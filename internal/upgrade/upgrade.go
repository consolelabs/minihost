package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	txpkg "github.com/consolelabs/minihost/internal/tx"
)

type HumanGateInfo struct {
	Code        string `json:"code"`
	Reason      string `json:"reason"`
	CommandHint string `json:"command_hint"`
}

type UpgradeStep struct {
	ID             string   `json:"id"`
	Layer          string   `json:"layer"`
	Action         string   `json:"action"`
	Subject        string   `json:"subject"`
	Summary        string   `json:"summary"`
	Privilege      string   `json:"privilege"`
	EstateRootVerb string   `json:"estate_root_verb,omitempty"`
	RollbackKind   string   `json:"rollback_kind"`
	Args           []string `json:"args,omitempty"`
	PriorValue     string   `json:"prior_value,omitempty"`
	CurrentVersion string   `json:"current_version,omitempty"`
	TargetVersion  string   `json:"target_version,omitempty"`
	Risk           string   `json:"risk,omitempty"`
	CommandHint    string   `json:"command_hint,omitempty"`
	Status         string   `json:"status"`
	Error          string   `json:"error,omitempty"`
}

type PreflightResult struct {
	OK                bool     `json:"ok"`
	DisksOK           bool     `json:"disks_ok"`
	TailnetOK         bool     `json:"tailnet_ok"`
	BrewLockHeld      bool     `json:"brew_lock_held"`
	ApplyLockHeld     bool     `json:"apply_lock_held"`
	UnfinishedTxID    string   `json:"unfinished_tx_id,omitempty"`
	UnfinishedTxState string   `json:"unfinished_tx_state,omitempty"`
	SnapshotRequired  bool     `json:"snapshot_required"`
	SnapshotTaken     bool     `json:"snapshot_taken"`
	SnapshotName      string   `json:"snapshot_name,omitempty"`
	RefusalCode       string   `json:"refusal_code,omitempty"`
	Reasons           []string `json:"reasons"`
}

type UpgradeReport struct {
	SchemaVersion int             `json:"schema_version"`
	CheckedAt     string          `json:"checked_at"`
	PlanID        string          `json:"plan_id"`
	Host          string          `json:"host"`
	Mode          string          `json:"mode"`
	Layers        []string        `json:"layers"`
	HostState     string          `json:"host_state"`
	TxState       string          `json:"tx_state"`
	DiffEmpty     bool            `json:"diff_empty"`
	SnapshotTaken bool            `json:"snapshot_taken"`
	SnapshotName  string          `json:"snapshot_name,omitempty"`
	Preflight     PreflightResult `json:"preflight"`
	Checks        *CheckReport    `json:"checks,omitempty"`
	Steps         []UpgradeStep   `json:"steps"`
	HumanGate     *HumanGateInfo  `json:"human_gate,omitempty"`
	RefusalCode   string          `json:"refusal_code,omitempty"`
	ErrorCode     string          `json:"error_code,omitempty"`
	Warnings      []string        `json:"warnings"`
	Errors        []string        `json:"errors"`
}

func checkSnapshotGate(needsSnapshot, snapshotTaken bool) error {
	if needsSnapshot && !snapshotTaken {
		return errors.New("snapshot_failed: pre-upgrade APFS snapshot is required before mutating brew, agents, or ollama")
	}
	return nil
}

func skipSnapshotRefused(layers []string) bool {
	for _, l := range layers {
		if l == "brew" || l == "macos" || l == "all" {
			return true
		}
	}
	return false
}

