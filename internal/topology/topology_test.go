package topology

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

type fakeDir struct{ name string }

func (e fakeDir) Name() string               { return e.name }
func (e fakeDir) IsDir() bool                { return false }
func (e fakeDir) Type() fs.FileMode          { return 0 }
func (e fakeDir) Info() (fs.FileInfo, error) { return nil, os.ErrNotExist }

type fakeRunner struct {
	mu      sync.Mutex
	calls   []string
	cmds    func(string, []string) probe.CmdResult
	files   map[string][]byte
	dirs    map[string][]fs.DirEntry
	stats   map[string]probe.PathStat
	tcpOK   bool
	tcp     []string
	tcpDown map[string]bool
	httpMap map[string]int
	bodies  map[string]string
}

func newFake() *fakeRunner {
	return &fakeRunner{
		files:   map[string][]byte{},
		dirs:    map[string][]fs.DirEntry{},
		stats:   map[string]probe.PathStat{},
		tcpOK:   true,
		httpMap: map[string]int{},
		bodies:  map[string]string{},
	}
}

func (f *fakeRunner) Run(_ context.Context, n string, a ...string) probe.CmdResult {
	f.mu.Lock()
	f.calls = append(f.calls, n+" "+strings.Join(a, " "))
	f.mu.Unlock()
	if f.cmds != nil {
		return f.cmds(n, a)
	}
	return probe.CmdResult{}
}
func (f *fakeRunner) HTTPGetStatus(_ context.Context, u string) (int, error) {
	if c, ok := f.httpMap[u]; ok {
		return c, nil
	}
	return 200, nil
}
func (f *fakeRunner) TCPCheck(_ context.Context, addr string) bool {
	f.mu.Lock()
	f.tcp = append(f.tcp, addr)
	f.mu.Unlock()
	return f.tcpOK && !f.tcpDown[addr]
}
func (f *fakeRunner) HTTPGetBody(_ context.Context, u string) (int, string, error) {
	if b, ok := f.bodies[u]; ok {
		return 200, b, nil
	}
	return 200, "ip=203.0.113.99\n", nil
}
func (f *fakeRunner) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) ReadDir(p string) ([]fs.DirEntry, error) {
	if d, ok := f.dirs[p]; ok {
		return d, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) Stat(p string) (probe.PathStat, error) {
	if s, ok := f.stats[p]; ok {
		return s, nil
	}
	return probe.PathStat{}, nil
}
func (f *fakeRunner) hasCall(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}
func (f *fakeRunner) checkReadOnly(t *testing.T, allowSpeed bool) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.Contains(c, "bootstrap") || strings.Contains(c, "bootout") || strings.Contains(c, "kickstart") || strings.HasPrefix(c, "sudo ") || strings.Contains(c, "--speed ") {
			t.Fatalf("read-only invariant I8 violated: %s", c)
		}
		if !allowSpeed && strings.Contains(c, "networkQuality") {
			t.Fatalf("unexpected networkQuality without --speed-test: %s", c)
		}
		if strings.Contains(c, "198.51.100.30") {
			t.Fatalf("the rule to keep apart is broken: probed work-gateway: %s", c)
		}
	}
}

func fix(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func probeFix(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "probe", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func noaMapFile(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../examples/noa/host-map.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func noaMap(t *testing.T) *hostMap {
	t.Helper()
	m, err := parseHostMap(noaMapFile(t))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The map of the host is data for commands too, so a slip in it is an error and never an argument.
func TestHostMap(t *testing.T) {
	for src, want := range map[string]string{
		`{}`:             "",
		`{"machine":[]}`: "unknown field",
		`{"machines":`:   "unexpected EOF",
		`{"internet":{"router_ip":"192.0.2.1; x"}}`:                   "router_ip",
		`{"internet":{"router_ip":"fe80::1%\"+x+\""}}`:                "router_ip",
		`{"internet":{"router_ip":"127.9"}}`:                          "router_ip",
		`{"services":[{"name":"web","bind":"127.9","port":80}]}`:      "bind",
		`{"services":[{"name":"web","bind":"lab.example"}]}`:          "bind",
		`{"services":[{"name":"web","port":80}]}`:                     "bind",
		`{"machines":[{"id":"lab","tailnet_ips":["127.9"]}]}`:         "tailnet_ips",
		`{"machines":[{"id":"lab","ssh":"127.9"}]}`:                   "no address",
		`{"machines":[{"id":"lab","ssh":"2130706441"}]}`:              "no address",
		`{"machines":[{"id":"lab","peer":"0x7f000009"}]}`:             "no address",
		`{"machines":[{"id":"lab","ssh":"-oProxyCommand=x"}]}`:        "no host name",
		`{"machines":[{"id":"lab","peer":"lab"}]}`:                    "",
		`{"about":"ok"} rest`:                                         "nothing after it",
		`{"about":"ok"}{"unknown":1}`:                                 "nothing after it",
		`null`:                                                        "one object",
		`{"machines":[{"id":"lab","tailnet_ips":["--timeout=1ns"]}]}`: "tailnet_ips",
		`{"machines":[{"id":"lab","tailnet_ips":["192.0.2.7; id"]}]}`: "tailnet_ips",
		`{"machines":[{"id":"lab","tailnet_ips":[""]}]}`:              "tailnet_ips",
		`{"internet":{"router_ip":"fe80::1% -f"}}`:                    "router_ip",
		`{"supervised_tunnels":[{"supervisor":"../../bin/sh"}]}`:      "name of a program",
		`{"machines":[{"id":"lab","peer":"lab","tailnet_ips":["192.0.2.7"],"ssh":"lab"}],"supervised_tunnels":[{"supervisor":"lab-supervise"}]}`: "",
	} {
		if _, err := parseHostMap([]byte(src)); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", src, err, want)
		}
	}
}

// Without a map nothing of another host is shown or asked, and each list stays a list for the app.
func TestTopologyWithoutAMap(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	delete(cfg.HostTools.Read, "host_map")
	f := healthyFake(t, repo, home, stateDir)
	delete(f.files, "/repo/tools/watch/clusters.json")
	rep, _, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, Peers: true})
	if err != nil || !slices.Contains(rep.NotSetUp, "host_map") || len(rep.Errors) > 0 {
		t.Fatalf("%v, not set up %v, errors %v", err, rep.NotSetUp, rep.Errors)
	}
	raw, _ := json.Marshal(rep)
	for _, part := range []string{`"machines":[]`, `"links":[]`, `"tailnets":[]`, `"services":[]`, `"endpoints":[]`, `"forwarded_udp_ports":[]`, `"isp":""`, `"router_ip":""`} {
		if !strings.Contains(string(raw), part) {
			t.Errorf("want %s", part)
		}
	}
	for _, call := range f.calls {
		if strings.Contains(call, "supervise") || strings.Contains(call, "ssh ") || strings.Contains(call, "asus") {
			t.Errorf("asked %s", call)
		}
	}
	// A map that cannot be read is an error, and the rest goes on.
	cfg = testCfg(t)
	f = healthyFake(t, repo, home, stateDir)
	f.files["/repo/host-map.json"] = []byte("{")
	if rep, code, _ := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, NoNetwork: true}); code != 2 || len(rep.Systems) == 0 || !strings.Contains(strings.Join(rep.Errors, ""), "host map") {
		t.Errorf("a broken map: exit %d, %v", code, rep.Errors)
	}
}

