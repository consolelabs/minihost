package tx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

// covers: A1b A2h A4 A5 A6 A7 A8 A9 A10 A11 A12 A13 A14 A15 A16 A17 A19 A20 A21 A22
func TestJournalTransitions_SMApply(t *testing.T) {
	legal := []struct {
		from, to State
	}{
		{StateIdle, StatePlanned},
		{StatePlanned, StatePreflightOK},
		{StatePlanned, StateIdle},
		{StatePreflightOK, StateApplying},
		{StatePreflightOK, StateRollingBack},
		{StatePreflightOK, StatePartialFailed},
		{StatePreflightOK, StateIdle},
		{StateApplying, StateApplying},
		{StateApplying, StateVerifying},
		{StateApplying, StateRollingBack},
		{StateApplying, StatePartialFailed},
		{StateVerifying, StateCommitted},
		{StateVerifying, StateRollingBack},
		{StateVerifying, StatePartialFailed},
		{StateRollingBack, StateRolledBack},
		{StateRollingBack, StatePartialFailed},
		{StatePartialFailed, StateRollingBack},
		{StatePartialFailed, StateRolledBack},
		{StatePartialFailed, StateIdle},
		{StateCommitted, StateIdle},
		{StateRolledBack, StateIdle},
	}
	for _, tc := range legal {
		j := &Journal{State: tc.from}
		if err := j.Transition(tc.to); err != nil {
			t.Fatalf("legal transition %s -> %s failed: %v", tc.from, tc.to, err)
		}
		if j.State != tc.to {
			t.Fatalf("state=%s want=%s", j.State, tc.to)
		}
	}

	illegal := []struct {
		from, to State
	}{
		{StateIdle, StatePreflightOK},
		{StateIdle, StateCommitted},
		{StatePlanned, StateApplying},
		{StatePreflightOK, StatePlanned},
		{StatePreflightOK, StateCommitted},
		{StateApplying, StateCommitted},
		{StateApplying, StateIdle},
		{StateVerifying, StateIdle},
		{StateCommitted, StateRollingBack},
		{StateRolledBack, StateApplying},
		{StatePartialFailed, StateCommitted},
	}
	for _, tc := range illegal {
		j := &Journal{State: tc.from}
		if err := j.Transition(tc.to); err == nil {
			t.Fatalf("illegal transition %s -> %s succeeded", tc.from, tc.to)
		}
		if j.State != tc.from {
			t.Fatalf("illegal transition mutated state to %s", j.State)
		}
	}

	for _, s := range []State{StatePreflightOK, StateApplying, StateVerifying, StateRollingBack, StatePartialFailed} {
		if !IsUnfinished(s) {
			t.Fatalf("expected %s to be unfinished", s)
		}
	}
	for _, s := range []State{StateIdle, StatePlanned, StateCommitted, StateRolledBack} {
		if IsUnfinished(s) {
			t.Fatalf("expected %s not to be unfinished", s)
		}
	}
}

func TestStoreJournalLifecycle(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	st := NewStore(home)
	st.Now = func() time.Time { return now }

	if st.TxDir() != filepath.Join(home, ".local", "state", "minihost", "tx") {
		t.Fatalf("unexpected TxDir: %s", st.TxDir())
	}

	j1 := &Journal{PlanID: "plan-1", Verb: "apply", Host: "mini", State: StateCommitted, CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)}
	if err := st.SaveJournal(j1); err != nil {
		t.Fatalf("SaveJournal j1: %v", err)
	}
	now = now.Add(time.Minute)
	j2 := &Journal{PlanID: "plan-2", Verb: "apply", Host: "mini", State: StatePartialFailed, CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)}
	if err := st.SaveJournal(j2); err != nil {
		t.Fatalf("SaveJournal j2: %v", err)
	}

	loaded, err := st.LoadJournal("plan-2")
	if err != nil || loaded.State != StatePartialFailed {
		t.Fatalf("LoadJournal: got=%+v err=%v", loaded, err)
	}
	latest, err := st.LatestJournal()
	if err != nil || latest.PlanID != "plan-2" {
		t.Fatalf("LatestJournal: got=%+v err=%v", latest, err)
	}
	unfin, err := st.UnfinishedJournals()
	if err != nil || len(unfin) != 1 || unfin[0].PlanID != "plan-2" {
		t.Fatalf("UnfinishedJournals: got=%+v err=%v", unfin, err)
	}
	if _, err := st.LoadJournal("../escape"); err == nil {
		t.Fatalf("expected traversal planID to be rejected")
	}
	_ = os.WriteFile(filepath.Join(st.TxDir(), "corrupt.json"), []byte("{not json"), 0o600)
	if _, err := st.LoadJournal("corrupt"); err == nil {
		t.Fatalf("expected corrupt journal error")
	}
}

