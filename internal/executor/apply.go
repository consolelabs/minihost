// Package executor runs guarded host convergence (apply) and transaction
// recovery (rollback) using internal/tx and internal/starter.
package executor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/starter"
	"github.com/consolelabs/minihost/internal/tx"
)

// ApplyOptions configures one minihost apply run. DryRun defaults to true at the CLI.
type ApplyOptions struct {
	Runner        tx.Runner
	Store         *tx.Store
	ConfigPath    string
	RepoRoot      string
	Home          string
	UserAgentsDir string
	RootDaemonDir string
	BrewLockDir   string
	Target        string
	DryRun        bool
	Now           time.Time
	PlanOverride  *planner.Plan
	VerifyHook    func(ctx context.Context, j *tx.Journal) error
	StepHook      func(ctx context.Context, step planner.PlanStep) error
	UID           string

	ExpectedPlanID     string
	SkipPlanIDCheck    bool
	ExplicitConfigPath string
}

// ApplyResult is the JSON contract emitted by minihost apply.
type ApplyResult struct {
	SchemaVersion int                `json:"schema_version"`
	RunID         string             `json:"run_id,omitempty"`
	PlanID        string             `json:"plan_id"`
	Host          string             `json:"host"`
	Target        string             `json:"target"`
	DryRun        bool               `json:"dry_run"`
	FinalState    tx.State           `json:"final_state"`
	Steps         []planner.PlanStep `json:"steps"`
	Applied       []string           `json:"applied"`
	Reverted      []string           `json:"reverted"`
	NotReverted   []string           `json:"not_reverted,omitempty"`
	HumanGate     *tx.HumanGate      `json:"human_gate"`
	ErrorCode     *string            `json:"error_code"`
	Error         string             `json:"error,omitempty"`
	// Plan is the plan behind a dry run, so that nobody has to run `minihost plan` for it too.
	Plan *planner.Plan `json:"plan,omitempty"`
}

func strPtr(s string) *string { return &s }

func applyErr(res *ApplyResult, code int, errCode, msg string) (*ApplyResult, int, error) {
	res.ErrorCode = strPtr(errCode)
	res.Error = msg
	return res, code, nil
}

func applyConfirmCmd(target, explicitCfg, planID string) string {
	parts := []string{"minihost", "apply", "--apply", "--plan-id", planID}
	if target != "" && target != "all" {
		parts = append(parts, "--target", target)
	}
	if explicitCfg != "" {
		parts = append(parts, "--config", explicitCfg)
	}
	return strings.Join(parts, " ")
}

