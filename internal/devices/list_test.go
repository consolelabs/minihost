package devices

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	cmds  func(string, []string) probe.CmdResult
	files map[string][]byte
}

func newFake() *fakeRunner {
	return &fakeRunner{files: map[string][]byte{}}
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

func (f *fakeRunner) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (f *fakeRunner) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) ReadDir(string) ([]fs.DirEntry, error) { return nil, os.ErrNotExist }
func (f *fakeRunner) Stat(string) (probe.PathStat, error)   { return probe.PathStat{}, nil }

func (f *fakeRunner) checkReadOnly(t *testing.T) {
	t.Helper()
	for _, c := range f.calls {
		if strings.Contains(c, "198.51.100.30") {
			t.Fatalf("the rule to keep apart is broken: probed work-gateway: %s", c)
		}
		if strings.HasPrefix(c, "sudo ") || strings.Contains(c, "tailscale up") || strings.Contains(c, "tailscale set") {
			t.Fatalf("read-only invariant I8 violated: %s", c)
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

func fleetCfg(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load(filepath.Join("testdata", "noa-devices.toml"))
	if err != nil {
		t.Fatalf("load noa-devices.toml: %v", err)
	}
	c.HostTools = &config.HostTools{Never: &config.NeverConnect{Nets: []netip.Prefix{netip.MustParsePrefix("203.0.113.128/25"), netip.MustParsePrefix("203.0.113.2/32")}}}
	return c
}

func baseFake(t *testing.T, repo string) *fakeRunner {
	f := newFake()
	f.files[filepath.Join(repo, "docs/infra/fleet.json")] = []byte(`{"links":[["noa-air","noa-mini","tailscale"],["noa-air","work-gateway","wg"]]}`)
	f.cmds = func(n string, a []string) probe.CmdResult {
		j := n + " " + strings.Join(a, " ")
		switch {
		case strings.Contains(j, "tailscaled.socket status"):
			return probe.CmdResult{Stdout: fix(t, "tailscale-status-brew.json")}
		case strings.Contains(j, "Tailscale status"):
			return probe.CmdResult{Stdout: fix(t, "tailscale-status-app.json")}
		case strings.Contains(j, "netstat -rn"):
			return probe.CmdResult{Stdout: "Destination Gateway Flags Netif\ndefault 192.0.2.1 UGScg en1\n"}
		case strings.Contains(j, "runnerpool nodes"):
			return probe.CmdResult{Stdout: fix(t, "runnerpool-nodes.json")}
		case strings.Contains(j, "ssh -G home-mini"):
			return probe.CmdResult{Stdout: fix(t, "ssh-g-mini.txt")}
		case strings.Contains(j, "ssh -G air"):
			return probe.CmdResult{Stdout: fix(t, "ssh-g-air.txt")}
		case strings.Contains(j, "ssh -G build-mini"):
			return probe.CmdResult{Stdout: fix(t, "ssh-g-build.txt")}
		}
		return probe.CmdResult{}
	}
	return f
}

func TestListDevices_TC_VERB_12(t *testing.T) {
	cfg, repo := fleetCfg(t), "/repo"
	f := baseFake(t, repo)
	rep, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, Live: true})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if code != 1 {
		t.Fatalf("TC-VERB-12 want exit 1 (build-mini offline), got %d", code)
	}
	if len(rep.Devices) != 3 {
		t.Fatalf("want 3 active devices, got %d: %+v", len(rep.Devices), rep.Devices)
	}
	byID := map[string]DeviceView{}
	for _, d := range rep.Devices {
		if d.ID == "work-gateway" {
			t.Fatalf("the rule to keep apart is broken: work-gateway listed")
		}
		byID[d.ID] = d
	}
	if byID["mini"].Online == nil || !*byID["mini"].Online {
		t.Fatalf("expected mini online, got %+v", byID["mini"])
	}
	if byID["air"].Online == nil || !*byID["air"].Online {
		t.Fatalf("expected air online, got %+v", byID["air"])
	}
	// Must match build-mini.work-team.ts.net (198.51.100.20, offline), NOT noa-other (online).
	if byID["build-mini"].Online == nil || *byID["build-mini"].Online {
		t.Fatalf("expected build-mini (198.51.100.20) offline, got %+v", byID["build-mini"])
	}
	if byID["build-mini"].RunnerpoolState != "ready" || byID["build-mini"].SSHPort != 22 {
		t.Fatalf("expected runnerpool/ssh correlation on build-mini, got %+v", byID["build-mini"])
	}
	if len(rep.IsolationRules) == 0 || rep.IsolationRules[0].Status != "ok" {
		t.Fatalf("expected kept apart, ok, got %+v", rep.IsolationRules)
	}
	var buf bytes.Buffer
	RenderTable(&buf, rep, false)
	if !strings.Contains(buf.String(), "build-mini") || !strings.Contains(buf.String(), "kept apart") {
		t.Fatalf("bad table output:\n%s", buf.String())
	}
	f.checkReadOnly(t)
}

func TestListDevices_HealthyAndFilters(t *testing.T) {
	cfg, repo := fleetCfg(t), "/repo"
	f := baseFake(t, repo)

	// Non-live returns exit 0 with Online omitted.
	rep, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, Live: false})
	if err != nil || code != 0 || len(rep.Devices) != 3 || rep.Devices[0].Online != nil {
		t.Fatalf("non-live want exit 0, got code=%d err=%v dev=%+v", code, err, rep.Devices)
	}

	// Include removed shows 4th device.
	repInc, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, IncludeRemoved: true})
	if err != nil || code != 0 || len(repInc.Devices) != 4 {
		t.Fatalf("include-removed want 4, got code=%d err=%v len=%d", code, err, len(repInc.Devices))
	}

	// Role filter.
	repRole, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, Role: "runnerpool-hub"})
	if err != nil || code != 0 || len(repRole.Devices) != 2 {
		t.Fatalf("role filter want 2 (mini, build-mini), got code=%d err=%v dev=%+v", code, err, repRole.Devices)
	}

	// State filter for removed implicitly returns removed device.
	repRem, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, State: "removed"})
	if err != nil || code != 0 || len(repRem.Devices) != 1 || repRem.Devices[0].ID != "mini-retired" {
		t.Fatalf("state=removed want mini-retired, got code=%d err=%v dev=%+v", code, err, repRem.Devices)
	}

	// All online under --live returns exit 0.
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "Tailscale status") {
			return probe.CmdResult{Stdout: strings.Replace(fix(t, "tailscale-status-app.json"), `"Online":false`, `"Online":true`, 1)}
		}
		return base(n, a)
	}
	if _, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, Live: true}); err != nil || code != 0 {
		t.Fatalf("all online want exit 0, got code=%d err=%v", code, err)
	}

	// joining/draining device exits 1 even without --live.
	cfg.Devices[2].State = "draining"
	if _, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, Live: false}); err != nil || code != 1 {
		t.Fatalf("draining want exit 1, got code=%d err=%v", code, err)
	}
}

