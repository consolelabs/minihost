package restore

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/executor"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/tx"
)

// procRunner is the fake host with real processes: ps is asked for real, and brew is the script of realBrew.
type procRunner struct {
	*tx.FakeRunner
	root string
}

func (p procRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	if name == "/usr/bin/env" {
		return (&probe.OSRunner{}).Run(ctx, name, args...)
	}
	return p.FakeRunner.Run(ctx, name, args...)
}

func (p procRunner) RunMutate(ctx context.Context, name string, args ...string) probe.CmdResult {
	if name == "brew" {
		return tx.RunWithProcessGroup(ctx, filepath.Join(p.root, "bin", "brew"), args...)
	}
	return p.FakeRunner.RunMutate(ctx, name, args...)
}

// realBrew writes a brew that says "started" in a file and then works for a minute, with a child of its own.
func realBrew(t *testing.T, h *fakeHost) (started string) {
	t.Helper()
	bin := filepath.Join(h.root, "bin")
	started = filepath.Join(h.root, "started")
	_ = os.MkdirAll(bin, 0o755)
	if err := os.WriteFile(filepath.Join(bin, "brew"), []byte("#!/bin/sh\nsleep 60 &\necho $$ > "+started+"\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return started
}

func runPackages(ctx context.Context, h *fakeHost, cfg *config.Config, dry bool) (*Result, int) {
	res, code, _ := Run(ctx, cfg, Options{Runner: procRunner{h.f, h.root}, Store: h.store(), RepoRoot: h.repo, Home: "/Users/noa", DryRun: dry, Phase: "packages"})
	return res, code
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited 10 seconds for %s", what)
		}
	}
}

// written waits for the content too: a shell makes the file first and writes into it later.
func written(p string) bool { st, err := os.Stat(p); return err == nil && st.Size() > 0 }

func TestKilledRestoreHelper(t *testing.T) {
	root := os.Getenv("MINIHOST_KILLED_RESTORE")
	if root == "" {
		t.Skip("runs only as the child of TestKilledRestoreLeavesBrewAndSaysSo")
	}
	h, cfg := newHost(t)
	h.root, h.f.AllowedRoot = root, root
	runPackages(context.Background(), h, cfg, false)
}

// covers: A12 A21r A22r A21
func TestKilledRestoreLeavesBrewAndSaysSo(t *testing.T) {
	h, cfg := newHost(t)
	started := realBrew(t, h)
	run := exec.Command(os.Args[0], "-test.run=^TestKilledRestoreHelper$")
	run.Env = append(os.Environ(), "MINIHOST_KILLED_RESTORE="+h.root)
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "brew", func() bool { return written(started) })
	_ = run.Process.Kill()
	_ = run.Wait()

	j, err := h.store().LatestJournal()
	if err != nil || len(j.Steps) != 1 || j.Steps[0].ChildPGID <= 1 || j.Steps[0].ChildStart == "" {
		t.Fatalf("the journal has no process group and start time: %+v err=%v", j, err)
	}
	pgid := j.Steps[0].ChildPGID
	t.Cleanup(func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })
	rollback := func(ack, dry bool) (*executor.RollbackResult, int) {
		res, code, err := executor.Rollback(context.Background(), executor.RollbackOptions{
			Runner: procRunner{h.f, h.root}, Store: h.store(), PlanID: j.RunID, ExpectedPlanID: j.PlanID, AckReset: ack, DryRun: dry, UID: "501"})
		if err != nil {
			t.Fatal(err)
		}
		return res, code
	}

	said := map[string]string{}
	for _, dry := range []bool{false, true} {
		res, code := runPackages(context.Background(), h, cfg, dry)
		if code != 3 || res.ErrorCode != tx.CodeChildStillRunning {
			t.Fatalf("restore dry=%t: code=%d errCode=%s err=%q", dry, code, res.ErrorCode, res.Error)
		}
		said["restore"] = res.Error
	}
	for _, ack := range []bool{false, true} {
		for _, dry := range []bool{false, true} {
			res, code := rollback(ack, dry)
			if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeChildStillRunning {
				t.Fatalf("rollback ack=%t dry=%t: code=%d %+v", ack, dry, code, res)
			}
			said["rollback"] = res.Error
		}
	}
	if syscall.Kill(pgid, 0) != nil {
		t.Fatal("minihost ended the command without being told")
	}

	for who, msg := range said {
		if !strings.Contains(msg, "brew bundle install") || !regexp.MustCompile(`End it with: kill -TERM -\d+$`).MatchString(msg) {
			t.Fatalf("%s said %q", who, msg)
		}
	}
	_, command, _ := strings.Cut(said["restore"], "End it with: ")
	if out, err := testenv.Shell("sh", h.root, command).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", command, err, out)
	}
	waitFor(t, "the end of brew", func() bool {
		return tx.LeftoverChild(context.Background(), procRunner{h.f, h.root}, j) == ""
	})

	want := "minihost rollback " + j.RunID + " --apply --plan-id " + j.PlanID
	if res, code := runPackages(context.Background(), h, cfg, true); code != 1 || !strings.Contains(res.Notice, want) {
		t.Fatalf("the dry run has to name the unfinished run: code=%d notice=%q", code, res.Notice)
	}
	if res, code := rollback(false, false); code != 0 || res.FinalState != tx.StateRolledBack {
		t.Fatalf("rollback after the end of brew: code=%d %+v", code, res)
	}
}