// Apply computes (or uses PlanOverride) a plan, enforces sm-apply and sm-job
// preflight guards, acquires apply.lock, journals every step, executes via
// user operations or estate-root only, verifies, and rolls back on failure.
func Apply(ctx context.Context, cfg *config.Config, opts ApplyOptions) (*ApplyResult, int, error) {
	r := opts.Runner
	if r == nil {
		r = &tx.OSRunner{EstateRootBin: cfg.RootWall.EstateRootBin}
	}
	store := opts.Store
	if store == nil {
		store = tx.NewStore(opts.Home)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	uid := probe.DefStr(opts.UID, strconv.Itoa(os.Getuid()))
	repo := probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot)
	userDir := probe.DefStr(opts.UserAgentsDir, filepath.Join(opts.Home, "Library", "LaunchAgents"))
	rootDir := probe.DefStr(opts.RootDaemonDir, "/Library/LaunchDaemons")
	brewLocks := probe.DefStr(opts.BrewLockDir, "/opt/homebrew/var/homebrew/locks")
	tgt := probe.DefStr(opts.Target, "all")

	res := &ApplyResult{
		SchemaVersion: 1,
		Host:          cfg.Host.Name,
		Target:        tgt,
		DryRun:        opts.DryRun,
		FinalState:    tx.StateIdle,
		Steps:         []planner.PlanStep{},
		Applied:       []string{},
		Reverted:      []string{},
	}

	// Dry-run checks flock/journals read-only; apply locks first, then builds and runs the same plan.
	var lock *tx.Lock
	if opts.DryRun {
		if code, detail := store.CheckLockAndTx(); code != "" {
			return applyErr(res, 3, code, detail)
		}
	} else {
		res.RunID = store.NewRunID("apply")
		var lerr error
		lock, lerr = store.AcquireLock(res.RunID, opts.ExpectedPlanID, "apply")
		if lerr != nil {
			return applyErr(res, 3, tx.CodeApplyLockHeld, lerr.Error())
		}
		defer func() { _ = lock.Release() }()
		if code, detail := store.CheckUnfinishedTx(); code != "" {
			return applyErr(res, 3, code, detail)
		}
	}

	plan := opts.PlanOverride
	if plan == nil {
		var code int
		var err error
		plan, code, err = planner.BuildPlan(ctx, cfg, planner.Options{
			Runner: r, ConfigPath: opts.ConfigPath, RepoRoot: repo, Home: opts.Home,
			UserAgentsDir: userDir, RootDaemonDir: rootDir, Target: tgt, Now: now,
		})
		if err != nil {
			return res, 2, err
		}
		if opts.DryRun {
			res.Plan = plan
		}
		if code == 2 {
			return applyErr(res, 2, "plan_error", strings.Join(plan.Errors, "; "))
		}
	}
	res.PlanID = plan.PlanID
	res.Steps = plan.Steps

	// A2c: duplicate root slot refusal.
	if plan.DuplicateRootSlot || hasDuplicateRootSlot(plan.Steps) {
		res.FinalState = tx.StatePlanned
		return applyErr(res, 3, tx.CodeDuplicateRootSlot, "plan targets the same estate-root slot more than once")
	}
	// Require confirmed content-based plan id before mutating.
	if !opts.DryRun && !opts.SkipPlanIDCheck {
		cmd := applyConfirmCmd(tgt, opts.ExplicitConfigPath, plan.PlanID)
		if opts.ExpectedPlanID == "" {
			if !plan.DiffEmpty && len(plan.Steps) > 0 {
				res.FinalState = tx.StatePlanned
				return applyErr(res, 3, tx.CodePlanIDRequired, "refused: --plan-id is required; review the plan and run: "+cmd)
			}
		} else if opts.ExpectedPlanID != plan.PlanID {
			if !plan.DiffEmpty && len(plan.Steps) > 0 {
				res.FinalState = tx.StatePlanned
			}
			return applyErr(res, 3, tx.CodePlanIDMismatch, fmt.Sprintf("rebuilt plan %s differs from --plan-id %s; nothing ran (review and run: %s)", plan.PlanID, opts.ExpectedPlanID, cmd))
		}
	}
	// A1a: empty diff stays idle with zero lock or journal writes.
	if plan.DiffEmpty || len(plan.Steps) == 0 {
		return res, 0, nil
	}
	res.FinalState = tx.StatePlanned

	jobsByLabel := map[string]config.JobSpec{}
	for _, j := range cfg.Jobs {
		jobsByLabel[j.Label] = j
		if o := jobnames.Other(j.Label); o != "" {
			jobsByLabel[o] = j
		}
	}

	// A2b / J1a / I1: classify root boundary and sudoers human gates before probing.
	var gate *tx.HumanGate
	needsEstateRoot := false
	needsJobs := false
	needsStarter := false
	needsRootWall := false
	needsScripts := []string{"disk_links", "tailnet"}
	for _, s := range plan.Steps {
		if s.Privilege == "sudo" {
			return applyErr(res, 3, tx.CodeEstateRootMissingVerb, fmt.Sprintf("step %s (%s) requires raw sudo, which is forbidden", s.ID, s.Subject))
		}
		if isSudoersStep(s) {
			if gate == nil {
				gate = &tx.HumanGate{
					Code:    tx.CodeHumanGateRequired,
					Reason:  fmt.Sprintf("sudoers step %s (%s) is never modified by minihost apply", s.ID, s.Subject),
					Command: sudoersText(cfg, s.Subject),
				}
			}
			continue
		}
		if s.Target == "jobs" {
			needsJobs = true
			if j, ok := jobsByLabel[s.Subject]; ok {
				if j.Packaging == "app-starter" {
					needsStarter = true
				}
				if j.Domain == "system" {
					needsRootWall = true
					needsScripts = append(needsScripts, "jobs")
					if _, _, err := resolveEstateRootArgs(s); err != nil {
						return applyErr(res, 3, tx.CodeEstateRootMissingVerb, fmt.Sprintf("root job %s lacks an allowlisted estate-root verb (%v); %s", s.Subject, err, verbText(cfg)))
					}
					needsEstateRoot = true
					continue
				}
			}
		}
		if s.Privilege == "estate-root" {
			if _, _, err := resolveEstateRootArgs(s); err != nil {
				return applyErr(res, 3, tx.CodeEstateRootMissingVerb, fmt.Sprintf("step %s (%s) lacks an allowlisted estate-root verb (%v); %s", s.ID, s.Subject, err, verbText(cfg)))
			}
			needsEstateRoot = true
			needsRootWall = true
			continue
		}
		if s.Privilege == "human_gate" && gate == nil {
			gate = &tx.HumanGate{
				Code:    tx.CodeHumanGateRequired,
				Reason:  fmt.Sprintf("step %s (%s): %s", s.ID, s.Subject, s.Summary),
				Command: s.CommandHint,
			}
		}
	}

	if needsJobs {
		needsScripts = append(needsScripts, "duplicate_jobs")
	}
	slices.Sort(needsScripts)
	if err := cfg.Need(slices.Compact(needsScripts)...); err != nil {
		return applyErr(res, 3, tx.CodeScriptMissing, err.Error())
	}

	// A2d..A2f and sm-job preflight guards.
	if code, msg := checkHostPreflight(ctx, r, cfg, brewLocks); code != "" {
		return applyErr(res, 3, code, msg)
	}
	if needsRootWall {
		if code, msg := checkRootWallPreflight(r, cfg, rootDir); code != "" {
			return applyErr(res, 3, code, msg)
		}
	}
	if needsStarter {
		if err := starter.VerifyStarter(ctx, r, cfg.App.StarterPath, cfg.RootWall.RequiredTeam); err != nil {
			return applyErr(res, 3, tx.CodeBadCodesign, err.Error())
		}
	}
	if needsJobs {
		if code, msg := checkJobsPreflight(ctx, r, cfg, plan.Steps, jobsByLabel); code != "" {
			return applyErr(res, 3, code, msg)
		}
	}
	if needsEstateRoot {
		v := r.EstateRoot(ctx, false, "verify")
		if v.Err != nil || v.ExitCode != 0 {
			return applyErr(res, 3, tx.CodeEstateRootDenied, fmt.Sprintf("estate-root verify denied (exit %d): %s", v.ExitCode, strings.TrimSpace(v.Stderr)))
		}
	}

	if gate != nil {
		res.HumanGate = gate
		return applyErr(res, 5, tx.CodeHumanGateRequired, gate.Reason)
	}
	if opts.DryRun {
		return res, 0, nil
	}

	// A2h: record confirmed plan id in informational lock text and persist journal before first host change.
	_ = lock.UpdateInfo(tx.LockInfo{PID: os.Getpid(), RunID: res.RunID, PlanID: plan.PlanID, Verb: "apply", StartedAt: now.UTC().Format(time.RFC3339)})

	j := &tx.Journal{
		SchemaVersion: 1,
		RunID:         res.RunID,
		PlanID:        plan.PlanID,
		Verb:          "apply",
		Host:          cfg.Host.Name,
		State:         tx.StatePreflightOK,
		BackupDir:     store.BackupDir(res.RunID),
		Steps:         make([]tx.StepRecord, len(plan.Steps)),
	}
	for i, s := range plan.Steps {
		j.Steps[i] = tx.StepRecord{
			ID:              s.ID,
			Target:          s.Target,
			Action:          s.Action,
			Subject:         s.Subject,
			Privilege:       s.Privilege,
			EstateRootVerb:  s.EstateRootVerb,
			RootSlot:        s.RootSlot,
			RollbackKind:    s.RollbackKind,
			RequiresBootout: s.RequiresBootout,
			Status:          tx.StepPending,
		}
		if spec, ok := jobsByLabel[s.Subject]; ok {
			j.Steps[i].Domain = spec.Domain
		}
	}
	if err := store.SaveJournal(j); err != nil {
		return res, 2, err
	}

	// Execute steps (A5, A6, A9, A10, A11).
	for i := range j.Steps {
		sr := &j.Steps[i]
		ps := plan.Steps[i]
		sr.Status = tx.StepInProgress
		sr.StartedAt = now.UTC().Format(time.RFC3339)
		if err := prepareStepBackup(ctx, r, store, cfg, res.RunID, sr, jobsByLabel, userDir, uid); err != nil {
			sr.Status = tx.StepFailed
			sr.Error = err.Error()
			return handleApplyFailure(ctx, r, store, res, j, i, uid, userDir, err)
		}
		if err := store.SaveJournal(j); err != nil {
			return handleApplyFailure(ctx, r, store, res, j, i, uid, userDir, err)
		}
		var stepErr error
		if opts.StepHook != nil {
			stepErr = opts.StepHook(ctx, ps)
		}
		if stepErr == nil {
			stepErr = executeStep(ctx, r, store, cfg, repo, opts.Home, userDir, uid, res.RunID, ps, sr, jobsByLabel)
		}
		if stepErr != nil {
			sr.Status = tx.StepFailed
			sr.Error = stepErr.Error()
			sr.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			return handleApplyFailure(ctx, r, store, res, j, i, uid, userDir, stepErr)
		}
		sr.Status = tx.StepApplied
		sr.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		if j.State == tx.StatePreflightOK {
			_ = j.Transition(tx.StateApplying) // A5
		}
		res.Applied = append(res.Applied, sr.ID)
		if err := store.SaveJournal(j); err != nil {
			return handleApplyFailure(ctx, r, store, res, j, i, uid, userDir, err)
		}
	}

	// A10: post-apply verification.
	if err := j.Transition(tx.StateVerifying); err != nil {
		return handleApplyFailure(ctx, r, store, res, j, len(j.Steps)-1, uid, userDir, err)
	}
	if err := store.SaveJournal(j); err != nil {
		return handleApplyFailure(ctx, r, store, res, j, len(j.Steps)-1, uid, userDir, err)
	}
	var verr error
	if opts.VerifyHook != nil {
		verr = opts.VerifyHook(ctx, j)
	} else {
		verr = verifyPostApply(ctx, r, cfg, j, jobsByLabel)
	}
	if verr != nil {
		// A14: verification failure enters rolling_back.
		return handleApplyFailure(ctx, r, store, res, j, len(j.Steps)-1, uid, userDir, verr)
	}

	// A13: commit and release lock.
	if err := j.Transition(tx.StateCommitted); err != nil {
		return res, 4, err
	}
	if err := store.SaveJournal(j); err != nil {
		return res, 4, err
	}
	res.FinalState = tx.StateCommitted
	return res, 0, nil
}