// covers: L1 L2 L3
func TestStoreLockAndRecovery(t *testing.T) {
	st := NewStore(t.TempDir())
	_ = os.MkdirAll(st.StateDir, 0o700)
	_ = os.WriteFile(st.LockPath(), []byte(`{"pid":200,"pid_started_at":"2026-12-21T01:00:00Z","plan_id":"old"}`), 0o600)
	lock, err := st.AcquireLock("run-a", "plan-a", "apply")
	if err != nil {
		t.Fatalf("AcquireLock: %v", err)
	}
	if held, err := st.IsLockHeld(); err != nil || !held {
		t.Fatalf("IsLockHeld=%v err=%v", held, err)
	}
	if _, err := st.AcquireLock("run-b", "plan-b", "apply"); !errors.Is(err, ErrApplyLockHeld) {
		t.Fatalf("expected ErrApplyLockHeld, got %v", err)
	}
	if code, _ := st.CheckLockAndTx(); code != CodeApplyLockHeld {
		t.Fatalf("CheckLockAndTx=%q want=%q", code, CodeApplyLockHeld)
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if _, err := os.Stat(st.LockPath()); err != nil {
		t.Fatalf("Release must never delete apply.lock: %v", err)
	}
	if held, err := st.IsLockHeld(); err != nil || held {
		t.Fatalf("expected unlocked, held=%v err=%v", held, err)
	}
	if err := st.SaveJournal(&Journal{PlanID: "plan-dead", State: StateApplying}); err != nil {
		t.Fatal(err)
	}
	if code, msg := st.CheckLockAndTx(); code != CodeUnfinishedTxExists || !strings.Contains(msg, "minihost rollback plan-dead --apply --plan-id plan-dead") {
		t.Fatalf("CheckLockAndTx=%q msg=%q", code, msg)
	}
	_ = os.Remove(st.JournalPath("plan-dead"))
	_ = os.WriteFile(st.JournalPath("dev-run-1"), []byte(`{"run_id":"dev-run-1","plan_id":"dev-plan-1","verb":"device add","status":"applying"}`), 0o600)
	if code, msg := st.CheckLockAndTx(); code != CodeUnfinishedTxExists || !strings.Contains(msg, "--ack-reset --apply --plan-id dev-plan-1") {
		t.Fatalf("device status journal: code=%q msg=%q", code, msg)
	}
}

func TestLock_UnheldAndConcurrentCases(t *testing.T) {
	st := NewStore(t.TempDir())
	_ = os.MkdirAll(st.StateDir, 0o700)
	_ = os.WriteFile(st.LockPath()+".reclaim", nil, 0o600)
	_ = st.SaveJournal(&Journal{PlanID: "plan-x", State: StateRolledBack})
	for _, body := range []string{"", `{corrupt`, `{"pid":200,"pid_started_at":"2026-12-21T01:00:00Z","plan_id":"plan-x","verb":"apply","started_at":"2026-12-21T01:00:00Z"}`, "pid=200 plan_id=old-device at=2026-12-21T01:00:00Z\n"} {
		_ = os.WriteFile(st.LockPath(), []byte(body), 0o600)
		if code, msg := st.CheckLockAndTx(); code != "" {
			t.Fatalf("unheld lock %q blocked: %s %s", body, code, msg)
		}
		l, err := st.AcquireLock(st.NewRunID("apply"), "plan-x", "apply")
		if err != nil {
			t.Fatalf("acquire over %q: %v", body, err)
		}
		_ = os.WriteFile(st.LockPath(), nil, 0o600)
		if _, err := st.AcquireLock("run-busy", "plan-busy", "apply"); !errors.Is(err, ErrApplyLockHeld) {
			t.Fatalf("held empty lock must block, got %v", err)
		}
		_ = l.Release()
	}
	start, wins, busy := make(chan struct{}), 0, 0
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			l, err := st.AcquireLock(fmt.Sprintf("rb-%d", i), "plan-x", "rollback")
			mu.Lock()
			if err == nil {
				wins++
				defer l.Release()
			} else if errors.Is(err, ErrApplyLockHeld) {
				busy++
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
		}(i)
	}
	close(start)
	wg.Wait()
	if wins != 1 || busy != 1 {
		t.Fatalf("want 1 win and 1 busy, got wins=%d busy=%d", wins, busy)
	}
}