// The same for its services and for the router, also when only Tailscale knows whose address it is.
func TestAMapNeverAsksAnIsolatedAddress(t *testing.T) {
	never := testCfg(t).HostTools.Never
	for _, ip := range []string{never.Nets[0].Addr().String(), "::ffff:" + never.Nets[0].Addr().String(), "198.51.100.77"} {
		cfg, f := testCfg(t), healthyFake(t, "/repo", "/home/user", "/state")
		answers := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			if n == appTailscaleBin && slices.Contains(a, "status") {
				return probe.CmdResult{Stdout: `{"Peer":{"a":{"HostName":"` + never.Names[0] + `","DNSName":"x.y.","TailscaleIPs":["198.51.100.77"]}}}`}
			}
			return answers(n, a)
		}
		f.files["/repo/host-map.json"] = []byte(`{"services":[{"name":"web","bind":"` + ip + `","port":80},{"name":"own","bind":"127.0.0.1","port":81}],"internet":{"router_ip":"` + ip + `"}}`)
		rep, code, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", StateDir: "/state"})
		if err != nil || code != 2 || rep.Services[0].Healthy || !rep.Services[1].Healthy {
			t.Errorf("%s: exit %d, %v, %+v", ip, code, err, rep.Services)
		}
		if said := strings.Join(rep.Errors, "\n"); !strings.Contains(said, "service web") || !strings.Contains(said, "router_ip") {
			t.Errorf("%s: nobody is told: %s", ip, said)
		}
		if !slices.Equal(f.tcp, []string{"127.0.0.1:81"}) || f.hasCall("asus_mesh") || f.hasCall("1000 "+ip) {
			t.Errorf("%s: asked %v %v", ip, f.tcp, f.calls)
		}
	}
}

// Tailscale ties three names and more than one address to one machine. One barred is enough for each of the others, in a service, the router and a machine without an address.
func TestAMapKnowsEachNameOfABarredPeer(t *testing.T) {
	cfg := testCfg(t)
	cfg.DeviceIsolation = append(cfg.DeviceIsolation, config.IsolationSpec{From: "home", To: "egress", AlsoNamed: []string{"far.noa-home.ts.net"}}) // only a full DNS name
	name, ip := cfg.HostTools.Never.Names[0], cfg.HostTools.Never.Nets[0].Addr().String()
	for what, peer := range map[string]tsPeerRaw{
		"full DNS name":  {DNSName: "far.noa-home.ts.net.", HostName: "box", TailscaleIPs: []string{"198.51.100.77", "2001:db8::77"}},
		"host name":      {DNSName: "far.noa-other.ts.net.", HostName: name, TailscaleIPs: []string{"198.51.100.77", "2001:db8::77"}},
		"second address": {DNSName: "far.noa-other.ts.net.", HostName: "box", TailscaleIPs: []string{"198.51.100.77", "2001:db8::77", ip}},
		"free":           {DNSName: "far.noa-other.ts.net.", HostName: "box", TailscaleIPs: []string{"198.51.100.77", "2001:db8::77"}},
	} {
		isFree, isBarred := what == "free", neverAsk(cfg, tsStatusRaw{}, tsStatusRaw{Peer: map[string]tsPeerRaw{"a": peer}})
		for _, at := range []string{"far", "FAR", peer.DNSName, strings.TrimSuffix(peer.DNSName, "."), peer.HostName, "198.51.100.77", "::ffff:198.51.100.77", "2001:db8:0::77"} {
			if isBarred(at) == isFree {
				t.Errorf("%s: %s is barred: %v", what, at, !isFree)
			}
		}
		if isBarred("") || isBarred("192.0.2.7") || isBarred("lab") {
			t.Errorf("%s: a machine that is free is barred", what)
		}
		for _, one := range []mapMachine{{Machine: Machine{ID: "wg"}, Peer: "far", SSH: "wg-ssh"}, {Machine: Machine{ID: "wg"}, Peer: "wg", SSH: peer.HostName}} {
			f := newFake()
			f.cmds = func(string, []string) probe.CmdResult { return probe.CmdResult{Stdout: "hostname 192.0.2.7\n"} }
			got := buildMachines(context.Background(), f, cfg, []mapMachine{one}, map[string]bool{"far": true, "wg": true}, true, isBarred, allRead, func(string) {})
			if got[0].Reachable != isFree || f.hasCall("BatchMode") != isFree {
				t.Errorf("%s: %+v, asked %v", what, got, f.calls)
			}
		}
	}
}

