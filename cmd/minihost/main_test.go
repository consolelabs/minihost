package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/executor"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/restore"
	"github.com/consolelabs/minihost/internal/tx"
)

type stubRunner struct{ failJC, failDisk, crashDF, signedOut bool }

func (s *stubRunner) Run(_ context.Context, name string, args ...string) probe.CmdResult {
	j := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(j, "sysctl"):
		return probe.CmdResult{Stdout: "vm.loadavg: { 1.00 1.00 1.00 }\nvm.swapusage: total = 3072.00M  used = 100.00M\n"}
	case strings.Contains(j, "df -k") && s.crashDF:
		return probe.CmdResult{ExitCode: 2, Err: errors.New("df crashed")}
	case strings.Contains(j, "df -k"):
		return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 400 400 40% 1 1 0% /\n"}
	case strings.Contains(j, "jobs-check.sh") && s.failJC:
		return probe.CmdResult{ExitCode: 1, Stdout: "FAIL solar: down\n"}
	case strings.Contains(j, "jobs-check.sh"):
		return probe.CmdResult{Stdout: "PASS ok\n"}
	case strings.Contains(j, "disk-link-check") && s.failDisk:
		return probe.CmdResult{ExitCode: 1, Stdout: "FLAG: Projects not found\n"}
	case strings.Contains(j, "disk-link-check"):
		return probe.CmdResult{Stdout: diskTable()}
	case strings.Contains(j, "diskutil info"):
		return probe.CmdResult{Stdout: "Mount Point: /Volumes/x\nOwners: Enabled\nFileVault: Yes\n"}
	case strings.HasSuffix(j, "job-systems list"): // no group at all counts as not read
		return probe.CmdResult{Stdout: "Workload clusters / Lab\n"}
	case strings.Contains(j, "mini-tailnet-doctor"):
		return probe.CmdResult{Stdout: tailnetOK()}
	case strings.Contains(j, "ssh -G "):
		return probe.CmdResult{Stdout: "hostname " + args[len(args)-1] + "\n"}
	case j == "/sbin/route -n get default":
		return probe.CmdResult{Stdout: "  interface: en0\n"}
	case j == "/usr/sbin/netstat -rn -f inet": // the same for an empty table
		return probe.CmdResult{Stdout: "127 127.0.0.1 UCS lo0\n"}
	case j == "/bin/launchctl list": // an empty answer counts as not read
		return probe.CmdResult{Stdout: "PID\tStatus\tLabel\n4101\t0\tcom.noa.solar\n-\t0\tcom.noa.house.notes\n"}
	case strings.Contains(j, "mini-jobs --json"):
		return probe.CmdResult{Stdout: "[]"}
	case s.signedOut && strings.Contains(strings.ToLower(j), "tailscale") && strings.HasSuffix(j, "status --json"):
		return probe.CmdResult{Stdout: `{"BackendState":"NeedsLogin","Self":{"HostName":"noa-mini","DNSName":""}}`}
	case strings.Contains(j, "tailscaled.socket status"):
		return probe.CmdResult{Stdout: `{"BackendState":"Running","Self":{"HostName":"noa-mini","DNSName":"noa-mini.example.ts.net.","Online":true},"Peer":{}}`}
	case strings.Contains(j, "Tailscale status"):
		return probe.CmdResult{Stdout: `{"BackendState":"Running","Self":{"HostName":"mac-mini","DNSName":"mac-mini.example.ts.net.","Online":true},"Peer":{"p1":{"HostName":"noa-air","DNSName":"noa-air.noa-home.ts.net.","TailscaleIPs":["` + airIP() + `"],"Online":true}}}`}
	}
	return probe.CmdResult{}
}
func (s *stubRunner) ReadFile(p string) ([]byte, error) {
	if strings.HasSuffix(p, "systems.json") {
		return []byte(`{"systems":[],"jobs":{}}`), nil
	}
	if strings.HasSuffix(p, "host-map.json") {
		return os.ReadFile("../../examples/noa/host-map.json")
	}
	return nil, os.ErrNotExist
}
func (s *stubRunner) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (s *stubRunner) Stat(string) (probe.PathStat, error) {
	return probe.PathStat{Exists: true, Mode: 0o755}, nil
}
func (s *stubRunner) ReadDir(_ string) ([]fs.DirEntry, error) { return []fs.DirEntry{}, nil }

// airIP is the address of the Air in the made-up settings.
func airIP() string {
	c, err := config.Load("../../examples/noa/minihost.toml")
	if err != nil {
		return err.Error()
	}
	for _, d := range c.Devices {
		if d.ID == "laptop" {
			return d.TailscaleIP
		}
	}
	return ""
}

// tailnetOK is the good answer for the nodes in the made-up settings.
func tailnetOK() string {
	c, err := config.Load("../../examples/noa/minihost.toml")
	if err != nil {
		return err.Error()
	}
	n := c.Network.Tailscale.Nodes
	return fmt.Sprintf("  ✓ Homebrew tailscaled up (node %s)\n  ✓ Tailscale.app node up (%s)\n  ✓ %s on utun0\n  ✓ %s on utun5\n", n[0].Name, n[1].Name, n[0].ExpectedIP, n[1].ExpectedIP)
}

// diskTable is the good answer for the disks in the made-up settings.
func diskTable() string {
	c, err := config.Load("../../examples/noa/minihost.toml")
	if err != nil {
		return err.Error()
	}
	out := "DISK  MODEL  BUS  LINK  VOLUMES\n"
	for _, d := range c.Storage.External {
		out += fmt.Sprintf("disk6  USB SSD  %s  fast  %s (%s)\n", d.RequiredBus, d.Volume, d.Mount)
	}
	return out
}

// noaCheckout is the made-up home with a file for each script that its settings name, and gives the path of minihost.toml.
func noaCheckout(t *testing.T) string {
	t.Helper()
	dir := noa.Dir(t)
	tools, err := config.ReadHostTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range tools.Run {
		if name == "router" { // a folder
			p = filepath.Join(p, "x")
		}
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "minihost.toml")
}

