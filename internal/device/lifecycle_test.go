package device

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

type fakeRunner struct {
	mu   sync.Mutex
	cmds func(string, []string) probe.CmdResult

	sshTo string // the host that ssh -G names, "" is the alias itself
	askG  int
	onAsk func() // runs before each answer of ssh -G
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) probe.CmdResult {
	if len(args) > 0 && args[0] == "-G" {
		f.askG++
		if f.onAsk != nil {
			f.onAsk()
		}
		return probe.CmdResult{Stdout: "hostname " + cmp.Or(f.sshTo, args[len(args)-1])}
	}
	f.mu.Lock()
	fn := f.cmds
	f.mu.Unlock()
	if fn != nil {
		return fn(name, args)
	}
	return probe.CmdResult{}
}
func (f *fakeRunner) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (f *fakeRunner) ReadFile(string) ([]byte, error)                    { return nil, os.ErrNotExist }
func (f *fakeRunner) ReadDir(string) ([]fs.DirEntry, error)              { return nil, os.ErrNotExist }
func (f *fakeRunner) Stat(string) (probe.PathStat, error)                { return probe.PathStat{}, nil }

type fakeWriter struct {
	mu     sync.Mutex
	events []string
	files  map[string][]byte
	cmds   func(string, []string) probe.CmdResult
}

func newFakeWriter() *fakeWriter { return &fakeWriter{files: map[string][]byte{}} }

func (w *fakeWriter) RunMutating(_ context.Context, name string, args ...string) probe.CmdResult {
	w.mu.Lock()
	w.events = append(w.events, "cmd:"+filepath.Base(name)+" "+strings.Join(args, " "))
	fn := w.cmds
	w.mu.Unlock()
	if fn != nil {
		return fn(name, args)
	}
	return probe.CmdResult{}
}

func (w *fakeWriter) WriteFileAtomic(path string, data []byte, _ os.FileMode) error {
	if err := config.ScanSecretsString(string(data)); err != nil {
		return err
	}
	w.mu.Lock()
	w.events = append(w.events, "write:"+filepath.Base(path))
	w.files[path] = append([]byte(nil), data...)
	w.mu.Unlock()
	return nil
}

func (w *fakeWriter) RemoveFile(path string) error {
	w.mu.Lock()
	w.events = append(w.events, "rm:"+filepath.Base(path))
	delete(w.files, path)
	w.mu.Unlock()
	return nil
}

func (w *fakeWriter) ReadFile(path string) ([]byte, error) {
	w.mu.Lock()
	b, ok := w.files[path]
	w.mu.Unlock()
	if ok {
		return append([]byte(nil), b...), nil
	}
	return nil, os.ErrNotExist
}

func (w *fakeWriter) MkdirAll(path string, _ os.FileMode) error {
	w.mu.Lock()
	w.events = append(w.events, "mkdir:"+filepath.Base(path))
	w.mu.Unlock()
	return nil
}

type fakeTxHandle struct {
	planID   string
	backups  map[string][]byte
	absent   map[string]bool
	status   string
	errCode  string
	released bool
	failRest bool
	w        *fakeWriter
}

func (h *fakeTxHandle) PlanID() string    { return h.planID }
func (h *fakeTxHandle) BackupDir() string { return "/tmp/fake-backup/" + h.planID }
func (h *fakeTxHandle) BackupFile(path string) error {
	if h.w == nil {
		return nil
	}
	if b, err := h.w.ReadFile(path); err == nil {
		h.backups[path] = b
	} else {
		h.absent[path] = true
	}
	return nil
}
func (h *fakeTxHandle) RestoreFile(path string, w Writer) error {
	if h.failRest {
		return errors.New("injected restore error")
	}
	if h.absent[path] {
		return w.RemoveFile(path)
	}
	if b, ok := h.backups[path]; ok {
		return w.WriteFileAtomic(path, b, 0o600)
	}
	return errors.New("missing backup for " + path)
}
func (h *fakeTxHandle) RecordStep(_, _, _ string) error { return nil }
func (h *fakeTxHandle) SetStatus(status, errCode string) error {
	h.status, h.errCode = status, errCode
	return nil
}
func (h *fakeTxHandle) Release() error { h.released = true; return nil }

type fakeTxMgr struct {
	checkErr error
	acquire  int
	w        *fakeWriter
	last     *fakeTxHandle
	failRest bool
}

func (m *fakeTxMgr) CheckReady() error { return m.checkErr }
func (m *fakeTxMgr) Acquire(planID, _, _ string) (TxHandle, error) {
	if m.checkErr != nil {
		return nil, m.checkErr
	}
	m.acquire++
	m.last = &fakeTxHandle{planID: planID, backups: map[string][]byte{}, absent: map[string]bool{}, failRest: m.failRest, w: m.w}
	return m.last, nil
}

func loadFixture(t *testing.T) (*config.Config, string, string) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "devices", "testdata", "noa-devices.toml"))
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(src), "[network.tailscale]\n", "[network.tailscale]\nauth_key_ref = \"op://example/tailscale-authkey/credential\"\n", 1)
	home := t.TempDir()
	cfgPath := filepath.Join(home, "minihost.toml")
	if err := os.WriteFile(cfgPath, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{config.HostToolsFile: "format = 1\n[run]\ntailscale_admin = \"tailscale-admin\"\n[say]\nnever_connect = \"lab-far 203.0.113.2 203.0.113.128/25\"\nprotected_devices = \"noa-mini\"\n", "tailscale-admin": ""} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(cfgPath), name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if cfg.HostTools, err = config.ReadHostTools(filepath.Dir(cfgPath)); err != nil {
		t.Fatal(err)
	}
	return cfg, cfgPath, home
}

func seedWithDevice(t *testing.T, d config.DeviceSpec) (*config.Config, string, string, *fakeWriter, *fakeTxMgr) {
	t.Helper()
	_, cfgPath, home := loadFixture(t)
	raw, _ := os.ReadFile(cfgPath)
	updated, err := UpsertDeviceInTOML(string(raw), d, nil)
	if err != nil {
		t.Fatalf("upsert fixture device: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(updated)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HostTools, err = config.ReadHostTools(filepath.Dir(cfgPath)); err != nil {
		t.Fatal(err)
	}
	w := newFakeWriter()
	w.files[cfgPath] = []byte(updated)
	return cfg, cfgPath, home, w, &fakeTxMgr{w: w}
}

func peerJSON(name, tailnet, ip string) string {
	return `{"Self":{"Online":true},"Peer":{"p1":{"HostName":"` + name + `","DNSName":"` + name + `.` + tailnet + `.","TailscaleIPs":["` + ip + `"],"Online":true}}}`
}

// covers: D3a
func TestAddDevice_HappyPath_TC_DEV_01(t *testing.T) {
	cfg, cfgPath, home := loadFixture(t)
	w := newFakeWriter()
	w.files[cfgPath], _ = os.ReadFile(cfgPath)
	tx := &fakeTxMgr{w: w}
	r := &fakeRunner{cmds: func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "status --json") {
			return probe.CmdResult{Stdout: peerJSON("lab-one", defaultPersonalTailnet, "198.51.100.110")}
		}
		return probe.CmdResult{}
	}}
	// Leave TailscaleIP empty to confirm discovered IP is persisted and written into SSH config.
	res, code := AddDevice(context.Background(), cfg, AddOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home,
		ID: "lab-one", Role: "client", TailscaleName: "lab-one",
		SSHAlias: "lab-one", SSHUser: "admin", SSHKeyRef: "op://example/ssh-lab-one/public-key",
		Apply: true, Now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
	})
	if code != ExitOK || res.FinalState != StateJoined || tx.last.status != "committed" || !tx.last.released {
		t.Fatalf("want joined exit 0 committed, got code=%d res=%+v tx=%+v", code, res, tx.last)
	}
	if sshB, _ := w.ReadFile(filepath.Join(home, ".ssh", "config.d", "lab-one.conf")); !strings.Contains(string(sshB), "HostName 198.51.100.110") {
		t.Fatalf("expected discovered IP in ssh config, got %q", string(sshB))
	}
	updated, err := config.Parse(string(w.files[cfgPath]))
	if err != nil {
		t.Fatal(err)
	}
	ok := false
	for _, d := range updated.Devices {
		if d.ID == "lab-one" && d.State == "joined" && d.TailscaleIP == "198.51.100.110" {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("lab-one not joined with discovered IP in manifest")
	}
}