func TestLock_SaysWhoHoldsItSinceWhen(t *testing.T) {
	st := NewStore(t.TempDir())
	l, err := st.AcquireLock(st.NewRunID("device-add"), "plan-x", "device add")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	var info LockInfo
	data, _ := os.ReadFile(st.LockPath())
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatal(err)
	}
	want := "another minihost run is in progress: minihost device add since " + info.StartedAt
	if code, msg := st.CheckLockAndTx(); code != CodeApplyLockHeld || msg != want {
		t.Fatalf("got %s %q, want %q", code, msg, want)
	}
	if _, err := st.AcquireLock("run-2", "plan-y", "apply"); !errors.Is(err, ErrApplyLockHeld) || !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("got %v", err)
	}
	_ = os.WriteFile(st.LockPath(), nil, 0o600)
	if got := st.LockHeldText(); got != "another minihost run is in progress (apply.lock held)" {
		t.Fatalf("empty lock file: %q", got)
	}
}

func TestLockHelperProcess(t *testing.T) {
	if os.Getenv("MINIHOST_LOCK_HELPER") != "1" {
		return
	}
	l, err := (&Store{StateDir: os.Getenv("MINIHOST_LOCK_DIR")}).AcquireLock("helper-run", "helper-plan", "apply")
	if err != nil {
		os.Exit(2)
	}
	flags, _, _ := syscall.Syscall(syscall.SYS_FCNTL, l.file.Fd(), syscall.F_GETFD, 0)
	grand := exec.Command("/bin/sleep", "30")
	if err := grand.Start(); err != nil {
		os.Exit(4)
	}
	fmt.Printf("READY cloexec=%v grand=%d\n", flags&syscall.FD_CLOEXEC != 0, grand.Process.Pid)
	time.Sleep(30 * time.Second)
}

// covers: L1 L2 L4
func TestLock_TwoProcessSIGKILLAndNoChildInherit(t *testing.T) {
	st := NewStore(t.TempDir())
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHelperProcess$")
	cmd.Env = append(os.Environ(), "MINIHOST_LOCK_HELPER=1", "MINIHOST_LOCK_DIR="+st.StateDir)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		t.Fatalf("start helper: %v", err)
	}
	buf := make([]byte, 128)
	n, err := out.Read(buf)
	line := strings.TrimSpace(string(buf[:n]))
	if err != nil || !strings.Contains(line, "cloexec=true") {
		_ = cmd.Process.Kill()
		t.Fatalf("helper err=%v line=%q", err, line)
	}
	_, gStr, _ := strings.Cut(line, "grand=")
	grandPID, _ := strconv.Atoi(strings.TrimSpace(gStr))
	t.Cleanup(func() { _ = syscall.Kill(grandPID, syscall.SIGKILL) })
	if _, err := st.AcquireLock("parent", "plan", "apply"); !errors.Is(err, ErrApplyLockHeld) {
		_ = cmd.Process.Kill()
		t.Fatalf("want ErrApplyLockHeld while helper alive, got %v", err)
	}
	_ = cmd.Process.Signal(syscall.SIGKILL)
	_ = cmd.Wait()
	if err := syscall.Kill(grandPID, 0); err != nil {
		t.Fatalf("grandchild %d not alive: %v", grandPID, err)
	}
	l, err := st.AcquireLock("after-kill", "after-plan", "apply")
	if err != nil {
		t.Fatalf("expected immediate acquire after SIGKILL: %v", err)
	}
	_ = l.Release()
}