func TestCLIExitCodes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	manifest := noaCheckout(t)
	noaDevices := filepath.Join("..", "..", "internal", "devices", "testdata", "noa-devices.toml")
	bad := filepath.Join(t.TempDir(), "bad.toml")
	_ = os.WriteFile(bad, []byte("schema_version = 99\n"), 0o600)
	cases := []struct {
		name     string
		args     []string
		r        *stubRunner
		wantCode int
		wantSub  string
	}{
		{"version json", []string{"version", "--json"}, &stubRunner{}, 0, `"config_found": `},
		{"status green", []string{"status", "--json", "--config", manifest}, &stubRunner{}, 0, `"status": "green"`},
		{"status kept", []string{"status", "--json", "--kept", "--config", manifest}, &stubRunner{}, 0, `"read_at":{`},
		{"status kept as text", []string{"status", "--kept", "--config", manifest}, &stubRunner{}, 2, "--kept is for status --json"},
		{"global before verb", []string{"--json", "--config", manifest, "status"}, &stubRunner{}, 0, `"status": "green"`},
		{"status red", []string{"status", "--json", "--config", manifest}, &stubRunner{failJC: true}, 1, `"status": "red"`},
		{"bad config", []string{"status", "--config", bad}, &stubRunner{}, 2, "schema_version"},
		{"doctor no-sudo warn", []string{"doctor", "--json", "--no-sudo", "--section", "disks", "--config", manifest}, &stubRunner{failDisk: true}, 1, `"disk_missing"`},
		{"doctor vm-target", []string{"doctor", "--json", "--vm-target", "mh-restore-rehearsal", "--no-sudo", "--section", "disks", "--config", manifest}, &stubRunner{failDisk: true}, 0, `"vm_skipped": 5`},
		{"doctor probe crash exit 2", []string{"doctor", "--json", "--no-sudo", "--section", "disks", "--config", manifest}, &stubRunner{crashDF: true}, 2, `df probe failed: df crashed`},
		{"doctor speed-dir", []string{"doctor", "--speed-dir", "/tmp", "--config", manifest}, &stubRunner{}, 2, "read-only"},
		{"plan json drift", []string{"plan", "--json", "--target", "disks", "--config", manifest}, &stubRunner{failDisk: true}, 1, `"diff_empty": false`},
		{"plan bad target", []string{"plan", "--target", "bogus", "--config", manifest}, &stubRunner{}, 2, "unknown plan target"},
		{"topology json no-network", []string{"topology", "--json", "--no-network", "--config", manifest}, &stubRunner{}, 1, `"isolation_rules"`},
		{"topology ascii no-network", []string{"topology", "--ascii", "--no-network", "--config", manifest}, &stubRunner{}, 1, "kept apart"},
		{"topology dot no-network", []string{"topology", "--dot", "--no-network", "--config", manifest}, &stubRunner{}, 1, "digraph minihost_topology"},
		{"topology conflicting flags", []string{"topology", "--json", "--dot", "--config", manifest}, &stubRunner{}, 2, "mutually exclusive"},
		{"device list table", []string{"device", "list", "--config", noaDevices}, &stubRunner{}, 0, "build-mini"},
		{"device list live json", []string{"device", "list", "--live", "--json", "--config", noaDevices}, &stubRunner{}, 1, `"isolation_rules"`},
		{"device list bad role", []string{"device", "list", "--role", "bogus", "--config", noaDevices}, &stubRunner{}, 2, "unknown device role"},
		{"device add dry-run", []string{"device", "add", "lab-demo", "--role", "client", "--tailscale-name", "lab-demo", "--ssh-alias", "lab-demo", "--auth-key-ref", "op://example/tailscale-authkey/credential", "--config", manifest, "--json"}, &stubRunner{}, 0, `"dry_run": true`},
		{"device add iso refused", []string{"device", "add", "work-gateway", "--role", "client", "--tailscale-name", "work-gateway", "--ssh-alias", "gateway", "--config", noaDevices, "--json"}, &stubRunner{}, 3, `"device_isolation_violation"`},
		{"device add help", []string{"device", "add", "--help"}, &stubRunner{}, 0, "usage:"},
		{"device remove help", []string{"device", "remove", "--help"}, &stubRunner{}, 0, "usage:"},
		{"device add usage", []string{"device", "add", "--config", noaDevices}, &stubRunner{}, 2, "usage:"},
		{"device remove primary refused", []string{"device", "remove", "mini", "--config", noaDevices, "--json"}, &stubRunner{}, 3, `"device_is_primary_host"`},
		{"device remove unknown", []string{"device", "remove", "ghost", "--config", noaDevices, "--json"}, &stubRunner{}, 2, `"device_not_found"`},
		{"device remove dry-run", []string{"device", "remove", "build-mini", "--config", noaDevices, "--json"}, &stubRunner{}, 0, `"dry_run": true`},
		{"import host section", []string{"import", "--section", "host", "--config", manifest}, &stubRunner{}, 0, "[host]"},
		{"import json", []string{"import", "--section", "host", "--json", "--config", manifest}, &stubRunner{}, 0, `"schema_version": 2`},
		{"import bogus section", []string{"import", "--section", "bogus", "--config", manifest}, &stubRunner{}, 2, "unknown import section"},
		{"import xpl refused", []string{"import", "--lsrules", "/tmp/a.xpl", "--config", manifest}, &stubRunner{}, 2, ".xpl"},
		{"apply dry-run default human gate", []string{"apply", "--dry-run", "--target", "disks", "--json", "--config", manifest}, &stubRunner{failDisk: true}, 3, `"disk_missing"`},
		{"apply dry-run brings its plan", []string{"apply", "--dry-run", "--target", "disks", "--json", "--config", manifest}, &stubRunner{failDisk: true}, 3, `"generated_at"`},
		{"apply dry-run mutually exclusive", []string{"apply", "--dry-run", "--apply", "--config", manifest}, &stubRunner{}, 2, "mutually exclusive"},
		{"apply rejects --yes", []string{"apply", "--yes", "--config", manifest}, &stubRunner{}, 2, "flag provided but not defined: -yes"},
		{"rollback rejects --yes", []string{"rollback", "--latest", "--yes"}, &stubRunner{}, 2, "flag provided but not defined: -yes"},
		{"upgrade rejects --yes", []string{"upgrade", "--layer", "brew", "--yes", "--config", manifest}, &stubRunner{}, 2, "flag provided but not defined: -yes"},
		{"device add rejects --yes", []string{"device", "add", "lab-demo", "--role", "client", "--tailscale-name", "lab-demo", "--ssh-alias", "lab-demo", "--yes", "--config", noaDevices}, &stubRunner{}, 2, "flag provided but not defined: -yes"},
		{"device remove rejects --yes", []string{"device", "remove", "build-mini", "--yes", "--config", noaDevices}, &stubRunner{}, 2, "flag provided but not defined: -yes"},
		{"rollback missing selector", []string{"rollback", "--dry-run", "--config", manifest}, &stubRunner{}, 2, "specify either"},
		{"rollback missing journal", []string{"rollback", "no-such-plan", "--dry-run", "--config", manifest}, &stubRunner{}, 2, "no-such-plan"},
		{"restore dry-run default", []string{"restore", "--json", "--vm-target", "lume-clean", "--config", manifest}, &stubRunner{}, 1, `"dry_run": true`},
		{"restore dry-run text", []string{"restore", "--phase", "verify", "--config", manifest}, &stubRunner{}, 1, "PLANNED"},
		{"restore bad phase", []string{"restore", "--phase", "bogus", "--config", manifest}, &stubRunner{}, 2, "unknown restore phase"},
		{"restore bad phase json", []string{"restore", "--json", "--phase", "bogus", "--config", manifest}, &stubRunner{}, 2, `"error_code": "usage_or_config"`},
		{"restore mutually exclusive", []string{"restore", "--dry-run", "--apply", "--config", manifest}, &stubRunner{}, 2, "mutually exclusive"},
		// The live config names nodes that need a key file, and without the file their exit code is 1. So these use the fixture.
		{"fleet status json", []string{"fleet", "status", "--json", "--config", noaDevices}, &stubRunner{}, 0, `"id": "work-gateway"`},
		{"fleet status text", []string{"fleet", "status", "--config", noaDevices}, &stubRunner{}, 0, "access=full"},
		{"fleet status one node", []string{"fleet", "status", "--json", "--node", "air", "--config", noaDevices}, &stubRunner{}, 0, `"state": "unread"`},
		{"fleet status unknown node", []string{"fleet", "status", "--node", "ghost", "--config", manifest}, &stubRunner{}, 2, "no node"},
		{"fleet status last", []string{"fleet", "status", "--last", "--json", "--config", noaDevices}, &stubRunner{}, 0, `"id": "mini"`},
		{"fleet status mini-status is - only", []string{"fleet", "status", "--mini-status", "/tmp/x.json", "--config", manifest}, &stubRunner{}, 2, "standard input"},
		{"fleet status mini-status with last", []string{"fleet", "status", "--mini-status", "-", "--last", "--config", manifest}, &stubRunner{}, 2, "--last"},
		{"fleet status signed out", []string{"fleet", "status", "--json", "--config", manifest}, &stubRunner{signedOut: true}, 2, "NeedsLogin"},
		{"status does not need Tailscale to be signed in", []string{"status", "--json", "--config", manifest}, &stubRunner{signedOut: true}, 0, `"status": "green"`},
		{"node status no config", []string{"node", "status", "--json"}, &stubRunner{}, 0, `"schema_version": 1`},
		{"fleet push build-mini refused", []string{"fleet", "push", "build-mini", "--config", noaDevices}, &stubRunner{}, 3, "refused_access"},
		{"fleet push gateway refused", []string{"fleet", "push", "work-gateway", "--config", noaDevices}, &stubRunner{}, 3, "refused_access"},
		{"fleet push measure is on or off", []string{"fleet", "push", "air", "--measure", "", "--apply", "--config", noaDevices}, &stubRunner{}, 2, "--measure is on or off"},
		{"fleet push measure gateway refused", []string{"fleet", "push", "work-gateway", "--measure", "on", "--config", noaDevices}, &stubRunner{}, 3, "refused_access"},
		{"measure is only for fleet push", []string{"fleet", "status", "--measure", "on", "--config", noaDevices}, &stubRunner{}, 2, "only for fleet push"},
		{"fleet push missing node", []string{"fleet", "push", "--config", noaDevices}, &stubRunner{}, 2, "requires one <node>"},
		{"fleet push rejects --yes", []string{"fleet", "push", "air", "--yes", "--config", noaDevices}, &stubRunner{}, 2, "flag provided but not defined: -yes"},
		{"fleet push mutually exclusive", []string{"fleet", "push", "air", "--dry-run", "--apply", "--config", noaDevices}, &stubRunner{}, 2, "mutually exclusive"},
		{"fleet alone", []string{"fleet", "--config", manifest}, &stubRunner{}, 2, "not in this build"},
		{"no verb", nil, &stubRunner{}, 2, "usage"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errB bytes.Buffer
			if code := run(tc.args, &out, &errB, tc.r); code != tc.wantCode {
				t.Fatalf("exit=%d want=%d out=%q err=%q", code, tc.wantCode, out.String(), errB.String())
			}
			if !strings.Contains(out.String()+errB.String(), tc.wantSub) {
				t.Fatalf("missing %q in %q %q", tc.wantSub, out.String(), errB.String())
			}
			if tc.wantCode <= 1 && strings.Contains(strings.Join(tc.args, " "), "--json") {
				var v map[string]any
				if err := json.Unmarshal(out.Bytes(), &v); err != nil {
					t.Fatalf("bad json: %v", err)
				}
			}
		})
	}
}

