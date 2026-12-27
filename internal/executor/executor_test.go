package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/device"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/tx"
)

func baseCfg(t *testing.T, root string) *config.Config {
	src := `schema_version = 2
[host]
name = "noa-mini"
systems_file = "tools/watch/systems.json"
[storage.internal]
mount = "/"
max_used_pct = 80
[[storage.external]]
id = "projects"
volume = "Projects"
mount = "/Volumes/Projects"
tier = "ci-warm"
required_bus = "Thunderbolt"
owners_enabled = true
[network.tailscale]
[[network.tailscale.nodes]]
name = "noa-mini"
kind = "brew-tailscaled"
expected_ip = "198.51.100.10"
[root_wall]
libexec_dir = "` + filepath.Join(root, "mini-root") + `"
log_dir = "` + filepath.Join(root, "mini-root-log") + `"
estate_root_bin = "` + filepath.Join(root, "estate-root") + `"
required_team = "TEAM000000"
[app]
bundle_id = "com.noa.minihost"
starter_path = "` + filepath.Join(root, "starter-bin") + `"
[[jobs]]
label = "com.noa.test.direct"
domain = "gui/501"
user = "noa"
ownership = "managed"
system_id = "upkeep"
packaging = "direct"
plist_source = "tools/test/com.noa.test.direct.plist"
[[jobs]]
label = "com.noa.test.starter"
domain = "gui/501"
user = "noa"
ownership = "managed"
system_id = "upkeep"
packaging = "app-starter"
associated_bundle_id = "com.noa.minihost"
plist_source = "tools/test/com.noa.test.starter.plist"
[[jobs]]
label = "com.noa.test.busy"
domain = "gui/501"
user = "noa"
ownership = "managed"
system_id = "backup"
packaging = "direct"
active_guard = true
plist_source = "tools/test/com.noa.test.busy.plist"
[[jobs]]
label = "so.console.assistant"
domain = "system"
user = "consolelabs"
ownership = "tenant"
system_id = "secrets"
packaging = "direct"
estate_root_verb = "job"
plist_source = "/Library/LaunchDaemons/so.console.assistant.plist"
[[jobs]]
label = "com.noa.host.caddy"
domain = "system"
user = "root"
ownership = "managed"
system_id = "net"
packaging = "direct"
estate_root_verb = "caddy-wall"
plist_source = "tools/home/com.noa.host.caddy.plist"
[[jobs]]
label = "com.noa.host.noverb"
domain = "system"
user = "root"
ownership = "managed"
system_id = "net"
packaging = "direct"
plist_source = "tools/test/com.noa.host.noverb.plist"
`
	cfg, err := config.Parse(src)
	if err == nil {
		cfg.HostTools, err = config.ReadHostTools(noa.Dir(t))
	}
	if err != nil {
		panic(err)
	}
	cfg.HostTools.Gone = nil // the tests have stand-ins for the scripts
	return cfg
}

type envFixture struct {
	root       string
	repo       string
	home       string
	userAgents string
	rootDir    string
	brewLocks  string
	cfg        *config.Config
	store      *tx.Store
	fr         *tx.FakeRunner
	disksOut   string
	tailnetOut string
	dupOut     string
	dupRC      int
	lcOut      string
	mjOut      string
	csValid    bool
	rootWallOK bool
	erVerifyRC int
	alivePIDs  map[int]bool
}

func newEnv(t *testing.T) *envFixture {
	t.Helper()
	root := t.TempDir()
	e := &envFixture{
		root:       root,
		repo:       filepath.Join(root, "repo"),
		home:       filepath.Join(root, "home"),
		userAgents: filepath.Join(root, "home", "Library", "LaunchAgents"),
		rootDir:    filepath.Join(root, "LaunchDaemons"),
		brewLocks:  filepath.Join(root, "brew-locks"),
		cfg:        baseCfg(t, root),
		alivePIDs:  map[int]bool{999: true, 777: false},
		disksOut:   "DISK  MODEL  BUS  LINK  VOLUMES\ndisk6  WD  Thunderbolt  TB3  Projects (/Volumes/Projects)\n",
		tailnetOut: "  ✓ Homebrew tailscaled up (node noa-mini)\n",
		dupOut:     "duplicate-jobs: 2 jobs, each runs its own program or config\n",
		lcOut:      "PID\tStatus\tLabel\n123\t0\tcom.noa.test.direct\n",
		mjOut:      "label: x\nstate: running\nlast exit: 0\n",
		csValid:    true,
		rootWallOK: true,
	}
	for _, d := range []string{e.repo, e.userAgents, e.rootDir, e.brewLocks, e.cfg.RootWall.LibexecDir, e.cfg.RootWall.LogDir} {
		_ = os.MkdirAll(d, 0o755)
	}
	_ = os.WriteFile(e.cfg.RootWall.EstateRootBin, []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(e.cfg.App.StarterPath, []byte("\xcf\xfa\xed\xfe-starter"), 0o755)
	_ = os.MkdirAll(filepath.Join(e.repo, "tools/test"), 0o755)
	_ = os.WriteFile(filepath.Join(e.repo, "tools/test/com.noa.test.direct.plist"), []byte(`<plist version="1.0"><dict><key>Label</key><string>com.noa.test.direct</string><key>ProgramArguments</key><array><string>/opt/homebrew/bin/foo</string></array></dict></plist>`), 0o644)
	_ = os.WriteFile(filepath.Join(e.repo, "tools/test/com.noa.test.starter.plist"), []byte(`<plist version="1.0"><dict><key>Label</key><string>com.noa.test.starter</string><key>ProgramArguments</key><array><string>/opt/homebrew/bin/bar</string></array></dict></plist>`), 0o644)
	e.store = tx.NewStore(e.home)
	e.store.Now = func() time.Time { return time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC) }
	e.fr = tx.NewFakeRunner(root)
	e.fr.EstateRootBin = e.cfg.RootWall.EstateRootBin
	e.fr.Stats[e.cfg.RootWall.LibexecDir] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o755, UID: 0}
	e.fr.Stats[e.cfg.RootWall.LogDir] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o755, UID: 0}
	e.fr.Stats[e.cfg.RootWall.EstateRootBin] = probe.PathStat{Exists: true, Mode: 0o755, UID: 0}
	e.fr.Stats[e.rootDir] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o755, UID: 0}
	e.fr.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
		j := name + " " + strings.Join(args, " ")
		switch {
		case strings.Contains(j, "df -k"):
			return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 500 500 50% 1 1 0% /\n"}, true
		case strings.Contains(j, "disk-link-check"):
			return probe.CmdResult{Stdout: e.disksOut}, true
		case strings.Contains(j, "diskutil info /Volumes/Projects"):
			if strings.Contains(e.disksOut, "not found") {
				return probe.CmdResult{ExitCode: 1}, true
			}
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/Projects\nOwners: Enabled\n"}, true
		case strings.Contains(j, "mini-tailnet-doctor"):
			return probe.CmdResult{Stdout: e.tailnetOut}, true
		case strings.Contains(j, "duplicate-jobs"):
			return probe.CmdResult{ExitCode: e.dupRC, Stdout: e.dupOut}, true
		case strings.Contains(j, "launchctl list"):
			return probe.CmdResult{Stdout: e.lcOut}, true
		case strings.Contains(j, "mini-jobs status"):
			return probe.CmdResult{Stdout: e.mjOut}, true
		case name == "/usr/bin/codesign":
			if !e.csValid {
				return probe.CmdResult{ExitCode: 1, Stderr: "Signature=adhoc\nTeamIdentifier=not set\n"}, true
			}
			if strings.Contains(strings.Join(args, " "), "-dvv") {
				return probe.CmdResult{Stderr: "Format=Mach-O thin (arm64)\nAuthority=Developer ID Application: Noa (TEAM000000)\nTeamIdentifier=TEAM000000\n"}, true
			}
			return probe.CmdResult{ExitCode: 0}, true
		}
		return probe.CmdResult{}, false
	}
	e.fr.OnEstateRoot = func(dryRun bool, verb string, args []string) (probe.CmdResult, bool) {
		if verb == "verify" && e.erVerifyRC != 0 {
			return probe.CmdResult{ExitCode: e.erVerifyRC, Stderr: "permission denied"}, true
		}
		return probe.CmdResult{ExitCode: 0}, true
	}
	return e
}