// covers: D1d D2 D3a
func TestAddDevice_RunnerpoolHumanGateThenJoin_TC_DEV_02(t *testing.T) {
	cfg, cfgPath, home := loadFixture(t)
	w := newFakeWriter()
	w.files[cfgPath], _ = os.ReadFile(cfgPath)
	tx := &fakeTxMgr{w: w}
	rpReady := false
	r := &fakeRunner{cmds: func(n string, a []string) probe.CmdResult {
		j := strings.Join(a, " ")
		if strings.Contains(j, "status --json") {
			return probe.CmdResult{Stdout: peerJSON("lab-rp", defaultPersonalTailnet, "198.51.100.111")}
		}
		if strings.Contains(j, "node ls") {
			if rpReady {
				return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-rp","state":"ready","connected":true}]}`}
			}
			return probe.CmdResult{Stdout: `{"nodes":[]}`}
		}
		return probe.CmdResult{}
	}}
	w.cmds = func(n string, _ []string) probe.CmdResult {
		if !rpReady && filepath.Base(n) == "runnerpool" {
			return probe.CmdResult{ExitCode: 5, Stderr: "human_gate: remote pf anchor approval required"}
		}
		return probe.CmdResult{}
	}
	opts := AddOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home,
		ID: "lab-rp", Role: "runnerpool-node", TailscaleName: "lab-rp", SSHAlias: "lab-rp",
		RunnerpoolJoin: true, HubURL: "https://127.0.0.1:9443", Apply: true,
	}
	res1, code1 := AddDevice(context.Background(), cfg, opts)
	if code1 != ExitHumanGate || res1.FinalState != StateJoining || res1.HumanGate == nil || !tx.last.released {
		t.Fatalf("want gate exit 5 joining released, got code=%d res=%+v tx=%+v", code1, res1, tx.last)
	}
	manifest := string(w.files[cfgPath])
	if !strings.Contains(manifest, `expected_services = ["so.console.runnerpool"]`) {
		t.Fatalf("a new machine must expect the fixed Runnerpool label:\n%s", manifest)
	}
	// A machine on an older Runnerpool build carries its own label; a second add keeps it.
	const own = `expected_services = ["lab.runnerpool-supervisor"]`
	manifest = strings.Replace(manifest, `expected_services = ["so.console.runnerpool"]`, own, 1)
	w.files[cfgPath] = []byte(manifest)
	cfg2, _ := config.Parse(manifest)
	cfg2.HostTools = cfg.HostTools
	rpReady = true
	res2, code2 := AddDevice(context.Background(), cfg2, opts)
	if code2 != ExitOK || res2.FinalState != StateJoined {
		t.Fatalf("after gate want exit 0 joined, got code=%d res=%+v", code2, res2)
	}
	if got := string(w.files[cfgPath]); !strings.Contains(got, own) {
		t.Fatalf("the machine's own expected_services was overwritten:\n%s", got)
	}
}