func TestCLI_ApplyAndRollbackPlanIDRefusal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	manifest := noaCheckout(t)
	runCLI := func(args ...string) (int, string) {
		var o, e bytes.Buffer
		return run(args, &o, &e, &stubRunner{failDisk: true}), o.String() + e.String()
	}
	if c, s := runCLI("apply", "--apply", "--target", "disks", "--config", manifest); c != 3 || !strings.Contains(s, "fix_disk_bus") || !strings.Contains(s, "minihost apply --apply --plan-id plan-") {
		t.Fatalf("apply without plan-id: code=%d out=%q", c, s)
	}
	if c, s := runCLI("apply", "--apply", "--plan-id", "plan-wrong", "--target", "disks", "--json", "--config", manifest); c != 3 || !strings.Contains(s, `"error_code": "plan_id_mismatch"`) {
		t.Fatalf("apply wrong plan-id: code=%d out=%q", c, s)
	}
	txDir := filepath.Join(home, ".local", "state", "minihost", "tx")
	_ = os.MkdirAll(txDir, 0o700)
	_ = os.WriteFile(filepath.Join(txDir, "plan-seeded.json"), []byte(`{"schema_version":1,"plan_id":"plan-seeded","verb":"apply","host":"mini","state":"partial_failed","steps":[{"id":"s1","target":"jobs","action":"restart_job","subject":"com.noa.solar","privilege":"user","rollback_kind":"user-backup","status":"applied"}]}`), 0o600)
	if c, s := runCLI("rollback", "--latest", "--apply", "--config", manifest); c != 3 || !strings.Contains(s, "com.noa.solar") || !strings.Contains(s, "minihost rollback --latest --apply --plan-id plan-seeded") {
		t.Fatalf("rollback without plan-id: code=%d out=%q", c, s)
	}
}