func handleApplyFailure(ctx context.Context, r tx.Runner, store *tx.Store, res *ApplyResult, j *tx.Journal, maxIdx int, uid, userDir string, cause error) (*ApplyResult, int, error) {
	// A6 (from preflight_ok), A11 (from applying), A14 (from verifying).
	if j.State != tx.StateRollingBack {
		_ = j.Transition(tx.StateRollingBack)
	}
	j.ErrorDetail = cause.Error()
	_ = store.SaveJournal(j)

	reverted, notRev, rbErr := revertJournalSteps(ctx, r, store, j, maxIdx, uid, userDir)
	if reverted == nil {
		reverted = []string{}
	}
	res.Reverted = reverted
	res.NotReverted = notRev
	if rbErr != nil {
		_ = j.Transition(tx.StatePartialFailed) // A17
		j.ErrorCode = tx.CodeRollbackFailed
		j.ErrorDetail = fmt.Sprintf("%s; rollback error: %s", cause.Error(), rbErr.Error())
		_ = store.SaveJournal(j)
		res.FinalState = tx.StatePartialFailed
		return applyErr(res, 4, tx.CodeRollbackFailed, j.ErrorDetail)
	}
	_ = j.Transition(tx.StateRolledBack) // A16
	j.ErrorCode = tx.CodeHalfApplyRolledBack
	_ = store.SaveJournal(j)
	res.FinalState = tx.StateRolledBack
	return applyErr(res, 4, tx.CodeHalfApplyRolledBack, cause.Error())
}