// ssh prints where an alias leads. A way to or over a machine of never_connect is not taken.
func TestAMapNeverTakesAnAliasToAnIsolatedMachine(t *testing.T) {
	never := testCfg(t).HostTools.Never.Nets[0].Addr().String()
	for settings, isAsked := range map[string]bool{
		"hostname 192.0.2.7\n": true, "hostname " + never + "\n": false, "hostname 192.0.2.7\nproxyjump noa@" + never + "\n": false, "": false,
	} {
		f, said := newFake(), ""
		f.cmds = func(n string, a []string) probe.CmdResult {
			if a[0] == "-G" {
				return probe.CmdResult{Stdout: settings}
			}
			return probe.CmdResult{}
		}
		cfg, one := testCfg(t), mapMachine{Machine: Machine{ID: "lab", TailnetIPs: []string{"192.0.2.7"}}, Peer: "lab", SSH: "lab"}
		got := buildMachines(context.Background(), f, cfg, []mapMachine{one}, map[string]bool{"lab": true}, true, neverAsk(cfg), allRead, func(m string) { said += m })
		if got[0].Reachable != isAsked || f.hasCall("BatchMode") != isAsked || (said == "") != isAsked {
			t.Errorf("%q: %+v, %q, asked %v", settings, got, said, f.calls)
		}
	}
}

// An address reaches Python as an argument, never as a part of the program.
func TestTheRouterAddressIsAnArgument(t *testing.T) {
	f := newFake()
	readASUS(context.Background(), f, "/m", "192.0.2.1")
	if len(f.calls) != 1 || !strings.HasSuffix(f.calls[0], " 192.0.2.1") || strings.Count(f.calls[0], "192.0.2.1") != 1 {
		t.Error(f.calls)
	}
}

// Whatever the map says, a machine of never_connect is not asked.
func TestAMapNeverLeadsToAnIsolatedMachine(t *testing.T) {
	cfg, f := testCfg(t), newFake()
	never := cfg.HostTools.Never.Names[0]
	for _, one := range []mapMachine{
		{Machine: Machine{TailnetIPs: []string{"192.0.2.7"}}, Peer: never, SSH: "lab"},
		{Machine: Machine{TailnetIPs: []string{"192.0.2.7"}}, Peer: "lab", SSH: never},
		{Machine: Machine{ID: never, TailnetIPs: []string{"192.0.2.7"}}, Peer: "lab", SSH: "lab"},
		{Machine: Machine{Hostname: never, TailnetIPs: []string{"192.0.2.7"}}, Peer: "lab", SSH: "lab"},
		{Machine: Machine{LANIP: cfg.HostTools.Never.Nets[0].Addr().String(), TailnetIPs: []string{"192.0.2.7"}}, Peer: "lab", SSH: "lab"},
		{Machine: Machine{TailnetIPs: []string{"192.0.2.7", cfg.HostTools.Never.Nets[0].Addr().String()}}, Peer: "lab", SSH: "lab"},
	} {
		got := buildMachines(context.Background(), f, cfg, []mapMachine{one}, map[string]bool{never: true, "lab": true}, true, neverAsk(cfg), allRead, func(string) {})
		if got[0].Reachable || len(f.calls) > 0 {
			t.Errorf("%+v, asked %v", got, f.calls)
		}
	}
}

// allRead stands for two Tailscale clients that were both read.
func allRead(string) bool { return false }

func testCfg(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	c.HostTools.Root, c.HostTools.Gone = "/repo", nil // the scripts are in the answers of the fake runner, not on the disk
	return c
}