func TestCLI_RollbackNoneStepsMessage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	txDir := filepath.Join(home, ".local", "state", "minihost", "tx")
	_ = os.MkdirAll(txDir, 0o700)
	_ = os.WriteFile(filepath.Join(txDir, "restore-run-1.json"), []byte(`{"schema_version":1,"run_id":"restore-run-1","plan_id":"restore-plan-1","verb":"restore","host":"mini","state":"applying","steps":[{"id":"pkg-brew-bundle","target":"restore/packages","action":"restore_step","subject":"brew bundle","privilege":"user","rollback_kind":"none","status":"in_progress"}]}`), 0o600)
	var o, e bytes.Buffer
	code := run([]string{"rollback", "restore-run-1", "--apply", "--plan-id", "restore-plan-1", "--config", noaCheckout(t)}, &o, &e, &stubRunner{})
	out := o.String() + e.String()
	if code != 0 {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if !strings.Contains(out, "reverted=0") || strings.Contains(out, "reverted: pkg-brew-bundle") || !strings.Contains(out, "not reverted (nothing was undone): pkg-brew-bundle") {
		t.Fatalf("unexpected rollback output: %q", out)
	}
}

func TestCLI_PrintApplyNotRevertedAndRestoreNotice(t *testing.T) {
	var ab bytes.Buffer
	printApply(&ab, &executor.ApplyResult{
		Host: "mini", FinalState: "rolled_back", PlanID: "plan-1",
		Reverted: []string{"s2"}, NotReverted: []string{"s1"},
	}, false)
	if !strings.Contains(ab.String(), "reverted: s2") || !strings.Contains(ab.String(), "not reverted (nothing was undone): s1") {
		t.Fatalf("unexpected printApply output: %q", ab.String())
	}

	var rb bytes.Buffer
	notice := "earlier restore progress was for vm-target vm1 (now real host); starting again"
	printRestore(&rb, &restore.Result{
		Host: "mini", HostState: restore.StateRestoring, Notice: notice,
	}, false)
	if !strings.Contains(rb.String(), "NOTE       "+notice) {
		t.Fatalf("unexpected printRestore output: %q", rb.String())
	}
}

func TestCLI_FleetStatusTakesTheStatusAnswer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	noaDevices := filepath.Join("..", "..", "internal", "devices", "testdata", "noa-devices.toml")
	var status, fleet, errB bytes.Buffer
	if code := run([]string{"status", "--json", "--config", noaDevices}, &status, &errB, &stubRunner{}); code != 0 {
		t.Fatalf("status: exit=%d %s", code, errB.String())
	}
	defer func(old io.Reader) { stdin = old }(stdin)
	stdin = &status
	// This runner cannot read a disk. The answer handed over can.
	if code := run([]string{"fleet", "status", "--json", "--mini-status", "-", "--config", noaDevices}, &fleet, &errB, &stubRunner{crashDF: true}); code != 0 {
		t.Fatalf("fleet status: exit=%d %s", code, errB.String())
	}
	if !strings.Contains(fleet.String(), `"used_pct": 60`) || strings.Contains(fleet.String(), "df probe failed") {
		t.Fatalf("the answer was not used: %s", fleet.String())
	}
}