func RunUpgrade(ctx context.Context, cfg *config.Config, opts Options) (*UpgradeReport, int, error) {
	if opts.DryRun && opts.Apply {
		return nil, 2, errors.New("--dry-run and --apply are mutually exclusive")
	}
	layers, err := ParseLayers(opts.Layer)
	if err != nil {
		return nil, 2, err
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	mode := "dry-run"
	if opts.Apply {
		mode = "apply"
	}
	rep := &UpgradeReport{
		SchemaVersion: 2,
		CheckedAt:     now.UTC().Format(time.RFC3339),
		Host:          cfg.Host.Name,
		Mode:          mode,
		Layers:        layers,
		HostState:     "converged",
		TxState:       "idle",
		Steps:         []UpgradeStep{},
		Warnings:      []string{},
		Errors:        []string{},
		Preflight:     PreflightResult{DisksOK: true, TailnetOK: true, Reasons: []string{}},
	}
	if opts.SkipSnapshot && skipSnapshotRefused(layers) {
		rep.TxState = "planned"
		rep.RefusalCode = "snapshot_failed"
		rep.Preflight.SnapshotRequired = true
		rep.Preflight.RefusalCode = "snapshot_failed"
		rep.Preflight.Reasons = append(rep.Preflight.Reasons, "--skip-snapshot is refused for brew, macos, and all layers")
		return rep, 3, nil
	}

	reader := opts.Reader
	if reader == nil {
		reader = NewOSReadRunner(cfg.RootWall.EstateRootBin)
	}
	opts.Reader = reader
	repo := probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot)
	stateDir := opts.StateDir
	if stateDir == "" && opts.Home != "" {
		stateDir = filepath.Join(opts.Home, ".local", "state", "minihost")
	}
	tx := opts.Tx
	if tx == nil && stateDir != "" {
		tx = NewFileTxStore(stateDir)
	}
	lockID := ""
	if opts.Apply && tx != nil {
		lockID = (&txpkg.Store{StateDir: stateDir}).NewRunID("upgrade")
		if err := tx.AcquireLock(lockID); err != nil {
			rep.RefusalCode, rep.Preflight.RefusalCode, rep.Preflight.ApplyLockHeld, rep.Preflight.OK = "apply_lock_held", "apply_lock_held", true, false
			rep.Preflight.Reasons = append(rep.Preflight.Reasons, err.Error())
			return rep, 3, nil
		}
		defer func() { _ = tx.ReleaseLock(lockID) }()
	}

	checks, err := CollectChecks(ctx, cfg, layers, opts)
	if err != nil {
		return nil, 2, err
	}
	rep.Checks = checks
	rep.Warnings = append(rep.Warnings, checks.Warnings...)
	steps, macGate, agentGate := buildSteps(cfg, checks)
	rep.Steps = steps
	rep.PlanID = computePlanID(now, steps)
	rep.DiffEmpty = len(steps) == 0
	if !rep.DiffEmpty {
		rep.TxState = "planned"
	}
	if macGate != nil {
		rep.HumanGate = macGate
	} else if agentGate != nil {
		rep.HumanGate = agentGate
	}

	execSteps := make([]UpgradeStep, 0, len(steps))
	needsSnapshot := false
	for _, s := range steps {
		if s.Privilege != "human_gate" {
			execSteps = append(execSteps, s)
			if s.Layer == "brew" || s.Layer == "agents" || s.Layer == "ollama" {
				needsSnapshot = true
			}
		}
	}
	rep.Preflight.SnapshotRequired = needsSnapshot

	needsScripts := []string{"disk_links", "tailnet"}
	if needsSnapshot && !opts.SkipSnapshot {
		needsScripts = append(needsScripts, "snapshot")
	}
	if err := cfg.Need(needsScripts...); err != nil {
		rep.RefusalCode, rep.Preflight.RefusalCode, rep.Preflight.OK = txpkg.CodeScriptMissing, txpkg.CodeScriptMissing, false
		rep.Preflight.Reasons = append(rep.Preflight.Reasons, err.Error())
		return rep, 3, nil
	}

	preflight := runPreflight(ctx, reader, tx, cfg, repo, checks, execSteps, lockID != "")
	preflight.SnapshotRequired = needsSnapshot
	rep.Preflight = preflight
	if !preflight.OK {
		rep.RefusalCode = preflight.RefusalCode
		return rep, 3, nil
	}

	if !opts.Apply {
		if macGate != nil {
			rep.RefusalCode = "human_gate_required"
			return rep, 5, nil
		}
		return rep, 0, nil
	}

	if len(execSteps) == 0 {
		if rep.HumanGate != nil {
			rep.RefusalCode = "human_gate_required"
			return rep, 5, nil
		}
		rep.TxState = "idle"
		rep.HostState = "converged"
		return rep, 0, nil
	}

	mut := opts.Mutator
	if mut == nil {
		mut = &OSMutator{}
	}
	if tx == nil {
		return rep, 2, errors.New("state directory required for --apply")
	}

	snapshotName := ""
	snapshotTaken := false
	if needsSnapshot {
		if opts.SkipSnapshot {
			snapshotName, snapshotTaken = findTodaySnapshot(ctx, reader, now)
		} else {
			name, _, serr := mut.RunSnapshot(ctx, cfg.Tool("snapshot"))
			if serr != nil {
				rep.Warnings = append(rep.Warnings, "snapshot failed: "+serr.Error())
			} else if name != "" {
				snapshotName, snapshotTaken = name, true
			}
		}
		rep.SnapshotTaken = snapshotTaken
		rep.SnapshotName = snapshotName
		rep.Preflight.SnapshotTaken = snapshotTaken
		rep.Preflight.SnapshotName = snapshotName
		if gerr := checkSnapshotGate(needsSnapshot, snapshotTaken); gerr != nil {
			rep.RefusalCode = "snapshot_failed"
			rep.Preflight.OK = false
			rep.Preflight.RefusalCode = "snapshot_failed"
			rep.Preflight.Reasons = append(rep.Preflight.Reasons, gerr.Error())
			rep.HostState = "converged"
			rep.TxState = "planned"
			return rep, 3, nil
		}
	}

	journal := &TxJournal{
		SchemaVersion: 1,
		RunID:         lockID,
		PlanID:        rep.PlanID,
		Kind:          "upgrade",
		State:         "preflight_ok",
		HostState:     "upgrading",
		SnapshotName:  snapshotName,
		StartedAt:     now.UTC().Format(time.RFC3339),
		Steps:         []TxStep{},
	}
	rep.TxState = "preflight_ok"
	rep.HostState = "upgrading"
	if err := tx.SaveJournal(journal); err != nil {
		return rep, 2, err
	}

	if opts.FaultHook != nil {
		if ferr := opts.FaultHook("preflight_ok", ""); errors.Is(ferr, ErrProcessKilled) {
			return markKilled(tx, rep, journal, ferr), 4, nil
		}
	}

	manifestBase := probe.DefStr(opts.OllamaManifestDir, filepath.Join(opts.Home, ".ollama", "models", "manifests"))
	startedIdx := []int{}
	stepIdxByID := map[string]int{}
	for i := range rep.Steps {
		stepIdxByID[rep.Steps[i].ID] = i
	}

	failed := false
	for _, s := range execSteps {
		ts := TxStep{
			ID: s.ID, Layer: s.Layer, Action: s.Action, Subject: s.Subject,
			Privilege: s.Privilege, EstateRootVerb: s.EstateRootVerb, RollbackKind: s.RollbackKind,
			Args: s.Args, PriorValue: s.PriorValue, TargetVersion: s.TargetVersion, Status: "running",
		}
		journal.Steps = append(journal.Steps, ts)
		ji := len(journal.Steps) - 1
		startedIdx = append(startedIdx, ji)
		rep.Steps[stepIdxByID[s.ID]].Status = "running"
		if err := tx.SaveJournal(journal); err != nil {
			failed = true
			break
		}
		if opts.FaultHook != nil {
			if ferr := opts.FaultHook("applying", s.ID); errors.Is(ferr, ErrProcessKilled) {
				journal.Steps[ji].Status = "failed"
				journal.Steps[ji].Error = ferr.Error()
				rep.Steps[stepIdxByID[s.ID]].Status = "failed"
				rep.Steps[stepIdxByID[s.ID]].Error = ferr.Error()
				return markKilled(tx, rep, journal, ferr), 4, nil
			} else if ferr != nil {
				journal.Steps[ji].Status = "failed"
				journal.Steps[ji].Error = ferr.Error()
				rep.Steps[stepIdxByID[s.ID]].Status = "failed"
				rep.Steps[stepIdxByID[s.ID]].Error = ferr.Error()
				failed = true
				break
			}
		}
		res := executeStep(ctx, mut, cfg.RootWall.EstateRootBin, s)
		if res.Err != nil || res.ExitCode != 0 {
			msg := strings.TrimSpace(res.Stderr)
			if res.Err != nil {
				msg = res.Err.Error()
			}
			if msg == "" {
				msg = fmt.Sprintf("exit %d", res.ExitCode)
			}
			journal.Steps[ji].Status = "failed"
			journal.Steps[ji].Error = msg
			rep.Steps[stepIdxByID[s.ID]].Status = "failed"
			rep.Steps[stepIdxByID[s.ID]].Error = msg
			failed = true
			break
		}
		journal.State = "applying"
		journal.Steps[ji].Status = "applied"
		rep.TxState = "applying"
		rep.Steps[stepIdxByID[s.ID]].Status = "applied"
		_ = tx.SaveJournal(journal)
	}

	if !failed {
		journal.State = "verifying"
		rep.TxState = "verifying"
		_ = tx.SaveJournal(journal)
		if opts.FaultHook != nil {
			if ferr := opts.FaultHook("verifying", ""); errors.Is(ferr, ErrProcessKilled) {
				return markKilled(tx, rep, journal, ferr), 4, nil
			} else if ferr != nil {
				rep.Errors = append(rep.Errors, "verify failed: "+ferr.Error())
				failed = true
			}
		}
		if !failed {
			if verr := verifyApplied(reader, manifestBase, execSteps); verr != nil {
				rep.Errors = append(rep.Errors, verr.Error())
				failed = true
			}
		}
	}

	if failed {
		journal.State = "rolling_back"
		journal.HostState = "degraded"
		rep.TxState = "rolling_back"
		rep.HostState = "degraded"
		_ = tx.SaveJournal(journal)

		manualSteps := []string{}
		manualLayers := []string{}
		seenLayer := map[string]bool{}
		for k := len(startedIdx) - 1; k >= 0; k-- {
			ji := startedIdx[k]
			st := journal.Steps[ji]
			if opts.FaultHook != nil {
				if ferr := opts.FaultHook("rolling_back", st.ID); errors.Is(ferr, ErrProcessKilled) {
					return markKilled(tx, rep, journal, ferr), 4, nil
				}
			}
			if rerr := mut.RollbackStep(ctx, cfg.RootWall.EstateRootBin, snapshotName, st); rerr != nil {
				journal.State = "partial_failed"
				journal.HostState = "degraded"
				journal.ErrorCode = "rollback_failed"
				rep.TxState = "partial_failed"
				rep.HostState = "degraded"
				rep.ErrorCode = "rollback_failed"
				rep.Errors = append(rep.Errors, fmt.Sprintf("rollback %s failed: %v", st.ID, rerr))
				_ = tx.SaveJournal(journal)
				return rep, 4, nil
			}
			if isManualSnapshotRollback(st) {
				journal.Steps[ji].Status = "manual_restore_required"
				rep.Steps[stepIdxByID[st.ID]].Status = "manual_restore_required"
				manualSteps = append(manualSteps, st.ID)
				if !seenLayer[st.Layer] {
					seenLayer[st.Layer] = true
					manualLayers = append(manualLayers, st.Layer)
				}
				continue
			}
			journal.Steps[ji].Status = "rolled_back"
			rep.Steps[stepIdxByID[st.ID]].Status = "rolled_back"
		}
		if len(manualSteps) > 0 {
			journal.State = "partial_failed"
			journal.HostState = "degraded"
			journal.ErrorCode = "manual_rollback_required"
			rep.TxState = "partial_failed"
			rep.HostState = "degraded"
			rep.ErrorCode = "manual_rollback_required"
			rep.HumanGate = &HumanGateInfo{
				Code:        "human_gate_required",
				Reason:      fmt.Sprintf("upgrade failed and %s changes were not auto-reverted; restore APFS snapshot %s in Recovery mode (or revert packages manually), then run minihost rollback %s --ack-reset --apply --plan-id %s", strings.Join(manualLayers, "/"), snapshotName, journal.RunID, rep.PlanID),
				CommandHint: fmt.Sprintf("tmutil listlocalsnapshots / # restore %s in Recovery mode, then: minihost rollback %s --ack-reset --apply --plan-id %s", snapshotName, journal.RunID, rep.PlanID),
			}
			_ = tx.SaveJournal(journal)
			return rep, 4, nil
		}
		journal.State = "rolled_back"
		journal.HostState = "converged"
		journal.ErrorCode = "half_apply_rolled_back"
		rep.TxState = "rolled_back"
		rep.HostState = "converged"
		rep.ErrorCode = "half_apply_rolled_back"
		_ = tx.SaveJournal(journal)
		return rep, 4, nil
	}

	journal.State = "committed"
	journal.HostState = "converged"
	rep.TxState = "committed"
	rep.HostState = "converged"
	_ = tx.SaveJournal(journal)
	if rep.HumanGate != nil {
		rep.RefusalCode = "human_gate_required"
		return rep, 5, nil
	}
	return rep, 0, nil
}