func TestListDevices_ADR004Violation(t *testing.T) {
	cfg, repo := fleetCfg(t), "/repo"
	cases := []struct {
		name   string
		setup  func(*fakeRunner)
		status string
	}{
		{"brew tailscale peer", func(f *fakeRunner) {
			base := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				if strings.Contains(n+" "+strings.Join(a, " "), "tailscaled.socket status") {
					return probe.CmdResult{Stdout: strings.Replace(fix(t, "tailscale-status-brew.json"), `"p3":`, `"p4":{"HostName":"work-gateway","DNSName":"work-gateway.noa-home.ts.net.","TailscaleIPs":["198.51.100.30"],"Online":true,"Tags":["tag:egress"]},"p3":`, 1)}
				}
				return base(n, a)
			}
		}, "violated"},
		{"the route of the Tailscale app to a single address", func(f *fakeRunner) {
			base := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				if strings.Contains(n+" "+strings.Join(a, " "), "netstat -rn") {
					return probe.CmdResult{Stdout: "Destination Gateway Flags Netif\n203.0.113.2/32 link#37 UCS utun7\n"}
				}
				return base(n, a)
			}
		}, "ok"},
		{"netstat wg route", func(f *fakeRunner) {
			base := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				if strings.Contains(n+" "+strings.Join(a, " "), "netstat -rn") {
					return probe.CmdResult{Stdout: "Destination Gateway Flags Netif\n203.0.113.128/25 link#99 UCS utun9\n"}
				}
				return base(n, a)
			}
		}, "violated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := baseFake(t, repo)
			tc.setup(f)
			rep, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, Live: true})
			if err != nil || code != 1 || len(rep.IsolationRules) == 0 || rep.IsolationRules[0].Status != tc.status {
				t.Fatalf("case=%s want %s, got code=%d err=%v iso=%+v", tc.name, tc.status, code, err, rep.IsolationRules)
			}
		})
	}
}

func TestListDevices_InvalidFlagsAndCrash(t *testing.T) {
	cfg, repo := fleetCfg(t), "/repo"
	f := baseFake(t, repo)
	if _, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, Role: "bogus"}); err == nil || code != 2 {
		t.Fatalf("bad role want exit 2, got code=%d err=%v", code, err)
	}
	if _, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, State: "bogus"}); err == nil || code != 2 {
		t.Fatalf("bad state want exit 2, got code=%d err=%v", code, err)
	}
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "tailscaled.socket status") {
			return probe.CmdResult{ExitCode: 2, Err: errors.New("socket boom")}
		}
		return probe.CmdResult{}
	}
	rep, code, err := ListDevices(context.Background(), cfg, ListOptions{Runner: f, RepoRoot: repo, Live: true})
	if err != nil || code != 2 || len(rep.Errors) == 0 {
		t.Fatalf("crash want exit 2 with errors[], got code=%d err=%v errors=%v", code, err, rep.Errors)
	}
}
