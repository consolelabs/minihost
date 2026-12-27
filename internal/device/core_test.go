package device

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/testenv"
)

// The tailnet of Noa, from noa-devices.toml.
const defaultPersonalTailnet = "noa-home.ts.net"

func TestSMDevice_CompletenessAndReachability(t *testing.T) {
	if errs := VerifyCompleteness(); len(errs) > 0 {
		t.Fatalf("completeness errors: %v", errs)
	}
}

// covers: D1a D1c D3a D3r D4 D6a D9r D11 D12
func TestSMDevice_AllCases(t *testing.T) {
	cases := []struct {
		id         string
		start      State
		ctx        SMContext
		events     []Event
		wantEnd    State
		wantAction string
		impossible bool
	}{
		{"TC-DEV-01", StatePlanned, SMContext{DeviceAuthOpRef: true, DeviceTailscaleReady: true, DeviceSSHReady: true}, []Event{EventJoinStart, EventJoinOK}, StateJoined, "mark_device_joined", false},
		{"TC-DEV-02", StatePlanned, SMContext{DeviceAuthOpRef: true, DeviceTailscaleReady: true, DeviceSSHReady: true, DeviceRunnerpoolRequired: true, DeviceRunnerpoolReady: true}, []Event{EventJoinStart, EventHumanGateHit, EventJoinOK}, StateJoined, "mark_device_joined", false},
		{"TC-DEV-03", StatePlanned, SMContext{DeviceAuthOpRef: true, DeviceIsolationViolation: true}, []Event{EventJoinStart}, StatePlanned, "refused_device_isolation", false},
		{"TC-DEV-04", StatePlanned, SMContext{DeviceAuthOpRef: false}, []Event{EventJoinStart}, StatePlanned, "refused_raw_secret_or_missing_op_ref", false},
		{"TC-DEV-05", StateJoining, SMContext{DeviceTailscaleReady: true, DeviceSSHReady: true, DeviceRunnerpoolRequired: true, DeviceRunnerpoolReady: false}, []Event{EventJoinOK}, StateJoining, "refused_device_join_unverified", false},
		{"TC-DEV-06", StateJoined, SMContext{DeviceBusy: true, DeviceTailscaleRevoked: true, DeviceSSHRevoked: true}, []Event{EventDrainStart, EventDrainReady, EventRevokeOK}, StateDraining, "refused_device_revoke_incomplete", false},
		{"TC-DEV-07", StateDraining, SMContext{DeviceTailscaleRevoked: false, DeviceSSHRevoked: true}, []Event{EventRevokeOK}, StateDraining, "refused_device_revoke_incomplete", false},
		{"TC-DEV-08", StateJoined, SMContext{DeviceTailscaleRevoked: true, DeviceSSHRevoked: true}, []Event{EventDrainStart, EventDrainReady, EventRevokeOK, EventReplan}, StatePlanned, "replan_archived_device", false},
		{"TC-DEV-09", StateJoined, SMContext{}, []Event{EventDrainStart, EventRevokeFail, EventRollbackOK}, StateJoined, "uncordon_and_restore_joined", false},
		{"TC-DEV-10", StateJoined, SMContext{DeviceIsPrimaryHost: true}, []Event{EventDrainStart}, StateJoined, "refused_remove_primary_host", false},
		{"TC-DEV-11", StatePlanned, SMContext{}, []Event{EventRevokeOK}, StatePlanned, "impossible", true},
		{"TC-DEV-12", StatePlanned, SMContext{DeviceAuthOpRef: true}, []Event{EventJoinStart, EventJoinFail}, StatePlanned, "rollback_partial_join", false},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			st := tc.start
			var last StepResult
			for _, ev := range tc.events {
				last = Step(st, ev, tc.ctx, nil)
				if len(last.Violations) > 0 {
					t.Fatalf("unexpected invariant violation: %v", last.Violations)
				}
				st = last.After
			}
			if tc.impossible {
				if !last.Impossible {
					t.Fatalf("expected impossible, got %+v", last)
				}
				return
			}
			if st != tc.wantEnd || last.Action != tc.wantAction {
				t.Fatalf("got state=%s action=%s, want state=%s action=%s", st, last.Action, tc.wantEnd, tc.wantAction)
			}
		})
	}
}