func isManualSnapshotRollback(st TxStep) bool {
	return st.RollbackKind == "apfs-snapshot" ||
		(st.RollbackKind == "" && (st.Layer == "brew" || st.Layer == "agents" || st.Layer == "ollama"))
}

func markKilled(tx TxManager, rep *UpgradeReport, j *TxJournal, err error) *UpgradeReport {
	j.State = "partial_failed"
	j.HostState = "degraded"
	j.ErrorCode = "process_killed"
	rep.TxState = "partial_failed"
	rep.HostState = "degraded"
	rep.ErrorCode = "process_killed"
	rep.Errors = append(rep.Errors, err.Error())
	_ = tx.SaveJournal(j)
	return rep
}

func executeStep(ctx context.Context, mut Mutator, estateRootBin string, s UpgradeStep) probe.CmdResult {
	switch s.Action {
	case "brew_tap":
		return mut.RunBrew(ctx, "tap", s.Subject)
	case "brew_install":
		args := append([]string{"install"}, s.Args...)
		args = append(args, s.Subject)
		return mut.RunBrew(ctx, args...)
	case "brew_install_cask":
		return mut.RunBrew(ctx, "install", "--cask", s.Subject)
	case "brew_upgrade":
		return mut.RunBrew(ctx, "upgrade", s.Subject)
	case "brew_upgrade_cask":
		return mut.RunBrew(ctx, "upgrade", "--cask", s.Subject)
	case "npm_upgrade":
		return mut.RunAgentUpgrade(ctx, "npm", s.Args...)
	case "ollama_pull":
		return mut.RunOllamaPull(ctx, s.Subject)
	case "softwareupdate_auto_os":
		return mut.RunEstateRoot(ctx, estateRootBin, s.EstateRootVerb, s.Args...)
	default:
		return probe.CmdResult{ExitCode: 2, Err: fmt.Errorf("unsupported upgrade action %q", s.Action)}
	}
}

