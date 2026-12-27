package executor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

// RollbackOptions configures one minihost rollback run.
type RollbackOptions struct {
	Runner   tx.Runner
	Store    *tx.Store
	PlanID   string
	Latest   bool
	DryRun   bool
	AckReset bool
	Now      time.Time
	UID      string
	Home     string

	ExpectedPlanID     string
	ExplicitConfigPath string
	Config             *config.Config // for the texts of this host, nil without settings that can be used
}

// RollbackStep summarizes one journal step targeted by rollback.
type RollbackStep struct {
	ID           string `json:"id"`
	Target       string `json:"target"`
	Action       string `json:"action"`
	Subject      string `json:"subject"`
	Privilege    string `json:"privilege"`
	RollbackKind string `json:"rollback_kind"`
}

// RollbackResult is the JSON contract emitted by minihost rollback.
type RollbackResult struct {
	SchemaVersion int            `json:"schema_version"`
	RunID         string         `json:"run_id,omitempty"`
	PlanID        string         `json:"plan_id"`
	DryRun        bool           `json:"dry_run"`
	FinalState    tx.State       `json:"final_state"`
	Reverted      []string       `json:"reverted"`
	NotReverted   []string       `json:"not_reverted,omitempty"`
	Steps         []RollbackStep `json:"steps,omitempty"`
	HumanGate     *tx.HumanGate  `json:"human_gate"`
	ErrorCode     *string        `json:"error_code"`
	Error         string         `json:"error,omitempty"`
}

func rollbackErr(res *RollbackResult, code int, errCode, msg string) (*RollbackResult, int, error) {
	res.ErrorCode = strPtr(errCode)
	res.Error = msg
	return res, code, nil
}

func rollbackConfirmCmd(opts RollbackOptions, runID, planID string) string {
	sel := runID
	if opts.Latest {
		sel = "--latest"
	}
	cmd := "minihost rollback " + sel
	if opts.AckReset {
		cmd += " --ack-reset"
	}
	cmd += " --apply --plan-id " + planID
	if opts.ExplicitConfigPath != "" {
		cmd += " --config " + opts.ExplicitConfigPath
	}
	return cmd
}

func checkRollbackPlanID(opts RollbackOptions, res *RollbackResult, runID, planID string) (int, bool) {
	cmd := rollbackConfirmCmd(opts, runID, planID)
	if opts.ExpectedPlanID == "" {
		res.ErrorCode, res.Error = strPtr(tx.CodePlanIDRequired), "refused: --plan-id is required; review and run: "+cmd
		return 3, true
	}
	if opts.ExpectedPlanID != planID {
		res.ErrorCode, res.Error = strPtr(tx.CodePlanIDMismatch), fmt.Sprintf("rollback plan %s differs from --plan-id %s; nothing ran (run: %s)", planID, opts.ExpectedPlanID, cmd)
		return 3, true
	}
	return 0, false
}