// covers: D1a
func TestAddDevice_ADR004IsolationRefusal_TC_DEV_03(t *testing.T) {
	cfg, cfgPath, home := loadFixture(t)
	// Exit 3 stands for a barred machine, exit 2 for a text that programs can read in more than one way. A new form is one line.
	for _, tc := range []struct {
		field, text string
		want        int
	}{
		{"id", "work-gateway", 3}, {"id", "lab-far", 3}, {"id", "lab-far-1", 3},
		{"name", "work-gateway", 3}, {"name", "Lab-Far", 3}, {"name", "lab-far.", 3}, {"name", "lab-far.home.example", 3}, {"name", "203.0.113.133", 3},
		{"ip", "203.0.113.133", 3}, {"ip", "203.0.113.2", 3}, {"ip", "::ffff:203.0.113.133", 3}, {"ip", "203.0.113.128/25", 3}, {"ip", "192.0.2.0/24", 2}, {"ip", "0xcb007185", 2},
		{"alias", "203.0.113.133", 3}, {"alias", "203.0.113.2", 3}, {"alias", "lab-far", 3}, {"alias", "203.0.113.133.nip.example", 3}, {"alias", "0xcb007185", 2}, {"alias", "203.0.29061", 2},
		{"hub", "https://203.0.113.133:9443", 3}, {"hub", "203.0.113.133:9443", 3}, {"hub", "lab-far:9443", 3}, {"hub", "https://LAB-FAR", 3},
		{"hub", "https://[::ffff:203.0.113.133]:9443", 3}, {"hub", "https://[::ffff:cb00:7185]:9443", 3}, {"hub", "https://203.0.113.133?x=1", 3}, {"hub", "https://203.0.113.133#x", 3},
		{"hub", "https://lab-far?x", 3}, {"hub", "https://a.lab-far.net", 3}, {"hub", "https://a@lab-far", 3}, {"hub", "https://lab-far@hub.example", 3}, {"hub", "https://hub.example/lab-far", 3},
		{"hub", "https://hub.example]", 2}, {"hub", "https://a@hub.example", 2}, {"hub", "http://hub.example", 2}, {"hub", "https://hub.example/x", 2}, {"hub", "https://hub.example?x", 2}, {"hub", "https://203.0.113.13\uff13", 2}, {"hub", "https://203.0.29061", 2},
		{"tag", "tag:egress", 3}, {"tag", "TAG:Egress", 3},
		{"ssh", "203.0.113.133", 3}, {"ssh", "lab-far.home.example", 3}, {"ssh", "192.0.2.9", 3}, {"ssh", "0xcb007185", 3},
	} {
		w, tx := newFakeWriter(), &fakeTxMgr{}
		w.files[cfgPath], _ = os.ReadFile(cfgPath)
		asked := &fakeRunner{cmds: func(name string, a []string) probe.CmdResult {
			if tc.field == "ssh" && slices.Contains(a, "status") { // a peer with a barred name has an address that no list holds
				return probe.CmdResult{Stdout: `{"BackendState":"Running","Self":{"DNSName":"mini.x."},"Peer":{"a":{"DNSName":"lab-far.x.","TailscaleIPs":["192.0.2.9"]}}}`}
			}
			t.Errorf("%s %q ran %s %q", tc.field, tc.text, name, a)
			return probe.CmdResult{}
		}}
		opts := AddOptions{Runner: asked, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-iso", Role: "client", TailscaleName: "lab-iso", SSHAlias: "lab-iso", Apply: true}
		if tc.field == "tag" {
			opts.Tags = []string{tc.text}
		} else {
			*map[string]*string{"id": &opts.ID, "name": &opts.TailscaleName, "ip": &opts.TailscaleIP, "alias": &opts.SSHAlias, "hub": &opts.HubURL, "ssh": &asked.sshTo}[tc.field] = tc.text
		}
		for _, opts.Apply = range []bool{true, false} {
			opts.DryRun = !opts.Apply
			if res, code := AddDevice(context.Background(), cfg, opts); code != tc.want || len(w.events) != 0 || tx.acquire != 0 || tc.field != "ssh" && asked.askG != 0 {
				t.Errorf("%s %q: want exit %d and nothing written, got %d %+v %v", tc.field, tc.text, tc.want, code, res, w.events)
			}
		}
	}
	// The new file for ssh leads to a barred machine: ssh does not run.
	turned, w1 := &fakeRunner{}, newFakeWriter()
	w1.files[cfgPath], _ = os.ReadFile(cfgPath)
	turned.onAsk = func() {
		if _, ok := w1.files[filepath.Join(home, ".ssh", "config.d", "lab-iso.conf")]; ok {
			turned.sshTo = "203.0.113.133"
		}
	}
	turned.cmds = func(name string, a []string) probe.CmdResult {
		if slices.Contains(a, "BatchMode=yes") {
			t.Errorf("ran %s %q", name, a)
		}
		return probe.CmdResult{Stdout: `{"Self":{},"Peer":{"a":{"DNSName":"lab-iso.x.","Online":true,"TailscaleIPs":["192.0.2.7"]}}}`}
	}
	if res, code := AddDevice(context.Background(), cfg, AddOptions{Runner: turned, Writer: w1, Tx: &fakeTxMgr{w: w1}, ConfigPath: cfgPath, Home: home, ID: "lab-iso", Role: "client", TailscaleName: "lab-iso", SSHAlias: "lab-iso", Apply: true}); code != ExitPartialOrRollback || res.ErrorCode != "device_isolation_violation" {
		t.Errorf("ssh was turned: code %d %+v", code, res)
	}
	// Tailscale gives a text that is no address, so nobody can compare it with never_connect.
	odd, w2 := &fakeRunner{}, newFakeWriter()
	w2.files[cfgPath], _ = os.ReadFile(cfgPath)
	odd.cmds = func(string, []string) probe.CmdResult {
		return probe.CmdResult{Stdout: `{"Self":{},"Peer":{"a":{"DNSName":"lab-iso.x.","Online":true,"TailscaleIPs":["192\u30020\u30022\u30027"]}}}`}
	}
	if res, code := AddDevice(context.Background(), cfg, AddOptions{Runner: odd, Writer: w2, Tx: &fakeTxMgr{w: w2}, ConfigPath: cfgPath, Home: home, ID: "lab-iso", Role: "client", TailscaleName: "lab-iso", SSHAlias: "lab-iso", Apply: true}); code != ExitPartialOrRollback || !strings.Contains(fmt.Sprintf("%+v", res), "which is no address") {
		t.Errorf("a text that is no address: code %d %+v", code, res)
	}
	// No file is written that the next command would refuse.
	raw, _ := os.ReadFile(cfgPath)
	if _, err := UpsertDeviceInTOML(string(raw), config.DeviceSpec{ID: "lab-iso", Role: "client", State: "joining", SSHAlias: "203.0.113.133"}, cfg.HostTools); err == nil || !strings.Contains(err.Error(), "kept apart") {
		t.Errorf("a barred alias was written: %v", err)
	}
	// Without host-tools.toml nobody knows whom to stay away from.
	cfg.HostTools = nil
	w := newFakeWriter()
	res, code := AddDevice(context.Background(), cfg, AddOptions{Runner: &fakeRunner{}, Writer: w, Tx: &fakeTxMgr{}, ConfigPath: cfgPath, Home: home,
		ID: "lab-iso", Role: "client", TailscaleName: "lab-iso", SSHAlias: "lab-iso", Apply: true})
	if code != ExitUsageOrConfig || !strings.Contains(res.Message, "never_connect") || len(w.events) != 0 {
		t.Errorf("no list: code %d %+v, wrote %v", code, res, w.events)
	}
}

// covers: D1c
func TestAddDevice_RawSecretOrMissingOpRef_TC_DEV_04(t *testing.T) {
	cfg, cfgPath, home := loadFixture(t)
	cases := []struct {
		name string
		mod  func(*AddOptions)
	}{
		{"raw tskey", func(o *AddOptions) { o.AuthKeyRef = "tskey-auth-1234567890" }},
		{"non-op auth ref", func(o *AddOptions) { o.AuthKeyRef = "plain-ref" }},
		{"todo auth ref", func(o *AddOptions) { o.AuthKeyRef = "op://" + "TODO/tailscale/auth" }},
		{"non-op ssh ref", func(o *AddOptions) { o.SSHKeyRef = "/Users/noa/.ssh/id_ed25519" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newFakeWriter()
			opts := AddOptions{
				Runner: &fakeRunner{}, Writer: w, Tx: &fakeTxMgr{w: w}, ConfigPath: cfgPath, Home: home,
				ID: "lab-sec", Role: "client", TailscaleName: "lab-sec", SSHAlias: "lab-sec", Apply: true,
			}
			tc.mod(&opts)
			if _, code := AddDevice(context.Background(), cfg, opts); code != ExitUsageOrConfig || len(w.events) != 0 {
				t.Fatalf("case=%s want exit 2 no writes, got code=%d events=%v", tc.name, code, w.events)
			}
		})
	}
	noAuth := *cfg
	noAuth.Network.Tailscale.AuthKeyRef = ""
	w := newFakeWriter()
	res, code := AddDevice(context.Background(), &noAuth, AddOptions{
		Runner: &fakeRunner{}, Writer: w, Tx: &fakeTxMgr{w: w}, ConfigPath: cfgPath, Home: home,
		ID: "lab-noauth", Role: "client", TailscaleName: "lab-noauth", SSHAlias: "lab-noauth", Apply: true,
	})
	if code != ExitUsageOrConfig || res.ErrorCode != "raw_secret_or_missing_op_ref" || len(w.events) != 0 {
		t.Fatalf("missing auth ref want exit 2, got code=%d res=%+v", code, res)
	}
}

// covers: D4
func TestAddDevice_UnreadyAndPartialRollback_TC_DEV_05_12(t *testing.T) {
	cfg, cfgPath, home := loadFixture(t)
	orig, _ := os.ReadFile(cfgPath)

	// TC-DEV-05: runnerpool node stays unready -> rolled back to planned.
	w1 := newFakeWriter()
	w1.files[cfgPath] = append([]byte(nil), orig...)
	r1 := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		j := strings.Join(a, " ")
		if strings.Contains(j, "status --json") {
			return probe.CmdResult{Stdout: peerJSON("lab-unready", defaultPersonalTailnet, "198.51.100.112")}
		}
		if strings.Contains(j, "node ls") {
			return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-unready","state":"pending","connected":false}]}`}
		}
		return probe.CmdResult{}
	}}
	res1, code1 := AddDevice(context.Background(), cfg, AddOptions{
		Runner: r1, Writer: w1, Tx: &fakeTxMgr{w: w1}, ConfigPath: cfgPath, Home: home,
		ID: "lab-unready", Role: "runnerpool-node", TailscaleName: "lab-unready", SSHAlias: "lab-unready",
		RunnerpoolJoin: true, HubURL: "https://127.0.0.1:9443", Apply: true,
	})
	if code1 != ExitPartialOrRollback || res1.ErrorCode != "device_join_unverified" || res1.FinalState != StatePlanned {
		t.Fatalf("TC-DEV-05 want exit 4 planned, got code=%d res=%+v", code1, res1)
	}
	if _, err := w1.ReadFile(filepath.Join(home, ".ssh", "config.d", "lab-unready.conf")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected ssh config rolled back")
	}

	// TC-DEV-12: ssh probe fails mid-join -> rolled back to planned, manifest restored byte-for-byte.
	w2 := newFakeWriter()
	w2.files[cfgPath] = append([]byte(nil), orig...)
	tx2 := &fakeTxMgr{w: w2}
	r2 := &fakeRunner{cmds: func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "status --json") {
			return probe.CmdResult{Stdout: peerJSON("lab-fail", defaultPersonalTailnet, "198.51.100.113")}
		}
		if strings.Contains(n, "ssh") {
			return probe.CmdResult{ExitCode: 255, Stderr: "connection timed out"}
		}
		return probe.CmdResult{}
	}}
	res2, code2 := AddDevice(context.Background(), cfg, AddOptions{
		Runner: r2, Writer: w2, Tx: tx2, ConfigPath: cfgPath, Home: home,
		ID: "lab-fail", Role: "client", TailscaleName: "lab-fail", SSHAlias: "lab-fail", Apply: true,
	})
	if code2 != ExitPartialOrRollback || res2.FinalState != StatePlanned || tx2.last.status != "rolled_back" || !tx2.last.released || string(w2.files[cfgPath]) != string(orig) {
		t.Fatalf("TC-DEV-12 want exit 4 planned rolled_back manifest restored, got code=%d res=%+v tx=%+v", code2, res2, tx2.last)
	}
}