func TestStore_UnknownMissingStateAndCorruptMessage(t *testing.T) {
	for name, body := range map[string]string{
		"missing state":                 `{"plan_id":"p","verb":"apply"}`,
		"unknown state":                 `{"plan_id":"p","verb":"apply","state":"aplying"}`,
		"closed state with open status": `{"plan_id":"p","state":"committed","status":"applying"}`,
	} {
		st := NewStore(t.TempDir())
		_ = os.MkdirAll(st.TxDir(), 0o700)
		_ = os.WriteFile(st.JournalPath("run-1"), []byte(body), 0o600)
		if code, msg := st.CheckLockAndTx(); code != CodeUnfinishedTxExists || !strings.Contains(msg, "--ack-reset --apply --plan-id p") {
			t.Fatalf("%s: code=%q msg=%q", name, code, msg)
		}
	}

	// ArchiveJournal preserves unknown fields and exact >2^53 integers, and rejects null JSON.
	st := NewStore(t.TempDir())
	_ = os.MkdirAll(st.TxDir(), 0o700)
	bigInt := "9007199254740993"
	_ = os.WriteFile(st.JournalPath("upg-1"), []byte(`{"run_id":"upg-1","plan_id":"p-upg","state":"partial_failed","snapshot_name":"snap-1","big_num":`+bigInt+`}`), 0o600)
	if err := st.ArchiveJournal(&Journal{RunID: "upg-1", PlanID: "p-upg"}); err != nil {
		t.Fatalf("ArchiveJournal: %v", err)
	}
	b, _ := os.ReadFile(st.JournalPath("upg-1"))
	if !strings.Contains(string(b), `"big_num": `+bigInt) || !strings.Contains(string(b), `"snapshot_name": "snap-1"`) || !strings.Contains(string(b), `"state": "idle"`) {
		t.Fatalf("ArchiveJournal lost exact fields:\n%s", b)
	}
	_ = os.WriteFile(st.JournalPath("null-1"), []byte(`null`), 0o600)
	if err := st.ArchiveJournal(&Journal{RunID: "null-1", PlanID: "p-null"}); err == nil || !strings.Contains(err.Error(), st.JournalPath("null-1")) || !strings.Contains(err.Error(), "mv ") {
		t.Fatalf("ArchiveJournal null: err=%v", err)
	}

	// Corrupt JSON and missing plan_id include full path and mv clear step.
	for name, body := range map[string]string{
		"truncated":  `{"plan_id":"p","state":"app`,
		"missing id": `{"state":"applying"}`,
	} {
		path := st.JournalPath("bad-" + strings.ReplaceAll(name, " ", "-"))
		_ = os.WriteFile(path, []byte(body), 0o600)
		_, err := st.LoadJournal(strings.TrimSuffix(filepath.Base(path), ".json"))
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "mv "+path+" "+path+".corrupt") {
			t.Fatalf("%s: err=%v", name, err)
		}
	}
}