func healthyFake(t *testing.T, repo, home, stateDir string) *fakeRunner {
	f := newFake()
	f.files[filepath.Join(repo, "tools/watch/systems.json")] = []byte(fix(t, "systems.json"))
	f.files[filepath.Join(repo, "docs/infra/fleet.json")] = []byte(fix(t, "fleet.json"))
	f.files[filepath.Join(repo, "tools/watch/clusters.json")] = []byte(fix(t, "clusters.json"))
	f.files[filepath.Join(repo, "host-map.json")] = noaMapFile(t)
	f.files[filepath.Join(stateDir, "net-speed-last.json")] = []byte(fix(t, "network-quality.json"))
	f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{fakeDir{"com.noa.host.1password-connect.plist"}, fakeDir{"com.noa.host.caddy.plist"}}
	f.files["/Library/LaunchDaemons/com.noa.host.1password-connect.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.1password-connect</string><key>AssociatedBundleIdentifiers</key><array><string>com.noa.minihost</string></array></dict></plist>`)
	f.files["/Library/LaunchDaemons/com.noa.host.caddy.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.caddy</string><key>AssociatedBundleIdentifiers</key><array><string>com.noa.minihost</string></array></dict></plist>`)
	f.stats["/etc/watchkeeper/caddy-heartbeat-url"] = probe.PathStat{Exists: true, Mode: 0o600}

	f.cmds = func(n string, a []string) probe.CmdResult {
		j := n + " " + strings.Join(a, " ")
		switch {
		case strings.Contains(j, "tailscaled.socket netcheck"):
			return probe.CmdResult{Stdout: fix(t, "tailscale-netcheck.json")}
		case strings.Contains(j, "tailscaled.socket status"):
			return probe.CmdResult{Stdout: fix(t, "tailscale-status-brew.json")}
		case strings.Contains(j, "Tailscale status"):
			return probe.CmdResult{Stdout: fix(t, "tailscale-status-app.json")}
		case strings.Contains(j, "tailscale ping") || strings.Contains(j, "Tailscale ping"):
			if strings.Contains(j, "198.51.100.20") {
				return probe.CmdResult{Stdout: fix(t, "tailscale-ping-derp.txt")}
			}
			return probe.CmdResult{Stdout: fix(t, "tailscale-ping-direct.txt")}
		case strings.Contains(j, "ping") && strings.Contains(j, "192.0.2.1"):
			return probe.CmdResult{Stdout: fix(t, "ping-gw.txt")}
		case strings.Contains(j, "ping") && strings.Contains(j, "1.1.1.1"):
			return probe.CmdResult{Stdout: fix(t, "ping-cf.txt")}
		case strings.Contains(j, "scutil --dns"):
			return probe.CmdResult{Stdout: fix(t, "scutil-dns.txt")}
		case strings.Contains(j, "ipconfig getsummary"):
			b, _ := os.ReadFile(filepath.Join("..", "planner", "testdata", "ipconfig-en1.txt"))
			return probe.CmdResult{Stdout: string(b)}
		case strings.Contains(j, "netstat -rn"):
			return probe.CmdResult{Stdout: fix(t, "netstat-rn.txt")}
		case strings.Contains(j, "asus_mesh"):
			return probe.CmdResult{Stdout: fix(t, "asus-bundle-ok.json")}
		case strings.Contains(j, "cloudflare-tunnel-run status"):
			return probe.CmdResult{Stdout: fix(t, "cloudflare-tunnel-status.txt")}
		case strings.Contains(j, "assistant-supervise status"):
			return probe.CmdResult{Stdout: fix(t, "supervise-status.txt")}
		case strings.Contains(j, "df -k"):
			return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 500 500 50% 1 1 0% /\n"}
		case strings.Contains(j, "disk-link-check"):
			return probe.CmdResult{Stdout: probeFix(t, "disk-link-ok.txt")}
		case strings.Contains(j, "diskutil info /Volumes/Projects"):
			return probe.CmdResult{Stdout: probeFix(t, "diskutil-projects.txt")}
		case strings.Contains(j, "diskutil info /Volumes/TimeMachine"):
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/TimeMachine\nOwners: Enabled\nEncrypted: Yes\n"}
		case strings.Contains(j, "diskutil info /Volumes/Backup"):
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/Backup\nOwners: Enabled\nFileVault: Yes\n"}
		case strings.Contains(j, "diskutil info /Volumes/Archive"):
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/Archive\nOwners: Enabled\n"}
		case strings.Contains(j, "launchctl list"):
			return probe.CmdResult{Stdout: probeFix(t, "noa-launchctl-list.txt")}
		case strings.Contains(j, "mini-jobs status"):
			return probe.CmdResult{Stdout: "label: com.noa.host.caddy\nstate: running\nlast exit: 0\n" + probeFix(t, "noa-launchctl-print-env.txt")}
		case strings.Contains(j, "networkQuality"):
			return probe.CmdResult{Stdout: fix(t, "network-quality.json")}
		}
		return probe.CmdResult{}
	}
	return f
}

func TestCollectTopology_HealthyExit0(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	now := time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)
	rep, code, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, Now: now})
	if err != nil || code != 0 {
		t.Fatalf("want exit 0, got code=%d err=%v links=%+v iso=%+v net=%+v errors=%v", code, err, rep.Links, rep.IsolationRules, rep.Network, rep.Errors)
	}
	raw, _ := json.Marshal(rep)
	if strings.Contains(string(raw), "FAKE_SECRET_DO_NOT_LEAK") || strings.Contains(string(raw), "/smuggled") {
		t.Fatalf("secret leaked in topology JSON: %s", raw)
	}
	f.checkReadOnly(t, false)
}

func TestCollectTopology_TC_VERB_07(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	f.tcpDown = map[string]bool{"198.51.100.12:22": true, "198.51.100.20:22": true}
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "Tailscale status") {
			return probe.CmdResult{Stdout: strings.Replace(fix(t, "tailscale-status-app.json"), `"Online":true`, `"Online":false`, 2)}
		}
		return base(n, a)
	}
	rep, code, err := CollectTopology(context.Background(), cfg, Options{
		Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir,
		Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC),
	})
	if err != nil || code != 1 {
		t.Fatalf("TC-VERB-07 want exit 1 degraded, got code=%d err=%v", code, err)
	}
	machines := map[string]bool{}
	for _, m := range rep.Machines {
		machines[m.ID] = true
	}
	for _, id := range []string{"home", "laptop", "build-mini", "hub-home", "work-gateway"} {
		if !machines[id] {
			t.Fatalf("missing machine %q in %+v", id, rep.Machines)
		}
	}
	foundOP := false
	for _, sys := range rep.Systems {
		if sys.ID == "secrets" {
			for _, j := range sys.Jobs {
				if j.Label == "com.noa.host.1password-connect" {
					foundOP = true
				}
			}
		}
	}
	if !foundOP {
		t.Fatalf("missing com.noa.host.1password-connect under secrets system: %+v", rep.Systems)
	}
	for _, l := range rep.Links {
		if (l.From == "home" && l.To == "work-gateway") || (l.From == "work-gateway" && l.To == "home") {
			t.Fatalf("the rule to keep apart is broken: link %+v", l)
		}
	}
	if len(rep.IsolationRules) == 0 || rep.IsolationRules[0].Expected != "absent" || rep.IsolationRules[0].Status != "ok" {
		t.Fatalf("bad isolation rules: %+v", rep.IsolationRules)
	}
	f.checkReadOnly(t, false)
}

func TestCollectTopology_ADR004Violations(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	cases := []struct {
		name  string
		setup func(*fakeRunner)
	}{
		{"fleet link", func(f *fakeRunner) {
			f.files[filepath.Join(repo, "docs/infra/fleet.json")] = []byte(`{"links":[["home","work-gateway","bad"]]}`)
		}},
		{"brew tailscale peer", func(f *fakeRunner) {
			base := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				if strings.Contains(n+" "+strings.Join(a, " "), "tailscaled.socket status") {
					return probe.CmdResult{Stdout: strings.Replace(fix(t, "tailscale-status-brew.json"), `"p3":`, `"p4":{"HostName":"work-gateway","DNSName":"work-gateway.noa-home.ts.net.","TailscaleIPs":["198.51.100.30"],"Online":true,"Tags":["tag:egress"]},"p3":`, 1)}
				}
				return base(n, a)
			}
		}},
		{"netstat wg route", func(f *fakeRunner) {
			base := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				if strings.Contains(n+" "+strings.Join(a, " "), "netstat -rn") {
					return probe.CmdResult{Stdout: fix(t, "netstat-rn.txt") + "203.0.113.0/24 link#99 UCS utun9\n"}
				}
				return base(n, a)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := healthyFake(t, repo, home, stateDir)
			tc.setup(f)
			rep, code, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)})
			if err != nil || code != 1 || len(rep.IsolationRules) == 0 || rep.IsolationRules[0].Status != "violated" {
				t.Fatalf("case=%s want violated exit 1, got code=%d err=%v iso=%+v", tc.name, code, err, rep.IsolationRules)
			}
		})
	}
}