func (e *envFixture) opts(plan *planner.Plan, dryRun bool) ApplyOptions {
	exp := ""
	if plan != nil && !dryRun {
		exp = plan.PlanID
	}
	return ApplyOptions{
		Runner: e.fr, Store: e.store, RepoRoot: e.repo, Home: e.home,
		UserAgentsDir: e.userAgents, RootDaemonDir: e.rootDir, BrewLockDir: e.brewLocks,
		Target: "all", DryRun: dryRun, ExpectedPlanID: exp, PlanOverride: plan, UID: "501",
		Now: time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC),
	}
}

// A script that is gone or has no name stops apply before anything runs.
func TestApplyNeedsItsScripts(t *testing.T) {
	step := func(domain, privilege, verb string) []planner.PlanStep {
		jobs := newEnv(t).cfg.Jobs
		i := slices.IndexFunc(jobs, func(j config.JobSpec) bool { return (j.Domain == "system") == (domain == "system") })
		return []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "restart_job", Subject: jobs[i].Label, Privilege: privilege, EstateRootVerb: verb, RollbackKind: "none"}}
	}
	user, root := step("user", "user", ""), step("system", "estate-root", "job")
	for _, tc := range []struct {
		name  string
		steps []planner.PlanStep
		stops bool
	}{{"disk_links", user, true}, {"tailnet", user, true}, {"duplicate_jobs", user, true}, {"jobs", root, true}, {"jobs", user, false}} {
		for _, isGone := range []bool{true, false} {
			e := newEnv(t)
			want := tc.name + " is not set up on this host"
			if isGone {
				e.cfg.HostTools.Gone, want = []string{tc.name}, e.cfg.Path(tc.name)+" is not there"
			} else {
				delete(e.cfg.HostTools.Run, tc.name)
			}
			ran := 0
			base := e.fr.OnRun
			e.fr.OnRun = func(name string, args []string) (probe.CmdResult, bool) { ran++; return base(name, args) }
			res, code, _ := Apply(context.Background(), e.cfg, e.opts(&planner.Plan{PlanID: "plan-need", Host: e.cfg.Host.Name, Target: "jobs", Steps: tc.steps}, false))
			stopped := code == 3 && res.ErrorCode != nil && *res.ErrorCode == tx.CodeScriptMissing && strings.Contains(res.Error, want) && ran == 0
			if stopped != tc.stops || !tc.stops && code != 0 {
				t.Errorf("without %s (gone %v): code %d, %d programs, %+v", tc.name, isGone, code, ran, res)
			}
		}
	}
}

// Only its two known answers count. Anything else is never "no duplicates".
func TestApplyStopsWithoutAnAnswerAboutDuplicates(t *testing.T) {
	good := "duplicate-jobs: 2 jobs, each runs its own program or config\n"
	for name, tc := range map[string]struct {
		res  probe.CmdResult
		code string
	}{
		"no duplicates":        {probe.CmdResult{Stdout: good}, ""},
		"duplicates":           {probe.CmdResult{ExitCode: 1, Stdout: "DUPLICATE a and b: both run x\n"}, tx.CodeDuplicateJob},
		"does not start":       {probe.CmdResult{Err: os.ErrNotExist}, tx.CodeDuplicateCheckFailed},
		"cut off after a line": {probe.CmdResult{Err: context.DeadlineExceeded, Stdout: good}, tx.CodeDuplicateCheckFailed},
		"a file was not read":  {probe.CmdResult{ExitCode: 2, Stderr: "cannot read a.plist"}, tx.CodeDuplicateCheckFailed},
		"it broke":             {probe.CmdResult{ExitCode: 1, Stderr: "Traceback"}, tx.CodeDuplicateCheckFailed},
		"no python":            {probe.CmdResult{ExitCode: 127}, tx.CodeDuplicateCheckFailed},
		"nothing said":         {probe.CmdResult{}, tx.CodeDuplicateCheckFailed},
		"stopped by a signal":  {probe.CmdResult{ExitCode: -1}, tx.CodeDuplicateCheckFailed},
		"something else said":  {probe.CmdResult{Stdout: "hello\n"}, tx.CodeDuplicateCheckFailed},
	} {
		e := newEnv(t)
		base := e.fr.OnRun
		e.fr.OnRun = func(program string, args []string) (probe.CmdResult, bool) {
			if strings.HasSuffix(program, "duplicate-jobs") {
				return tc.res, true
			}
			return base(program, args)
		}
		steps := []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "restart_job", Subject: e.cfg.Jobs[slices.IndexFunc(e.cfg.Jobs, func(j config.JobSpec) bool { return j.Domain != "system" })].Label, Privilege: "user", RollbackKind: "none"}}
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(&planner.Plan{PlanID: "plan-dup", Host: e.cfg.Host.Name, Target: "jobs", Steps: steps}, false))
		got := ""
		if res.ErrorCode != nil {
			got = *res.ErrorCode
		}
		if got != tc.code || (tc.code == "") != (code == 0) || tc.code != "" && (code != 3 || len(e.fr.MutateCalls) > 0) {
			t.Errorf("%s: code %d %q, changed %v, %s", name, code, got, e.fr.MutateCalls, res.Error)
		}
		said := map[string]string{"nothing said": "it said nothing.", "stopped by a signal": "something stopped it before it was done.", "a file was not read": "it ended with 2: cannot read a.plist."}[name]
		why, hasTool := strings.CutSuffix(res.Error, "Run it yourself and read its output: "+e.cfg.Tool("duplicate_jobs")) // the path can hold -1 too
		if tc.code == tx.CodeDuplicateCheckFailed && (strings.Contains(why, "-1") || !strings.Contains(why, said) || !hasTool) {
			t.Errorf("%s: %s", name, res.Error)
		}
	}
}