func TestBackupAndRestoreUserFiles(t *testing.T) {
	root := t.TempDir()
	st := NewStore(filepath.Join(root, "home"))
	fr := NewFakeRunner(root)

	// Existing regular file.
	orig := filepath.Join(root, "agent.plist")
	if err := fr.WriteFileAtomic(orig, []byte("old-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	entry, err := st.BackupUserFile("plan-bk", orig, fr)
	if err != nil {
		t.Fatalf("BackupUserFile regular: %v", err)
	}
	if err := fr.WriteFileAtomic(orig, []byte("new-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A second backup in the same run must not overwrite the original copy.
	if _, err := st.BackupUserFile("plan-bk", orig, fr); err != nil {
		t.Fatalf("second BackupUserFile: %v", err)
	}
	if err := st.RestoreUserFile("plan-bk", entry, fr); err != nil {
		t.Fatalf("RestoreUserFile regular: %v", err)
	}
	got, err := fr.ReadFile(orig)
	if err != nil || string(got) != "old-content" {
		t.Fatalf("restored=%q err=%v", string(got), err)
	}

	// Non-existent file -> restore deletes it.
	created := filepath.Join(root, "created.plist")
	entryNew, err := st.BackupUserFile("plan-bk", created, fr)
	if err != nil || entryNew.Existed {
		t.Fatalf("BackupUserFile missing: entry=%+v err=%v", entryNew, err)
	}
	_ = fr.WriteFileAtomic(created, []byte("temp"), 0o644)
	if err := st.RestoreUserFile("plan-bk", entryNew, fr); err != nil {
		t.Fatalf("RestoreUserFile missing: %v", err)
	}
	if _, err := os.Lstat(created); !os.IsNotExist(err) {
		t.Fatalf("expected created file to be removed, err=%v", err)
	}

	// Symlink -> restore recreates symlink.
	sym := filepath.Join(root, "link")
	if err := fr.Symlink("/opt/real/bin", sym); err != nil {
		t.Fatal(err)
	}
	entrySym, err := st.BackupUserFile("plan-bk", sym, fr)
	if err != nil || !entrySym.IsSymlink || entrySym.LinkTarget != "/opt/real/bin" {
		t.Fatalf("BackupUserFile symlink: entry=%+v err=%v", entrySym, err)
	}
	_ = fr.RemoveFile(sym)
	_ = fr.WriteFileAtomic(sym, []byte("replaced"), 0o755)
	if err := st.RestoreUserFile("plan-bk", entrySym, fr); err != nil {
		t.Fatalf("RestoreUserFile symlink: %v", err)
	}
	tgt, err := os.Readlink(sym)
	if err != nil || tgt != "/opt/real/bin" {
		t.Fatalf("restored symlink=%q err=%v", tgt, err)
	}

	// Root paths refused.
	for _, rp := range []string{
		"/Library/LaunchDaemons/com.noa.host.caddy.plist",
		"/etc/sudoers.d/estate-root",
		"/usr/local/libexec/mini-root/caddy/start-mini-caddy",
		"/var/db/estate-root/eb-secret",
	} {
		if _, err := st.BackupUserFile("plan-bk", rp, fr); !errors.Is(err, ErrProtectedRootBackup) {
			t.Fatalf("expected ErrProtectedRootBackup for %s, got %v", rp, err)
		}
	}
}

func TestOSRunnerMutatingGuards_I1(t *testing.T) {
	fakeRead := NewFakeRunner(t.TempDir())
	fakeRead.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
		t.Fatalf("read guard regression: ReadRunner.Run reached with %s %v", name, args)
		return probe.CmdResult{ExitCode: 2, Err: errors.New("read exec blocked in test")}, true
	}
	r := &OSRunner{
		ReadRunner:    fakeRead,
		EstateRootBin: "/usr/local/libexec/estate-root",
		ExecFn: func(_ context.Context, name string, args ...string) probe.CmdResult {
			t.Fatalf("guard regression: exec reached with %s %v", name, args)
			return probe.CmdResult{ExitCode: 2, Err: errors.New("exec blocked in test")}
		},
	}
	cases := []struct {
		name string
		cmd  string
		args []string
		want error
	}{
		{"raw sudo ls", "sudo", []string{"ls"}, ErrRawSudoRefused},
		{"env sudo ls", "/usr/bin/env", []string{"FOO=1", "sudo", "ls"}, ErrRawSudoRefused},
		{"sudo rm", "sudo", []string{"-n", "/bin/rm", "-rf", "/tmp/x"}, ErrRawSudoRefused},
		{"sudo unknown verb", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "unknown-verb"}, ErrMissingEstateRootVerb},
		{"sudo install caddy slot", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "install", "mini-caddy-plist"}, ErrCaddySlotDirectRefused},
		{"sudo rollback caddy slot", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "rollback", "mini-caddy-launcher"}, ErrCaddySlotDirectRefused},
		{"sudo install sudoers slot", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "install", "estate-root-sudoers"}, ErrSudoersRefused},
		{"sudo job disallowed label", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "job", "restart", "com.noa.host.caddy"}, ErrMissingEstateRootVerb},
		{"sudo job old label", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "job", "restart", "noa.host.caddy"}, ErrMissingEstateRootVerb},
		{"sudo job new Caddy label", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "job", "restart", "so.console.minihost.caddy"}, ErrMissingEstateRootVerb},
		{"sudo subjob disallowed label", "sudo", []string{"-n", "/usr/local/libexec/estate-root", "subjob", "restart", "com.noa.host.caddy", "web"}, ErrMissingEstateRootVerb},
		{"raw op refused", "/opt/homebrew/bin/op", []string{"read", "op://example/a/b"}, ErrRawSudoRefused},
		{"sh -c refused", "sh", []string{"-c", "sudo ls"}, ErrRawSudoRefused},
		{"bash -c refused", "/bin/bash", []string{"-c", "sudo ls"}, ErrRawSudoRefused},
		{"zsh -lc refused", "/bin/zsh", []string{"-lc", "sudo ls"}, ErrRawSudoRefused},
		{"env bash -o pipefail -c refused", "env", []string{"FOO=1", "bash", "-o", "pipefail", "-c", "sudo ls"}, ErrRawSudoRefused},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := r.RunMutate(context.Background(), tc.cmd, tc.args...)
			if res.Err == nil || !errors.Is(res.Err, tc.want) {
				t.Fatalf("got err=%v want=%v", res.Err, tc.want)
			}
		})
	}
	if err := r.WriteFileAtomic("/etc/sudoers.d/test", []byte("x"), 0o440); !errors.Is(err, ErrSudoersRefused) {
		t.Fatalf("WriteFileAtomic sudoers got %v", err)
	}
	if err := r.RemoveFile("/etc/sudoers.d/test"); !errors.Is(err, ErrSudoersRefused) {
		t.Fatalf("RemoveFile sudoers got %v", err)
	}
	// Verify EstateRoot rejects bad verbs directly.
	if res := r.EstateRoot(context.Background(), true, "job", "restart", "com.noa.host.caddy"); !errors.Is(res.Err, ErrMissingEstateRootVerb) {
		t.Fatalf("EstateRoot disallowed job got %v", res.Err)
	}
	if err := ValidateEstateRootCall("caddy-wall", nil); err != nil {
		t.Fatalf("caddy-wall should be valid: %v", err)
	}
	if err := ValidateEstateRootCall("job", []string{"restart", "so.console.assistant"}); err != nil {
		t.Fatalf("so.console.assistant job should be valid: %v", err)
	}
	part := []string{"restart", "com.noa.work.assistant", "web"}
	if err := ValidateEstateRootCall("subjob", part); !errors.Is(err, ErrMissingEstateRootVerb) {
		t.Fatalf("a subjob that no setting names: %v", err)
	}
	jobnames.SetHost(jobnames.Host{RootSubjobs: []string{"com.noa.work.assistant"}})
	defer jobnames.SetHost(jobnames.Host{})
	if err := ValidateEstateRootCall("subjob", part); err != nil {
		t.Fatalf("the subjob of the settings should be valid: %v", err)
	}
	// Verify FakeRunner enforces guards too.
	fr := NewFakeRunner(t.TempDir())
	if res := fr.RunMutate(context.Background(), "sudo", "ls"); !errors.Is(res.Err, ErrRawSudoRefused) {
		t.Fatalf("FakeRunner should refuse raw sudo, got %v", res.Err)
	}
	if res := fr.EstateRoot(context.Background(), false, "install", "mini-caddy-plist"); !errors.Is(res.Err, ErrCaddySlotDirectRefused) {
		t.Fatalf("FakeRunner should refuse caddy direct install, got %v", res.Err)
	}
	if err := fr.WriteFileAtomic("/outside/path", []byte("x"), 0o644); err == nil {
		t.Fatalf("FakeRunner should refuse writes outside AllowedRoot")
	}
	// Verify valid EstateRoot and script-path bash calls reach injectable ExecFn.
	var calls []string
	recRead := NewFakeRunner(t.TempDir())
	rec := &OSRunner{
		ReadRunner:    recRead,
		EstateRootBin: "/usr/local/libexec/estate-root",
		ExecFn: func(_ context.Context, name string, args ...string) probe.CmdResult {
			calls = append(calls, name+" "+strings.Join(args, " "))
			return probe.CmdResult{}
		},
	}
	if res := rec.EstateRoot(context.Background(), true, "caddy-wall"); res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("EstateRoot dry-run caddy-wall failed: %+v", res)
	}
	if res := rec.RunMutate(context.Background(), "/bin/bash", "/path/to/script.sh", "-c"); res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("RunMutate script path before -c should be allowed: %+v", res)
	}
	if res := rec.Run(context.Background(), "/bin/launchctl", "list"); res.Err != nil || res.ExitCode != 0 {
		t.Fatalf("allowed read call failed: %+v", res)
	}
	if len(recRead.ReadCalls) != 1 || recRead.ReadCalls[0] != "/bin/launchctl list" {
		t.Fatalf("unexpected ReadRunner calls: %v", recRead.ReadCalls)
	}
	if len(calls) != 2 ||
		calls[0] != "sudo -n /usr/local/libexec/estate-root --dry-run caddy-wall" ||
		calls[1] != "/bin/bash /path/to/script.sh -c" {
		t.Fatalf("unexpected ExecFn calls: %v", calls)
	}
	// Verify OSRunner.Run keeps read-only guard from probe without touching real OS.
	res := r.Run(context.Background(), "launchctl", "bootout", "gui/501/x")
	if res.ExitCode != 2 || res.Err == nil || !strings.Contains(res.Err.Error(), "refused") {
		t.Fatalf("OSRunner.Run did not keep read-only guard: %+v", res)
	}
	_ = probe.CmdResult{}
}