func TestCLIVersion(t *testing.T) {
	info := func(kv ...string) *debug.BuildInfo {
		b := &debug.BuildInfo{}
		for i := 0; i < len(kv); i += 2 {
			b.Settings = append(b.Settings, debug.BuildSetting{Key: kv[i], Value: kv[i+1]})
		}
		return b
	}
	for want, in := range map[string]*debug.BuildInfo{
		"20261222.075824-9a694d1dc":          info("vcs.time", "2026-12-22T07:58:24Z", "vcs.revision", "9a694d1dc8a1f96c", "vcs.modified", "false"),
		"20261222.075824-9a694d1dc-modified": info("vcs.time", "2026-12-22T07:58:24Z", "vcs.revision", "9a694d1dc8a1f96c", "vcs.modified", "true"),
		"unknown":                            nil,
	} {
		if got := cliVersion(in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

type sigWaitRunner struct {
	stubRunner
	match   string
	once    sync.Once
	started chan struct{}
	waitCh  <-chan os.Signal
	ctxErr  error
	mu      sync.Mutex
}

func (s *sigWaitRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	line := name + " " + strings.Join(args, " ")
	if s.match != "" && strings.Contains(line, s.match) {
		first := false
		s.once.Do(func() {
			first = true
			close(s.started)
		})
		if first {
			if s.waitCh != nil {
				<-s.waitCh
				// Allow signal.NotifyContext's goroutine to observe the signal if wired.
				time.Sleep(25 * time.Millisecond)
			} else {
				<-ctx.Done()
			}
			s.mu.Lock()
			s.ctxErr = ctx.Err()
			s.mu.Unlock()
			return probe.CmdResult{ExitCode: 1, Err: ctx.Err()}
		}
	}
	return s.stubRunner.Run(ctx, name, args...)
}

func TestCLISignalCancelsFleetVerbsOnly(t *testing.T) {
	manifest := noaCheckout(t)

	t.Run("fleet_status_cancels_on_sigterm", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		r := &sigWaitRunner{match: "tailscaled.socket status", started: make(chan struct{})}
		done := make(chan int, 1)
		var out, errB bytes.Buffer
		go func() {
			done <- run([]string{"fleet", "status", "--json", "--config", manifest}, &out, &errB, r)
		}()
		select {
		case <-r.started:
		case <-time.After(2 * time.Second):
			t.Fatal("fleet status did not invoke tailscale in time")
		}
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("SIGTERM did not cancel fleet status context promptly")
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if !errors.Is(r.ctxErr, context.Canceled) {
			t.Fatalf("fleet status ctx.Err() = %v, want context.Canceled", r.ctxErr)
		}
	})

	t.Run("fleet_push_context_cancels_on_sigterm", func(t *testing.T) {
		ctx, cancel := commandContext("fleet push", 5*time.Second)
		defer cancel()
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("SIGTERM did not cancel fleet push context")
		}
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("fleet push ctx.Err() = %v, want context.Canceled", ctx.Err())
		}
	})

	t.Run("non_fleet_verbs_not_canceled_by_sigint", func(t *testing.T) {
		sigCh := make(chan os.Signal, 2)
		signal.Notify(sigCh, os.Interrupt)
		defer signal.Stop(sigCh)

		for _, verb := range []string{"apply", "rollback", "restore", "upgrade", "status", "doctor", "plan", "node status"} {
			ctx, cancel := commandContext(verb, 5*time.Second)
			if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
				cancel()
				t.Fatal(err)
			}
			select {
			case <-sigCh:
			case <-time.After(2 * time.Second):
				cancel()
				t.Fatalf("SIGINT was not delivered for %s", verb)
			}
			if ctx.Err() != nil {
				cancel()
				t.Fatalf("verb %q context was canceled by SIGINT: %v", verb, ctx.Err())
			}
			cancel()
		}

		t.Setenv("HOME", t.TempDir())
		r := &sigWaitRunner{match: "disk-link-check", started: make(chan struct{}), waitCh: sigCh}
		done := make(chan int, 1)
		var out, errB bytes.Buffer
		go func() {
			done <- run([]string{"apply", "--dry-run", "--target", "disks", "--config", manifest}, &out, &errB, r)
		}()
		select {
		case <-r.started:
		case <-time.After(2 * time.Second):
			t.Fatal("apply did not invoke disk-link-check in time")
		}
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("apply did not complete after SIGINT")
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.ctxErr != nil {
			t.Fatalf("apply ctx.Err() = %v after SIGINT, want nil", r.ctxErr)
		}
	})
}

func TestCLIFleetPushPassesTimeout(t *testing.T) {
	opts := fleetPushOptions(&stubRunner{}, "/tmp/home", "air", "/tmp/cli", true, 7*time.Second)
	if opts.Timeout != 7*time.Second || opts.NodeID != "air" || opts.SourcePath != "/tmp/cli" || !opts.Apply {
		t.Fatalf("unexpected fleetPushOptions: %+v", opts)
	}
	noaDevices := filepath.Join("..", "..", "internal", "devices", "testdata", "noa-devices.toml")
	var out, errB bytes.Buffer
	if code := run([]string{"fleet", "push", "build-mini", "--timeout", "10ms", "--config", noaDevices}, &out, &errB, &stubRunner{}); code != 3 || !strings.Contains(errB.String()+out.String(), "refused_access") {
		t.Fatalf("fleet push with --timeout: code=%d out=%q err=%q", code, out.String(), errB.String())
	}
}

func TestVersionSaysIfTheSettingsCanBeUsed(t *testing.T) {
	good := noaCheckout(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	write := func(name, text string, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ask := func(args ...string) (found bool, problem, text string) {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := run(append([]string{"version", "--json"}, args...), &out, &errOut, &stubRunner{}); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		var answer struct {
			Found bool   `json:"config_found"`
			Error string `json:"config_error"`
		}
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		return answer.Found, answer.Error, out.String()
	}
	write("folder/minihost.toml/x", "", 0o600)
	text, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	newer := write("newer/minihost.toml", string(text), 0o600)
	write("newer/host-tools.toml", "format = 2\n", 0o600)
	needs := write("needs/minihost.toml", string(text), 0o600)
	write("needs/host-tools.toml", "format = 1\nmin_cli = \"zero\"\n", 0o600)
	gone := write("gone/minihost.toml", string(text), 0o600)
	write("gone/host-tools.toml", "format = 1\n[run]\njobs = \"gone\"\n[say]\nnever_connect = \"none\"\n", 0o600)
	for _, tc := range []struct{ want, fit, path string }{
		{"", "ok", good},
		{"", "ok", filepath.Dir(good)},
		{"missing", "", filepath.Join(home, "none.toml")},
		{"missing", "", home},
		{"not_readable", "", filepath.Join(home, "folder")}, // its minihost.toml is a folder: a file without rights is still readable for root
		{"not_valid", "", write("bad.toml", "secret_word = [", 0o600)},
		{"not_valid", "cli_too_old", newer},
		{"not_valid", "", needs},
		{"", "ok", gone},
		{"not_valid", "config_too_old", write("old.toml", "schema_version = 0\n", 0o600)},
	} {
		path, want := tc.path, tc.want
		found, problem, text := ask("--config", path)
		if fit := regexp.MustCompile(`"config_fit": "(\w+)"`).FindStringSubmatch(text); (fit == nil) != (tc.fit == "") || fit != nil && fit[1] != tc.fit {
			t.Errorf("%s: want config_fit %q, got %s", path, tc.fit, text)
		}
		if file := strings.Contains(text, `"config_error_file"`); file != (path == newer || path == needs) || strings.Contains(text, `"scripts_gone"`) != (path == gone) {
			t.Errorf("%s: the wrong file is named: %s", path, text)
		}
		if problem != want || found != (want == "") || strings.Contains(text, "secret_word") {
			t.Errorf("%s: want %q, got %s", path, want, text)
		}
	}
	write(".config/minihost/config.toml", "unknown_key = 1\n", 0o600)
	if found, problem, text := ask(); found || problem != "pointer" {
		t.Errorf("an unknown key in config.toml: %s", text)
	}
}

// seenRunner keeps what was run and read.
type seenRunner struct {
	stubRunner
	mu   sync.Mutex
	seen []string
}

func (s *seenRunner) note(line string) { s.mu.Lock(); s.seen = append(s.seen, line); s.mu.Unlock() }
func (s *seenRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	s.note(name + " " + strings.Join(args, " "))
	return s.stubRunner.Run(ctx, name, args...)
}

// Another Mac has our minihost.toml in the worst case, but no host-tools.toml. Nothing of this host may run there.
func TestWithoutHostToolsNothingOfThisHostRuns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	text, err := os.ReadFile(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "minihost.toml")
	if err := os.WriteFile(path, text, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, want, not string }{
		{"status --include-stages --json", `"not_set_up": [`, "job-systems"},
		{"status --json", `"link": "not set up"`, "not read"},
		{"topology --json", `"link": "not set up"`, "not read"},
		{"status", "not set up on this host: disk_links, tailnet, checks", "0 pass"},
		{"doctor --no-sudo --login-items --json", `"message": "not set up on this host"`, "not ready"},
		{"plan --json", `"not_set_up": [`, "start_tailscale_node"},
		{"topology --json", `"reason": "not set up on this host"`, "systems.json"},
		{"topology --ascii", "Mesh:  not set up on this host", "online=0"},
		{"device list --live --json", `"devices"`, "tailscale-admin"},
	} {
		var out, errOut bytes.Buffer
		r := &seenRunner{}
		run(append(strings.Fields(tc.args), "--config", path), &out, &errOut, r)
		if got := out.String(); !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
			t.Errorf("%s: want %q and not %q, got %s%s", tc.args, tc.want, tc.not, got, errOut.String())
		}
		for _, line := range r.seen {
			if strings.HasPrefix(line, "/bin/bash") || strings.Contains(line, "/tools/") || strings.Contains(line, ".local/state") || strings.Contains(line, "/libexec/") || strings.Contains(line, "PYTHONPATH") {
				t.Errorf("%s ran %s", tc.args, line)
			}
		}
	}
}