// covers: D6c D8a D9a
func TestRemoveDevice_BusyThenDrained_TC_DEV_06(t *testing.T) {
	cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-busy", Role: "runnerpool-node", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-busy", SSHAlias: "lab-busy",
		SSHUser: "admin", RunnerpoolHub: "https://127.0.0.1:9443",
	})
	calls := 0
	r := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "node ls") {
			calls++
			return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-busy","state":"ready","connected":true,"capacity":{"active_leases":["lease_1"]}}]}`}
		}
		return probe.CmdResult{}
	}}
	res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-busy", Apply: true,
	})
	if code != ExitRefused || res.ErrorCode != "device_busy" || res.FinalState != StateDraining {
		t.Fatalf("want exit 3 device_busy draining, got code=%d res=%+v", code, res)
	}
	for _, ev := range w.events {
		if strings.Contains(ev, "ssh") || strings.Contains(ev, "tailscale-admin") || strings.Contains(ev, "rm:") {
			t.Fatalf("must not revoke ssh/tailscale while busy: %v", w.events)
		}
	}
	// If drain clears the active lease after initial pre-read, fresh post-drain check allows removal.
	cleared := false
	w2 := newFakeWriter()
	w2.files[cfgPath] = w.files[cfgPath]
	r2 := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "node ls") {
			if cleared {
				return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-busy","state":"ready","connected":true,"capacity":{"active_leases":[]}}]}`}
			}
			return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-busy","state":"ready","connected":true,"capacity":{"active_leases":["lease_1"]}}]}`}
		}
		return probe.CmdResult{}
	}}
	w2.cmds = func(n string, a []string) probe.CmdResult {
		if filepath.Base(n) == "runnerpool" && len(a) > 1 && a[1] == "drain" {
			cleared = true
		}
		return probe.CmdResult{}
	}
	res2, code2 := RemoveDevice(context.Background(), cfg, RemoveOptions{
		Runner: r2, Writer: w2, Tx: &fakeTxMgr{w: w2}, ConfigPath: cfgPath, Home: home, ID: "lab-busy", Apply: true,
	})
	if code2 != ExitOK || res2.FinalState != StateRemoved || calls == 0 {
		t.Fatalf("post-drain idle want exit 0 removed, got code=%d res=%+v", code2, res2)
	}
}

// covers: D6c D7 D9a
func TestRemoveDevice_HumanGateAndResume_TC_DEV_07(t *testing.T) {
	cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-gate", Role: "client", State: "joined",
		Tailnet: "work-team.ts.net", TailscaleName: "lab-gate", SSHAlias: "lab-gate", SSHUser: "admin",
	})
	w.files[filepath.Join(home, ".ssh", "config.d", "lab-gate.conf")] = []byte("Host lab-gate\n")
	peerPresent := true
	r := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "status --json") && peerPresent {
			return probe.CmdResult{Stdout: peerJSON("lab-gate", "work-team.ts.net", "198.51.100.250")}
		} else if strings.Contains(strings.Join(a, " "), "status --json") {
			return probe.CmdResult{Stdout: `{"BackendState":"Running","Self":{"DNSName":"mac-mini.work-team.ts.net."},"Peer":{}}`}
		}
		return probe.CmdResult{}
	}}
	res1, code1 := RemoveDevice(context.Background(), cfg, RemoveOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-gate", Apply: true,
	})
	if code1 != ExitHumanGate || res1.FinalState != StateDraining || res1.HumanGate == nil || !tx.last.released {
		t.Fatalf("ext tailnet want exit 5 draining human gate, got code=%d res=%+v", code1, res1)
	}
	// Resume from draining after manual console deletion: SSH step skips cleanly and device archives.
	cfg2, _ := config.Parse(string(w.files[cfgPath]))
	cfg2.HostTools = cfg.HostTools
	peerPresent = false
	res2, code2 := RemoveDevice(context.Background(), cfg2, RemoveOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-gate", Apply: true,
	})
	if code2 != ExitOK || res2.FinalState != StateRemoved {
		t.Fatalf("resume after gate want exit 0 removed, got code=%d res=%+v", code2, res2)
	}
	// Personal tailnet 2FA gate also pauses with exit 5.
	pCfg, pPath, pHome, pw, ptx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-2fa", Role: "client", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-2fa", SSHAlias: "lab-2fa", SSHUser: "admin",
	})
	pw.cmds = func(n string, _ []string) probe.CmdResult {
		if filepath.Base(n) == "tailscale-admin" {
			return probe.CmdResult{ExitCode: 2, Stderr: "human_gate: 2FA approval required"}
		}
		return probe.CmdResult{}
	}
	if res3, code3 := RemoveDevice(context.Background(), pCfg, RemoveOptions{
		Runner: &fakeRunner{}, Writer: pw, Tx: ptx, ConfigPath: pPath, Home: pHome, ID: "lab-2fa", Apply: true,
	}); code3 != ExitHumanGate || res3.FinalState != StateDraining {
		t.Fatalf("2fa gate want exit 5 draining, got code=%d res=%+v", code3, res3)
	}
}