func hasDuplicateRootSlot(steps []planner.PlanStep) bool {
	seen := map[string]bool{}
	for _, s := range steps {
		if s.RootSlot == "" {
			continue
		}
		if seen[s.RootSlot] {
			return true
		}
		seen[s.RootSlot] = true
	}
	return false
}

func sudoersText(cfg *config.Config, path string) string {
	other := "Change the sudoers file by hand with visudo, which checks it before it saves"
	if tx.IsSudoersPath(path) && filepath.Clean(path) != "/etc/sudoers.d" {
		other = config.Command(other, "sudo visudo -f %s", path)
	}
	return cfg.Say("install_root_helper", other)
}

func verbText(cfg *config.Config) string {
	return cfg.Say("root_helper_verb", "Mini Host cannot do this step, so do it by hand as root")
}

func isSudoersStep(s planner.PlanStep) bool {
	return s.Target == "sudoers" || tx.IsSudoersSlot(s.RootSlot) || tx.IsSudoersPath(s.Subject)
}

func resolveEstateRootArgs(s planner.PlanStep) (string, []string, error) {
	verb := s.EstateRootVerb
	if verb == "" && tx.IsCaddySlot(s.RootSlot) {
		verb = "caddy-wall"
	}
	var args []string
	switch verb {
	case "caddy-wall", "restic-stable":
		args = nil
	case "install", "setup", "hb-url":
		if s.RootSlot != "" {
			args = []string{s.RootSlot}
		}
	case "job":
		act := "restart"
		switch s.Action {
		case "stage_job", "bootstrap_job":
			act = "start"
		case "retire_job":
			act = "stop"
		}
		args = []string{act, s.Subject}
	case "subjob":
		args = []string{"restart", s.Subject, s.RootSlot}
	}
	if err := tx.ValidateEstateRootCall(verb, args); err != nil {
		return "", nil, err
	}
	return verb, args, nil
}