// The first process of brew ends on TERM and its child does not, like an installer that a user cannot end.
func TestChildThatOutlivesBrewStopsASecondInstall(t *testing.T) {
	h, cfg := newHost(t)
	realBrew(t, h)
	starts, child := filepath.Join(h.root, "starts"), filepath.Join(h.root, "child")
	brew := "#!/bin/sh\necho x >> " + starts + "\n(trap '' TERM; exec sleep 60) &\necho $! > " + child + ".tmp; sleep 0.2; mv " + child + ".tmp " + child + "\nwait\n"
	if err := os.WriteFile(filepath.Join(h.root, "bin", "brew"), []byte(brew), 0o755); err != nil {
		t.Fatal(err)
	}
	run := exec.Command(os.Args[0], "-test.run=^TestKilledRestoreHelper$")
	run.Env = append(os.Environ(), "MINIHOST_KILLED_RESTORE="+h.root)
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the child of brew", func() bool { return written(child) })
	_ = run.Process.Kill()
	_ = run.Wait()
	j, err := h.store().LatestJournal()
	if err != nil {
		t.Fatal(err)
	}
	pgid := j.Steps[0].ChildPGID
	t.Cleanup(func() { _ = syscall.Kill(-pgid, syscall.SIGKILL) })
	leftover := func() string { return tx.LeftoverChild(context.Background(), procRunner{h.f, h.root}, j) }

	_, command, _ := strings.Cut(leftover(), "End it with: ")
	if out, err := testenv.Shell("sh", h.root, command).CombinedOutput(); err != nil {
		t.Fatalf("%q: %v %s", command, err, out)
	}
	waitFor(t, "the end of brew", func() bool { return strings.Contains(leftover(), "first process") })

	pid, _ := os.ReadFile(child)
	want := "ps -o pid,user,lstart,command -p " + strings.TrimSpace(string(pid)) + ". "
	for _, dry := range []bool{true, false} {
		res, code := runPackages(context.Background(), h, cfg, dry)
		if code != 3 || res.ErrorCode != tx.CodeChildStillRunning || !strings.Contains(res.Error, want) || strings.Contains(res.Error, "kill -") {
			t.Fatalf("restore dry=%t: code=%d errCode=%s err=%q", dry, code, res.ErrorCode, res.Error)
		}
		rb, code, err := executor.Rollback(context.Background(), executor.RollbackOptions{
			Runner: procRunner{h.f, h.root}, Store: h.store(), PlanID: j.RunID, ExpectedPlanID: j.PlanID, AckReset: !dry, DryRun: dry, UID: "501"})
		if err != nil || code != 3 || !strings.Contains(rb.Error, want) {
			t.Fatalf("rollback dry=%t: code=%d %+v err=%v", dry, code, rb, err)
		}
	}
	if b, _ := os.ReadFile(starts); string(b) != "x\n" {
		t.Fatalf("a second install started: %q", b)
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	waitFor(t, "the end of the child", func() bool { return leftover() == "" })
}

func TestReusedGroupNumberDoesNotCount(t *testing.T) {
	const saved = "Wed Dec 23 16:09:16 2026"
	for name, tc := range map[string]struct {
		ps   string
		code string
	}{
		"same start":  {"  700   700 S    Wed Dec 23 16:09:16 2026\n", tx.CodeChildStillRunning},
		"other start": {"  700   700 S    Wed Dec 23 18:40:01 2026\n  701   700 S    Wed Dec 23 18:40:02 2026\n", tx.CodeUnfinishedTxExists},
		"other group": {"  700  1700 S    Wed Dec 23 16:09:16 2026\n", tx.CodeUnfinishedTxExists},
		"dead":        {"  700   700 Z    Wed Dec 23 16:09:16 2026\n", tx.CodeUnfinishedTxExists},
		"no leader":   {"  705   700 S    Wed Dec 23 16:09:20 2026\n", tx.CodeChildStillRunning},
		"dead leader": {"  700   700 Z    Wed Dec 23 16:09:16 2026\n  705   700 S    Wed Dec 23 16:09:20 2026\n", tx.CodeChildStillRunning},
		"no answer":   {"", tx.CodeChildStillRunning},
	} {
		t.Run(name, func(t *testing.T) {
			h, cfg := newHost(t)
			h.out["/usr/bin/env "+strings.Join([]string{"LC_ALL=C", "TZ=UTC0", "/bin/ps", "-A", "-o", "pid=", "-o", "pgid=", "-o", "stat=", "-o", "lstart="}, " ")] = tc.ps
			_ = h.store().SaveJournal(&tx.Journal{RunID: "r", PlanID: "p", Verb: "restore", State: tx.StateApplying, Steps: []tx.StepRecord{
				{ID: "pkg-brew-bundle", Subject: "brew bundle", Privilege: "user", RollbackKind: "none", Status: tx.StepInProgress, ChildPGID: 700, ChildStart: saved}}})
			if res, code := h.run(t, cfg, false, "", ""); code != 3 || res.ErrorCode != tc.code {
				t.Fatalf("code=%d errCode=%s, want %s: %s", code, res.ErrorCode, tc.code, res.Error)
			}
			if len(h.f.MutateCalls) != 0 {
				t.Fatalf("something ran: %v", h.f.MutateCalls)
			}
		})
	}
}

func TestDryRunWhileRestoreRunsDoesNotOfferToEndIt(t *testing.T) {
	h, cfg := newHost(t)
	_ = h.store().SaveJournal(&tx.Journal{RunID: "r", PlanID: "p", Verb: "restore", State: tx.StateApplying, Steps: []tx.StepRecord{{ID: "x", Status: tx.StepInProgress, ChildPGID: 700, ChildStart: "x"}}})
	lock, err := h.store().AcquireLock("r", "p", "restore")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if res, _ := h.run(t, cfg, true, "", ""); res.ErrorCode != "" || !strings.Contains(res.Notice, "in progress") || strings.Contains(res.Notice, "kill") {
		t.Fatalf("errCode=%s notice=%q", res.ErrorCode, res.Notice)
	}
}

func TestStoppedRestoreEndsItsChildAndClosesTheJournal(t *testing.T) {
	h, cfg := newHost(t)
	started := realBrew(t, h)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for !written(started) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	res, code := runPackages(ctx, h, cfg, false)
	if code != 4 || !strings.Contains(res.Error, "stopped by Ctrl-C") {
		t.Fatalf("code=%d err=%q", code, res.Error)
	}
	j, err := h.store().LatestJournal()
	if err != nil || j.State != tx.StateRolledBack || j.Steps[0].ChildPGID <= 1 {
		t.Fatalf("journal %+v err=%v", j, err)
	}
	waitFor(t, "the end of the group", func() bool { return syscall.Kill(-j.Steps[0].ChildPGID, 0) != nil })
}

// rootChildRunner says that a child of brew still lives after SIGKILL, like an installer of root that holds no output.
type rootChildRunner struct {
	procRunner
	started string
	lives   bool
}

func (r *rootChildRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	res := r.procRunner.Run(ctx, name, args...)
	if group, err := os.ReadFile(r.started); err == nil && name == "/usr/bin/env" && r.lives {
		res.Stdout += "999999 " + strings.TrimSpace(string(group)) + " S Wed Dec 23 16:09:20 2026\n"
	}
	return res
}

func TestRootChildThatOutlivesCtrlCStopsASecondInstall(t *testing.T) {
	h, cfg := newHost(t)
	r := &rootChildRunner{procRunner{h.f, h.root}, realBrew(t, h), true}
	packages := func(ctx context.Context, dry bool, limit time.Duration) (*Result, int) {
		res, code, _ := Run(ctx, cfg, Options{Runner: r, Store: h.store(), RepoRoot: h.repo, Home: "/Users/noa", Phase: "packages", DryRun: dry, ActionTimeout: limit})
		return res, code
	}
	for name, limit := range map[string]time.Duration{"Ctrl-C": time.Minute, "time limit": time.Second} {
		_ = os.Remove(r.started)
		r.lives = true
		ctx, cancel := context.WithCancel(context.Background())
		if name == "Ctrl-C" {
			go func() {
				for !written(r.started) {
					time.Sleep(10 * time.Millisecond)
				}
				cancel()
			}()
		}
		res, code := packages(ctx, false, limit)
		cancel()
		if code != 4 || !strings.Contains(res.Error, "999999") || strings.Contains(res.Error, "kill -") {
			t.Fatalf("%s: code=%d err=%q", name, code, res.Error)
		}
		j, err := h.store().LatestJournal()
		if err != nil || !tx.IsUnfinished(j.EffectiveState()) || j.Steps[0].Status != tx.StepInProgress {
			t.Fatalf("%s: the journal has to stay open: %+v err=%v", name, j, err)
		}
		group, _ := os.ReadFile(r.started)
		for _, dry := range []bool{true, false} {
			if res, code := packages(context.Background(), dry, limit); code != 3 || res.ErrorCode != tx.CodeChildStillRunning {
				t.Fatalf("%s: second restore dry=%t: code=%d errCode=%s", name, dry, code, res.ErrorCode)
			}
		}
		if again, _ := os.ReadFile(r.started); string(again) != string(group) {
			t.Fatalf("%s: a second brew started", name)
		}
		r.lives = false
		rb, code, err := executor.Rollback(context.Background(), executor.RollbackOptions{Runner: r, Store: h.store(), PlanID: j.RunID, ExpectedPlanID: j.PlanID, UID: "501"})
		if err != nil || code != 0 || rb.FinalState != tx.StateRolledBack {
			t.Fatalf("%s: rollback after the end of the child: code=%d %+v err=%v", name, code, rb, err)
		}
	}
}

// liveRunner is the fake host that, like a real one, does not start a command when its context has ended.
type liveRunner struct{ *tx.FakeRunner }

func (l liveRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	if ctx.Err() != nil {
		return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
	}
	return procRunner{FakeRunner: l.FakeRunner}.Run(ctx, name, args...)
}

// answer gives stdout, stderr and the exit code of each command that starts with prefix.
func (h *fakeHost) answer(prefix string, give func() (string, string, int)) {
	run := h.f.OnRun
	h.f.OnRun = func(cmd string, args []string) (probe.CmdResult, bool) {
		if !strings.HasPrefix(cmd+" "+strings.Join(args, " "), prefix) {
			return run(cmd, args)
		}
		out, errOut, code := give()
		return probe.CmdResult{Stdout: out, Stderr: errOut, ExitCode: code}, true
	}
}