// strangerMac has the settings on its disk, and notes each address that is asked.
type strangerMac struct {
	*seenRunner
	dir string
}

func (s strangerMac) ReadFile(path string) ([]byte, error) {
	if strings.HasPrefix(path, s.dir) {
		return os.ReadFile(path)
	}
	return s.seenRunner.ReadFile(path)
}
func (s strangerMac) HTTPGetStatus(ctx context.Context, url string) (int, error) {
	s.note("GET " + url)
	return s.seenRunner.HTTPGetStatus(ctx, url)
}

// Somebody copies examples/noa as it is and starts. No answer names a script that is not there, and nothing but macOS and the settings is asked.
func TestAStrangerCanStart(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if err := os.CopyFS(dir, os.DirFS("../../examples/noa")); err != nil {
		t.Fatal(err)
	}
	settings, err := os.ReadFile(filepath.Join(dir, "minihost.toml"))
	if err != nil {
		t.Fatal(err)
	}
	tools, err := config.ReadHostTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range tools.Say {
		if strings.Contains(text, "/") && name != "never_connect" {
			t.Errorf("%s names a file that does not come with Mini Host: %s", name, text)
		}
	}
	asked := 0
	for _, tc := range []struct {
		line, want string
		below      int
	}{
		{"import --dry-run", `tailscale_name = "noa-laptop"`, 2},
		{"import --json", `"todo_refs"`, 2},
		{"doctor --no-sudo --json", `"message": "not set up on this host"`, 3},
		{"plan --json", `"not_set_up": [`, 2},
		{"status --json", `"not_set_up": [`, 2},
	} {
		var out, errOut bytes.Buffer
		r := strangerMac{&seenRunner{}, dir}
		code := run(append(strings.Fields(tc.line), "--config", dir), &out, &errOut, r)
		all := out.String() + errOut.String()
		if code >= tc.below || !strings.Contains(all, tc.want) || strings.Contains(all, " is not there") || strings.Contains(all, "tools/home/") {
			t.Errorf("%s: exit %d, want %q and no script, got %s", tc.line, code, tc.want, all)
		}
		for _, line := range r.seen {
			url, isGet := strings.CutPrefix(line, "GET ")
			if isGet {
				asked++
			}
			if strings.Contains(line, dir) || strings.HasPrefix(line, "/bin/bash") && !strings.Contains(line, ".local/state/") || isGet && !strings.Contains(string(settings), strings.TrimSuffix(url, "/heartbeat")) {
				t.Errorf("%s ran %s", tc.line, line)
			}
		}
	}
	if asked == 0 {
		t.Error("no address was asked")
	}
}

// withoutScript is the config folder of this host in a made-up checkout. The script of one name is gone, or it has no name at all.
func withoutScript(t *testing.T, name string, isNamed bool) (dir, script string) {
	t.Helper()
	tools, err := config.ReadHostTools(noa.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	toml := "format = 1\nbase = \"..\"\n[run]\n"
	for n, p := range tools.Run {
		if n != name || isNamed {
			toml += fmt.Sprintf("%s = %q\n", n, p)
		}
		if n == "router" && n != name {
			_ = os.MkdirAll(filepath.Join(root, p), 0o700)
		} else if n != name {
			_ = os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o700)
			_ = os.WriteFile(filepath.Join(root, p), nil, 0o700)
		}
	}
	toml += "[say]\nnever_connect = \"none\"\n"
	dir = filepath.Join(root, "config")
	_ = os.Mkdir(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "host-tools.toml"), []byte(toml), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "minihost.toml"), text, 0o600)
	return dir, tools.Run[name]
}

