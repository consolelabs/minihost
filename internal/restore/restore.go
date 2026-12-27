// Package restore runs the phased fresh-machine rebuild.
// Dry-run is the default and only probes. Apply runs user commands and
// estate-root verbs through tx.Runner, journals each mutation in internal/tx,
// stops at human gates with exit 5, and resumes from the last finished phase,
// after checking the security steps of the finished phases again.
package restore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

// Phases is the fixed restore order. secrets must stay before daemons.
var Phases = []string{"system", "users", "network", "disks", "secrets", "packages", "daemons", "verify"}

// HostState is the sm-host subset that restore drives (docs/design/STATE-MACHINES.md).
type HostState string

const (
	StateRestoring     HostState = "restoring"
	StateAwaitingHuman HostState = "awaiting_human"
	StateConverged     HostState = "converged"
	StateDegraded      HostState = "degraded"
)

// Check status values.
const (
	StatusPass      = "pass"
	StatusFixed     = "fixed"
	StatusApplied   = "applied"
	StatusWouldFix  = "would_fix"
	StatusPlanned   = "planned"
	StatusGate      = "gate"
	StatusFail      = "fail"
	StatusVMSkipped = "vm-skipped"
)

// Error codes emitted in Result.ErrorCode.
const (
	CodeSecretsNotReady   = "secrets_not_ready" // secret-scan: allow the name of a code
	CodeRestoreUnverified = "restore_unverified"
	CodePhaseFailed       = "restore_phase_failed"
	CodeUsageOrConfig     = "usage_or_config"
	CodeStateIO           = "restore_state_io"
)

// Gate is a pending human step. Command is printed, never executed.
type Gate struct {
	ID      string `json:"id"`
	Phase   string `json:"phase"`
	Reason  string `json:"reason"`
	Command string `json:"command"`
}