func verifyApplied(r ReadRunner, manifestBase string, steps []UpgradeStep) error {
	for _, s := range steps {
		if s.Action != "ollama_pull" || s.TargetVersion == "" {
			continue
		}
		model, tag, ok := strings.Cut(s.Subject, ":")
		if !ok {
			continue
		}
		mp := ollamaManifestPath(manifestBase, model, tag)
		live, err := readOllamaDigest(r, mp)
		if err != nil {
			return fmt.Errorf("verify %s manifest unreadable: %w", s.Subject, err)
		}
		if live != s.TargetVersion {
			return fmt.Errorf("verify %s digest mismatch: got %s want %s", s.Subject, live, s.TargetVersion)
		}
	}
	return nil
}

func findTodaySnapshot(ctx context.Context, r ReadRunner, now time.Time) (string, bool) {
	res := r.RunRead(ctx, nil, "/usr/bin/tmutil", "listlocalsnapshots", "/")
	if res.Err != nil || res.ExitCode != 0 {
		return "", false
	}
	today := now.UTC().Format("2006-01-02")
	for _, line := range strings.Split(res.Stdout, "\n") {
		if strings.Contains(line, today) {
			if name := ParseSnapshotName(line); name != "" {
				return name, true
			}
		}
	}
	return "", false
}