// A script that was renamed makes only its own part an error, and nothing is run in its place.
func TestOneScriptIsGone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for verb, uses := range map[string]string{
		"status --include-stages": "disk_links job_systems jobs tailnet",
		"doctor --no-sudo":        "disk_links duplicate_jobs job_systems jobs router snapshot tailnet tailscale_admin tunnel",
		"plan":                    "disk_links jobs tailnet",
		"topology":                "disk_links jobs router tunnel",
	} {
		for _, name := range strings.Fields(uses) {
			dir, script := withoutScript(t, name, true)
			var out, errOut bytes.Buffer
			r, want := &seenRunner{}, "the script "+script+" is not there"
			run(append(strings.Fields(verb), "--json", "--config", dir), &out, &errOut, r)
			var got struct {
				Errors   []string
				Findings []struct{ Status, Message string }
			}
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatalf("%s without %s: %v %s", verb, name, err, errOut.String())
			}
			found := slices.ContainsFunc(got.Errors, func(e string) bool { return strings.Contains(e, want) })
			if strings.HasPrefix(verb, "doctor") {
				found = false
				for _, f := range got.Findings {
					found = found || f.Status == "fail" && strings.Contains(f.Message, want)
				}
			}
			if all := strings.Join(r.seen, "\n"); !found || strings.Contains(all, script) || strings.Contains(all, "/bin/bash  ") || !strings.Contains(all, "/tools/") {
				t.Errorf("%s without %s: found=%v %v, ran:\n%s", verb, name, found, got, all)
			}
		}
	}
}

// A command that changes this Mac stops before its first step: no program runs, and no file is written.
func TestACommandThatActsNeedsItsScripts(t *testing.T) {
	for line, uses := range map[string]string{
		"restore --apply":                 "disk_links duplicate_jobs job_systems jobs tailnet",
		"restore --apply --vm-target x":   "router snapshot tailscale_admin tunnel",
		"restore --apply --phase daemons": "disk_links duplicate_jobs jobs tailnet",
		"restore --apply --phase disks":   "disk_links",
		"device add lab-demo --apply --role client --tailscale-name lab-demo --ssh-alias lab-demo": "tailscale_admin",
		"device remove laptop --apply": "tailscale_admin",
		"import":                       "disk_links router",
	} {
		for _, name := range strings.Fields(uses) {
			for _, isNamed := range []bool{true, false} {
				if !isNamed && (line == "import" || strings.HasSuffix(line, "--vm-target x")) {
					continue // import leaves the part out, and doctor at the end of restore passes over it
				}
				home := t.TempDir()
				t.Setenv("HOME", home)
				dir, script := withoutScript(t, name, isNamed)
				before, _ := os.ReadFile(filepath.Join(dir, "minihost.toml"))
				want := name + " is not set up on this host"
				if isNamed {
					want = "the script " + script + " is not there"
				}
				var out, errOut bytes.Buffer
				r := &seenRunner{}
				code := run(append(strings.Fields(line), "--json", "--config", dir), &out, &errOut, r)
				after, _ := os.ReadFile(filepath.Join(dir, "minihost.toml"))
				written, _ := filepath.Glob(filepath.Join(home, "*"))
				hidden, _ := filepath.Glob(filepath.Join(home, ".*", "*", "*", "*"))
				if code < 2 || !strings.Contains(out.String()+errOut.String(), want) || len(r.seen) > 0 || !bytes.Equal(before, after) || len(written)+len(hidden) > 0 {
					t.Errorf("%s without %s: exit %d, ran %q, wrote %q %q, %s%s", line, name, code, r.seen, written, hidden, out.String(), errOut.String())
				}
			}
		}
	}
}

// A slip in a name must not turn a real part silently into "not set up".
func TestAnUnknownNameIsTold(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	src := noa.Dir(t) + "/"
	for _, tc := range []struct {
		slip string
		told bool
	}{{"router", false}, {"ruoter", true}} {
		dir := t.TempDir()
		for _, f := range []string{"minihost.toml", "host-tools.toml"} {
			b, err := os.ReadFile(src + f)
			if err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(dir, f), bytes.Replace(b, []byte("\nrouter ="), []byte("\n"+tc.slip+" ="), 1), 0o600)
		}
		for _, args := range []string{"version", "doctor --no-sudo --section jobs"} {
			var out, errOut bytes.Buffer
			run(append(strings.Fields(args), "--json", "--config", dir), &out, &errOut, &seenRunner{})
			got, warn := out.String(), strings.Contains(out.String(), `"warn"`+",\n"+`      "message": "this CLI does not know the name run.ruoter`)
			if told := strings.Contains(got, `"unknown_names"`) || warn; told != tc.told || strings.Contains(got, "does not know") != warn || strings.Contains(got, "config_error") {
				t.Errorf("%s with %s: %s%s", args, tc.slip, got, errOut.String())
			}
		}
	}
}

func TestCLIRestoreContextEndsOnCtrlC(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		ctx, stop := restoreContext()
		_ = syscall.Kill(os.Getpid(), sig)
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			t.Errorf("%s did not end the restore", sig)
		}
		stop()
	}
}

// hungRunner never answers the probes in hang before their limit. starved has every probe that started with no time left.
type hungRunner struct {
	stubRunner
	hang    []string
	mu      sync.Mutex
	starved []string
}

func (h *hungRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	line := name + " " + strings.Join(args, " ")
	if ctx.Err() != nil {
		h.mu.Lock()
		h.starved = append(h.starved, line)
		h.mu.Unlock()
		return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
	}
	for _, s := range h.hang {
		if strings.Contains(line, s) {
			<-ctx.Done()
			return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
		}
	}
	return h.stubRunner.Run(ctx, name, args...)
}

func TestCLIDoctorHungProbeCostsOnlyItself(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	manifest := noaCheckout(t)
	r := &hungRunner{hang: []string{"mini-tailnet-doctor", "disk-link-check", "duplicate-jobs", "chezmoi"}}
	var out, errB bytes.Buffer
	var took time.Duration
	// The clock of synctest goes on only when every probe waits, so a busy machine changes nothing.
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		run([]string{"doctor", "--json", "--no-sudo", "--timeout", "500ms", "--config", manifest}, &out, &errB, r)
		took = time.Since(start)
	})
	if len(r.starved) > 0 {
		t.Fatalf("probes with no time left: %q", r.starved)
	}
	if took != 500*time.Millisecond {
		t.Fatalf("four hung probes took %s and not the limit of one, so they waited for each other", took)
	}
	var rep probe.DoctorReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || len(rep.Errors) != 3 {
		t.Fatalf("want the 3 hung probes that count as errors, got %q err=%v %s", rep.Errors, err, errB.String())
	}
	for i := 1; i < len(rep.Findings); i++ {
		if rep.Findings[i].Section == "disks" && rep.Findings[i-1].Section != "disks" {
			t.Fatal("the sections are not in their fixed order")
		}
	}
}