func TestSMDevice_FaultInjection(t *testing.T) {
	r1 := Step(StatePlanned, EventJoinStart, SMContext{DeviceAuthOpRef: true, DeviceIsolationViolation: true}, map[string]bool{"device_isolation_guard": true})
	if r1.After != StateJoining || !slices.Contains(r1.Violations, "I10") {
		t.Fatalf("expected I10 violation, got %+v", r1)
	}
	r2 := Step(StateDraining, EventRevokeOK, SMContext{DeviceBusy: true, DeviceTailscaleRevoked: false, DeviceSSHRevoked: false}, map[string]bool{"device_revoke_guard": true})
	if r2.After != StateRemoved || !slices.Contains(r2.Violations, "I11") {
		t.Fatalf("expected I11 violation, got %+v", r2)
	}
}

func TestLocalTxManager_LockAndKilledTx(t *testing.T) {
	stateDir := t.TempDir()
	targetDir := t.TempDir()
	mgr := &LocalTxManager{StateDir: stateDir}
	w := &OSWriter{}

	h, err := mgr.Acquire("plan-1", "device add", "lab-a")
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	if err := mgr.CheckReady(); !errors.Is(err, ErrUnfinishedTx) && !errors.Is(err, ErrApplyLockHeld) {
		t.Fatalf("want lock/unfinished error while active, got %v", err)
	}

	existing := filepath.Join(targetDir, "existing.conf")
	absent := filepath.Join(targetDir, "new.conf")
	if err := w.WriteFileAtomic(existing, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.BackupFile(existing); err != nil {
		t.Fatal(err)
	}
	if err := h.BackupFile(absent); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteFileAtomic(existing, []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteFileAtomic(absent, []byte("created\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.RestoreFile(existing, w); err != nil {
		t.Fatal(err)
	}
	if err := h.RestoreFile(absent, w); err != nil {
		t.Fatal(err)
	}
	if got, err := w.ReadFile(existing); err != nil || string(got) != "old\n" {
		t.Fatalf("existing not restored: got=%q err=%v", string(got), err)
	}
	if _, err := w.ReadFile(absent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("absent file not removed on restore: err=%v", err)
	}

	// Simulate killed process: lock removed but journal stuck in applying.
	if err := h.SetStatus("applying", ""); err != nil {
		t.Fatal(err)
	}
	if err := h.Release(); err != nil {
		t.Fatal(err)
	}
	if err := mgr.CheckReady(); !errors.Is(err, ErrUnfinishedTx) {
		t.Fatalf("killed tx in applying must block CheckReady with ErrUnfinishedTx, got %v", err)
	}
	if err := h.SetStatus("committed", ""); err != nil {
		t.Fatal(err)
	}
	if err := mgr.CheckReady(); err != nil {
		t.Fatalf("expected ready after committed, got %v", err)
	}
}

func TestPersonalTailnet(t *testing.T) {
	cfg := &config.Config{}
	if personalTailnet(nil, "lab") != "lab" || personalTailnet(cfg, "lab") != "lab" {
		t.Error("a tailnet that nobody wrote down must count as ours")
	}
	if cfg.Devices = []config.DeviceSpec{{Tailnet: "far"}, {Tailnet: "home", PrimaryHost: true}}; personalTailnet(cfg, "lab") != "home" {
		t.Error("the row of this host does not count")
	}
	if cfg.Network.Tailscale.Tailnet = "set"; personalTailnet(cfg, "lab") != "set" {
		t.Error("the setting does not come first")
	}
}

func TestOSWriter_RefusesForbiddenCommands(t *testing.T) {
	cfg, err := config.Load("../../examples/noa/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.HostTools.Set = map[string]string{"protected_devices": "noa-mini noa-air"}
	forbidden := []struct {
		name string
		args []string
	}{
		{"sudo", []string{"-n", "/usr/local/libexec/estate-root", "job"}},
		{"launchctl", []string{"bootout", "gui/501/x"}},
		{"brew", []string{"install", "jq"}},
		{"defaults", []string{"write", "x", "y", "z"}},
		{"op", []string{"read", "op://example/x/y"}},
		{"tailscale", []string{"up"}},
		{"tailscale-admin", []string{"delete-device", "noa-mini"}},
		{"tailscale-admin", []string{"delete-device", "Noa-Air"}},
		{"runnerpool", []string{"node", "rm", "lab-x", "--force"}},
		{"runnerpool", []string{"node", "drain", "noa-air"}},
		{"ssh", []string{"lab-x", "true"}},
		{"ssh", []string{"-o", "BatchMode=yes", "noa-mini", "true"}},
	}
	for _, tc := range forbidden {
		if err := checkMutatingCmd(cfg, tc.name, tc.args); err == nil {
			t.Fatalf("expected refusal for %s %v", tc.name, tc.args)
		}
	}
	allowed := []struct {
		name string
		args []string
	}{
		{"tailscale-admin", []string{"delete-device", "lab-x"}},
		{"runnerpool", []string{"node", "drain", "lab-x"}},
		{"ssh", []string{"-o", "BatchMode=yes", "lab-x", "true"}},
	}
	for _, tc := range allowed {
		if err := checkMutatingCmd(cfg, tc.name, tc.args); err != nil {
			t.Fatalf("unexpected refusal for %s %v: %v", tc.name, tc.args, err)
		}
	}
	w := &OSWriter{}
	p := filepath.Join(t.TempDir(), "leak.conf")
	if err := w.WriteFileAtomic(p, []byte("token=ghp_1234567890abcdefghij\n"), 0o600); err == nil {
		t.Fatalf("expected secret refusal on WriteFileAtomic")
	}
}

func TestOSWriter_TimeoutKillsProcessGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	script := testenv.Script(t, "sleep 30 & echo $! > "+pidFile+"; wait")
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := runWithProcessGroup(ctx, nil, "/bin/sh", script)
	if res.Err == nil || !errors.Is(res.Err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %+v", res)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("timeout took too long: %s", time.Since(start))
	}
	if b, err := os.ReadFile(pidFile); err == nil {
		pid := 0
		for _, ch := range strings.TrimSpace(string(b)) {
			if ch >= '0' && ch <= '9' {
				pid = pid*10 + int(ch-'0')
			}
		}
		if pid > 0 {
			deadline := time.Now().Add(2 * time.Second)
			for syscall.Kill(pid, 0) == nil && !isZombie(pid) {
				if time.Now().After(deadline) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Fatalf("child pid %d survived process group kill", pid)
				}
				time.Sleep(25 * time.Millisecond)
			}
		}
	}
}

func TestManifestUpdate_PreservesOtherSections(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "devices", "testdata", "noa-devices.toml"))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := UpsertDeviceInTOML(string(src), config.DeviceSpec{
		ID: "lab-new", Role: "runnerpool-node", Roles: []string{"runnerpool-node"},
		State: "planned", Tailnet: defaultPersonalTailnet, TailscaleName: "lab-new",
		SSHAlias: "lab-new", SSHUser: "admin", SSHKeyRef: "op://example/ssh-lab-new/public-key",
		ExpectedServices: []string{"so.console.runnerpool"},
	}, nil)
	if err != nil {
		t.Fatalf("upsert failed: %v", err)
	}
	if !strings.Contains(updated, "[storage.internal]") || !strings.Contains(updated, "[[devices.isolation]]") {
		t.Fatalf("other sections lost:\n%s", updated)
	}
	if _, err := config.Parse(updated); err != nil {
		t.Fatalf("updated TOML failed parse: %v", err)
	}
}