// Rollback reverses a partial_failed, killed, or rolling_back transaction in
// reverse journal order. Committed Caddy downgrades and sudoers exit 5.
func Rollback(ctx context.Context, opts RollbackOptions) (*RollbackResult, int, error) {
	if (opts.PlanID != "" && opts.Latest) || (opts.PlanID == "" && !opts.Latest && opts.ExpectedPlanID == "") {
		return nil, 2, fmt.Errorf("specify either <plan_id> or --latest")
	}
	store := opts.Store
	if store == nil {
		store = tx.NewStore(opts.Home)
	}
	r := opts.Runner
	if r == nil {
		r = &tx.OSRunner{}
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	uid := probe.DefStr(opts.UID, strconv.Itoa(os.Getuid()))
	userDir := filepath.Join(opts.Home, "Library", "LaunchAgents")

	if opts.DryRun {
		if held, herr := store.IsLockHeld(); herr != nil || held {
			return rollbackErr(&RollbackResult{SchemaVersion: 1, DryRun: true, Reverted: []string{}}, 3, tx.CodeApplyLockHeld, store.LockHeldText())
		}
	} else {
		rbRunID := store.NewRunID("rollback")
		lock, lerr := store.AcquireLock(rbRunID, opts.ExpectedPlanID, "rollback")
		if lerr != nil {
			return rollbackErr(&RollbackResult{SchemaVersion: 1, RunID: rbRunID, Reverted: []string{}}, 3, tx.CodeApplyLockHeld, lerr.Error())
		}
		defer func() { _ = lock.Release() }()
	}

	var j *tx.Journal
	var err error
	switch {
	case opts.Latest:
		j, err = store.LatestJournal()
	case opts.PlanID != "":
		j, err = store.LoadJournal(opts.PlanID)
	default:
		j, err = store.LoadJournal(opts.ExpectedPlanID)
	}
	if err != nil {
		return nil, 2, err
	}

	res := &RollbackResult{
		SchemaVersion: 1,
		RunID:         j.EffectiveRunID(),
		PlanID:        j.PlanID,
		DryRun:        opts.DryRun,
		FinalState:    j.EffectiveState(),
		Reverted:      []string{},
	}

	// Before --ack-reset too: a closed journal would hide the command that still runs.
	if msg := tx.LeftoverChild(ctx, r, j); msg != "" {
		return rollbackErr(res, 3, tx.CodeChildStillRunning, "nothing was changed: "+msg)
	}

	if opts.AckReset {
		st := j.EffectiveState()
		if st != tx.StatePartialFailed && st != tx.StateCommitted && st != tx.StateRolledBack && !tx.IsUnfinished(st) {
			return rollbackErr(res, 3, tx.CodeUnfinishedTxExists, fmt.Sprintf("--ack-reset requires partial_failed, unfinished, committed, or rolled_back, got %s", st))
		}
		if opts.DryRun {
			return res, 0, nil
		}
		if code, blocked := checkRollbackPlanID(opts, res, j.EffectiveRunID(), j.PlanID); blocked {
			return res, code, nil
		}
		if st != tx.StatePartialFailed && st != tx.StateCommitted && st != tx.StateRolledBack {
			_ = j.Transition(tx.StatePartialFailed)
		}
		j.ArchivedAt = now.Format(time.RFC3339)
		_ = j.Transition(tx.StateIdle) // A22 / A19 / A20
		j.State = tx.StateIdle
		if err := store.ArchiveJournal(j); err != nil {
			return res, 4, err
		}
		res.FinalState = tx.StateIdle
		return res, 0, nil
	}

	st := j.EffectiveState()
	if st == tx.StateRolledBack || st == tx.StateIdle {
		return res, 0, nil
	}
	if st != tx.StateCommitted && (strings.HasPrefix(j.Verb, "device ") || j.Kind == "upgrade" || (st != tx.StatePreflightOK && st != tx.StateApplying && st != tx.StateVerifying && st != tx.StateRollingBack && st != tx.StatePartialFailed)) {
		return rollbackErr(res, 3, tx.CodeUnfinishedTxExists, fmt.Sprintf("journal %s cannot be auto-reverted; finish recovery and run: %s", j.EffectiveRunID(), tx.RollbackHint(j)))
	}

	// Refuse committed Caddy downgrades and sudoers before any mutation.
	var toRevert []string
	var notReverted []string
	var toRevertSteps []RollbackStep
	stepsByID := make(map[string]RollbackStep, len(j.Steps))
	for i := len(j.Steps) - 1; i >= 0; i-- {
		sr := j.Steps[i]
		if !needsRevert(sr.Status) {
			continue
		}
		if j.EffectiveState() != tx.StateCommitted && (sr.Target == "sudoers" || tx.IsSudoersSlot(sr.RootSlot) || tx.IsSudoersPath(sr.Subject)) {
			res.HumanGate = &tx.HumanGate{
				Code:    tx.CodeHumanGateRequired,
				Reason:  fmt.Sprintf("sudoers step %s (%s) is never reverted by minihost rollback", sr.ID, sr.Subject),
				Command: sudoersText(opts.Config, sr.Subject),
			}
			return rollbackErr(res, 5, tx.CodeHumanGateRequired, res.HumanGate.Reason)
		}
		if isCaddyStepRecord(sr) && sr.Status == tx.StepApplied {
			res.HumanGate = &tx.HumanGate{
				Code:    tx.CodeHumanGateRequired,
				Reason:  opts.Config.Say("revert_caddy_reason", "post-commit Caddy downgrade is refused; put the old version back by hand"),
				Command: opts.Config.Say("revert_caddy", "Put the old files of Caddy back as root, then start its job again"),
			}
			return rollbackErr(res, 5, tx.CodeHumanGateRequired, res.HumanGate.Reason)
		}
		rs := RollbackStep{
			ID:           sr.ID,
			Target:       sr.Target,
			Action:       sr.Action,
			Subject:      sr.Subject,
			Privilege:    sr.Privilege,
			RollbackKind: sr.RollbackKind,
		}
		if sr.RollbackKind == "none" {
			notReverted = append(notReverted, sr.ID)
		} else {
			toRevert = append(toRevert, sr.ID)
		}
		toRevertSteps = append(toRevertSteps, rs)
		stepsByID[sr.ID] = rs
	}
	if j.EffectiveState() == tx.StateCommitted {
		return rollbackErr(res, 3, tx.CodeTxAlreadyCommitted, fmt.Sprintf("run %s (plan %s) is already committed and cannot be rolled back", j.EffectiveRunID(), j.PlanID))
	}

	res.Reverted = toRevert
	res.NotReverted = notReverted
	res.Steps = toRevertSteps
	if opts.DryRun {
		return res, 0, nil
	}
	if code, blocked := checkRollbackPlanID(opts, res, j.EffectiveRunID(), j.PlanID); blocked {
		return res, code, nil
	}

	// Killed-tx recovery (A8, A12, A15, A18): record partial_failed first.
	if j.State == tx.StatePreflightOK || j.State == tx.StateApplying || j.State == tx.StateVerifying || j.State == tx.StateRollingBack {
		j.ErrorDetail = "recovered killed transaction from " + string(j.State)
		_ = j.Transition(tx.StatePartialFailed)
		if err := store.SaveJournal(j); err != nil {
			return res, 4, err
		}
	}
	if err := j.Transition(tx.StateRollingBack); err != nil {
		return rollbackErr(res, 4, tx.CodeRollbackFailed, err.Error())
	}
	_ = store.SaveJournal(j)

	reverted, notRev, rbErr := revertJournalSteps(ctx, r, store, j, len(j.Steps)-1, uid, userDir)
	res.Reverted = reverted
	res.NotReverted = notRev
	res.Steps = nil
	for _, id := range reverted {
		if rs, ok := stepsByID[id]; ok {
			res.Steps = append(res.Steps, rs)
		}
	}
	for _, id := range notRev {
		if rs, ok := stepsByID[id]; ok {
			res.Steps = append(res.Steps, rs)
		}
	}
	if rbErr != nil {
		_ = j.Transition(tx.StatePartialFailed)
		j.ErrorCode = tx.CodeRollbackFailed
		j.ErrorDetail = rbErr.Error()
		_ = store.SaveJournal(j)
		res.FinalState = tx.StatePartialFailed
		return rollbackErr(res, 4, tx.CodeRollbackFailed, rbErr.Error())
	}
	_ = j.Transition(tx.StateRolledBack) // A21 / A16
	j.ErrorCode = ""
	_ = store.SaveJournal(j)
	res.FinalState = tx.StateRolledBack
	return res, 0, nil
}

func needsRevert(st tx.StepStatus) bool {
	return st == tx.StepApplied || st == tx.StepInProgress || st == tx.StepFailed || st == tx.StepRevertFailed
}

func isCaddyStepRecord(sr tx.StepRecord) bool {
	return sr.RollbackKind == "caddy-wall-self" || sr.EstateRootVerb == "caddy-wall" || tx.IsCaddySlot(sr.RootSlot)
}

func revertJournalSteps(ctx context.Context, r tx.Runner, store *tx.Store, j *tx.Journal, maxIdx int, uid, userDir string) ([]string, []string, error) {
	var reverted []string
	var notReverted []string
	if maxIdx >= len(j.Steps) {
		maxIdx = len(j.Steps) - 1
	}
	for i := maxIdx; i >= 0; i-- {
		sr := &j.Steps[i]
		if !needsRevert(sr.Status) {
			continue
		}
		if sr.RollbackKind == "none" {
			notReverted = append(notReverted, sr.ID)
			_ = store.SaveJournal(j)
			continue
		}
		if err := revertOneStep(ctx, r, store, j.EffectiveRunID(), sr, uid, userDir); err != nil {
			sr.Status = tx.StepRevertFailed
			sr.Error = err.Error()
			_ = store.SaveJournal(j)
			return reverted, notReverted, fmt.Errorf("revert step %s (%s): %w", sr.ID, sr.Subject, err)
		}
		sr.Status = tx.StepReverted
		sr.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		reverted = append(reverted, sr.ID)
		_ = store.SaveJournal(j)
	}
	return reverted, notReverted, nil
}

func revertOneStep(ctx context.Context, r tx.Runner, store *tx.Store, planID string, sr *tx.StepRecord, uid, userDir string) error {
	switch sr.RollbackKind {
	case "caddy-wall-self":
		// caddy-wall rolls itself back when it fails before committing.
		if sr.Status == tx.StepApplied {
			return fmt.Errorf("committed caddy-wall requires human gate")
		}
		return nil
	case "estate-root-slot":
		if sr.RootSlot == "" {
			return fmt.Errorf("missing root_slot for rollback")
		}
		res := r.EstateRoot(ctx, false, "rollback", sr.RootSlot)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("estate-root rollback %s failed (exit %d): %s %v", sr.RootSlot, res.ExitCode, strings.TrimSpace(res.Stderr), res.Err)
		}
		return nil
	case "job-inverse":
		act := "restart"
		if sr.Action == "retire_job" || sr.PriorJobState == "running" {
			if sr.Action == "retire_job" {
				act = "start"
			} else {
				act = "restart"
			}
		} else {
			act = "stop"
		}
		verb := sr.EstateRootVerb
		if verb == "" {
			verb = "job"
		}
		args := []string{act, sr.Subject}
		if verb == "subjob" {
			args = []string{act, sr.Subject, sr.PriorSubjob}
		}
		res := r.EstateRoot(ctx, false, verb, args...)
		if res.Err != nil || res.ExitCode != 0 {
			return fmt.Errorf("estate-root %s %s failed (exit %d): %s %v", verb, strings.Join(args, " "), res.ExitCode, strings.TrimSpace(res.Stderr), res.Err)
		}
		return nil
	case "user-backup":
		for i := len(sr.Backups) - 1; i >= 0; i-- {
			if err := store.RestoreUserFile(planID, sr.Backups[i], r); err != nil {
				return err
			}
		}
		switch sr.Action {
		case "install_formula":
			res := r.RunMutate(ctx, "/opt/homebrew/bin/brew", "uninstall", sr.Subject)
			if res.Err != nil || res.ExitCode != 0 {
				return fmt.Errorf("brew uninstall %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
			}
		case "install_cask":
			res := r.RunMutate(ctx, "/opt/homebrew/bin/brew", "uninstall", "--cask", sr.Subject)
			if res.Err != nil || res.ExitCode != 0 {
				return fmt.Errorf("brew uninstall --cask %s failed: %s %v", sr.Subject, strings.TrimSpace(res.Stderr), res.Err)
			}
		case "stage_job", "update_job", "bootstrap_job", "restart_job", "retire_job":
			domain := probe.DefStr(sr.Domain, "gui/"+uid)
			if sr.PriorJobState == "absent" || sr.PriorJobState == "" {
				_ = r.RunMutate(ctx, "/bin/launchctl", "bootout", domain+"/"+sr.Subject)
			} else {
				plistPath := filepath.Join(userDir, sr.Subject+".plist")
				if len(sr.Backups) > 0 {
					plistPath = sr.Backups[0].OriginalPath
				}
				_ = r.RunMutate(ctx, "/bin/launchctl", "bootout", domain+"/"+sr.Subject)
				if sr.PriorJobState == "running" || sr.PriorJobState == "loaded" {
					_ = r.RunMutate(ctx, "/bin/launchctl", "bootstrap", domain, plistPath)
				}
			}
		}
		return nil
	case "none":
		return nil
	default:
		return fmt.Errorf("unknown rollback_kind %q", sr.RollbackKind)
	}
}