// covers: A1b A13
func TestApply_TC_APPLY_01_HappyAndDryRun(t *testing.T) {
	e := newEnv(t)
	plan := &planner.Plan{
		PlanID: "plan-happy", Host: "noa-mini", Target: "jobs",
		Steps: []planner.PlanStep{
			{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"},
			{ID: "s2", Target: "jobs", Action: "restart_job", Subject: "so.console.assistant", Privilege: "estate-root", EstateRootVerb: "job", RollbackKind: "job-inverse"},
		},
	}
	// Dry-run makes zero mutations and writes no lock or journal.
	res, code, err := Apply(context.Background(), e.cfg, e.opts(plan, true))
	if err != nil || code != 0 || res.FinalState != tx.StatePlanned || len(e.fr.MutateCalls) != 0 || len(e.fr.WriteCalls) != 0 {
		t.Fatalf("dry-run failed: code=%d err=%v res=%+v mut=%v wr=%v", code, err, res, e.fr.MutateCalls, e.fr.WriteCalls)
	}
	if _, lerr := os.Stat(e.store.LockPath()); !os.IsNotExist(lerr) {
		t.Fatalf("dry-run created apply.lock")
	}

	res, code, err = Apply(context.Background(), e.cfg, e.opts(plan, false))
	if err != nil || code != 0 || res.FinalState != tx.StateCommitted || len(res.Applied) != 2 {
		t.Fatalf("apply failed: code=%d err=%v res=%+v", code, err, res)
	}
	if held, lerr := e.store.IsLockHeld(); lerr != nil || held {
		t.Fatalf("apply left apply.lock held=%v err=%v", held, lerr)
	}
	if len(e.fr.EstateRootCalls) == 0 {
		t.Fatalf("expected estate-root call for root job")
	}
}

func TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14(t *testing.T) {
	userPlan := func() *planner.Plan {
		return &planner.Plan{PlanID: "plan-p", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "restart_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"}}}
	}

	// covers: A2d
	t.Run("TC-APPLY-02 disk usb fallback", func(t *testing.T) {
		e := newEnv(t)
		e.disksOut = "FLAG: Projects links over USB\n"
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(userPlan(), false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeDiskUSBFallback {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: A2e
	t.Run("TC-APPLY-03 tailnet down", func(t *testing.T) {
		e := newEnv(t)
		e.tailnetOut = "  ✗ Homebrew tailscaled up (node noa-mini)\n"
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(userPlan(), false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeTailnetDown {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: A2f
	t.Run("TC-APPLY-04 brew lock held", func(t *testing.T) {
		e := newEnv(t)
		lf := filepath.Join(e.brewLocks, "brew.lock")
		f, _ := os.OpenFile(lf, os.O_CREATE|os.O_RDWR, 0o600)
		defer f.Close()
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(userPlan(), false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeBrewLockHeld {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: A2b J1a
	t.Run("TC-APPLY-05 TC-JOB-03 missing estate-root verb", func(t *testing.T) {
		e := newEnv(t)
		p := &planner.Plan{PlanID: "plan-noverb", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.host.noverb", Privilege: "human_gate", RollbackKind: "none"}}}
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeEstateRootMissingVerb {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: A1a
	t.Run("TC-APPLY-10 empty diff", func(t *testing.T) {
		e := newEnv(t)
		p := &planner.Plan{PlanID: "plan-empty", Host: "noa-mini", Target: "all", DiffEmpty: true}
		res, code, err := Apply(context.Background(), e.cfg, e.opts(p, false))
		if err != nil || code != 0 || res.FinalState != tx.StateIdle {
			t.Fatalf("got code=%d err=%v res=%+v", code, err, res)
		}
	})
	// covers: A2a L2
	t.Run("TC-APPLY-12 apply lock held", func(t *testing.T) {
		e := newEnv(t)
		defer mustLock(t, e.store, "run-other", "other").Release()
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(userPlan(), false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeApplyLockHeld {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: A2c
	t.Run("TC-APPLY-14 duplicate root slot", func(t *testing.T) {
		e := newEnv(t)
		p := &planner.Plan{PlanID: "plan-dup", Host: "noa-mini", Target: "jobs", DuplicateRootSlot: true, RefusalCode: tx.CodeDuplicateRootSlot,
			Steps: []planner.PlanStep{
				{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "a", Privilege: "estate-root", EstateRootVerb: "install", RootSlot: "watchkeeper-hosts", RollbackKind: "estate-root-slot"},
				{ID: "s2", Target: "jobs", Action: "stage_job", Subject: "b", Privilege: "estate-root", EstateRootVerb: "install", RootSlot: "watchkeeper-hosts", RollbackKind: "estate-root-slot"},
			}}
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeDuplicateRootSlot {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
}

func TestApply_RollbackPaths_TC_APPLY_06_07_08_11(t *testing.T) {
	twoStep := func() *planner.Plan {
		return &planner.Plan{PlanID: "plan-rb", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{
				{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"},
				{ID: "s2", Target: "jobs", Action: "restart_job", Subject: "so.console.assistant", Privilege: "estate-root", EstateRootVerb: "job", RollbackKind: "job-inverse"},
			}}
	}

	// covers: A6 A16
	t.Run("TC-APPLY-11 first step fail enters rollback A6", func(t *testing.T) {
		e := newEnv(t)
		opts := e.opts(twoStep(), false)
		opts.StepHook = func(_ context.Context, step planner.PlanStep) error {
			if step.ID == "s1" {
				return errors.New("boom mid first step")
			}
			return nil
		}
		res, code, _ := Apply(context.Background(), e.cfg, opts)
		if code != 4 || res.FinalState != tx.StateRolledBack || res.ErrorCode == nil || *res.ErrorCode != tx.CodeHalfApplyRolledBack {
			t.Fatalf("A6 got code=%d res=%+v", code, res)
		}
		if len(res.Reverted) != 1 || res.Reverted[0] != "s1" {
			t.Fatalf("expected s1 reverted, got %v", res.Reverted)
		}
	})

	// covers: A11 A16
	t.Run("TC-APPLY-06 mid apply fail rolls back", func(t *testing.T) {
		e := newEnv(t)
		opts := e.opts(twoStep(), false)
		opts.StepHook = func(_ context.Context, step planner.PlanStep) error {
			if step.ID == "s2" {
				return errors.New("boom step 2")
			}
			return nil
		}
		res, code, _ := Apply(context.Background(), e.cfg, opts)
		if code != 4 || res.FinalState != tx.StateRolledBack || len(res.Reverted) != 2 {
			t.Fatalf("TC-APPLY-06 got code=%d res=%+v", code, res)
		}
		if _, err := os.Lstat(filepath.Join(e.userAgents, "com.noa.test.direct.plist")); !os.IsNotExist(err) {
			t.Fatalf("expected s1 plist removed on rollback")
		}
	})

	// covers: A14 A16
	t.Run("TC-APPLY-07 verify fail rolls back", func(t *testing.T) {
		e := newEnv(t)
		opts := e.opts(twoStep(), false)
		opts.VerifyHook = func(context.Context, *tx.Journal) error { return errors.New("probe failed") }
		res, code, _ := Apply(context.Background(), e.cfg, opts)
		if code != 4 || res.FinalState != tx.StateRolledBack || len(res.Reverted) != 2 {
			t.Fatalf("TC-APPLY-07 got code=%d res=%+v", code, res)
		}
	})

	// covers: A17
	t.Run("TC-APPLY-08 rollback fail marks partial_failed", func(t *testing.T) {
		e := newEnv(t)
		e.mjOut = "label: so.console.assistant\nstate: not loaded\n"
		e.fr.OnEstateRoot = func(dryRun bool, verb string, args []string) (probe.CmdResult, bool) {
			if verb == "job" && len(args) > 0 && args[0] == "stop" {
				return probe.CmdResult{ExitCode: 1, Stderr: "revert failed"}, true
			}
			return probe.CmdResult{}, true
		}
		opts := e.opts(twoStep(), false)
		opts.VerifyHook = func(context.Context, *tx.Journal) error { return errors.New("probe failed") }
		res, code, _ := Apply(context.Background(), e.cfg, opts)
		if code != 4 || res.FinalState != tx.StatePartialFailed || res.ErrorCode == nil || *res.ErrorCode != tx.CodeRollbackFailed {
			t.Fatalf("TC-APPLY-08 got code=%d res=%+v", code, res)
		}
		if held, herr := e.store.IsLockHeld(); herr != nil || held {
			t.Fatalf("partial_failed must release flock (open journal blocks next run): held=%v err=%v", held, herr)
		}
		if code, _ := e.store.CheckUnfinishedTx(); code != tx.CodeUnfinishedTxExists {
			t.Fatalf("expected unfinished_tx_exists after partial_failed, got %q", code)
		}
	})
}

func TestApply_JobGuards_TC_JOB_02_04_05_06_07_10(t *testing.T) {
	// covers: J1c
	t.Run("TC-JOB-02 bad codesign", func(t *testing.T) {
		e := newEnv(t)
		e.csValid = false
		p := &planner.Plan{PlanID: "plan-cs", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.test.starter", Privilege: "user", RollbackKind: "user-backup"}}}
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeBadCodesign {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: J13d
	t.Run("TC-JOB-04 root wall gap", func(t *testing.T) {
		e := newEnv(t)
		e.fr.Stats[e.cfg.RootWall.LibexecDir] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o777, UID: 501}
		p := &planner.Plan{PlanID: "plan-rw", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "restart_job", Subject: "so.console.assistant", Privilege: "estate-root", EstateRootVerb: "job", RollbackKind: "job-inverse"}}}
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeRootWallGap {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: J16e
	t.Run("TC-JOB-05 bootout and bootstrap on plist change", func(t *testing.T) {
		e := newEnv(t)
		_ = os.WriteFile(filepath.Join(e.userAgents, "com.noa.test.direct.plist"), []byte(`<plist><dict><key>Label</key><string>com.noa.test.direct</string></dict></plist>`), 0o644)
		p := &planner.Plan{PlanID: "plan-upd", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "update_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup", RequiresBootout: true}}}
		res, code, err := Apply(context.Background(), e.cfg, e.opts(p, false))
		if err != nil || code != 0 || res.FinalState != tx.StateCommitted {
			t.Fatalf("code=%d err=%v res=%+v", code, err, res)
		}
		joined := strings.Join(e.fr.MutateCalls, "\n")
		if !strings.Contains(joined, "bootout gui/501/com.noa.test.direct") || !strings.Contains(joined, "bootstrap gui/501") {
			t.Fatalf("expected bootout+bootstrap, got %s", joined)
		}
	})
	// covers: J13f
	t.Run("TC-JOB-05 kickstart -k when plist unchanged", func(t *testing.T) {
		e := newEnv(t)
		p := &planner.Plan{PlanID: "plan-ks", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "update_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup", RequiresBootout: false}}}
		res, code, err := Apply(context.Background(), e.cfg, e.opts(p, false))
		if err != nil || code != 0 || res.FinalState != tx.StateCommitted {
			t.Fatalf("code=%d err=%v res=%+v", code, err, res)
		}
		joined := strings.Join(e.fr.MutateCalls, "\n")
		if !strings.Contains(joined, "kickstart -k gui/501/com.noa.test.direct") || strings.Contains(joined, "bootout") || strings.Contains(joined, "bootstrap") {
			t.Fatalf("expected kickstart -k only, got %s", joined)
		}
	})
	// covers: J1e
	t.Run("app-starter positive end-to-end via Apply", func(t *testing.T) {
		e := newEnv(t)
		e.lcOut = "PID\tStatus\tLabel\n123\t0\tcom.noa.test.starter\n"
		p := &planner.Plan{PlanID: "plan-st", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.test.starter", Privilege: "user", RollbackKind: "user-backup"}}}
		res, code, err := Apply(context.Background(), e.cfg, e.opts(p, false))
		if err != nil || code != 0 || res.FinalState != tx.StateCommitted {
			t.Fatalf("code=%d err=%v res=%+v", code, err, res)
		}
		got, rerr := os.ReadFile(filepath.Join(e.home, ".local", "libexec", "jobs", "com.noa.test.starter"))
		want, _ := os.ReadFile(e.cfg.App.StarterPath)
		if rerr != nil || string(got) != string(want) {
			t.Fatalf("starter bytes mismatch: err=%v got=%q", rerr, string(got))
		}
		pb, _ := os.ReadFile(filepath.Join(e.userAgents, "com.noa.test.starter.plist"))
		if meta := probe.ReadPlistMeta(pb); len(meta.AssociatedBundleIdentifiers) != 1 || meta.AssociatedBundleIdentifiers[0] != "com.noa.minihost" {
			t.Fatalf("bad AssociatedBundleIdentifiers: %v", meta.AssociatedBundleIdentifiers)
		}
	})
	// covers: J13b
	t.Run("TC-JOB-06 active job busy refused", func(t *testing.T) {
		e := newEnv(t)
		e.lcOut = "PID\tStatus\tLabel\n4321\t0\tcom.noa.test.busy\n"
		p := &planner.Plan{PlanID: "plan-busy", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "restart_job", Subject: "com.noa.test.busy", Privilege: "user", RollbackKind: "user-backup"}}}
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeActiveCIJob {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: J1d
	t.Run("TC-JOB-07 duplicate job refused", func(t *testing.T) {
		e := newEnv(t)
		e.dupRC = 1
		e.dupOut = "DUPLICATE a.plist b.plist\n"
		p := &planner.Plan{PlanID: "plan-dupjob", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"}}}
		res, code, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeDuplicateJob {
			t.Fatalf("got code=%d res=%+v", code, res)
		}
	})
	// covers: J15a
	t.Run("TC-JOB-10 retire idle user job", func(t *testing.T) {
		e := newEnv(t)
		plist := filepath.Join(e.userAgents, "com.noa.test.direct.plist")
		_ = os.WriteFile(plist, []byte(`<plist><dict><key>Label</key><string>com.noa.test.direct</string></dict></plist>`), 0o644)
		p := &planner.Plan{PlanID: "plan-ret", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "retire_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"}}}
		res, code, err := Apply(context.Background(), e.cfg, e.opts(p, false))
		if err != nil || code != 0 || res.FinalState != tx.StateCommitted {
			t.Fatalf("code=%d err=%v res=%+v", code, err, res)
		}
		if _, err := os.Lstat(plist); !os.IsNotExist(err) {
			t.Fatalf("expected retired plist removed")
		}
	})
}

func TestRollback_KilledTx_Caddy_Sudoers_AckReset_TC_APPLY_13_VERB_08(t *testing.T) {
	// covers: A2a
	t.Run("TC-APPLY-13 TC-VERB-08 killed tx blocks apply then rolls back", func(t *testing.T) {
		e := newEnv(t)
		plist := filepath.Join(e.userAgents, "com.noa.test.direct.plist")
		_ = os.WriteFile(plist, []byte("new-plist"), 0o644)
		bk, err := e.store.BackupUserFile("plan-killed", plist, e.fr)
		if err != nil {
			t.Fatal(err)
		}
		// Overwrite backup with original content so restore proves reversal.
		_ = os.WriteFile(filepath.Join(e.store.BackupDir("plan-killed"), bk.BackupRel), []byte("orig-plist"), 0o600)
		_ = e.store.SaveJournal(&tx.Journal{
			PlanID: "plan-killed", Verb: "apply", Host: "noa-mini", State: tx.StateApplying,
			Steps: []tx.StepRecord{
				{ID: "s1", Target: "jobs", Action: "update_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup", Status: tx.StepApplied, Backups: []tx.BackupEntry{bk}, Domain: "gui/501"},
				{ID: "s2", Target: "jobs", Action: "stage_job", Subject: "x", Privilege: "estate-root", EstateRootVerb: "install", RootSlot: "watchkeeper-hosts", RollbackKind: "estate-root-slot", Status: tx.StepInProgress},
			},
		})
		_ = os.WriteFile(e.store.LockPath(), []byte(`{"pid":777,"plan_id":"plan-killed","verb":"apply","started_at":"2026-12-21T00:00:00Z"}`), 0o600)

		p := &planner.Plan{PlanID: "plan-next", Host: "noa-mini", Target: "jobs",
			Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"}}}
		ares, acode, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if acode != 3 || ares.ErrorCode == nil || *ares.ErrorCode != tx.CodeUnfinishedTxExists {
			t.Fatalf("new apply must refuse unfinished tx: code=%d res=%+v", acode, ares)
		}

		// Dry-run rollback touches nothing.
		dres, dcode, derr := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-killed", DryRun: true, UID: "501"})
		if derr != nil || dcode != 0 || len(dres.Reverted) != 2 || len(e.fr.EstateRootCalls) != 0 {
			t.Fatalf("dry-run rollback failed: code=%d err=%v res=%+v", dcode, derr, dres)
		}

		rres, rcode, rerr := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-killed", ExpectedPlanID: "plan-killed", DryRun: false, UID: "501"})
		if rerr != nil || rcode != 0 || rres.FinalState != tx.StateRolledBack || len(rres.Reverted) != 2 {
			t.Fatalf("rollback failed: code=%d err=%v res=%+v", rcode, rerr, rres)
		}
		got, _ := os.ReadFile(plist)
		if string(got) != "orig-plist" {
			t.Fatalf("restored plist=%q want=orig-plist", string(got))
		}
		if held, herr := e.store.IsLockHeld(); herr != nil || held {
			t.Fatalf("rollback must release flock: held=%v err=%v", held, herr)
		}
	})

	t.Run("committed caddy downgrade refused exit 5", func(t *testing.T) {
		e := newEnv(t)
		_ = e.store.SaveJournal(&tx.Journal{
			PlanID: "plan-caddy", Verb: "apply", Host: "noa-mini", State: tx.StateCommitted,
			Steps: []tx.StepRecord{{ID: "s1", Target: "jobs", Action: "update_job", Subject: "com.noa.host.caddy", Privilege: "estate-root", EstateRootVerb: "caddy-wall", RootSlot: "caddy-wall", RollbackKind: "caddy-wall-self", Status: tx.StepApplied}},
		})
		res, code, _ := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-caddy", ExpectedPlanID: "plan-caddy", DryRun: false, UID: "501"})
		if code != 5 || res.HumanGate == nil || res.ErrorCode == nil || *res.ErrorCode != tx.CodeHumanGateRequired {
			t.Fatalf("expected exit 5 human_gate for committed caddy, got code=%d res=%+v", code, res)
		}
	})

	t.Run("sudoers refused exit 5 on apply and rollback", func(t *testing.T) {
		e := newEnv(t)
		p := &planner.Plan{PlanID: "plan-sudoers", Host: "noa-mini", Target: "rootwall",
			Steps: []planner.PlanStep{{ID: "s1", Target: "rootwall", Action: "install_sudoers", Subject: "/etc/sudoers.d/estate-root", Privilege: "human_gate", RootSlot: "estate-root-sudoers", RollbackKind: "none"}}}
		ares, acode, _ := Apply(context.Background(), e.cfg, e.opts(p, false))
		if acode != 5 || ares.HumanGate == nil {
			t.Fatalf("apply sudoers want exit 5, got code=%d res=%+v", acode, ares)
		}
		_ = e.store.SaveJournal(&tx.Journal{
			PlanID: "plan-sudoers-rb", Verb: "apply", Host: "noa-mini", State: tx.StatePartialFailed,
			Steps: []tx.StepRecord{{ID: "s1", Target: "rootwall", Action: "install_sudoers", Subject: "/etc/sudoers.d/estate-root", Privilege: "human_gate", RootSlot: "estate-root-sudoers", RollbackKind: "none", Status: tx.StepApplied}},
		})
		rres, rcode, _ := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-sudoers-rb", ExpectedPlanID: "plan-sudoers-rb", DryRun: false, UID: "501"})
		if rcode != 5 || rres.HumanGate == nil {
			t.Fatalf("rollback sudoers want exit 5, got code=%d res=%+v", rcode, rres)
		}
	})

	// covers: A22
	t.Run("ack-reset archives partial_failed", func(t *testing.T) {
		e := newEnv(t)
		_ = e.store.SaveJournal(&tx.Journal{PlanID: "plan-ack", Verb: "apply", Host: "noa-mini", State: tx.StatePartialFailed})
		res, code, err := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-ack", ExpectedPlanID: "plan-ack", AckReset: true})
		if err != nil || code != 0 || res.FinalState != tx.StateIdle {
			t.Fatalf("ack-reset failed: code=%d err=%v res=%+v", code, err, res)
		}
		loaded, _ := e.store.LoadJournal("plan-ack")
		if loaded.ArchivedAt == "" || loaded.State != tx.StateIdle {
			t.Fatalf("expected archived idle journal, got %+v", loaded)
		}
	})

	// covers: L2
	t.Run("rollback refuses live flock apply.lock", func(t *testing.T) {
		e := newEnv(t)
		_ = e.store.SaveJournal(&tx.Journal{PlanID: "plan-live", Verb: "apply", Host: "noa-mini", State: tx.StatePartialFailed})
		defer mustLock(t, e.store, "run-live", "plan-live").Release()
		res, code, _ := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-live", ExpectedPlanID: "plan-live", DryRun: false, UID: "501"})
		if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeApplyLockHeld {
			t.Fatalf("expected exit 3 apply_lock_held, got code=%d res=%+v", code, res)
		}
	})
}

func TestRollbackDryRunPopulatesStepNames(t *testing.T) {
	e := newEnv(t)
	_ = e.store.SaveJournal(&tx.Journal{
		PlanID: "plan-rb-names", Verb: "apply", Host: "noa-mini", State: tx.StatePartialFailed,
		Steps: []tx.StepRecord{
			{ID: "s1", Target: "jobs", Action: "restart_job", Subject: "com.noa.models", Privilege: "user", RollbackKind: "user-backup", Status: tx.StepApplied},
			{ID: "s2", Target: "jobs", Action: "stage_job", Subject: "so.console.watchkeeper", Privilege: "estate-root", RollbackKind: "estate-root-slot", Status: tx.StepApplied},
		},
	})
	res, code, err := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-rb-names", DryRun: true, UID: "501"})
	if err != nil || code != 0 {
		t.Fatalf("dry-run rollback failed: code=%d err=%v", code, err)
	}
	if len(res.Reverted) != 2 || res.Reverted[0] != "s2" || res.Reverted[1] != "s1" {
		t.Fatalf("unexpected reverted ids: %v", res.Reverted)
	}
	if len(res.Steps) != 2 || res.Steps[0].ID != "s2" || res.Steps[0].Action != "stage_job" || res.Steps[0].Subject != "so.console.watchkeeper" || res.Steps[0].RollbackKind != "estate-root-slot" {
		t.Fatalf("unexpected step[0]: %+v", res.Steps)
	}
	if res.Steps[1].ID != "s1" || res.Steps[1].Action != "restart_job" || res.Steps[1].Subject != "com.noa.models" {
		t.Fatalf("unexpected step[1]: %+v", res.Steps[1])
	}
}

func TestRollback_KilledRestoreNoneSteps(t *testing.T) {
	t.Run("killed restore with only none steps", func(t *testing.T) {
		e := newEnv(t)
		_ = e.store.SaveJournal(&tx.Journal{
			RunID: "restore-run-1", PlanID: "restore-plan-1", Verb: "restore", Host: "noa-mini", State: tx.StateApplying,
			Steps: []tx.StepRecord{
				{ID: "pkg-brew-bundle", Target: "restore/packages", Action: "restore_step", Subject: "brew bundle", Privilege: "user", RollbackKind: "none", Status: tx.StepInProgress},
			},
		})
		code, detail := e.store.CheckLockAndTx()
		wantCmd := "minihost rollback restore-run-1 --apply --plan-id restore-plan-1"
		if code != tx.CodeUnfinishedTxExists || !strings.Contains(detail, wantCmd) {
			t.Fatalf("CheckLockAndTx got code=%q detail=%q, want %q", code, detail, wantCmd)
		}
		res, rcode, err := Rollback(context.Background(), RollbackOptions{
			Runner: e.fr, Store: e.store, PlanID: "restore-run-1", ExpectedPlanID: "restore-plan-1", DryRun: false, UID: "501",
		})
		if err != nil || rcode != 0 || res.FinalState != tx.StateRolledBack {
			t.Fatalf("rollback failed: code=%d err=%v res=%+v", rcode, err, res)
		}
		if len(res.Reverted) != 0 || len(res.NotReverted) != 1 || res.NotReverted[0] != "pkg-brew-bundle" {
			t.Fatalf("got reverted=%v not_reverted=%v, want [] and [pkg-brew-bundle]", res.Reverted, res.NotReverted)
		}
		if c, d := e.store.CheckLockAndTx(); c != "" {
			t.Fatalf("journal not cleared after rollback: %s %s", c, d)
		}
	})

	t.Run("mixed user-backup and none steps", func(t *testing.T) {
		e := newEnv(t)
		plist := filepath.Join(e.userAgents, "com.noa.test.direct.plist")
		_ = os.WriteFile(plist, []byte("new-plist"), 0o644)
		bk, err := e.store.BackupUserFile("run-mixed", plist, e.fr)
		if err != nil {
			t.Fatal(err)
		}
		_ = e.store.SaveJournal(&tx.Journal{
			RunID: "run-mixed", PlanID: "plan-mixed", Verb: "apply", Host: "noa-mini", State: tx.StatePartialFailed,
			Steps: []tx.StepRecord{
				{ID: "s1", Target: "jobs", Action: "update_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup", Status: tx.StepApplied, Backups: []tx.BackupEntry{bk}, Domain: "gui/501"},
				{ID: "s2", Target: "restore/packages", Action: "restore_step", Subject: "brew bundle", Privilege: "user", RollbackKind: "none", Status: tx.StepApplied},
			},
		})
		res, rcode, rerr := Rollback(context.Background(), RollbackOptions{
			Runner: e.fr, Store: e.store, PlanID: "run-mixed", ExpectedPlanID: "plan-mixed", DryRun: false, UID: "501",
		})
		if rerr != nil || rcode != 0 || res.FinalState != tx.StateRolledBack {
			t.Fatalf("mixed rollback failed: code=%d err=%v res=%+v", rcode, rerr, res)
		}
		if len(res.Reverted) != 1 || res.Reverted[0] != "s1" || len(res.NotReverted) != 1 || res.NotReverted[0] != "s2" {
			t.Fatalf("got reverted=%v not_reverted=%v, want [s1] and [s2]", res.Reverted, res.NotReverted)
		}
	})
}

func TestApplyRollback_NamesNotRevertedSteps(t *testing.T) {
	e := newEnv(t)
	plist := filepath.Join(e.userAgents, "com.noa.test.direct.plist")
	_ = os.WriteFile(plist, []byte("old-plist"), 0o644)
	plan := &planner.Plan{
		PlanID: "plan-not-rev", Host: "noa-mini", Target: "all",
		Steps: []planner.PlanStep{
			{ID: "s1", Target: "packages", Action: "install_formula", Subject: "jq", Privilege: "user", RollbackKind: "none"},
			{ID: "s2", Target: "jobs", Action: "update_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"},
		},
	}
	opts := e.opts(plan, false)
	opts.StepHook = func(_ context.Context, step planner.PlanStep) error {
		if step.ID == "s2" {
			return errors.New("s2 failed")
		}
		return nil
	}
	res, code, err := Apply(context.Background(), e.cfg, opts)
	if err != nil || code != 4 || res.FinalState != tx.StateRolledBack {
		t.Fatalf("apply rollback got code=%d err=%v res=%+v", code, err, res)
	}
	if len(res.NotReverted) != 1 || res.NotReverted[0] != "s1" {
		t.Fatalf("got not_reverted=%v, want [s1]", res.NotReverted)
	}
	for _, id := range res.Reverted {
		if id == "s1" {
			t.Fatalf("none step s1 listed in reverted=%v", res.Reverted)
		}
	}
}

func TestApplyAndRollback_PlanIDCheck(t *testing.T) {
	e := newEnv(t)
	plan := &planner.Plan{PlanID: "plan-confirm", Host: "noa-mini", Target: "jobs", Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "stage_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup"}}}
	noID := e.opts(plan, false)
	noID.ExpectedPlanID = ""
	if res, code, err := Apply(context.Background(), e.cfg, noID); err != nil || code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodePlanIDRequired || len(res.Steps) != 1 || !strings.Contains(res.Error, "minihost apply --apply --plan-id plan-confirm") || len(e.fr.MutateCalls) != 0 {
		t.Fatalf("missing plan-id: code=%d err=%v res=%+v mut=%v", code, err, res, e.fr.MutateCalls)
	}
	wrong := e.opts(plan, false)
	wrong.ExpectedPlanID = "plan-stale"
	if res, code, err := Apply(context.Background(), e.cfg, wrong); err != nil || code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodePlanIDMismatch || len(e.fr.MutateCalls) != 0 {
		t.Fatalf("wrong plan-id: code=%d err=%v res=%+v mut=%v", code, err, res, e.fr.MutateCalls)
	}
	_ = e.store.SaveJournal(&tx.Journal{PlanID: "plan-rb-check", Verb: "apply", Host: "noa-mini", State: tx.StatePartialFailed, Steps: []tx.StepRecord{{ID: "s1", Target: "jobs", Action: "restart_job", Subject: "com.noa.test.direct", Privilege: "user", RollbackKind: "user-backup", Status: tx.StepApplied}}})
	_ = os.MkdirAll(e.store.StateDir, 0o700)
	_ = os.WriteFile(e.store.LockPath(), []byte(`{"pid":777,"plan_id":"plan-rb-check","verb":"apply","started_at":"2026-12-21T00:00:00Z"}`), 0o600)
	if r1, c1, e1 := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, Latest: true, UID: "501"}); e1 != nil || c1 != 3 || r1.ErrorCode == nil || *r1.ErrorCode != tx.CodePlanIDRequired || !strings.Contains(r1.Error, "minihost rollback --latest --apply --plan-id plan-rb-check") {
		t.Fatalf("rollback missing plan-id: code=%d err=%v res=%+v", c1, e1, r1)
	}
	if r2, c2, e2 := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-rb-check", ExpectedPlanID: "plan-other", UID: "501"}); e2 != nil || c2 != 3 || r2.ErrorCode == nil || *r2.ErrorCode != tx.CodePlanIDMismatch {
		t.Fatalf("rollback wrong plan-id: code=%d err=%v res=%+v", c2, e2, r2)
	}
	if held, herr := e.store.IsLockHeld(); herr != nil || held {
		t.Fatalf("refused rollback must leave flock free, held=%v err=%v", held, herr)
	}
}

func mustLock(t *testing.T, st *tx.Store, runID, planID string) *tx.Lock {
	t.Helper()
	l, err := st.AcquireLock(runID, planID, "apply")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func setupSingleJob(t *testing.T) (*envFixture, *planner.Plan, ApplyOptions) {
	t.Helper()
	e := newEnv(t)
	onlyJob(e, "com.noa.test.direct")
	p := buildJobsPlan(t, e)
	o := e.opts(nil, false)
	o.Target, o.ExpectedPlanID = "jobs", p.PlanID
	return e, p, o
}

func TestRollback_CommittedRefusedDryRunAndApply(t *testing.T) {
	e, _, o := setupSingleJob(t)
	if res, code, err := Apply(context.Background(), e.cfg, o); err != nil || code != 0 || res.FinalState != tx.StateCommitted {
		t.Fatalf("apply: code=%d err=%v res=%+v", code, err, res)
	}
	rb := RollbackOptions{Runner: e.fr, Store: e.store, Latest: true, DryRun: true, UID: "501", Home: e.home}
	d, c, _ := Rollback(context.Background(), rb)
	if c != 3 || d.ErrorCode == nil || *d.ErrorCode != tx.CodeTxAlreadyCommitted || len(d.Reverted) != 0 {
		t.Fatalf("dry-run: code=%d res=%+v", c, d)
	}
	rb.DryRun, rb.ExpectedPlanID = false, d.PlanID
	if r, c2, _ := Rollback(context.Background(), rb); c2 != 3 || r.ErrorCode == nil || *r.ErrorCode != tx.CodeTxAlreadyCommitted || len(r.Reverted) != 0 {
		t.Fatalf("apply: code=%d res=%+v", c2, r)
	}
	if held, _ := e.store.IsLockHeld(); held {
		t.Fatalf("flock held after refused committed rollback")
	}
	_ = os.Remove(filepath.Join(e.userAgents, "com.noa.test.direct.plist"))
	o.ExpectedPlanID = buildJobsPlan(t, e).PlanID
	if a, c3, _ := Apply(context.Background(), e.cfg, o); c3 != 0 || a.FinalState != tx.StateCommitted {
		t.Fatalf("next apply: code=%d res=%+v", c3, a)
	}
}

func TestApply_RetrySamePlanIDDiesBeforeJournalAndPreservesHistory(t *testing.T) {
	e, p, o := setupSingleJob(t)
	o.StepHook = func(context.Context, planner.PlanStep) error { return errors.New("boom") }
	r1, c1, _ := Apply(context.Background(), e.cfg, o)
	if c1 != 4 || r1.FinalState != tx.StateRolledBack || r1.RunID == "" {
		t.Fatalf("run 1: code=%d res=%+v", c1, r1)
	}
	p2 := buildJobsPlan(t, e)
	if p2.PlanID != p.PlanID {
		t.Fatalf("expected same plan id on retry")
	}
	mustLock(t, e.store, e.store.NewRunID("apply"), p2.PlanID).Release() // death before journal
	o.StepHook, o.ExpectedPlanID = nil, p2.PlanID
	r3, c3, _ := Apply(context.Background(), e.cfg, o)
	if c3 != 0 || r3.FinalState != tx.StateCommitted || r3.RunID == r1.RunID {
		t.Fatalf("run 3: code=%d r1=%s r3=%+v", c3, r1.RunID, r3)
	}
	for _, id := range []string{r1.RunID, r3.RunID} {
		if _, err := os.Stat(e.store.JournalPath(id)); err != nil {
			t.Fatalf("journal %s missing: %v", id, err)
		}
	}
}

func TestRollback_DeviceLockAndOpenJournal(t *testing.T) {
	e, _, o := setupSingleJob(t)
	_ = e.store.SaveJournal(&tx.Journal{PlanID: "plan-old", Verb: "apply", State: tx.StateCommitted})
	h, err := (&device.LocalTxManager{StateDir: e.store.StateDir}).Acquire("device-add-1", "device add", "lab")
	if err != nil {
		t.Fatal(err)
	}
	_ = h.SetStatus("applying", "")
	if r, c, _ := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-old", ExpectedPlanID: "plan-old", AckReset: true, UID: "501", Home: e.home}); c != 3 || r.ErrorCode == nil || *r.ErrorCode != tx.CodeApplyLockHeld {
		t.Fatalf("rollback over live device lock: code=%d res=%+v", c, r)
	}
	if a, c, _ := Apply(context.Background(), e.cfg, o); c != 3 || a.ErrorCode == nil || *a.ErrorCode != tx.CodeApplyLockHeld {
		t.Fatalf("apply over live device lock: code=%d res=%+v", c, a)
	}
	_ = h.RecordStep("write_ssh", "applied", "")
	_ = h.Release()
	if a, c, _ := Apply(context.Background(), e.cfg, o); c != 3 || a.ErrorCode == nil || *a.ErrorCode != tx.CodeUnfinishedTxExists {
		t.Fatalf("open device journal must block apply: code=%d res=%+v", c, a)
	}
	rb := RollbackOptions{Runner: e.fr, Store: e.store, Latest: true, ExpectedPlanID: "device-add-1", UID: "501", Home: e.home}
	if r, c, _ := Rollback(context.Background(), rb); c != 3 || r.ErrorCode == nil || *r.ErrorCode != tx.CodeUnfinishedTxExists || !strings.Contains(r.Error, "--ack-reset") {
		t.Fatalf("plain device rollback: code=%d res=%+v", c, r)
	}
	if held, _ := e.store.IsLockHeld(); held {
		t.Fatalf("flock held after refused device rollback")
	}
	rb.AckReset = true
	if r, c, _ := Rollback(context.Background(), rb); c != 0 || r.FinalState != tx.StateIdle {
		t.Fatalf("ack-reset device journal: code=%d res=%+v", c, r)
	}
}

func onlyJob(e *envFixture, label string) {
	for _, j := range e.cfg.Jobs {
		if j.Label == label {
			e.cfg.Jobs = []config.JobSpec{j}
			return
		}
	}
}

func buildJobsPlan(t *testing.T, e *envFixture) *planner.Plan {
	t.Helper()
	p, c, err := planner.BuildPlan(context.Background(), e.cfg, planner.Options{Runner: e.fr, RepoRoot: e.repo, Home: e.home, UserAgentsDir: e.userAgents, RootDaemonDir: e.rootDir, Target: "jobs"})
	if err != nil {
		t.Fatalf("plan c=%d err=%v", c, err)
	}
	return p
}

func TestApply_SourceSwappedOrUnreadableAfterPlanCheck(t *testing.T) {
	// Swapped plist source fails step and never writes unconfirmed bytes.
	e := newEnv(t)
	onlyJob(e, "com.noa.test.direct")
	src := filepath.Join(e.repo, "tools/test/com.noa.test.direct.plist")
	p := buildJobsPlan(t, e)
	old := e.fr.OnRun
	e.fr.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if strings.Contains(n, "duplicate-jobs") {
			b, _ := os.ReadFile(src)
			_ = os.WriteFile(src, []byte(strings.Replace(string(b), "/opt/homebrew/bin/foo", "/tmp/UNCONFIRMED", 1)), 0o644)
		}
		return old(n, a)
	}
	o := e.opts(nil, false)
	o.Target, o.ExpectedPlanID = "jobs", p.PlanID
	res, code, err := Apply(context.Background(), e.cfg, o)
	live, _ := os.ReadFile(filepath.Join(e.userAgents, "com.noa.test.direct.plist"))
	if err != nil || code != 4 || res.FinalState != tx.StateRolledBack || strings.Contains(string(live), "UNCONFIRMED") {
		t.Fatalf("swapped source: code=%d err=%v state=%s live=%q", code, err, res.FinalState, live)
	}
	// Unreadable plist source fails step instead of ignoring the error.
	e2 := newEnv(t)
	onlyJob(e2, "com.noa.test.direct")
	p2 := buildJobsPlan(t, e2)
	src2 := filepath.Join(e2.repo, "tools/test/com.noa.test.direct.plist")
	old2 := e2.fr.OnRun
	e2.fr.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if strings.Contains(n, "duplicate-jobs") {
			_ = os.Rename(src2, src2+".gone")
		}
		return old2(n, a)
	}
	o2 := e2.opts(nil, false)
	o2.Target, o2.ExpectedPlanID = "jobs", p2.PlanID
	if r2, c2, err2 := Apply(context.Background(), e2.cfg, o2); err2 != nil || c2 != 4 || r2.FinalState != tx.StateRolledBack {
		t.Fatalf("unreadable source: code=%d err=%v state=%s", c2, err2, r2.FinalState)
	}
	// Swapped starter binary fails before writing starter destination.
	e3 := newEnv(t)
	onlyJob(e3, "com.noa.test.starter")
	p3 := buildJobsPlan(t, e3)
	old3 := e3.fr.OnRun
	e3.fr.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if strings.Contains(n, "duplicate-jobs") {
			_ = os.WriteFile(e3.cfg.App.StarterPath, []byte("\xcf\xfa\xed\xfe-SWAPPED"), 0o755)
		}
		return old3(n, a)
	}
	o3 := e3.opts(nil, false)
	o3.Target, o3.ExpectedPlanID = "jobs", p3.PlanID
	if r3, c3, err3 := Apply(context.Background(), e3.cfg, o3); err3 != nil || c3 != 4 || r3.FinalState != tx.StateRolledBack {
		t.Fatalf("swapped starter: code=%d err=%v state=%s", c3, err3, r3.FinalState)
	}
	if _, serr := os.Stat(filepath.Join(e3.home, ".local/libexec/jobs/com.noa.test.starter")); !os.IsNotExist(serr) {
		t.Fatalf("swapped starter must not be written")
	}
}

func TestApply_StarterUpdateRollbackRestoresOriginalPlist(t *testing.T) {
	e := newEnv(t)
	onlyJob(e, "com.noa.test.starter")
	e.lcOut = "PID\tStatus\tLabel\n123\t0\tcom.noa.test.starter\n"
	live := filepath.Join(e.userAgents, "com.noa.test.starter.plist")
	_ = os.WriteFile(live, []byte(`<plist version="1.0"><dict><key>Label</key><string>com.noa.test.starter</string><key>ProgramArguments</key><array><string>/ORIGINAL/prog</string></array></dict></plist>`), 0o644)
	p := buildJobsPlan(t, e)
	o := e.opts(nil, false)
	o.Target, o.ExpectedPlanID = "jobs", p.PlanID
	o.VerifyHook = func(context.Context, *tx.Journal) error { return errors.New("verify failed") }
	r, c, err := Apply(context.Background(), e.cfg, o)
	b, _ := os.ReadFile(live)
	if err != nil || c != 4 || r.FinalState != tx.StateRolledBack || !strings.Contains(string(b), "/ORIGINAL/prog") {
		t.Fatalf("action=%s code=%d err=%v state=%s live=%q", p.Steps[0].Action, c, err, r.FinalState, b)
	}
}

// covers: A3
func TestApply_PreflightFailEstateRootDenied_A3(t *testing.T) {
	e := newEnv(t)
	e.erVerifyRC = 1
	p := &planner.Plan{PlanID: "plan-a3", Host: "noa-mini", Target: "jobs", Steps: []planner.PlanStep{{ID: "s1", Target: "jobs", Action: "restart_job", Subject: "so.console.assistant", Privilege: "estate-root", EstateRootVerb: "job", RollbackKind: "job-inverse"}}}
	res, code, err := Apply(context.Background(), e.cfg, e.opts(p, false))
	if err != nil || code != 3 || res.FinalState != tx.StatePlanned || res.ErrorCode == nil || *res.ErrorCode != tx.CodeEstateRootDenied {
		t.Fatalf("A3 got code=%d err=%v res=%+v", code, err, res)
	}
	if held, lerr := e.store.IsLockHeld(); lerr != nil || held {
		t.Fatalf("A3 must release apply.lock flock: held=%v err=%v", held, lerr)
	}
	if js, _ := e.store.ListJournals(); len(js) != 0 {
		t.Fatalf("A3 must not write journal, got %d", len(js))
	}
	if len(e.fr.EstateRootCalls) != 1 || e.fr.EstateRootCalls[0] != "verify" {
		t.Fatalf("A3 expected only verify call, got %v", e.fr.EstateRootCalls)
	}
}

func TestApply_LockHeldInsideStep(t *testing.T) {
	e, _, o := setupSingleJob(t)
	checked := false
	o.StepHook = func(context.Context, planner.PlanStep) error {
		runtime.GC()
		runtime.GC()
		held, err := e.store.IsLockHeld()
		unfin, uerr := e.store.UnfinishedJournals()
		if err != nil || !held || uerr != nil || len(unfin) != 1 {
			t.Fatalf("inside step: held=%v err=%v unfin=%d uerr=%v", held, err, len(unfin), uerr)
		}
		checked = true
		return nil
	}
	res, code, err := Apply(context.Background(), e.cfg, o)
	if err != nil || code != 0 || res.FinalState != tx.StateCommitted || !checked {
		t.Fatalf("apply: code=%d err=%v checked=%v res=%+v", code, err, checked, res)
	}
	if held, err := e.store.IsLockHeld(); err != nil || held {
		t.Fatalf("lock still held after apply: held=%v err=%v", held, err)
	}
}

func TestApply_CorruptJournalBlocks(t *testing.T) {
	e, _, o := setupSingleJob(t)
	badPath := e.store.JournalPath("bad")
	_ = os.MkdirAll(e.store.TxDir(), 0o700)
	_ = os.WriteFile(badPath, []byte(`{"plan_id":"p","state":"app`), 0o600)
	res, code, _ := Apply(context.Background(), e.cfg, o)
	if code != 3 || res.ErrorCode == nil || *res.ErrorCode != tx.CodeUnfinishedTxExists || !strings.Contains(res.Error, badPath) || !strings.Contains(res.Error, "mv "+badPath+" "+badPath+".corrupt") {
		t.Fatalf("corrupt journal: code=%d res=%+v", code, res)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("apply mutated over corrupt journal: %v", res.Applied)
	}
}