// covers: D6a D9a D10 D11 D12
func TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11(t *testing.T) {
	// TC-DEV-08: clean remove -> archive with timestamp -> replan add.
	cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-rm", Role: "client", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-rm", SSHAlias: "lab-rm", SSHUser: "admin",
	})
	w.files[filepath.Join(home, ".ssh", "config.d", "lab-rm.conf")] = []byte("Host lab-rm\n")
	now := time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC)
	res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{
		Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-rm", Apply: true, Now: now,
	})
	if code != ExitOK || res.FinalState != StateRemoved {
		t.Fatalf("TC-DEV-08 remove want exit 0 removed, got code=%d res=%+v", code, res)
	}
	parsed, _ := config.Parse(string(w.files[cfgPath]))
	parsed.HostTools = cfg.HostTools
	if d, ok := findDevice(parsed, "lab-rm"); !ok || d.State != "removed" || d.ArchivedAt != now.Format(time.RFC3339) {
		t.Fatalf("expected archived entry with timestamp, got %+v", d)
	}
	r := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "status --json") {
			return probe.CmdResult{Stdout: peerJSON("lab-rm", defaultPersonalTailnet, "198.51.100.199")}
		}
		return probe.CmdResult{}
	}}
	if res2, code2 := AddDevice(context.Background(), parsed, AddOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home,
		ID: "lab-rm", Role: "client", TailscaleName: "lab-rm", SSHAlias: "lab-rm", Apply: true, Now: now,
	}); code2 != ExitOK || res2.InitialState != StatePlanned || res2.FinalState != StateJoined {
		t.Fatalf("TC-DEV-08 replan want planned->joined exit 0, got code=%d res=%+v", code2, res2)
	}

	// TC-DEV-09: revoke fail restores ssh config, uncordons runnerpool, restores manifest to joined.
	rbCfg, rbPath, rbHome, rbw, rbtx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-rb", Role: "runnerpool-node", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-rb", SSHAlias: "lab-rb",
		SSHUser: "admin", RunnerpoolHub: "https://127.0.0.1:9443",
	})
	sshPath := filepath.Join(rbHome, ".ssh", "config.d", "lab-rb.conf")
	rbw.files[sshPath] = []byte("Host lab-rb\n")
	rbr := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "node ls") {
			return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-rb","state":"ready","connected":true,"capacity":{"active_leases":[]}}]}`}
		}
		return probe.CmdResult{}
	}}
	rbw.cmds = func(n string, a []string) probe.CmdResult {
		if filepath.Base(n) == "tailscale-admin" && len(a) > 0 && a[0] == "delete-device" {
			return probe.CmdResult{ExitCode: 1, Stderr: "api timeout"}
		}
		return probe.CmdResult{}
	}
	rbRes, rbCode := RemoveDevice(context.Background(), rbCfg, RemoveOptions{
		Runner: rbr, Writer: rbw, Tx: rbtx, ConfigPath: rbPath, Home: rbHome, ID: "lab-rb", Apply: true,
	})
	if rbCode != ExitPartialOrRollback || rbRes.ErrorCode != "device_revoke_incomplete" || rbRes.FinalState != StateJoined {
		t.Fatalf("TC-DEV-09 want exit 4 joined, got code=%d res=%+v", rbCode, rbRes)
	}
	if _, err := rbw.ReadFile(sshPath); err != nil {
		t.Fatalf("ssh config not restored: %v", err)
	}
	if !strings.Contains(strings.Join(rbw.events, "\n"), "runnerpool node resume lab-rb") {
		t.Fatalf("expected runnerpool node resume on rollback: %v", rbw.events)
	}

	// TC-DEV-10 and TC-DEV-11: primary host refused and planned state refused.
	priCfg, priPath, priHome := loadFixture(t)
	priW := newFakeWriter()
	if pRes, pCode := RemoveDevice(context.Background(), priCfg, RemoveOptions{
		Runner: &fakeRunner{}, Writer: priW, Tx: &fakeTxMgr{w: priW}, ConfigPath: priPath, Home: priHome, ID: "mini", Apply: true,
	}); pCode != ExitRefused || pRes.ErrorCode != "device_is_primary_host" || len(priW.events) != 0 {
		t.Fatalf("TC-DEV-10 want exit 3 primary host, got code=%d res=%+v", pCode, pRes)
	}
	plCfg, plPath, plHome, plW, plTx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-plan", Role: "client", State: "planned", Tailnet: defaultPersonalTailnet, TailscaleName: "lab-plan", SSHAlias: "lab-plan",
	})
	if _, plCode := RemoveDevice(context.Background(), plCfg, RemoveOptions{
		Runner: &fakeRunner{}, Writer: plW, Tx: plTx, ConfigPath: plPath, Home: plHome, ID: "lab-plan", Apply: true,
	}); plCode != ExitRefused || len(plW.events) != 0 {
		t.Fatalf("TC-DEV-11 want exit 3 invalid state, got code=%d", plCode)
	}
}

// covers: D9a
func TestRemoveDevice_SSHRevokedBeforeTailscale(t *testing.T) {
	cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-order", Role: "client", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-order", SSHAlias: "lab-order", SSHUser: "admin",
	})
	w.files[filepath.Join(home, ".ssh", "config.d", "lab-order.conf")] = []byte("Host lab-order\n")
	res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{
		Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-order", Apply: true,
	})
	if code != ExitOK || res.FinalState != StateRemoved {
		t.Fatalf("want exit 0 removed, got code=%d res=%+v", code, res)
	}
	sshIdx, rmIdx, tsIdx := -1, -1, -1
	for i, ev := range w.events {
		switch {
		case strings.HasPrefix(ev, "cmd:ssh "):
			sshIdx = i
		case ev == "rm:lab-order.conf":
			rmIdx = i
		case strings.HasPrefix(ev, "cmd:tailscale-admin delete-device"):
			tsIdx = i
		}
	}
	if sshIdx < 0 || rmIdx < 0 || tsIdx < 0 || !(sshIdx < tsIdx && rmIdx < tsIdx) {
		t.Fatalf("order violation: ssh=%d rmConf=%d ts=%d events=%v", sshIdx, rmIdx, tsIdx, w.events)
	}
}

func TestRemoveDevice_RollbackFailPartialFailed(t *testing.T) {
	cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-pf", Role: "client", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-pf", SSHAlias: "lab-pf", SSHUser: "admin",
	})
	w.files[filepath.Join(home, ".ssh", "config.d", "lab-pf.conf")] = []byte("Host lab-pf\n")
	w.cmds = func(n string, _ []string) probe.CmdResult {
		if filepath.Base(n) == "tailscale-admin" {
			return probe.CmdResult{ExitCode: 1, Stderr: "boom"}
		}
		return probe.CmdResult{}
	}
	tx.failRest = true
	res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{
		Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-pf", Apply: true,
	})
	if code != ExitPartialOrRollback || res.ErrorCode != "rollback_failed" || tx.last.status != "partial_failed" {
		t.Fatalf("want partial_failed exit 4, got code=%d res=%+v tx=%+v", code, res, tx.last)
	}
}

func TestDevice_DryRunDefaultMutatesNothing(t *testing.T) {
	cfg, cfgPath, home := loadFixture(t)
	w := newFakeWriter()
	tx := &fakeTxMgr{w: w}
	res, code := AddDevice(context.Background(), cfg, AddOptions{
		Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home,
		ID: "lab-dry", Role: "client", TailscaleName: "lab-dry", SSHAlias: "lab-dry",
	})
	if code != ExitOK || !res.DryRun || len(w.events) != 0 || tx.acquire != 0 {
		t.Fatalf("dry-run must exit 0 and mutate nothing, got code=%d res=%+v", code, res)
	}
	if _, code2 := AddDevice(context.Background(), cfg, AddOptions{
		Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home,
		ID: "lab-dry", Role: "client", TailscaleName: "lab-dry", SSHAlias: "lab-dry", DryRun: true, Apply: true,
	}); code2 != ExitUsageOrConfig {
		t.Fatalf("--dry-run --apply want exit 2, got %d", code2)
	}
}