func TestCollectTopology_TC_VERB_10(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "asus_mesh") {
			return probe.CmdResult{Stdout: `{"dns":{"server":"192.0.2.1","verdict":"ok","nvram":{},"dnspriv_servers":[]},"wan_nvram":{},"mesh_error":"router unreachable","clients":[{"mac":"02:00:00:00:00:99","name":"Private-Phone-Test"}]}`}
		}
		return base(n, a)
	}
	rep, code, err := CollectTopology(context.Background(), cfg, Options{
		Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir,
		Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC),
	})
	if err != nil || code != 2 || rep.Network == nil || !slices.Equal(rep.Errors, []string{"router read failed: router unreachable"}) {
		t.Fatalf("TC-VERB-10 want exit 2 and the reason, with network block, got code=%d err=%v", code, err)
	}
	raw, _ := json.Marshal(rep.Network)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"wan", "speed", "dns", "mesh", "tailscale_peers", "tunnels"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing network key %q in %s", k, raw)
		}
	}
	if rep.Network.Speed.Mode != "cached_6h" {
		t.Fatalf("want cached_6h, got %q", rep.Network.Speed.Mode)
	}
	if rep.Network.Mesh.State != "blind" || rep.Network.Mesh.Reason == "" {
		t.Fatalf("want blind mesh with reason, got %+v", rep.Network.Mesh)
	}
	if strings.Contains(string(raw), "02:00:00:00:00:99") || strings.Contains(string(raw), "Private-Phone-Test") {
		t.Fatalf("privacy invariant violated: client MAC or name leaked in %s", raw)
	}
	f.checkReadOnly(t, false)
}

func TestCollectTopology_FlagsAndSpeed(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	t.Run("stale speed exits 1", func(t *testing.T) {
		f := healthyFake(t, repo, home, stateDir)
		rep, code, err := CollectTopology(context.Background(), cfg, Options{
			Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir,
			Now: time.Date(2026, 12, 23, 8, 45, 0, 0, time.UTC),
		})
		if err != nil || code != 1 || !rep.Network.Speed.Stale {
			t.Fatalf("want stale exit 1, got code=%d err=%v speed=%+v", code, err, rep.Network.Speed)
		}
	})
	t.Run("no-network skips network probes", func(t *testing.T) {
		f := healthyFake(t, repo, home, stateDir)
		rep, code, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, NoNetwork: true})
		if err != nil || code != 0 || rep.Network != nil {
			t.Fatalf("want nil network exit 0, got code=%d err=%v net=%+v", code, err, rep.Network)
		}
		for _, sub := range []string{"netcheck", "ping ", "asus_mesh", "scutil --dns", "cloudflare-tunnel-run"} {
			if f.hasCall(sub) {
				t.Fatalf("unexpected call %q with --no-network", sub)
			}
		}
	})
	t.Run("opt-in speed-test", func(t *testing.T) {
		f := healthyFake(t, repo, home, t.TempDir())
		rep, code, err := CollectTopology(context.Background(), cfg, Options{
			Runner: f, RepoRoot: repo, Home: home, StateDir: "", SpeedTest: true,
			Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC),
		})
		if err != nil || code != 0 || rep.Network.Speed.Mode != "live_opt_in" || rep.Network.Speed.Stale {
			t.Fatalf("want live_opt_in exit 0, got code=%d err=%v speed=%+v", code, err, rep.Network.Speed)
		}
		if !f.hasCall("networkQuality") {
			t.Fatal("expected networkQuality invocation under --speed-test")
		}
		f.checkReadOnly(t, true)
	})
}

func TestRenderASCIIAndDOT(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	rep, _, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	var ascii, dot bytes.Buffer
	RenderASCII(&ascii, rep, false)
	RenderDOT(&dot, rep)
	if strings.Contains(ascii.String(), "```mermaid") || !strings.Contains(ascii.String(), "kept apart") || !strings.Contains(ascii.String(), "Cellar") {
		t.Fatalf("bad ascii render:\n%s", ascii.String())
	}
	if !strings.HasPrefix(dot.String(), "digraph minihost_topology") || strings.Contains(dot.String(), `"home" -> "work-gateway"`) {
		t.Fatalf("bad dot render:\n%s", dot.String())
	}
}

func TestAStateOfATunnelIsWhatItsStatusSays(t *testing.T) {
	const up = "tunnel-serve           always          2026-12-21 00:45 up 16h, pid 4203        no-LLM   bot:hm\n"
	for out, want := range map[string]string{
		"": "unknown", "permission denied": "unknown", up: "up", strings.ReplaceAll(up, "up 16h, pid 4203", "exit 1"): "down",
	} {
		f := newFake()
		f.cmds = func(string, []string) probe.CmdResult { return probe.CmdResult{Stdout: out} }
		got := collectTunnels(context.Background(), f, noaMap(t), "/repo/tunnel", "/home/user")
		if s := got[len(got)-1].State; s != want {
			t.Errorf("status %q: want %s, got %s", out, want, s)
		}
	}
}