func brewFormulaArgs(cfg *config.Config, formula string) []string {
	opt, ok := cfg.Packages.BrewFormulaOpts[formula]
	if !ok {
		opt, ok = cfg.Packages.BrewFormulaOpts[filepath.Base(formula)]
	}
	if !ok || len(opt.Args) == 0 {
		return nil
	}
	args := make([]string, 0, len(opt.Args))
	for _, a := range opt.Args {
		if strings.HasPrefix(a, "-") {
			args = append(args, a)
		} else {
			args = append(args, "--"+a)
		}
	}
	return args
}

func buildSteps(cfg *config.Config, checks *CheckReport) ([]UpgradeStep, *HumanGateInfo, *HumanGateInfo) {
	steps := []UpgradeStep{}
	var macGate, agentGate *HumanGateInfo
	if checks.Brew != nil {
		for _, t := range checks.Brew.MissingTaps {
			steps = append(steps, UpgradeStep{
				Layer: "brew", Action: "brew_tap", Subject: t, Summary: "add missing tap",
				Privilege: "user", RollbackKind: "apfs-snapshot", Status: "pending",
			})
		}
		for _, f := range checks.Brew.MissingFormulae {
			steps = append(steps, UpgradeStep{
				Layer: "brew", Action: "brew_install", Subject: f, Summary: "install missing formula",
				Privilege: "user", RollbackKind: "apfs-snapshot", Args: brewFormulaArgs(cfg, f), Status: "pending",
			})
		}
		for _, c := range checks.Brew.MissingCasks {
			steps = append(steps, UpgradeStep{
				Layer: "brew", Action: "brew_install_cask", Subject: c, Summary: "install missing cask",
				Privilege: "user", RollbackKind: "apfs-snapshot", Status: "pending",
			})
		}
		for _, it := range checks.Brew.OutdatedDeclared {
			action := "brew_upgrade"
			if it.Kind == "cask" {
				action = "brew_upgrade_cask"
			}
			cur := strings.Join(it.Installed, ",")
			steps = append(steps, UpgradeStep{
				Layer: "brew", Action: action, Subject: it.Name,
				Summary:   fmt.Sprintf("upgrade %s %s -> %s", it.Kind, cur, it.Current),
				Privilege: "user", RollbackKind: "apfs-snapshot",
				CurrentVersion: cur, TargetVersion: it.Current, Status: "pending",
			})
		}
	}
	if checks.Agents != nil {
		for _, a := range checks.Agents.Items {
			if a.Source == "npm-global" && a.Name == "OpenClaw" && a.Risk == "routine" {
				steps = append(steps, UpgradeStep{
					Layer: "agents", Action: "npm_upgrade", Subject: a.Name,
					Summary:   fmt.Sprintf("upgrade OpenClaw %s -> %s", a.Current, a.Latest),
					Privilege: "user", RollbackKind: "apfs-snapshot",
					Args:           []string{"install", "-g", "openclaw@" + a.Latest},
					CurrentVersion: a.Current, TargetVersion: a.Latest, Risk: a.Risk,
					CommandHint: a.Hint, Status: "pending",
				})
				continue
			}
			steps = append(steps, UpgradeStep{
				Layer: "agents", Action: "agent_human_gate", Subject: a.Name,
				Summary:   fmt.Sprintf("%s %s -> %s (%s)", a.Name, a.Current, a.Latest, a.Risk),
				Privilege: "human_gate", RollbackKind: "none",
				CurrentVersion: a.Current, TargetVersion: a.Latest, Risk: a.Risk,
				CommandHint: a.Hint, Status: "human_gate",
			})
			if agentGate == nil {
				agentGate = &HumanGateInfo{
					Code:        "human_gate_required",
					Reason:      fmt.Sprintf("%s requires manual review before updating (%s)", a.Name, a.Risk),
					CommandHint: a.Hint,
				}
			}
		}
	}
	if checks.Ollama != nil {
		for _, m := range checks.Ollama.Models {
			if m.Status == "current" {
				continue
			}
			ref := m.Model + ":" + m.Tag
			steps = append(steps, UpgradeStep{
				Layer: "ollama", Action: "ollama_pull", Subject: ref,
				Summary:   fmt.Sprintf("pull %s (%s)", ref, m.Status),
				Privilege: "user", RollbackKind: "apfs-snapshot",
				CurrentVersion: m.LiveDigest, TargetVersion: m.PinnedDigest, Status: "pending",
			})
		}
	}
	if checks.MacOS != nil {
		if checks.MacOS.AutoOSDrift {
			want, prior := "off", "on"
			if checks.MacOS.AutoOSDesired {
				want, prior = "on", "off"
			}
			steps = append(steps, UpgradeStep{
				Layer: "macos", Action: "softwareupdate_auto_os", Subject: "AutomaticallyInstallMacOSUpdates",
				Summary:   fmt.Sprintf("set AutomaticallyInstallMacOSUpdates %s -> %s", prior, want),
				Privilege: "estate-root", EstateRootVerb: "softwareupdate-auto-os",
				RollbackKind: "job-inverse", Args: []string{want}, PriorValue: prior, Status: "pending",
			})
		}
		if len(checks.MacOS.UpdatesAvailable) > 0 {
			steps = append(steps, UpgradeStep{
				Layer: "macos", Action: "macos_ssv_upgrade", Subject: "macOS",
				Summary:   strings.Join(checks.MacOS.UpdatesAvailable, "; "),
				Privilege: "human_gate", RollbackKind: "none",
				CommandHint: "sudo softwareupdate -i -a", Status: "human_gate",
			})
			macGate = &HumanGateInfo{
				Code:        "human_gate_required",
				Reason:      "macOS SSV updates cannot be rolled back by local APFS snapshots",
				CommandHint: "sudo softwareupdate -i -a",
			}
		}
	}
	for i := range steps {
		steps[i].ID = fmt.Sprintf("u%d", i+1)
	}
	return steps, macGate, agentGate
}