// covers: D1a D1d D2 D3a
func TestVerb_TC_VERB_13_DeviceAdd(t *testing.T) {
	_, cfgPath, _ := loadFixture(t)
	w := newFakeWriter()
	w.files[cfgPath], _ = os.ReadFile(cfgPath)
	tx := &fakeTxMgr{w: w}
	rpReady := false
	r := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		j := strings.Join(a, " ")
		if strings.Contains(j, "status --json") {
			return probe.CmdResult{Stdout: peerJSON("lab-v13", defaultPersonalTailnet, "198.51.100.133")}
		}
		if strings.Contains(j, "node ls") && rpReady {
			return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-v13","state":"ready","connected":true}]}`}
		}
		return probe.CmdResult{}
	}}
	w.cmds = func(n string, _ []string) probe.CmdResult {
		if !rpReady && filepath.Base(n) == "runnerpool" {
			return probe.CmdResult{ExitCode: 5, Stderr: "human_gate: approve node"}
		}
		return probe.CmdResult{}
	}
	runCLI := func(args ...string) (int, OpResult) {
		var out, errB bytes.Buffer
		c := RunCLI("device add", args, &out, &errB, r, w, tx)
		var res OpResult
		_ = json.Unmarshal(out.Bytes(), &res)
		return c, res
	}
	if c, res := runCLI("work-gateway", "--role", "client", "--tailscale-name", "work-gateway", "--ssh-alias", "gateway", "--config", cfgPath, "--apply", "--json"); c != ExitRefused || res.ErrorCode != "device_isolation_violation" {
		t.Fatalf("iso step want exit 3, got %d %+v", c, res)
	}
	args := []string{"lab-v13", "--role", "runnerpool-node", "--tailscale-name", "lab-v13", "--ssh-alias", "lab-v13", "--runnerpool-join", "--hub", "https://127.0.0.1:9443", "--config", cfgPath, "--apply", "--json"}
	if c, res := runCLI(args...); c != ExitHumanGate || res.FinalState != StateJoining {
		t.Fatalf("gate step want exit 5 joining, got %d %+v", c, res)
	}
	_ = os.WriteFile(cfgPath, w.files[cfgPath], 0o600)
	rpReady = true
	if c, res := runCLI(args...); c != ExitOK || res.FinalState != StateJoined {
		t.Fatalf("final step want exit 0 joined, got %d %+v", c, res)
	}
}

// covers: D6a D8a D9a D11
func TestVerb_TC_VERB_14_DeviceRemove(t *testing.T) {
	_, cfgPath, _, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-v14", Role: "runnerpool-node", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-v14", SSHAlias: "lab-v14",
		SSHUser: "admin", RunnerpoolHub: "https://127.0.0.1:9443",
	})
	busy, failTS := true, false
	r := &fakeRunner{cmds: func(_ string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "node ls") {
			if busy {
				return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-v14","state":"ready","connected":true,"capacity":{"active_leases":["l1"]}}]}`}
			}
			return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-v14","state":"ready","connected":true,"capacity":{"active_leases":[]}}]}`}
		}
		return probe.CmdResult{}
	}}
	w.cmds = func(n string, a []string) probe.CmdResult {
		if failTS && filepath.Base(n) == "tailscale-admin" && len(a) > 0 && a[0] == "delete-device" {
			return probe.CmdResult{ExitCode: 1, Stderr: "ts fail"}
		}
		return probe.CmdResult{}
	}
	runCLI := func(id string) (int, OpResult) {
		var out, errB bytes.Buffer
		c := RunCLI("device remove", []string{id, "--config", cfgPath, "--apply", "--json"}, &out, &errB, r, w, tx)
		var res OpResult
		_ = json.Unmarshal(out.Bytes(), &res)
		return c, res
	}
	if c, res := runCLI("mini"); c != ExitRefused || res.ErrorCode != "device_is_primary_host" {
		t.Fatalf("primary want exit 3, got %d %+v", c, res)
	}
	if c, res := runCLI("lab-v14"); c != ExitRefused || res.ErrorCode != "device_busy" {
		t.Fatalf("busy want exit 3, got %d %+v", c, res)
	}
	busy, failTS = false, true
	if c, res := runCLI("lab-v14"); c != ExitPartialOrRollback || res.FinalState != StateJoined {
		t.Fatalf("revoke fail want exit 4 joined, got %d %+v", c, res)
	}
	failTS = false
	if c, res := runCLI("lab-v14"); c != ExitOK || res.FinalState != StateRemoved {
		t.Fatalf("clean remove want exit 0 removed, got %d %+v", c, res)
	}
}

func TestRestoreFile_MissingBackupFailsRollback(t *testing.T) {
	h, err := (&LocalTxManager{StateDir: t.TempDir()}).Acquire("plan-missing-bak", "device remove", "lab-x")
	if err != nil {
		t.Fatal(err)
	}
	unbacked := filepath.Join(t.TempDir(), "unbacked.conf")
	if err := h.RestoreFile(unbacked, &OSWriter{}); err == nil {
		t.Fatalf("localTxHandle.RestoreFile must fail when no backup exists")
	}
	fh := &fakeTxHandle{planID: "p", backups: map[string][]byte{}, absent: map[string]bool{}}
	if err := fh.RestoreFile(unbacked, newFakeWriter()); err == nil {
		t.Fatalf("fakeTxHandle.RestoreFile must fail when no backup exists")
	}
}