func checkHostPreflight(ctx context.Context, r tx.Runner, cfg *config.Config, brewLocks string) (string, string) {
	df := r.Run(ctx, "/bin/df", "-k", cfg.Storage.Internal.Mount)
	if df.Err != nil || df.ExitCode != 0 {
		return tx.CodeDiskMissing, "internal disk unreadable: " + cfg.Storage.Internal.Mount
	}
	dlc := probe.ReadDiskLinks(ctx, r.Run, cfg.Tool("disk_links"))
	if dlc.NotRead != "" {
		return tx.CodeDiskLinksNotRead, dlc.NotRead
	}
	if code, fault := dlc.Fault(cfg); code != "" {
		return code, fault
	}
	for _, ext := range cfg.Storage.External {
		di := r.Run(ctx, "/usr/sbin/diskutil", "info", "/Volumes/"+ext.Volume)
		if di.Err != nil || di.ExitCode != 0 {
			return tx.CodeDiskMissing, ext.Volume + " is not mounted"
		}
	}
	tnArgs := []string{cfg.Tool("tailnet")}
	if cfg.Network.Tailscale.PeerProbeIP != "" {
		tnArgs = append(tnArgs, cfg.Network.Tailscale.PeerProbeIP)
	}
	tn := r.Run(ctx, "/bin/bash", tnArgs...)
	if tn.Err != nil {
		return tx.CodeTailnetDown, "mini-tailnet-doctor failed: " + tn.Err.Error()
	}
	up, _, ar := probe.ParseTailnetOutput(tn.Stdout)
	if ar || strings.Contains(probe.StripANSI(tn.Stdout), "✗ ") {
		return tx.CodeTailnetDown, "tailnet check failed"
	}
	for _, n := range cfg.Network.Tailscale.Nodes {
		if !up[n.Name] {
			return tx.CodeTailnetDown, "tailscale node down: " + n.Name
		}
	}
	if locks, err := os.ReadDir(brewLocks); err == nil {
		for _, e := range locks {
			if e.IsDir() {
				continue
			}
			f, oerr := os.Open(filepath.Join(brewLocks, e.Name()))
			if oerr != nil {
				continue
			}
			locked := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
			if !locked {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			}
			_ = f.Close()
			if locked {
				return tx.CodeBrewLockHeld, "active homebrew lock: " + e.Name()
			}
		}
	}
	return "", ""
}