func TestPeerThatAnswersIsReachable(t *testing.T) {
	const air, build = "198.51.100.12:22", "198.51.100.20:22"
	for name, tc := range map[string]struct {
		offline bool
		down    map[string]bool
		want    map[string]bool
	}{
		"tailscale says online, no answer": {false, map[string]bool{air: true, build: true}, map[string]bool{"laptop": true, "build-mini": true}},
		"offline, both answer":             {true, nil, map[string]bool{"laptop": true, "build-mini": true}},
		"offline, only the Air answers":    {true, map[string]bool{build: true}, map[string]bool{"laptop": true, "build-mini": false}},
		"offline, no answer":               {true, map[string]bool{air: true, build: true}, map[string]bool{"laptop": false, "build-mini": false}},
	} {
		repo, home, stateDir := "/repo", "/home/user", "/state"
		f := healthyFake(t, repo, home, stateDir)
		f.tcpDown = tc.down
		base := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			res := base(n, a)
			if tc.offline && strings.Contains(strings.ToLower(n), "tailscale") {
				res.Stdout = strings.NewReplacer(`"Online":true`, `"Online":false`, `"Online": true`, `"Online": false`).Replace(res.Stdout)
			}
			return res
		}
		rep, _, err := CollectTopology(context.Background(), testCfg(t), Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range rep.Machines {
			if want, ok := tc.want[m.ID]; ok && m.Reachable != want {
				t.Errorf("%s: %s reachable=%v, want %v", name, m.ID, m.Reachable, want)
			}
		}
	}
}

func TestCollectTopology_RenamedJobs(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	const dir, to = "/Library/LaunchDaemons/", "so.console.minihost.caddy"
	f.files[dir+to+".plist"] = []byte(strings.NewReplacer("com.noa.host.caddy", to, "com.noa.minihost", "so.console.minihost").Replace(string(f.files[dir+"com.noa.host.caddy.plist"])))
	delete(f.files, dir+"com.noa.host.caddy.plist")
	f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{fakeDir{"com.noa.host.1password-connect.plist"}, fakeDir{to + ".plist"}}
	rep, _, _ := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir})
	owners := map[string]string{}
	for _, s := range rep.Services {
		owners[s.Name] = s.OwnerJob
	}
	if owners["caddy"] != to || owners["1p-connect"] != "com.noa.host.1password-connect" {
		t.Fatalf("a service must name the installed job: %v", owners)
	}
	raw, _ := json.Marshal(rep.Systems)
	if !strings.Contains(string(raw), `"`+to+`"`) || strings.Contains(string(raw), `"com.noa.host.caddy"`) {
		t.Fatalf("the system does not show the installed name: %s", raw)
	}
}

// The old field keeps its words for the app of today, the new one says what the router said.
func TestBackhaulAndFixedWords(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/noa", "/state"
	for wired, want := range map[string][2]string{
		"":                          {"5G wireless", "not known"},
		`"wired_mac":null,`:         {"5G wireless", "not known"},
		`"wired_mac":"",`:           {"5G wireless", "not known"},
		`"wired_mac":[],`:           {"5G wireless", "wireless"},
		`"wired_mac":"[]",`:         {"5G wireless", "wireless"},
		`"wired_mac":["02:00:00"],`: {"wired", "wired"},
		`"wired_mac":"02:00:00",`:   {"5G wireless", "wired"},
	} {
		f := healthyFake(t, repo, home, stateDir)
		base := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			res := base(n, a)
			if strings.Contains(strings.Join(a, " "), "asus_mesh") {
				res.Stdout = strings.Replace(res.Stdout, `"alias":"Upstairs",`, `"alias":"Upstairs",`+wired, 1)
			}
			return res
		}
		rep, _, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)})
		if err != nil || len(rep.Network.Mesh.Nodes) != 2 {
			t.Fatalf("%s: %v", wired, err)
		}
		root, node := rep.Network.Mesh.Nodes[0], rep.Network.Mesh.Nodes[1]
		if got := [2]string{node.Backhaul, node.BackhaulLink}; got != want || root.Backhaul != "root" || root.BackhaulLink != "root" {
			t.Errorf("%s: %v, want %v, root %+v", wired, got, want, root)
		}
		if raw, _ := json.Marshal(rep); strings.Contains(string(raw), "02:00:00") {
			t.Errorf("%s: a hardware address came out", wired)
		}
		wan := rep.Network.WAN
		if wan.ISP == "" || wan.ONTModel == "" || !wan.DoubleNAT || len(wan.ForwardedUDPPorts) == 0 {
			t.Errorf("the app of today lost a word: %+v", wan)
		}
		for _, k := range []string{"isp", "double_nat", "ont_model", "forwarded_udp_ports"} {
			if wan.Sources[k] != "fixed" {
				t.Errorf("%s is drawn as a fact: %v", k, wan.Sources)
			}
		}
	}
}

// Two readers at the same time: the router ends the login of one of them. Each way to get nothing is told.
func TestARouterThatGivesNothingIsAnError(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/noa", "/state"
	const nodes = `"mesh":{"nodes":[{"alias":"Cellar","level":"0","online":"1"}]}`
	for name, tc := range map[string]struct {
		res  probe.CmdResult
		want string
	}{
		"timeout":     {probe.CmdResult{Err: errors.New("signal: killed")}, "signal: killed"},
		"no answer":   {probe.CmdResult{ExitCode: 1}, "asus_mesh returned empty or invalid JSON"},
		"cut off":     {probe.CmdResult{Stdout: `{"dns":`}, "asus_mesh JSON parse error: unexpected end of JSON input"},
		"login":       {probe.CmdResult{Stdout: `{"dns":{"verdict":"ok"},"mesh_error":"login rejected"}`}, "login rejected"},
		"no points":   {probe.CmdResult{Stdout: `{"dns":{"verdict":"ok"},"mesh":{"nodes":[]}}`}, "the router gave an empty page, another program may be reading it (asus_mesh returned no nodes)"},
		"no settings": {probe.CmdResult{Stdout: `{"dns":{"verdict":"ok","nvram":{"dnspriv_enable":""}},"wan_nvram":{"link_internet":""},` + nodes + `}`}, "the router gave an empty page, another program may be reading it (asus_mesh returned no settings)"},
		"not set up":  {probe.CmdResult{Stdout: `{"mesh_error":"not set up on this host"}`}, ""},
		"half read":   {probe.CmdResult{Stdout: `{"dns":{"verdict":"ok","nvram":{"dnssec_enable":"0"}},"wan_nvram":{"link_internet":"2"},` + nodes + `}`}, ""},
		"all is read": {probe.CmdResult{Stdout: `{"dns":{"verdict":"ok","nvram":{"dnspriv_enable":"0"}},"wan_nvram":{"link_internet":"2"},` + nodes + `}`}, ""},
	} {
		f := healthyFake(t, repo, home, stateDir)
		base := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			if strings.Contains(strings.Join(a, " "), "asus_mesh") {
				return tc.res
			}
			return base(n, a)
		}
		var rep *TopologyReport
		var code int
		var err error
		synctest.Test(t, func(t *testing.T) {
			rep, code, err = CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir, Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)})
		})
		if err != nil {
			t.Fatal(err)
		}
		var text bytes.Buffer
		RenderASCII(&text, rep, false)
		if tc.want == "" {
			dot := map[string]string{"half read": "dot=not read dnssec=false", "all is read": "dot=false dnssec=not read", "not set up": "dot=not read dnssec=not read"}[name]
			if len(rep.Errors) != 0 || code != 0 || !strings.Contains(text.String(), dot) || rep.Network.DNS.DoTNotRead != (name != "all is read") {
				t.Errorf("%s: exit %d, %v\n%s", name, code, rep.Errors, text.String())
			}
			continue
		}
		if code != 2 || !slices.Equal(rep.Errors, []string{"router read failed: " + tc.want}) || rep.Network.Mesh.Reason != tc.want || !strings.Contains(text.String(), "dot=not read dnssec=not read") {
			t.Errorf("%s: exit %d, %v, %q\n%s", name, code, rep.Errors, rep.Network.Mesh.Reason, text.String())
		}
	}
}