// covers: D6c D7 D9a
func TestRemoveDevice_RunnerpoolRmFailAfterRevoke_HumanGate(t *testing.T) {
	cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-rprm", Role: "runnerpool-node", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-rprm", SSHAlias: "lab-rprm",
		SSHUser: "admin", RunnerpoolHub: "https://127.0.0.1:9443",
	})
	sshPath := filepath.Join(home, ".ssh", "config.d", "lab-rprm.conf")
	w.files[sshPath] = []byte("Host lab-rprm\n")
	tsDeleted := false
	r := &fakeRunner{cmds: func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "node ls") {
			return probe.CmdResult{Stdout: `{"nodes":[{"name":"lab-rprm","state":"ready","connected":true,"capacity":{"active_leases":[]}}]}`}
		}
		if filepath.Base(n) == "tailscale-admin" && len(a) > 0 && a[0] == "devices" {
			if tsDeleted {
				return probe.CmdResult{Stdout: "id1 other-host 198.51.100.102\n"}
			}
			return probe.CmdResult{Stdout: "id1 lab-rprm 198.51.100.140\n"}
		}
		return probe.CmdResult{}
	}}
	failRm := true
	w.cmds = func(n string, a []string) probe.CmdResult {
		if filepath.Base(n) == "tailscale-admin" && len(a) > 0 && a[0] == "delete-device" {
			tsDeleted = true
			return probe.CmdResult{}
		}
		if failRm && filepath.Base(n) == "runnerpool" && len(a) > 1 && a[1] == "rm" {
			return probe.CmdResult{ExitCode: 1, Stderr: "hub unreachable"}
		}
		return probe.CmdResult{}
	}

	res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-rprm", Apply: true,
	})
	if code != ExitHumanGate || res.FinalState != StateDraining || res.ErrorCode != "human_gate_required" {
		t.Fatalf("want exit 5 draining human_gate_required, got code=%d res=%+v", code, res)
	}
	if res.HumanGate == nil || res.HumanGate.Step != "runnerpool_rm" || res.HumanGate.URL != tailscaleMachinesURL {
		t.Fatalf("unexpected HumanGate: %+v", res.HumanGate)
	}
	if !strings.Contains(res.HumanGate.Reason, "cannot undo") || !strings.Contains(res.Message, "cannot undo") {
		t.Fatalf("reason/message must say revocation cannot be undone: reason=%q msg=%q", res.HumanGate.Reason, res.Message)
	}
	for _, want := range []string{"tailscale up", "ssh-copy-id", "minihost device add", "runnerpool node rm"} {
		if !strings.Contains(res.HumanGate.Command, want) {
			t.Fatalf("missing %q in HumanGate.Command: %q", want, res.HumanGate.Command)
		}
	}
	if len(res.Reverted) != 0 || strings.Contains(strings.Join(w.events, "\n"), "runnerpool node resume") {
		t.Fatalf("must not revert local files or resume runnerpool after revoke: reverted=%v events=%v", res.Reverted, w.events)
	}
	if _, err := w.ReadFile(sshPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ssh config must stay removed after post-revoke failure, err=%v", err)
	}
	parsed, err := config.Parse(string(w.files[cfgPath]))
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := findDevice(parsed, "lab-rprm"); !ok || d.State != "draining" {
		t.Fatalf("manifest must stay draining (not joined), got %+v", d)
	}
	if tx.last.status != "awaiting_human" || !tx.last.released {
		t.Fatalf("tx must be awaiting_human and released, got %+v", tx.last)
	}

	// Verify CLI text and JSON rendering exit 5 with human_gate:.
	_ = os.WriteFile(cfgPath, w.files[cfgPath], 0o600)
	var textOut, textErr bytes.Buffer
	if c := RunCLI("device remove", []string{"lab-rprm", "--config", cfgPath, "--apply"}, &textOut, &textErr, r, w, tx); c != ExitHumanGate || !strings.Contains(textOut.String(), "human_gate:") {
		t.Fatalf("CLI text want exit 5 with human_gate:, got c=%d out=%q err=%q", c, textOut.String(), textErr.String())
	}
	var jsonOut, jsonErr bytes.Buffer
	if c := RunCLI("device remove", []string{"lab-rprm", "--config", cfgPath, "--apply", "--json"}, &jsonOut, &jsonErr, r, w, tx); c != ExitHumanGate {
		t.Fatalf("CLI json want exit 5, got c=%d out=%q err=%q", c, jsonOut.String(), jsonErr.String())
	}
	var cliRes OpResult
	if err := json.Unmarshal(jsonOut.Bytes(), &cliRes); err != nil || cliRes.HumanGate == nil || cliRes.FinalState != StateDraining {
		t.Fatalf("CLI json bad payload: err=%v res=%+v", err, cliRes)
	}

	// Resume cleanly once runnerpool node rm succeeds.
	failRm = false
	cfg2, _ := config.Parse(string(w.files[cfgPath]))
	cfg2.HostTools = cfg.HostTools
	res2, code2 := RemoveDevice(context.Background(), cfg2, RemoveOptions{
		Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-rprm", Apply: true,
	})
	if code2 != ExitOK || res2.FinalState != StateRemoved {
		t.Fatalf("resume want exit 0 removed, got code=%d res=%+v", code2, res2)
	}
}

func TestDeviceCLI_RejectsYesAndConflictingDryRunApply(t *testing.T) {
	_, cfgPath, _ := loadFixture(t)
	cases := []struct {
		name string
		verb string
		args []string
		want string
	}{
		{"add --yes", "device add", []string{"lab-x", "--role", "client", "--tailscale-name", "lab-x", "--ssh-alias", "lab-x", "--yes", "--config", cfgPath}, "flag provided but not defined: -yes"},
		{"remove --yes", "device remove", []string{"build-mini", "--yes", "--config", cfgPath}, "flag provided but not defined: -yes"},
		{"add --dry-run --apply", "device add", []string{"lab-x", "--role", "client", "--tailscale-name", "lab-x", "--ssh-alias", "lab-x", "--dry-run", "--apply", "--config", cfgPath}, "mutually exclusive"},
		{"remove --dry-run --apply", "device remove", []string{"build-mini", "--dry-run", "--apply", "--config", cfgPath}, "mutually exclusive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errB bytes.Buffer
			if code := RunCLI(tc.verb, tc.args, &out, &errB, &fakeRunner{}, newFakeWriter(), &fakeTxMgr{}); code != ExitUsageOrConfig {
				t.Fatalf("got exit=%d want=%d out=%q err=%q", code, ExitUsageOrConfig, out.String(), errB.String())
			}
			if !strings.Contains(out.String()+errB.String(), tc.want) {
				t.Fatalf("missing %q in out=%q err=%q", tc.want, out.String(), errB.String())
			}
		})
	}
}

// covers: D1b D6b D7
func TestDevice_LockAndHumanGateTransitions_D1b_D6b_D7(t *testing.T) {
	cfg, cfgPath, home, w, _ := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-lg", Role: "client", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-lg", SSHAlias: "lab-lg", SSHUser: "admin",
	})
	sshPath := filepath.Join(home, ".ssh", "config.d", "lab-lg.conf")
	w.files[sshPath] = []byte("Host lab-lg\n")

	for _, mode := range []string{"lock", "unfinished"} {
		stDir := t.TempDir()
		mgr := &LocalTxManager{StateDir: stDir}
		h, err := mgr.Acquire("plan-busy", "apply", "host")
		if err != nil {
			t.Fatal(err)
		}
		wantCode := "apply_lock_held"
		if mode == "lock" {
			_ = h.SetStatus("committed", "")
			defer func() { _ = h.Release() }()
		} else {
			_ = h.SetStatus("applying", "")
			_ = h.Release()
			wantCode = "unfinished_tx_exists"
		}
		w.events = nil
		if res, code := AddDevice(context.Background(), cfg, AddOptions{Runner: &fakeRunner{}, Writer: w, Tx: mgr, ConfigPath: cfgPath, Home: home, ID: "lab-new", Role: "client", TailscaleName: "lab-new", SSHAlias: "lab-new", Apply: true}); code != ExitRefused || res.ErrorCode != wantCode || res.FinalState != StatePlanned || len(w.events) != 0 {
			t.Fatalf("D1b (%s): code=%d res=%+v events=%v", mode, code, res, w.events)
		}
		if res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{Runner: &fakeRunner{}, Writer: w, Tx: mgr, ConfigPath: cfgPath, Home: home, ID: "lab-lg", Apply: true}); code != ExitRefused || res.ErrorCode != wantCode || res.FinalState != StateJoined || len(w.events) != 0 {
			t.Fatalf("D6b (%s): code=%d res=%+v events=%v", mode, code, res, w.events)
		}
	}

	// D7: SSH key revoke human gate pauses in draining without removing SSH config or calling tailscale-admin.
	tx := &fakeTxMgr{w: w}
	w.events = nil
	w.cmds = func(n string, _ []string) probe.CmdResult {
		if filepath.Base(n) == "ssh" {
			return probe.CmdResult{ExitCode: 5, Stderr: "human_gate: 2FA required"}
		}
		return probe.CmdResult{}
	}
	res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-lg", Apply: true})
	if code != ExitHumanGate || res.FinalState != StateDraining || res.HumanGate == nil || res.HumanGate.Step != "ssh_key_revoke" || !tx.last.released {
		t.Fatalf("D7: code=%d res=%+v tx=%+v", code, res, tx.last)
	}
	if _, err := w.ReadFile(sshPath); err != nil {
		t.Fatalf("D7 must keep ssh config intact: %v", err)
	}
	if strings.Contains(strings.Join(w.events, "\n"), "tailscale-admin") {
		t.Fatalf("D7 must not call tailscale-admin: %v", w.events)
	}
}