func checkRootWallPreflight(r tx.Runner, cfg *config.Config, rootDir string) (string, string) {
	for _, p := range []string{cfg.RootWall.LibexecDir, cfg.RootWall.LogDir, cfg.RootWall.EstateRootBin, rootDir} {
		st, err := r.Stat(p)
		if err != nil {
			return tx.CodeRootWallGap, "stat failed: " + p
		}
		if st.Exists && (st.IsSymlink || st.UID != 0 || st.Mode&0o022 != 0) {
			return tx.CodeRootWallGap, fmt.Sprintf("%s uid=%d mode=%o symlink=%v", p, st.UID, st.Mode, st.IsSymlink)
		}
	}
	return "", ""
}

func checkJobsPreflight(ctx context.Context, r tx.Runner, cfg *config.Config, steps []planner.PlanStep, jobs map[string]config.JobSpec) (string, string) {
	dj := r.Run(ctx, cfg.Tool("duplicate_jobs"))
	if strings.Contains(dj.Stdout, "DUPLICATE ") {
		return tx.CodeDuplicateJob, strings.TrimSpace(dj.Stdout)
	}
	// Exit 2 is a job file that it could not read. No answer and an unknown one are not "no duplicates" either.
	if dj.Err != nil || dj.ExitCode != 0 || !strings.HasPrefix(dj.Stdout, "duplicate-jobs: ") {
		why := fmt.Sprintf("it ended with %d", dj.ExitCode)
		switch {
		case dj.Err != nil:
			why = "it did not start or did not end: " + dj.Err.Error()
		case dj.ExitCode < 0:
			why = "something stopped it before it was done"
		case dj.ExitCode == 0 && strings.TrimSpace(dj.Stdout) == "":
			why = "it said nothing"
		case dj.ExitCode == 0:
			why = "Mini Host does not know its answer"
		}
		if text := strings.TrimSpace(dj.Stderr); text != "" {
			why += ": " + text
		}
		return tx.CodeDuplicateCheckFailed, "The check for duplicate jobs gave no answer, so nothing was changed: " + why + ". Run it yourself and read its output: " + cfg.Tool("duplicate_jobs")
	}
	lcRes := r.Run(ctx, "/bin/launchctl", "list")
	lcMap := probe.ParseLaunchctlList(lcRes.Stdout)
	mjBin := cfg.Tool("jobs")
	for _, s := range steps {
		if s.Target != "jobs" {
			continue
		}
		spec, ok := jobs[s.Subject]
		if !ok || !spec.ActiveGuard {
			continue
		}
		if spec.Domain == "system" {
			st := r.Run(ctx, "/bin/bash", mjBin, "status", s.Subject)
			if st.Err == nil && st.ExitCode == 0 && probe.ParseMiniJobsStatus(probe.ScrubLaunchctlEnv(st.Stdout)).Running {
				return tx.CodeActiveCIJob, "root job is currently running: " + s.Subject
			}
			continue
		}
		if e, loaded := lcMap[s.Subject]; loaded && e[0] >= 0 {
			return tx.CodeActiveCIJob, "user job is currently running: " + s.Subject
		}
	}
	return "", ""
}