// CheckResult is one probe or action outcome.
type CheckResult struct {
	ID      string `json:"id"`
	Phase   string `json:"phase"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Detail  string `json:"detail,omitempty"`
	Gate    string `json:"gate,omitempty"`
	Command string `json:"command,omitempty"`
}

// State persists in restore-state.json between runs.
type State struct {
	SchemaVersion   int       `json:"schema_version"`
	HostState       HostState `json:"host_state"`
	VMTarget        string    `json:"vm_target,omitempty"`
	CopyOf          string    `json:"copy_of,omitempty"` // the sum of the file of another Mac
	CompletedPhases []string  `json:"completed_phases"`
	PendingGate     *Gate     `json:"pending_gate"`
	SecretsReady    bool      `json:"secrets_ready"`
	DoctorOK        bool      `json:"doctor_ok"`
	PackagesSpaceOK bool      `json:"packages_space_ok,omitempty"` // checked once, before packages filled the disk
	LastPlanIDs     []string  `json:"last_plan_ids,omitempty"`
	UpdatedAt       string    `json:"updated_at"`
}

// Result is the JSON contract of minihost restore.
type Result struct {
	SchemaVersion   int           `json:"schema_version"`
	Host            string        `json:"host"`
	VMTarget        string        `json:"vm_target,omitempty"`
	DryRun          bool          `json:"dry_run"`
	Phase           string        `json:"phase"`
	HostState       HostState     `json:"host_state"`
	PhasesRun       []string      `json:"phases_run"`
	CompletedPhases []string      `json:"completed_phases"`
	Checks          []CheckResult `json:"checks"`
	Gates           []Gate        `json:"gates"`
	SecretsReady    bool          `json:"secrets_ready"`
	DoctorOK        bool          `json:"doctor_ok"`
	PlanIDs         []string      `json:"plan_ids"`
	Notice          string        `json:"notice,omitempty"`
	ErrorCode       string        `json:"error_code,omitempty"`
	Error           string        `json:"error,omitempty"`
}

// Options configures one restore run.
type Options struct {
	Runner        tx.Runner
	Store         *tx.Store
	ConfigPath    string
	RepoRoot      string
	Home          string
	VMTarget      string
	Phase         string // "" or "all" runs every unfinished phase
	DryRun        bool
	ProbeTimeout  time.Duration
	ActionTimeout time.Duration
	Now           func() time.Time
	// Progress gets short lines while a packages step runs; nil keeps it silent.
	Progress io.Writer
	// Doctor reports whether minihost doctor passes; nil uses probe.CollectDoctor.
	Doctor func(ctx context.Context) (bool, string)
	// ApplyJobs converges declared jobs; nil uses executor.Apply --target jobs.
	ApplyJobs func(ctx context.Context) (int, *tx.HumanGate, string)
	// TempDir creates the scratch dir for the backup check; nil uses os.MkdirTemp.
	TempDir func() (string, error)
	// Copy is set when the settings come from the file of another Mac.
	Copy *Copy
}

// StatePath is restore-state.json inside the tx store dir.
func StatePath(s *tx.Store) string { return filepath.Join(s.StateDir, "restore-state.json") }

func loadState(s *tx.Store) (*State, error) {
	b, err := os.ReadFile(StatePath(s))
	if errors.Is(err, os.ErrNotExist) {
		return &State{SchemaVersion: 1, CompletedPhases: []string{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("corrupt %s: %w", StatePath(s), err)
	}
	if st.CompletedPhases == nil {
		st.CompletedPhases = []string{}
	}
	return &st, nil
}

func saveState(r tx.Runner, s *tx.Store, st *State, now time.Time) error {
	if err := r.MkdirAll(s.StateDir, 0o700); err != nil {
		return err
	}
	st.UpdatedAt = now.UTC().Format(time.RFC3339)
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return r.WriteFileAtomic(StatePath(s), append(b, '\n'), 0o600)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func validPhase(p string) bool { return p == "" || p == "all" || contains(Phases, p) }

// run holds per-invocation state shared by phases and steps.
type run struct {
	ctx   context.Context
	cfg   *config.Config
	opts  Options
	r     tx.Runner
	store *tx.Store
	repo  string
	now   func() time.Time
	st    *State
	res   *Result
	j     *tx.Journal // open tx for the current phase, nil until a mutation is needed
	lock  *tx.Lock
	seq   int

	leftover string // what still lives of a command that could not be ended; the journal of its phase stays open
}

func (x *run) probeCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(x.ctx, x.opts.ProbeTimeout)
}

func (x *run) actionCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(x.ctx, x.opts.ActionTimeout)
}

// openTx lazily acquires apply.lock and starts a journal for one phase.
func (x *run) openTx(phase string) error {
	if x.j != nil {
		return nil
	}
	x.seq++
	planID := fmt.Sprintf("restore-%s-%s-%d", x.now().UTC().Format("20060102T150405Z"), phase, x.seq)
	runID := x.store.NewRunID("restore")
	lock, err := x.store.AcquireLock(runID, planID, "restore")
	if err != nil {
		return err
	}
	if code, detail := x.store.CheckUnfinishedTx(); code != "" {
		_ = lock.Release()
		return fmt.Errorf("%w: %s", tx.ErrUnfinishedTx, detail)
	}
	x.j = &tx.Journal{PlanID: planID, RunID: runID, Verb: "restore", Host: x.cfg.Host.Name, State: tx.StatePreflightOK, Steps: []tx.StepRecord{}}
	if err := x.j.Transition(tx.StateApplying); err != nil {
		_ = lock.Release()
		return err
	}
	if err := x.store.SaveJournal(x.j); err != nil {
		_ = lock.Release()
		x.j = nil
		return err
	}
	x.lock = lock
	x.res.PlanIDs = append(x.res.PlanIDs, planID)
	x.st.LastPlanIDs = append([]string{}, x.res.PlanIDs...)
	return nil
}

// closeTx ends the phase tx. Restore steps are forward-only (rollback_kind
// none), so a failure records rolling_back -> rolled_back with nothing to revert.
func (x *run) closeTx(failed bool, code, detail string) error {
	if x.j == nil {
		return nil
	}
	if x.leftover != "" {
		// The step stays in_progress, so the next run finds the process and starts nothing beside it.
		err := x.store.SaveJournal(x.j)
		if rerr := x.lock.Release(); err == nil {
			err = rerr
		}
		x.lock, x.j = nil, nil
		return err
	}
	path := []tx.State{tx.StateVerifying, tx.StateCommitted}
	if failed {
		path = []tx.State{tx.StateRollingBack, tx.StateRolledBack}
	}
	for _, s := range path {
		if err := x.j.Transition(s); err != nil {
			return err
		}
	}
	x.j.ErrorCode, x.j.ErrorDetail = code, detail
	err := x.store.SaveJournal(x.j)
	if rerr := x.lock.Release(); err == nil {
		err = rerr
	}
	x.lock = nil
	x.j = nil
	return err
}

func targetLabel(vm string) string {
	if vm == "" {
		return "real host"
	}
	return "vm-target " + vm
}

// Run executes restore. It returns the result, the process exit code, and an
// error only for usage or I/O problems (exit 2). The result is never nil and
// carries error_code on every exit 2.
func Run(ctx context.Context, cfg *config.Config, opts Options) (*Result, int, error) {
	res := &Result{
		SchemaVersion: 1, Host: cfg.Host.Name, VMTarget: opts.VMTarget, DryRun: opts.DryRun, Phase: probe.DefStr(opts.Phase, "all"),
		PhasesRun: []string{}, CompletedPhases: []string{}, Checks: []CheckResult{}, Gates: []Gate{}, PlanIDs: []string{},
	}
	if !validPhase(opts.Phase) {
		return res.fail(CodeUsageOrConfig, fmt.Errorf("unknown restore phase %q (want %s or all)", opts.Phase, strings.Join(Phases, ", ")))
	}
	if opts.Runner == nil {
		return res.fail(CodeUsageOrConfig, errors.New("restore requires a runner"))
	}
	if opts.Home == "" {
		return res.fail(CodeUsageOrConfig, errors.New("restore does not know the home folder: set HOME"))
	}
	if opts.Store == nil {
		opts.Store = tx.NewStore(opts.Home)
	}
	if opts.ConfigPath != "" {
		// Repo-root discovery walks up to tools/, which a relative path hides.
		if abs, err := filepath.Abs(opts.ConfigPath); err == nil {
			opts.ConfigPath = abs
		}
	}
	if opts.ProbeTimeout <= 0 {
		opts.ProbeTimeout = 30 * time.Second
	}
	if opts.ActionTimeout <= 0 {
		opts.ActionTimeout = 30 * time.Minute
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	st, err := loadState(opts.Store)
	if err != nil {
		return res.fail(CodeStateIO, err)
	}
	x := &run{
		ctx: ctx, cfg: cfg, opts: opts, r: opts.Runner, store: opts.Store,
		repo: probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot), now: now, st: st, res: res,
	}
	// Progress from a VM target never counts for another target or a real run.
	hasPrior := st.HostState != "" || len(st.CompletedPhases) > 0 || st.SecretsReady || st.DoctorOK || st.PendingGate != nil || st.UpdatedAt != ""
	if st.VMTarget != opts.VMTarget || st.CopyOf != opts.copyID() {
		if hasPrior && st.CopyOf != opts.copyID() {
			res.Notice = "earlier progress was for other settings; starting again"
		} else if hasPrior {
			res.Notice = fmt.Sprintf("earlier restore progress was for %s (now %s); starting again", targetLabel(st.VMTarget), targetLabel(opts.VMTarget))
		}
		st.CompletedPhases, st.SecretsReady, st.DoctorOK, st.PackagesSpaceOK, st.HostState, st.PendingGate = []string{}, false, false, false, "", nil
	}
	if opts.Copy == nil && (res.Phase == "all" || res.Phase == "users") && cfg.Path("server_user") == "" {
		res.Notice = strings.TrimPrefix(res.Notice+"; ", "; ") + "the account for services is " + config.NotSetUp + ", so its steps are left out (server_user)"
	}
	if opts.VMTarget != "" && opts.Copy == nil && cfg.Packages.BrewfileSource != "" && (res.Phase == "all" || res.Phase == "packages") {
		res.Notice = strings.TrimPrefix(res.Notice+"; ", "; ") + "packages is the small list for a guest, not the full Brewfile: " + x.brewfile()
	}
	names := x.scripts()
	missing := []error{cfg.Need(names...)}
	if opts.Copy == nil && contains(x.phases(), "verify") {
		// Its last check is doctor, which fails for a script that is gone and passes over one that is not set up.
		for _, name := range []string{"router", "snapshot", "tailscale_admin", "tunnel"} {
			for _, gone := range cfg.Gone(name) {
				missing = append(missing, errors.New(gone))
			}
		}
	}
	if err := errors.Join(missing...); err != nil {
		res.ErrorCode, res.Error = tx.CodeScriptMissing, strings.ReplaceAll(err.Error(), "\n", "; ")
		return x.finish(3)
	}
	if opts.DryRun {
		return x.dryRun(res.Phase)
	}
	return x.apply(res.Phase)
}

// fail records an exit 2 outcome on the result.
func (r *Result) fail(code string, err error) (*Result, int, error) {
	r.ErrorCode, r.Error = code, err.Error()
	return r, 2, err
}

func (x *run) selected(phase string) []string {
	if phase != "all" {
		return []string{phase}
	}
	out := []string{}
	for _, p := range Phases {
		if !contains(x.st.CompletedPhases, p) {
			out = append(out, p)
		}
	}
	return out
}

func (x *run) phases() []string {
	if x.st.HostState == StateConverged && x.res.Phase == "all" {
		return Phases
	}
	return x.selected(x.res.Phase)
}

// scripts are the names of host-tools.toml that the selected phases run.
func (x *run) scripts() []string {
	phases := x.phases()
	names := []string{}
	if x.opts.Copy != nil {
		return names // a step of its own asks for them, after the ones that need none
	}
	for _, d := range x.cfg.Storage.External {
		if strings.EqualFold(d.RequiredBus, "Thunderbolt") && x.opts.VMTarget == "" && contains(phases, "disks") {
			names = append(names, "disk_links")
		}
	}
	if contains(phases, "daemons") {
		names = append(names, "disk_links", "duplicate_jobs", "jobs", "tailnet")
	}
	if contains(phases, "verify") {
		names = append(names, "disk_links", "duplicate_jobs", "job_systems", "jobs", "tailnet")
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (x *run) finish(code int) (*Result, int, error) {
	x.res.HostState = x.st.HostState
	x.res.CompletedPhases = append([]string{}, x.st.CompletedPhases...)
	x.res.SecretsReady, x.res.DoctorOK = x.st.SecretsReady, x.st.DoctorOK
	return x.res, code, nil
}

// dryRun probes every selected phase read-only and lists every pending gate.
// No lock, journal, or state file is written.
func (x *run) dryRun(phase string) (*Result, int, error) {
	if x.st.HostState == "" {
		x.st.HostState = StateRestoring
	}
	code := 0
	if c, detail := x.store.CheckLockTxAndChild(x.ctx, x.r); c == tx.CodeChildStillRunning {
		x.res.ErrorCode, x.res.Error = c, detail
		return x.finish(3)
	} else if c != "" {
		code = 1
		x.res.Notice = strings.TrimPrefix(x.res.Notice+"; ", "; ") + "--apply stops here: " + detail
	}
	phases := x.selected(phase)
	if x.st.HostState == StateConverged && phase == "all" {
		phases = Phases
	}
	probeSteps := func(p string, steps []step) {
		for _, s := range steps {
			cr := x.dryStep(s)
			x.res.Checks = append(x.res.Checks, cr)
			if cr.Status == StatusGate {
				x.res.Gates = append(x.res.Gates, Gate{ID: s.gate, Phase: p, Reason: cr.Detail, Command: cr.Command})
			}
			if cr.Status == StatusGate || cr.Status == StatusFail {
				code = 1
			}
		}
	}
	for _, p := range x.finished(phases) {
		probeSteps(p, x.securitySteps(p))
	}
	for _, p := range phases {
		x.res.PhasesRun = append(x.res.PhasesRun, p)
		probeSteps(p, x.steps(p))
	}
	return x.finish(code)
}

// finished lists the completed phases this run would skip.
func (x *run) finished(selected []string) []string {
	out := []string{}
	for _, p := range Phases {
		if contains(x.st.CompletedPhases, p) && !contains(selected, p) {
			out = append(out, p)
		}
	}
	return out
}

func (x *run) dryStep(s step) CheckResult {
	cr := CheckResult{ID: s.id, Phase: s.phase, Name: s.name}
	if s.hardware && x.opts.VMTarget != "" {
		cr.Status, cr.Detail = StatusVMSkipped, "hardware-only check skipped on --vm-target "+x.opts.VMTarget
		return cr
	}
	if s.plan != "" {
		cr.Status, cr.Detail = StatusPlanned, s.plan
		return cr
	}
	if s.check == nil {
		cr.Status, cr.Detail = StatusPlanned, s.actionText()
		return cr
	}
	ctx, cancel := x.probeCtx()
	ok, detail := s.check(ctx)
	cancel()
	cr.Detail = detail
	switch {
	case ok:
		cr.Status = StatusPass
	case s.hasAction():
		cr.Status, cr.Detail = StatusWouldFix, detail+"; would run "+s.actionText()
	case s.gates(detail):
		cr.Status, cr.Gate, cr.Command = StatusGate, s.gate, s.gateCommand(detail)
	default:
		cr.Status = StatusFail
	}
	return cr
}

func (x *run) apply(phase string) (*Result, int, error) {
	if code, detail := x.store.CheckLockTxAndChild(x.ctx, x.r); code != "" {
		x.res.ErrorCode, x.res.Error = code, detail
		x.res.HostState = x.st.HostState
		return x.finish(3)
	}
	// H14: a new restore on a converged host starts a fresh cycle.
	if x.st.HostState == StateConverged && phase == "all" {
		x.st.CompletedPhases, x.st.SecretsReady, x.st.DoctorOK = []string{}, false, false
	}
	// H3/H9/H20/H26 restore_start, H35 human_gate_cleared once the gate re-probes clean.
	x.st.HostState, x.st.VMTarget, x.st.CopyOf = StateRestoring, x.opts.VMTarget, x.opts.copyID()
	x.st.PendingGate = nil
	selected := x.selected(phase)
	// A finished phase is skipped, but its security steps can be undone later.
	// One that no longer holds reopens the phase, before anything else runs.
	for _, p := range x.finished(selected) {
		outcome, gate, err := x.runSteps(p, x.securitySteps(p))
		if err == nil && outcome == StatusPass {
			continue
		}
		x.st.CompletedPhases = slices.DeleteFunc(x.st.CompletedPhases, func(done string) bool { return done == p })
		if p == "secrets" {
			x.st.SecretsReady = false
		}
		return x.stop(p, outcome, gate, err)
	}
	for _, p := range selected {
		// I9 ordering: daemons never run before a passing secrets phase.
		if p == "daemons" && !(x.st.SecretsReady && contains(x.st.CompletedPhases, "secrets")) {
			x.res.ErrorCode = CodeSecretsNotReady
			x.res.Error = "daemons phase refused: secrets phase (1Password Connect /heartbeat 200) has not passed"
			return x.saveAndFinish(3)
		}
		x.res.PhasesRun = append(x.res.PhasesRun, p)
		outcome, gate, err := x.runPhase(p)
		if err != nil || outcome != StatusPass {
			return x.stop(p, outcome, gate, err)
		}
		if p == "secrets" {
			x.st.SecretsReady = true
		}
		if !contains(x.st.CompletedPhases, p) {
			x.st.CompletedPhases = append(x.st.CompletedPhases, p)
		}
		if err := saveState(x.r, x.store, x.st, x.now()); err != nil {
			return x.res.fail(CodeStateIO, err)
		}
	}
	for _, p := range Phases {
		if !contains(x.st.CompletedPhases, p) {
			return x.saveAndFinish(0) // a single --phase run finished; restore is not complete yet
		}
	}
	// H31 restore_ok only when secrets_ready && doctor_ok, else H31r.
	if !(x.st.SecretsReady && x.st.DoctorOK) {
		x.res.ErrorCode = CodeRestoreUnverified
		x.res.Error = fmt.Sprintf("refusing converged: secrets_ready=%t doctor_ok=%t", x.st.SecretsReady, x.st.DoctorOK)
		return x.saveAndFinish(3)
	}
	x.st.HostState = StateConverged
	return x.saveAndFinish(0)
}

// stop saves and reports a phase that ended on an error, a gate or a failure.
func (x *run) stop(p, outcome string, gate *Gate, err error) (*Result, int, error) {
	switch {
	case errors.Is(err, tx.ErrApplyLockHeld):
		x.res.ErrorCode, x.res.Error = tx.CodeApplyLockHeld, err.Error()
		return x.saveAndFinish(3)
	case errors.Is(err, tx.ErrUnfinishedTx):
		x.res.ErrorCode, x.res.Error = tx.CodeUnfinishedTxExists, err.Error()
		return x.saveAndFinish(3)
	case err != nil:
		x.res.ErrorCode, x.res.Error = CodeStateIO, err.Error()
		return x.saveAndFinish(2)
	case outcome == StatusGate:
		// H34 human_gate_hit, or H38 when the same gate is still pending.
		x.st.HostState, x.st.PendingGate = StateAwaitingHuman, gate
		x.res.Gates = append(x.res.Gates, *gate)
		x.res.ErrorCode, x.res.Error = tx.CodeHumanGateRequired, gate.Reason
		return x.saveAndFinish(5)
	}
	// H32 restore_fail.
	x.st.HostState = StateDegraded
	x.res.ErrorCode = CodePhaseFailed
	if x.res.Error == "" {
		x.res.Error = "phase " + p + " failed"
	}
	return x.saveAndFinish(4)
}

func (x *run) saveAndFinish(code int) (*Result, int, error) {
	if err := saveState(x.r, x.store, x.st, x.now()); err != nil {
		return x.res.fail(CodeStateIO, err)
	}
	return x.finish(code)
}

// runPhase runs one phase's steps in order and stops at the first gate or failure.
func (x *run) runPhase(p string) (string, *Gate, error) {
	if p == "verify" {
		x.st.DoctorOK = false
	}
	if p == "secrets" {
		x.st.SecretsReady = false
	}
	return x.runSteps(p, x.steps(p))
}

// runSteps runs steps of one phase and stops at the first gate or failure.
func (x *run) runSteps(p string, steps []step) (string, *Gate, error) {
	for _, s := range steps {
		cr, err := x.applyStep(s)
		if x.ctx.Err() != nil && err == nil {
			cr.Status, cr.Gate, cr.Command = StatusFail, "", ""
			cr.Detail = "stopped by Ctrl-C or a signal; run the same command to go on"
		}
		if x.leftover != "" {
			cr.Status, cr.Detail = StatusFail, x.leftover
		}
		x.res.Checks = append(x.res.Checks, cr)
		if err != nil {
			_ = x.closeTx(true, CodePhaseFailed, err.Error())
			return "", nil, err
		}
		switch cr.Status {
		case StatusGate:
			if err := x.closeTx(false, tx.CodeHumanGateRequired, cr.Detail); err != nil {
				return "", nil, err
			}
			return StatusGate, &Gate{ID: s.gate, Phase: p, Reason: cr.Detail, Command: cr.Command}, nil
		case StatusFail:
			x.res.Error = s.id + ": " + cr.Detail
			if err := x.closeTx(true, CodePhaseFailed, cr.Detail); err != nil {
				return "", nil, err
			}
			return StatusFail, nil, nil
		}
		if s.id == "vfy-doctor" && cr.Status == StatusPass {
			x.st.DoctorOK = true
		}
		if s.id == "pkg-free-space" && !x.st.PackagesSpaceOK {
			// Saved now: a run that is killed later has less free space, and that is no reason for the gate.
			x.st.PackagesSpaceOK = true
			if err := saveState(x.r, x.store, x.st, x.now()); err != nil {
				return "", nil, err
			}
		}
	}
	return StatusPass, nil, x.closeTx(false, "", "")
}

func (x *run) applyStep(s step) (CheckResult, error) {
	cr := CheckResult{ID: s.id, Phase: s.phase, Name: s.name}
	if s.hardware && x.opts.VMTarget != "" {
		cr.Status, cr.Detail = StatusVMSkipped, "hardware-only check skipped on --vm-target "+x.opts.VMTarget
		return cr, nil
	}
	if s.check != nil {
		ctx, cancel := x.probeCtx()
		ok, detail := s.check(ctx)
		cancel()
		cr.Detail = detail
		if ok {
			cr.Status = StatusPass
			return cr, nil
		}
		if !s.hasAction() {
			if s.gates(detail) {
				cr.Status, cr.Gate, cr.Command = StatusGate, s.gate, s.gateCommand(detail)
			} else {
				cr.Status = StatusFail
			}
			return cr, nil
		}
	}
	if s.run != nil {
		// Custom steps (jobs apply, backup check) own their own tx handling.
		if s.ownsTx {
			if err := x.closeTx(false, "", ""); err != nil {
				return cr, err
			}
		}
		ctx, cancel := x.actionCtx()
		if s.ownsTx {
			// Its own rollback needs a live context, so Ctrl-C waits for this step.
			cancel()
			ctx, cancel = context.WithTimeout(context.WithoutCancel(x.ctx), x.opts.ActionTimeout)
		}
		status, detail, gate := s.run(ctx)
		cancel()
		cr.Status, cr.Detail = status, detail
		if gate != nil {
			cr.Status, cr.Gate, cr.Command, cr.Detail = StatusGate, s.gate, gate.Command, gate.Reason
		}
		return cr, nil
	}
	if err := x.openTx(s.phase); err != nil {
		return cr, err
	}
	res, err := x.journaled(s)
	if err != nil {
		return cr, err
	}
	missing := ""
	if s.after != nil && x.ctx.Err() == nil && x.leftover == "" {
		missing = s.after()
	}
	if missing != "" && res.Err == nil && res.ExitCode == 0 {
		cr.Status, cr.Detail = StatusFail, missing+"; "+s.actionText()+" exited 0"
		return cr, nil
	}
	if res.Err != nil || res.ExitCode != 0 {
		cr.Status, cr.Detail = StatusFail, strings.TrimPrefix(missing+"; ", "; ")+fmt.Sprintf("%s exited %d: %s", s.actionText(), res.ExitCode, errText(res))
		return cr, nil
	}
	if s.check == nil {
		cr.Status, cr.Detail = StatusApplied, s.actionText()
		return cr, nil
	}
	ctx, cancel := x.probeCtx()
	ok, detail := s.check(ctx)
	cancel()
	if !ok {
		cr.Status, cr.Detail = StatusFail, "still failing after "+s.actionText()+": "+detail
		return cr, nil
	}
	cr.Status, cr.Detail = StatusFixed, s.actionText()
	return cr, nil
}

func errText(res probe.CmdResult) string {
	if res.Err != nil {
		return res.Err.Error()
	}
	return strings.TrimSpace(printable(res.Stderr))
}

// stillLives names what is left of the command of this run after SIGKILL. A process that got it can need a moment to go.
func (x *run) stillLives() string {
	for end := time.Now().Add(time.Second); ; time.Sleep(50 * time.Millisecond) {
		msg := tx.LeftoverChild(context.WithoutCancel(x.ctx), x.r, x.j)
		if msg == "" || time.Now().After(end) {
			return msg
		}
	}
}

// journaled records the step in_progress, runs it, and records the outcome.
func (x *run) journaled(s step) (probe.CmdResult, error) {
	priv := "user"
	if s.verb != "" {
		priv = "estate-root"
	}
	rec := tx.StepRecord{
		ID: s.id, Target: "restore/" + s.phase, Action: "restore_step", Subject: s.actionText(),
		Privilege: priv, EstateRootVerb: s.verb, RollbackKind: "none",
		Status: tx.StepInProgress, StartedAt: x.now().UTC().Format(time.RFC3339),
	}
	x.j.Steps = append(x.j.Steps, rec)
	i := len(x.j.Steps) - 1
	if err := x.store.SaveJournal(x.j); err != nil {
		return probe.CmdResult{}, err
	}
	ctx, cancel := x.actionCtx()
	var p *progress
	ctx = tx.OnChildStart(ctx, func(pgid int, start string) error {
		if p != nil {
			p.root.Store(int64(pgid))
		}
		x.j.Steps[i].ChildPGID, x.j.Steps[i].ChildStart = pgid, start
		return x.store.SaveJournal(x.j)
	})
	if s.phase == "packages" && x.opts.Progress != nil {
		var err error
		if p, err = newProgress(x.opts.Progress, x.store.StateDir, s.id, x.landed, x.oldestAtWork); err != nil {
			cancel()
			return probe.CmdResult{}, err
		}
		defer p.close()
		ctx = tx.TeeOutput(ctx, &progressStream{p: p}, &progressStream{p: p})
	}
	var res probe.CmdResult
	if s.verb != "" {
		res = x.r.EstateRoot(ctx, false, s.verb, s.args...)
	} else {
		res = x.r.RunMutate(ctx, s.user[0], s.user[1:]...)
	}
	cancel()
	if errors.Is(res.Err, context.Canceled) || errors.Is(res.Err, context.DeadlineExceeded) {
		if x.leftover = x.stillLives(); x.leftover != "" {
			return res, nil // closeTx saves the open journal
		}
	}
	x.j.Steps[i].FinishedAt = x.now().UTC().Format(time.RFC3339)
	x.j.Steps[i].Status = tx.StepApplied
	if res.Err != nil || res.ExitCode != 0 {
		x.j.Steps[i].Status, x.j.Steps[i].Error = tx.StepFailed, errText(res)
	}
	return res, x.store.SaveJournal(x.j)
}