func TestDevice_CorruptJournalBlocks(t *testing.T) {
	cfg, cfgPath, home, w, _ := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-lg", Role: "client", State: "joined",
		Tailnet: defaultPersonalTailnet, TailscaleName: "lab-lg", SSHAlias: "lab-lg", SSHUser: "admin",
	})
	mgr := &LocalTxManager{StateDir: t.TempDir()}
	badPath := filepath.Join(mgr.txDir(), "bad.json")
	_ = os.MkdirAll(mgr.txDir(), 0o700)
	_ = os.WriteFile(badPath, []byte(`{"plan_id":"p","state":"app`), 0o600)
	w.events = nil
	if res, code := AddDevice(context.Background(), cfg, AddOptions{Runner: &fakeRunner{}, Writer: w, Tx: mgr, ConfigPath: cfgPath, Home: home, ID: "lab-new", Role: "client", TailscaleName: "lab-new", SSHAlias: "lab-new", Apply: true}); code != ExitRefused || res.ErrorCode != "unfinished_tx_exists" || !strings.Contains(res.Message, badPath) || !strings.Contains(res.Message, "mv "+badPath+" "+badPath+".corrupt") || len(w.events) != 0 {
		t.Fatalf("add corrupt journal: code=%d res=%+v events=%v", code, res, w.events)
	}
	if res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{Runner: &fakeRunner{}, Writer: w, Tx: mgr, ConfigPath: cfgPath, Home: home, ID: "lab-lg", Apply: true}); code != ExitRefused || res.ErrorCode != "unfinished_tx_exists" || !strings.Contains(res.Message, badPath) || !strings.Contains(res.Message, "mv "+badPath+" "+badPath+".corrupt") || len(w.events) != 0 {
		t.Fatalf("remove corrupt journal: code=%d res=%+v events=%v", code, res, w.events)
	}
}

// The dry run says that --apply will refuse, and says nothing for a device that is free.
func TestDryRunSaysThatADeviceIsProtected(t *testing.T) {
	cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
		ID: "lab-kept", Role: "client", State: string(StateJoined), Tailnet: defaultPersonalTailnet, TailscaleName: "lab-kept", SSHAlias: "lab-kept", SSHUser: "admin",
	})
	for _, tc := range []struct {
		line string
		want bool
	}{{"", true}, {"lab-kept", true}, {"other", false}} {
		cfg.HostTools.Set = map[string]string{"protected_devices": tc.line}
		res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-kept"})
		if got := strings.Contains(strings.Join(res.Warnings, " "), "lab-kept is protected"); code != ExitOK || got != tc.want {
			t.Errorf("remove, %q: code %d, warnings %q", tc.line, code, res.Warnings)
		}
		cfg.Devices[len(cfg.Devices)-1].State = string(StatePlanned)
		res, code = AddDevice(context.Background(), cfg, AddOptions{Runner: &fakeRunner{}, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "lab-kept", Role: "client", TailscaleName: "lab-kept", SSHAlias: "lab-kept"})
		if got := strings.Contains(strings.Join(res.Warnings, " "), "lab-kept is protected"); code != ExitOK || got != tc.want {
			t.Errorf("add, %q: code %d, warnings %q, %s", tc.line, code, res.Warnings, res.Message)
		}
		cfg.Devices[len(cfg.Devices)-1].State = string(StateJoined)
	}
}

// One name in protected_devices is enough: --apply stops before the lock, the file and each command.
func TestApplyLeavesAProtectedDevice(t *testing.T) {
	for _, tc := range []struct {
		line string
		code int
	}{{"", ExitRefused}, {"attic", ExitRefused}, {"attic-net", ExitRefused}, {"attic-ssh", ExitRefused}, {"attic-2", ExitRefused}, {"other", ExitOK}} {
		for _, state := range []State{StateJoined, StatePlanned} {
			cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
				ID: "attic", Role: "client", State: string(state), Tailnet: defaultPersonalTailnet, TailscaleName: "attic-net", SecondaryTS: "attic-2", SSHAlias: "attic-ssh", SSHUser: "admin",
			})
			cfg.HostTools.Set = map[string]string{"protected_devices": tc.line}
			r := &fakeRunner{cmds: func(string, []string) probe.CmdResult {
				return probe.CmdResult{Stdout: peerJSON("attic-new", defaultPersonalTailnet, "198.51.100.110")}
			}}
			var res *OpResult
			var code int
			if state == StateJoined {
				res, code = RemoveDevice(context.Background(), cfg, RemoveOptions{Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "attic", Apply: true})
			} else { // the new names are free, the ones in the file are not
				res, code = AddDevice(context.Background(), cfg, AddOptions{Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "attic", Role: "client", TailscaleName: "attic-new", SSHAlias: "attic-new", Apply: true})
			}
			if code != tc.code || code == ExitRefused && (res.ErrorCode != "device_is_protected" || len(w.events) != 0 || tx.acquire != 0) {
				t.Errorf("%s, %q: code %d %s %s, events %v", state, tc.line, code, res.ErrorCode, res.Message, w.events)
			}
		}
	}
}

// A new device cannot take a name of a protected one, whichever name that is and whichever name the settings protect.
func TestANewDeviceTakesNoProtectedName(t *testing.T) {
	for _, taken := range []string{"attic", "attic-net", "attic-2", "attic-ssh"} {
		cfg, cfgPath, home, w, tx := seedWithDevice(t, config.DeviceSpec{
			ID: "attic", Role: "client", State: "joined", Tailnet: defaultPersonalTailnet, TailscaleName: "attic-net", SecondaryTS: "attic-2", SSHAlias: "attic-ssh", SSHUser: "admin",
		})
		cfg.HostTools.Set = map[string]string{"protected_devices": "attic"}
		r := &fakeRunner{cmds: func(string, []string) probe.CmdResult { return probe.CmdResult{} }}
		res, code := AddDevice(context.Background(), cfg, AddOptions{Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "newdev", Role: "client", TailscaleName: taken, TailscaleIP: "198.51.100.99", SSHAlias: "newdev", Apply: true})
		if code != ExitRefused || len(w.events) != 0 || tx.acquire != 0 {
			t.Errorf("%s: code %d %s, events %v", taken, code, res.ErrorCode, w.events)
		}
		for _, argv := range [][]string{{"tailscale-admin", "set-ip", taken, "198.51.100.99"}, {"tailscale-admin", "delete-device", taken}, {"ssh", "-o", "BatchMode=yes", taken, "true"}, {"runnerpool", "node", "rm", taken}} {
			if err := checkMutatingCmd(cfg, argv[0], argv[1:]); err == nil {
				t.Errorf("%v passes", argv)
			}
		}
		// Also when nothing is protected but another device: the second Tailscale name is taken too.
		cfg.HostTools.Set["protected_devices"] = "other"
		if res, code := AddDevice(context.Background(), cfg, AddOptions{Runner: r, Writer: w, Tx: tx, ConfigPath: cfgPath, Home: home, ID: "newdev", Role: "client", TailscaleName: taken, SSHAlias: "newdev"}); strings.HasPrefix(taken, "attic-2") && (code != ExitRefused || res.ErrorCode != "device_already_exists") {
			t.Errorf("%s: code %d %s", taken, code, res.ErrorCode)
		}
	}
}