func prepareStepBackup(ctx context.Context, r tx.Runner, store *tx.Store, cfg *config.Config, planID string, sr *tx.StepRecord, jobs map[string]config.JobSpec, userDir, uid string) error {
	if sr.Target != "jobs" {
		return nil
	}
	spec, ok := jobs[sr.Subject]
	if ok && spec.Domain == "system" {
		sr.Domain = "system"
		st := r.Run(ctx, "/bin/bash", cfg.Tool("jobs"), "status", sr.Subject)
		if st.Err == nil && st.ExitCode == 0 {
			if probe.ParseMiniJobsStatus(probe.ScrubLaunchctlEnv(st.Stdout)).Running {
				sr.PriorJobState = "running"
			} else {
				sr.PriorJobState = "not loaded"
			}
		}
		return nil
	}
	sr.Domain = "gui/" + uid
	lc := r.Run(ctx, "/bin/launchctl", "list")
	if e, loaded := probe.ParseLaunchctlList(lc.Stdout)[sr.Subject]; loaded {
		if e[0] >= 0 {
			sr.PriorJobState = "running"
		} else {
			sr.PriorJobState = "loaded"
		}
	} else {
		sr.PriorJobState = "absent"
	}
	if sr.RollbackKind == "user-backup" {
		plistPath := filepath.Join(userDir, sr.Subject+".plist")
		bk, err := store.BackupUserFile(planID, plistPath, r)
		if err != nil {
			return err
		}
		sr.Backups = append(sr.Backups, bk)
	}
	return nil
}

func executeStep(ctx context.Context, r tx.Runner, store *tx.Store, cfg *config.Config, repo, home, userDir, uid, planID string, ps planner.PlanStep, sr *tx.StepRecord, jobs map[string]config.JobSpec) error {
	if sr.Privilege == "estate-root" {
		verb, args, err := resolveEstateRootArgs(planner.PlanStep{
			ID: sr.ID, Target: sr.Target, Action: sr.Action, Subject: sr.Subject,
			Privilege: sr.Privilege, EstateRootVerb: sr.EstateRootVerb, RootSlot: sr.RootSlot,
		})
		if err != nil {
			return err
		}
		res := r.EstateRoot(ctx, false, verb, args...)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("estate-root %s failed (exit %d): %s %v", verb, res.ExitCode, strings.TrimSpace(res.Stderr), res.Err)
		}
		return nil
	}

	switch sr.Action {
	case "install_formula":
		res := r.RunMutate(ctx, "/opt/homebrew/bin/brew", "install", sr.Subject)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("brew install %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
		}
	case "install_cask":
		res := r.RunMutate(ctx, "/opt/homebrew/bin/brew", "install", "--cask", sr.Subject)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("brew install --cask %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
		}
	case "disable_accept_routes":
		res := r.RunMutate(ctx, "/Applications/Tailscale.app/Contents/MacOS/Tailscale", "set", "--accept-routes=false")
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("tailscale set failed: %s %v", strings.TrimSpace(res.Stderr), res.Err)
		}
		// The app can end with 0 and change nothing, so only its own settings say that it is done. They hold keys too, and nobody prints them.
		var prefs struct{ RouteAll *bool }
		if err := gate.ReadJSON(r.Run(ctx, "/Applications/Tailscale.app/Contents/MacOS/Tailscale", "debug", "prefs"), &prefs); err != nil {
			return fmt.Errorf("accept-routes was not read back: %w", err)
		} else if prefs.RouteAll == nil {
			return errors.New("accept-routes was not read back: no RouteAll in its answer")
		} else if *prefs.RouteAll {
			return errors.New("tailscale set ended with 0, and accept-routes is still on")
		}
	case "stage_job", "update_job", "bootstrap_job", "restart_job", "retire_job":
		return executeUserJobStep(ctx, r, store, cfg, repo, home, userDir, uid, planID, ps, sr, jobs[sr.Subject])
	default:
		return fmt.Errorf("unsupported user step action %q", sr.Action)
	}
	return nil
}