// The clock is the one of the test, so 3 seconds take no time and are exact.
func TestABadPageOfTheRouterIsAskedOnceMore(t *testing.T) {
	const good = `{"dns":{"verdict":"ok","nvram":{"dnspriv_enable":"1"}},"wan_nvram":{"link_internet":"2"},"mesh":{"nodes":[{"alias":"Cellar","level":"0","online":"1"}]}}`
	bad := func(page string) string {
		return `{"dns":{"verdict":"ok"},"bad_page":"` + page + `","mesh_error":"Expecting value: line 1 column 1 (char 0)"}`
	}
	refused, silent := `{"mesh_error":"login rejected"}`, `{"mesh_error":"<urlopen error timed out>"}`
	const empty, sentence = "Expecting value: line 1 column 1 (char 0)", "page, another program may be reading it"
	for name, tc := range map[string]struct {
		answers []string
		limit   time.Duration
		state   string
		reason  string
		took    time.Duration
	}{
		"good":                  {[]string{good}, time.Minute, "ok", "", 0},
		"empty, then good":      {[]string{bad("empty"), good}, time.Minute, "ok", "", 3 * time.Second},
		"no points, then good":  {[]string{`{"mesh":{"nodes":[]}}`, good}, time.Minute, "ok", "", 3 * time.Second},
		"empty two times":       {[]string{bad("empty"), bad("empty")}, time.Minute, "blind", "the router gave an empty " + sentence + " (" + empty + ")", 3 * time.Second},
		"broken two times":      {[]string{bad("empty"), bad("broken")}, time.Minute, "blind", "the router gave a broken " + sentence + " (" + empty + ")", 3 * time.Second},
		"empty, then refused":   {[]string{bad("empty"), refused}, time.Minute, "blind", "login rejected", 3 * time.Second},
		"refused":               {[]string{refused}, time.Minute, "blind", "login rejected", 0},
		"silent":                {[]string{silent}, time.Minute, "blind", "<urlopen error timed out>", 0},
		"no time to ask again":  {[]string{bad("empty")}, 2 * time.Second, "blind", "the router gave an empty " + sentence + " (" + empty + ")", 2 * time.Second},
		"cut in the second ask": {[]string{bad("empty"), "cut"}, 4 * time.Second, "blind", "the router gave an empty " + sentence + " (" + empty + ")", 4 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), tc.limit)
				defer cancel()
				f, asked, start := newFake(), 0, time.Now()
				f.cmds = func(string, []string) probe.CmdResult {
					asked++
					if asked > len(tc.answers) {
						t.Fatalf("asked %d times", asked)
					}
					if tc.answers[asked-1] == "cut" {
						<-ctx.Done()
						return probe.CmdResult{Err: errors.New("signal: killed")}
					}
					return probe.CmdResult{Stdout: tc.answers[asked-1]}
				}
				mesh, dns, _ := collectASUS(ctx, f, "/repo", "192.0.2.1")
				if mesh.State != tc.state || mesh.Reason != tc.reason || asked != len(tc.answers) || time.Since(start) != tc.took || dns.DoTEnabled != (tc.state == "ok") {
					t.Errorf("%s, %q, asked %d times in %s, DoT %v", mesh.State, mesh.Reason, asked, time.Since(start), dns.DoTEnabled)
				}
			})
		})
	}
}