func runPreflight(ctx context.Context, r ReadRunner, tx TxManager, cfg *config.Config, repo string, checks *CheckReport, execSteps []UpgradeStep, lockHeld bool) PreflightResult {
	pf := PreflightResult{OK: true, DisksOK: true, TailnetOK: true, Reasons: []string{}}
	refuse := func(code, reason string) {
		pf.OK = false
		if pf.RefusalCode == "" {
			pf.RefusalCode = code
		}
		pf.Reasons = append(pf.Reasons, reason)
	}
	if tx != nil {
		if id, st, err := tx.FindUnfinishedTx(); err != nil {
			refuse("unfinished_tx_exists", "tx journal scan failed: "+err.Error())
		} else if id != "" {
			pf.UnfinishedTxID = id
			pf.UnfinishedTxState = st
			msg := fmt.Sprintf("unfinished tx %s in state %s; run: minihost rollback %s --ack-reset --apply --plan-id %s", id, st, id, id)
			if hc, ok := tx.(interface{ CheckUnfinishedTx() (string, string) }); ok {
				if _, shared := hc.CheckUnfinishedTx(); shared != "" {
					msg = shared
				}
			}
			refuse("unfinished_tx_exists", msg)
		}
	}
	if tx != nil && !lockHeld {
		if held, pid, planID, err := tx.HasLock(); err != nil {
			refuse("apply_lock_held", "apply.lock check failed: "+err.Error())
		} else if held {
			pf.ApplyLockHeld = true
			refuse("apply_lock_held", fmt.Sprintf("apply.lock held by pid=%d plan=%s", pid, planID))
		}
	}
	for _, s := range execSteps {
		if s.Privilege == "estate-root" && !allowedUpgradeEstateRootVerbs[s.EstateRootVerb] {
			refuse("estate_root_missing_verb", "missing allowlisted estate-root verb: "+s.EstateRootVerb)
		}
	}
	if checks.Brew != nil && checks.Brew.LockHeld {
		pf.BrewLockHeld = true
		refuse("brew_lock_held", "homebrew lock directory has an active lock")
	}
	dlc := probe.ReadDiskLinks(ctx, func(ctx context.Context, name string, args ...string) probe.CmdResult {
		return r.RunRead(ctx, nil, name, args...)
	}, cfg.Tool("disk_links"))
	if dlc.NotRead != "" {
		pf.DisksOK = false
		refuse("disk_links_not_read", dlc.NotRead)
	} else if code, fault := dlc.Fault(cfg); code != "" {
		pf.DisksOK = false
		refuse(code, fault)
	}
	if pf.DisksOK {
		for _, ext := range cfg.Storage.External {
			di := r.RunRead(ctx, nil, "/usr/sbin/diskutil", "info", "/Volumes/"+ext.Volume)
			if di.Err != nil || di.ExitCode != 0 {
				pf.DisksOK = false
				refuse("disk_missing", ext.Volume+" is not mounted")
				break
			}
		}
	}
	tnArgs := []string{cfg.Tool("tailnet")}
	if cfg.Network.Tailscale.PeerProbeIP != "" {
		tnArgs = append(tnArgs, cfg.Network.Tailscale.PeerProbeIP)
	}
	tn := r.RunRead(ctx, nil, "/bin/bash", tnArgs...)
	if tn.Err != nil {
		pf.TailnetOK = false
		refuse("tailnet_down", "mini-tailnet-doctor failed: "+tn.Err.Error())
	} else {
		up, _, ar := probe.ParseTailnetOutput(tn.Stdout)
		if ar {
			pf.TailnetOK = false
			refuse("tailnet_down", "Tailscale.app accept-routes=true")
		}
		for _, n := range cfg.Network.Tailscale.Nodes {
			if !up[n.Name] {
				pf.TailnetOK = false
				refuse("tailnet_down", "tailscale node down: "+n.Name)
			}
		}
		if pf.TailnetOK && tn.ExitCode != 0 {
			pf.TailnetOK = false
			refuse("tailnet_down", fmt.Sprintf("mini-tailnet-doctor exited %d", tn.ExitCode))
		}
	}
	return pf
}