func executeUserJobStep(ctx context.Context, r tx.Runner, store *tx.Store, cfg *config.Config, repo, home, userDir, uid, planID string, ps planner.PlanStep, sr *tx.StepRecord, spec config.JobSpec) error {
	plistPath := filepath.Join(userDir, sr.Subject+".plist")
	domain := "gui/" + uid
	switch sr.Action {
	case "retire_job":
		_ = r.RunMutate(ctx, "/bin/launchctl", "bootout", domain+"/"+sr.Subject)
		if err := r.RemoveFile(plistPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	case "bootstrap_job":
		res := r.RunMutate(ctx, "/bin/launchctl", "bootstrap", domain, plistPath)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("launchctl bootstrap %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
		}
		return nil
	case "restart_job":
		res := r.RunMutate(ctx, "/bin/launchctl", "kickstart", "-k", domain+"/"+sr.Subject)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("launchctl kickstart %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
		}
		return nil
	case "stage_job", "update_job":
		if spec.PlistSource != "" && !filepath.IsAbs(spec.PlistSource) && !strings.HasPrefix(spec.PlistSource, "~/") {
			srcBytes, err := r.ReadFile(filepath.Join(repo, spec.PlistSource))
			if err != nil {
				return fmt.Errorf("read plist source %s: %w", spec.PlistSource, err)
			}
			if ps.SourceSHA256 != "" {
				sum := sha256.Sum256(srcBytes)
				if "sha256:"+hex.EncodeToString(sum[:]) != ps.SourceSHA256 || (len(ps.SourceBytes) > 0 && !bytes.Equal(srcBytes, ps.SourceBytes)) {
					return fmt.Errorf("plist source %s changed after plan confirmation", spec.PlistSource)
				}
			}
			if err := r.MkdirAll(userDir, 0o755); err != nil {
				return err
			}
			if err := r.WriteFileAtomic(plistPath, srcBytes, 0o644); err != nil {
				return err
			}
		}
		if spec.Packaging == "app-starter" {
			jobsDir := filepath.Join(home, ".local", "libexec", "jobs")
			bundleID := probe.DefStr(spec.AssociatedBundleID, cfg.App.BundleID)
			sres, err := starter.StageUserStarter(ctx, r, store, planID, starter.StageOptions{
				Label: sr.Subject, StarterSrc: cfg.App.StarterPath,
				RequiredTeam: cfg.RootWall.RequiredTeam, BundleID: bundleID,
				JobsDir: jobsDir, PlistPath: plistPath,
				ExpectedStarterSHA256: ps.StarterSHA256, SkipPlistBackup: true,
			})
			for _, bk := range sres.Backups {
				if bk.OriginalPath != plistPath {
					sr.Backups = append(sr.Backups, bk)
				}
			}
			if err != nil {
				return err
			}
		}
		if sr.Action == "update_job" && !sr.RequiresBootout && spec.Packaging != "app-starter" {
			res := r.RunMutate(ctx, "/bin/launchctl", "kickstart", "-k", domain+"/"+sr.Subject)
			if res.Err != nil || res.ExitCode != 0 {
				return fmt.Errorf("launchctl kickstart %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
			}
			return nil
		}
		if sr.Action == "update_job" && (sr.RequiresBootout || spec.Packaging == "app-starter") {
			_ = r.RunMutate(ctx, "/bin/launchctl", "bootout", domain+"/"+sr.Subject)
		}
		res := r.RunMutate(ctx, "/bin/launchctl", "bootstrap", domain, plistPath)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("launchctl bootstrap %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
		}
		return nil
	}
	return fmt.Errorf("unknown user job action %q", sr.Action)
}

func verifyPostApply(ctx context.Context, r tx.Runner, cfg *config.Config, j *tx.Journal, jobs map[string]config.JobSpec) error {
	lcMap := probe.ParseLaunchctlList(r.Run(ctx, "/bin/launchctl", "list").Stdout)
	mjBin := cfg.Tool("jobs")
	for _, s := range j.Steps {
		if s.Target != "jobs" || s.Action == "retire_job" || s.Status != tx.StepApplied {
			continue
		}
		if spec, ok := jobs[s.Subject]; ok && spec.Domain == "system" {
			st := r.Run(ctx, "/bin/bash", mjBin, "status", s.Subject)
			if st.Err != nil || st.ExitCode != 0 {
				return fmt.Errorf("post-verify failed for root job %s", s.Subject)
			}
			ps := probe.ParseMiniJobsStatus(probe.ScrubLaunchctlEnv(st.Stdout))
			if ps.LastExitCode != nil && *ps.LastExitCode != 0 {
				return fmt.Errorf("root job %s exited %d after apply", s.Subject, *ps.LastExitCode)
			}
			continue
		}
		e, loaded := lcMap[s.Subject]
		if !loaded {
			return fmt.Errorf("user job %s not loaded after apply", s.Subject)
		}
		if e[0] < 0 && e[1] != 0 {
			return fmt.Errorf("user job %s exited %d after apply", s.Subject, e[1])
		}
	}
	return nil
}