// The script itself says which failure is a bad page, so it runs here with a router that is made up.
func TestTheScriptKnowsABadPage(t *testing.T) {
	for fault, want := range map[string]string{
		`json.loads("")`: "empty", `json.loads("<html>login</html>")`: "broken", `[].get("x")`: "broken", `sys.exit("login rejected")`: "",
		`(_ for _ in ()).throw(urllib.error.URLError("timed out"))`: "", `(_ for _ in ()).throw(TimeoutError("timed out"))`: "",
	} {
		dir := t.TempDir()
		for file, text := range map[string]string{
			"__init__.py": "", "cli.py": "DNS_PROBE_NAMES = ()\ndef dns_verdict(probes): return 'ok'\n",
			"client.py": "import json, sys, urllib.error\ndef login(): " + fault + "\n",
		} {
			if err := os.MkdirAll(filepath.Join(dir, "asus_mesh"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "asus_mesh", file), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("/usr/bin/python3", "-c", asusBundlePy, "192.0.2.1")
		cmd.Env = append(os.Environ(), "PYTHONPATH="+dir)
		out, err := cmd.Output()
		var got struct {
			BadPage   string `json:"bad_page"`
			MeshError string `json:"mesh_error"`
		}
		if err != nil || json.Unmarshal(out, &got) != nil || got.BadPage != want || got.MeshError == "" {
			t.Errorf("%s: %v, %s", fault, err, out)
		}
	}
}

func TestADropOfATunnelHasItsTime(t *testing.T) {
	f, at := newFake(), time.Date(2026, 12, 20, 7, 0, 0, 0, time.UTC)
	f.cmds = func(string, []string) probe.CmdResult {
		return probe.CmdResult{Stdout: "one-serve  up (pid 7)  restarts 0\ntwo-serve  up (pid 8)  restarts 1\nother-serve  up (pid 9)  restarts 2\n"}
	}
	// The start of the job writes its file too, with a 0.
	for _, sub := range []string{"one", "two"} {
		f.stats["/home/user/.local/state/cloudflare-tunnel/"+sub+"-serve.restarts"] = probe.PathStat{Exists: true, ModTime: at}
	}
	got := collectTunnels(context.Background(), f, noaMap(t), "/repo/tunnel", "/home/user")
	for i, want := range []string{"", "2026-12-20T07:00:00Z", ""} {
		if got[i].LastRestart != want {
			t.Errorf("%s: want %q, got %q", got[i].Subjob, want, got[i].LastRestart)
		}
	}
}

func TestTheSettingsSayWhatAServiceIs(t *testing.T) {
	got := toldServices([]Service{{Name: "solar-api", Port: 8820}, {Name: "caddy", Port: 443}}, []config.ServiceSpec{
		{Name: "solar-api", Title: "Roof power", Line: "What the roof gives today", Sign: "solar"}, {Name: "not-here", Title: "Nobody"},
	})
	want := []Service{{Name: "solar-api", Port: 8820, Title: "Roof power", Line: "What the roof gives today", Sign: "solar"}, {Name: "caddy", Port: 443}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if raw, _ := json.Marshal(got[1]); strings.Contains(string(raw), "title") || strings.Contains(string(raw), "sign") {
		t.Fatalf("a service that nobody described has no empty words: %s", raw)
	}
}

func TestTheHomeOfNoaDescribesTwoServices(t *testing.T) {
	cfg, err := config.Load("../../examples/noa/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	all := cfg.Things.Service
	if len(all) != 2 || all[0].Name == "" || all[0].Title == "" || all[0].Line == "" || all[0].Sign == "" || all[1].Sign == "" {
		t.Fatalf("services of Noa: %+v", all)
	}
}

// A machine without an address, and the Mac itself with a peer, are no reason to stop.
func TestAMachineWithoutAnAddress(t *testing.T) {
	cfg, f := testCfg(t), newFake()
	cfg.Network.Tailscale.Nodes = nil
	got := buildMachines(context.Background(), f, cfg, []mapMachine{
		{Machine: Machine{ID: "home", TailnetIPs: []string{"192.0.2.1"}}, Self: true, Peer: "home"}, {Machine: Machine{ID: "lab"}, Peer: "lab", SSH: "lab"},
	}, map[string]bool{}, true, neverAsk(cfg), allRead, func(string) {})
	if !got[0].Reachable || got[1].Reachable || len(f.tcp)+len(f.calls) > 0 {
		t.Errorf("%+v, asked %v %v", got, f.tcp, f.calls)
	}
}

// Tailscale knows a machine by three names and more than one address. One barred is enough.
func TestABarredPeerGetsNoPing(t *testing.T) {
	cfg := testCfg(t)
	name, ip := cfg.HostTools.Never.Names[0], cfg.HostTools.Never.Nets[0].Addr().String()
	for _, peer := range []tsPeerRaw{
		{DNSName: name + ".noa-home.ts.net.", HostName: "box", TailscaleIPs: []string{"192.0.2.7"}}, {DNSName: "box.noa-home.ts.net.", HostName: name, TailscaleIPs: []string{"192.0.2.7"}},
		{DNSName: "box.noa-home.ts.net.", TailscaleIPs: []string{"192.0.2.7", "::ffff:" + ip}}, {DNSName: "box.noa-home.ts.net.", TailscaleIPs: []string{"192.0.2.7"}},
	} {
		f := newFake()
		peer.Online = true
		collectTailscalePeers(context.Background(), f, cfg, tsStatusRaw{Peer: map[string]tsPeerRaw{"a": peer}}, tsStatusRaw{})
		if isFree := peer.HostName == "" && len(peer.TailscaleIPs) == 1; f.hasCall(" ping ") != isFree {
			t.Errorf("%+v: asked %v", peer, f.calls)
		}
	}
}

// Nobody wrote down the router and the port, so the table of routes says them. A program that is not here is no fault.
func TestTopologyWithoutSettings(t *testing.T) {
	r := &fakeRunner{cmds: func(name string, args []string) probe.CmdResult {
		switch j := name + " " + strings.Join(args, " "); {
		case strings.Contains(strings.ToLower(name), "tailscale"):
			return probe.CmdResult{ExitCode: 2, Err: os.ErrNotExist}
		case strings.Contains(j, "netstat -rn"):
			return probe.CmdResult{Stdout: "Destination Gateway Flags Netif Expire\ndefault link#22 UCSIg utun4\ndefault 192.0.2.1 UGScg en0\n"}
		case strings.Contains(j, "df -k"):
			return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity Mounted\n/dev/disk3s1s1 1000 400 400 40% /\n"}
		case j == "/usr/sbin/ipconfig getsummary en0":
			return probe.CmdResult{Stdout: "  IPv4 : <array> {\n    0 : 192.0.2.7\n  }\n"}
		}
		return probe.CmdResult{}
	}}
	rep, _, err := CollectTopology(t.Context(), config.BuiltIn("Studio mini"), Options{Runner: r, Home: t.TempDir()})
	if err != nil || len(rep.Errors) > 0 || !rep.NoSettings || rep.Network.WAN.LANIP != "192.0.2.7" || rep.Network.DNS.RouterIP != "192.0.2.1" || len(rep.Disks) != 1 {
		t.Errorf("%v: %+v, network %+v", err, rep, rep.Network)
	}
}