func TestRunWithProcessGroup_KillsChildrenOnTimeout(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	script := testenv.Script(t, `sleep 60 & pid=$!; printf '%s\n' "$pid" > "$1.tmp" && mv "$1.tmp" "$1"; sleep 60`)
	resCh := make(chan probe.CmdResult, 1)
	go func() {
		resCh <- RunWithProcessGroup(ctx, "/bin/sh", script, pidFile)
	}()

	var childPID int
	pidDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(pidDeadline) {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, perr := strconv.Atoi(strings.TrimSpace(string(b))); perr == nil && pid > 0 {
				childPID = pid
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	res := <-resCh
	if childPID <= 0 {
		t.Fatalf("child PID file was not written before deadline: stdout=%q stderr=%q err=%v", res.Stdout, res.Stderr, res.Err)
	}
	if res.Err == nil {
		t.Fatalf("expected cancellation error, got stdout=%q", res.Stdout)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		kerr := syscall.Kill(childPID, 0)
		if errors.Is(kerr, syscall.ESRCH) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	_ = syscall.Kill(childPID, syscall.SIGKILL)
	t.Fatalf("child pid %d survived process-group timeout kill", childPID)
}

func TestOnChildStartRunsBeforeTheProgram(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "ran")
	early, pgid := false, 0
	hook := func(ret error) context.Context {
		return OnChildStart(context.Background(), func(p int, start string) error {
			time.Sleep(100 * time.Millisecond)
			_, err := os.Stat(mark)
			early, pgid = err == nil || start == "", p
			return ret
		})
	}
	if res := RunWithProcessGroup(hook(errors.New("disk full")), "touch", mark); res.Err == nil || !strings.Contains(res.Err.Error(), "disk full") {
		t.Fatalf("a journal that cannot be saved has to stop the command: %+v", res)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the program ran without a saved process group")
	}
	res := RunWithProcessGroup(hook(nil), "/bin/sh", testenv.Script(t, `echo "$$ $1"; touch "$2"; exit 7`), "a b", mark)
	if early || res.ExitCode != 7 || res.Stdout != fmt.Sprintf("%d a b\n", pgid) {
		t.Fatalf("early=%t pgid=%d res=%+v", early, pgid, res)
	}
	if res := RunWithProcessGroup(hook(nil), "no-such-program"); !errors.Is(res.Err, exec.ErrNotFound) {
		t.Fatalf("missing program: %+v", res)
	}
}

func TestCtrlCAsksFirstAndEndsWhatIsLeft(t *testing.T) {
	old := termGrace
	termGrace = 400 * time.Millisecond
	defer func() { termGrace = old }()
	dir := t.TempDir()
	run := func(name, script string, ctx context.Context, stop func()) (probe.CmdResult, time.Duration) {
		ready := filepath.Join(dir, name)
		got := make(chan probe.CmdResult, 1)
		file := testenv.Script(t, script)
		go func() { got <- RunWithProcessGroup(ctx, "/bin/sh", file, ready) }()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(ready); err == nil {
				break
			}
		}
		start := time.Now()
		stop()
		return <-got, time.Since(start)
	}

	ctx, cancel := context.WithCancel(context.Background())
	res, took := run("clean", `trap 'echo cleaned; exit 0' TERM; echo > "$1"; while :; do sleep 0.02; done`, ctx, cancel)
	if !errors.Is(res.Err, context.Canceled) || res.Stdout != "cleaned\n" || took >= termGrace {
		t.Fatalf("the command has to get time to clean up: took=%v %+v", took, res)
	}

	// The first process ends on TERM. Its child ignores TERM and holds no pipe.
	ctx, cancel = context.WithCancel(context.Background())
	res, took = run("stays", `(trap '' TERM; exec sleep 60) >/dev/null 2>&1 & echo $!; sleep 0.1; echo > "$1"; wait`, ctx, cancel)
	pid, _ := strconv.Atoi(strings.TrimSpace(res.Stdout))
	if pid <= 0 || took < termGrace {
		t.Fatalf("took=%v %+v", took, res)
	}
	for end := time.Now().Add(2 * time.Second); syscall.Kill(pid, 0) == nil && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if syscall.Kill(pid, 0) == nil {
		t.Fatal("a child that ignores TERM lives on after Ctrl-C")
	}

	ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if res, _ = run("late", `trap 'echo cleaned; exit 0' TERM; echo > "$1"; while :; do sleep 0.02; done`, ctx, func() {}); res.Stdout != "" || !errors.Is(res.Err, context.DeadlineExceeded) {
		t.Fatalf("a time limit ends the command at once: %+v", res)
	}
	if old != 5*time.Second {
		t.Fatalf("grace is %v", old)
	}
}

func TestHungPsDoesNotHoldTheStart(t *testing.T) {
	oldArgs, oldLimit := psArgs, psLimit
	defer func() { psArgs, psLimit = oldArgs, oldLimit }()
	psArgs = []string{"sleep", "20"}
	mark := filepath.Join(t.TempDir(), "ran")
	hook := func(ctx context.Context) context.Context {
		return OnChildStart(ctx, func(int, string) error { return nil })
	}
	check := func(ctx context.Context, want error) {
		t.Helper()
		start := time.Now()
		res := RunWithProcessGroup(hook(ctx), "touch", mark)
		if _, err := os.Stat(mark); err == nil || !errors.Is(res.Err, want) || time.Since(start) > 2*time.Second {
			t.Fatalf("took=%v ran=%t %+v", time.Since(start), err == nil, res)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	check(ctx, context.Canceled)
	psLimit = 100 * time.Millisecond
	check(context.Background(), context.DeadlineExceeded)
}