// isZombie reports a killed child that an init without a reaper (a container
// PID 1) has not collected yet. macOS has no /proc, so it reports false there.
func isZombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	f := strings.Fields(string(b)[strings.LastIndexByte(string(b), ')')+1:])
	return len(f) > 0 && f[0] == "Z"
}

// covers: D1b D6b D7
func TestSMDevice_LockGuardsAndRemovedD5(t *testing.T) {
	if r := Step(StatePlanned, EventJoinStart, SMContext{DeviceAuthOpRef: true, MinihostLockHeld: true}, nil); r.TID != "D1b" || r.After != StatePlanned {
		t.Fatalf("D1b got %+v", r)
	}
	if r := Step(StateJoined, EventDrainStart, SMContext{UnfinishedTx: true}, nil); r.TID != "D6b" || r.After != StateJoined {
		t.Fatalf("D6b got %+v", r)
	}
	if r := Step(StateDraining, EventHumanGateHit, SMContext{}, nil); r.TID != "D7" || r.After != StateDraining {
		t.Fatalf("D7 got %+v", r)
	}
	if r := Step(StateJoining, EventRollbackOK, SMContext{}, nil); !r.Impossible {
		t.Fatalf("D5 must be impossible after model fix, got %+v", r)
	}
}

// The tailnet of a new device comes from the settings, not from the fixed value.
func TestPersonalTailnetIsTheOneOfTheSettings(t *testing.T) {
	cfg, err := config.Load(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	if got := personalTailnet(cfg, "lab"); got != "noa-home.ts.net" {
		t.Fatalf("got %q", got)
	}
}