func computePlanID(now time.Time, steps []UpgradeStep) string {
	h := sha256.New()
	for _, s := range steps {
		fmt.Fprintf(h, "%s|%s|%s|%s|%s\n", s.ID, s.Layer, s.Action, s.Subject, s.TargetVersion)
	}
	return fmt.Sprintf("upgrade-%s-%s", now.UTC().Format("20060102T150405Z"), hex.EncodeToString(h.Sum(nil))[:8])
}

func RenderReport(w io.Writer, rep *UpgradeReport, quiet bool) {
	status := rep.TxState
	if rep.RefusalCode != "" {
		status = "refused:" + rep.RefusalCode
	} else if rep.ErrorCode != "" {
		status = rep.TxState + ":" + rep.ErrorCode
	}
	fmt.Fprintf(w, "minihost upgrade (%s): mode=%s state=%s host=%s steps=%d id=%s\n",
		rep.Host, rep.Mode, status, rep.HostState, len(rep.Steps), rep.PlanID)
	if !quiet {
		if rep.Checks != nil {
			if b := rep.Checks.Brew; b != nil {
				fmt.Fprintf(w, "  brew:    declared_outdated=%d transitive=%d pinned_held=%d missing=%d/%d/%d lock=%v\n",
					len(b.OutdatedDeclared), len(b.OutdatedTransitive), len(b.PinnedHeld),
					len(b.MissingTaps), len(b.MissingFormulae), len(b.MissingCasks), b.LockHeld)
			}
			if a := rep.Checks.Agents; a != nil {
				fmt.Fprintf(w, "  agents:  pins=%d updates=%d\n", len(a.Pins), len(a.Items))
			}
			if o := rep.Checks.Ollama; o != nil {
				cur := 0
				for _, m := range o.Models {
					if m.Status == "current" {
						cur++
					}
				}
				fmt.Fprintf(w, "  ollama:  models=%d current=%d drift_or_missing=%d\n", len(o.Models), cur, len(o.Models)-cur)
			}
			if mc := rep.Checks.MacOS; mc != nil {
				fmt.Fprintf(w, "  macos:   updates=%d auto_os_drift=%v\n", len(mc.UpdatesAvailable), mc.AutoOSDrift)
			}
		}
		fmt.Fprintf(w, "  snap:    required=%v taken=%v", rep.Preflight.SnapshotRequired, rep.SnapshotTaken)
		if rep.SnapshotName != "" {
			fmt.Fprintf(w, " name=%s", rep.SnapshotName)
		}
		fmt.Fprintln(w)
		for _, s := range rep.Steps {
			fmt.Fprintf(w, "  %-4s %-7s %-12s %-22s %s: %s\n", s.ID, s.Layer, s.Privilege, s.Action, s.Subject, s.Summary)
			if s.CommandHint != "" {
				fmt.Fprintf(w, "       hint: %s\n", s.CommandHint)
			}
		}
	}
	if rep.HumanGate != nil {
		fmt.Fprintf(w, "  gate:    %s (%s)\n", rep.HumanGate.Reason, rep.HumanGate.CommandHint)
	}
	for _, r := range rep.Preflight.Reasons {
		fmt.Fprintf(w, "  block:   %s\n", r)
	}
	for _, wn := range rep.Warnings {
		fmt.Fprintf(w, "  warn:    %s\n", wn)
	}
	for _, e := range rep.Errors {
		fmt.Fprintf(w, "  err:     %s\n", e)
	}
}