func TestCLIVerifyHungProbeCostsOnlyItself(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	manifest := noaCheckout(t)
	r := &hungRunner{hang: []string{"mini-tailnet-doctor", "disk-link-check", "duplicate-jobs", "job-systems"}}
	var out, errB bytes.Buffer
	_, stop := restoreContext() // the runtime starts its loop for signals once, and here that is outside of the bubble
	stop()
	var took time.Duration
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		run([]string{"restore", "--phase", "verify", "--timeout", "300ms", "--config", manifest}, &out, &errB, r)
		took = time.Since(start)
	})
	// duplicate-jobs and job-systems are of one section, and its probes run one after the other.
	if took != 600*time.Millisecond {
		t.Fatalf("four hung probes in three sections took %s, want the limit of two", took)
	}
	if len(r.starved) > 0 || !strings.Contains(out.String(), "4 errors") {
		t.Fatalf("probes with no time left: %q, output %s%s", r.starved, out.String(), errB.String())
	}
}

func TestCLIPackagesProgressLeavesJSONAlone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	manifest := noaCheckout(t)
	for _, quiet := range []bool{false, true} {
		args := []string{"restore", "--apply", "--phase", "packages", "--json", "--config", manifest}
		if quiet {
			args = append(args, "--quiet")
		}
		var out, errB bytes.Buffer
		run(args, &out, &errB, tx.NewFakeRunner(home))
		var res restore.Result
		if err := json.Unmarshal(out.Bytes(), &res); err != nil || len(res.Checks) == 0 {
			t.Fatalf("stdout is not the JSON report: %v\n%s\n%s", err, out.String(), errB.String())
		}
		if got := strings.Contains(errB.String(), "pkg-brew-bundle: started"); got == quiet {
			t.Fatalf("quiet=%v stderr=%q", quiet, errB.String())
		}
	}
}

func TestClosedStderrHelper(t *testing.T) {
	home := os.Getenv("MINIHOST_CLOSED_STDERR")
	if home == "" {
		t.Skip("runs only as the child of TestCLIClosedStderrDoesNotEndTheRestore")
	}
	t.Setenv("HOME", home)
	manifest := noaCheckout(t)
	run([]string{"restore", "--apply", "--phase", "packages", "--json", "--config", manifest}, os.Stdout, os.Stderr, tx.NewFakeRunner(home))
}

func TestCLIClosedStderrDoesNotEndTheRestore(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	var out bytes.Buffer
	cmd := exec.Command(os.Args[0], "-test.run=^TestClosedStderrHelper$")
	cmd.Env = append(os.Environ(), "MINIHOST_CLOSED_STDERR="+t.TempDir())
	cmd.Stdout, cmd.Stderr = &out, w
	err = cmd.Run()
	_ = w.Close()
	if err != nil || !strings.Contains(out.String(), "pkg-chezmoi") {
		t.Fatalf("err=%v stdout=%q", err, out.String())
	}
}

// The app is Swift, so its numbers are read from its source.
func TestAppWaitsLongerThanAWholeDoctorRun(t *testing.T) {
	src, err := os.ReadFile("../../app/Sources/MiniHostCore/MinihostCLIClient.swift")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)func fetchDoctor\([^)]*timeout: TimeInterval = (\d+)\).*?cliDuration\(for: timeout / (\d+), margin: (\d+)\)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("fetchDoctor has another form: read its limits again")
	}
	n := func(i int) int { v, _ := strconv.Atoi(string(m[i])); return v }
	probeLimit := time.Duration(n(1)/n(2)-n(3)) * time.Second
	if wait := time.Duration(n(1)) * time.Second; probeLimit != 11*time.Second || probe.DoctorRunLimit(probeLimit) >= wait {
		t.Fatalf("%s for each probe is %s in all, and the app waits %s", probeLimit, probe.DoctorRunLimit(probeLimit), wait)
	}
}

// The app takes its own words, the second names of jobs and the folder of waiting scripts from here, and nothing when the settings are broken.
func TestVersionJSONSaysWhatTheAppNeeds(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	src, err := os.ReadFile(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^pending_dir = .*$`)
	for _, tc := range []struct{ pending, tools, want string }{
		{`pending_dir = "~/steps"`, "format = 1\n[say]\nnever_connect = \"none\"\nwatch_automation = \"watch-1\"\n\"system.Photos (Noa)\" = \"Photos\"\n", home + "/steps"},
		{`pending_dir = ""`, "format = 1\n[say]\nnever_connect = \"none\"\n", home + "/.local/state/minihost-app/minihost-root"},
		{`pending_dir = "/steps"`, "format = 9\n", ""},
	} {
		for name, text := range map[string]string{"minihost.toml": line.ReplaceAllString(string(src), tc.pending), "host-tools.toml": tc.tools, "job-names.tsv": "com.noa.old\tcom.noa.new\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var out, errOut bytes.Buffer
		run([]string{"version", "--json", "--config", dir}, &out, &errOut, &stubRunner{})
		var got struct {
			Dir  string            `json:"pending_dir"`
			Say  map[string]string `json:"say"`
			Jobs map[string]string `json:"job_names"`
			Bot  *string           `json:"watch_automation"`
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Dir != tc.want || (got.Jobs["com.noa.new"] == "com.noa.old") != (tc.want != "") || (got.Say["system.Photos (Noa)"] == "Photos") != strings.Contains(tc.tools, "Photos") || (got.Bot != nil && *got.Bot == "watch-1") != strings.Contains(tc.tools, "watch-1") {
			t.Errorf("%s: %s", tc.pending, out.String())
		}
	}
}
