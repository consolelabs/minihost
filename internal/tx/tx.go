// Package tx provides the shared transaction journal, apply lock, user backup
// store, and guarded mutating runner used by apply, rollback, upgrade, and
// device lifecycle commands.
package tx

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// State names a transaction state in sm-apply (docs/design/STATE-MACHINES.md).
type State string

const (
	StateIdle          State = "idle"
	StatePlanned       State = "planned"
	StatePreflightOK   State = "preflight_ok"
	StateApplying      State = "applying"
	StateVerifying     State = "verifying"
	StateCommitted     State = "committed"
	StateRollingBack   State = "rolling_back"
	StateRolledBack    State = "rolled_back"
	StatePartialFailed State = "partial_failed"
)

// StepStatus tracks the execution outcome of one journaled step.
type StepStatus string

const (
	StepPending      StepStatus = "pending"
	StepInProgress   StepStatus = "in_progress"
	StepApplied      StepStatus = "applied"
	StepFailed       StepStatus = "failed"
	StepReverted     StepStatus = "reverted"
	StepRevertFailed StepStatus = "revert_failed"
)

// Deterministic error codes from docs/design/CLI-DESIGN.md.
const (
	CodeDiskMissing           = "disk_missing"
	CodeDiskUSBFallback       = "disk_usb_fallback"
	CodeDiskLinksNotRead      = "disk_links_not_read"
	CodeTailnetDown           = "tailnet_down"
	CodeBrewLockHeld          = "brew_lock_held"
	CodeApplyLockHeld         = "apply_lock_held"
	CodeUnfinishedTxExists    = "unfinished_tx_exists"
	CodeChildStillRunning     = "child_still_running"
	CodeDuplicateRootSlot     = "duplicate_root_slot"
	CodeEstateRootMissingVerb = "estate_root_missing_verb"
	CodeEstateRootDenied      = "estate_root_denied"
	CodeRootWallGap           = "root_wall_gap"
	CodeActiveCIJob           = "active_ci_job"
	CodeBadCodesign           = "bad_codesign"
	CodeDuplicateJob          = "duplicate_job"
	CodeDuplicateCheckFailed  = "duplicate_check_failed"
	CodeScriptMissing         = "script_missing"
	CodeSnapshotFailed        = "snapshot_failed"
	CodeHalfApplyRolledBack   = "half_apply_rolled_back"
	CodeRollbackFailed        = "rollback_failed"
	CodePlanIDRequired        = "plan_id_required"
	CodePlanIDMismatch        = "plan_id_mismatch"
	CodeTxAlreadyCommitted    = "tx_already_committed"
	CodeHumanGateRequired     = "human_gate_required"
)

var (
	ErrApplyLockHeld          = errors.New("apply lock held")
	ErrUnfinishedTx           = errors.New("unfinished transaction exists")
	ErrRawSudoRefused         = errors.New("raw sudo refused")
	ErrMissingEstateRootVerb  = errors.New("estate-root verb missing or disallowed")
	ErrCaddySlotDirectRefused = errors.New("caddy slot requires caddy-wall")
	ErrSudoersRefused         = errors.New("sudoers changes require human gate")
	ErrProtectedRootBackup    = errors.New("root path refused in user backup store")
)

var allowedTransitions = map[State]map[State]bool{
	StateIdle: {
		StatePlanned: true,
	},
	StatePlanned: {
		StatePreflightOK: true,
		StateIdle:        true,
	},
	StatePreflightOK: {
		StateApplying:      true, // A5
		StateRollingBack:   true, // A6 (first-step failure)
		StatePartialFailed: true, // A8
		StateIdle:          true, // A7
	},
	StateApplying: {
		StateApplying:      true, // A9
		StateVerifying:     true, // A10
		StateRollingBack:   true, // A11
		StatePartialFailed: true, // A12
	},
	StateVerifying: {
		StateCommitted:     true, // A13
		StateRollingBack:   true, // A14
		StatePartialFailed: true, // A15
	},
	StateRollingBack: {
		StateRolledBack:    true, // A16
		StatePartialFailed: true, // A17, A18
	},
	StatePartialFailed: {
		StateRollingBack: true, // recovery via minihost rollback
		StateRolledBack:  true, // A21
		StateIdle:        true, // A22 (--ack-reset)
	},
	StateCommitted: {
		StateIdle: true, // A19
	},
	StateRolledBack: {
		StateIdle: true, // A20
	},
}

// BackupEntry records one user-owned file saved prior to mutation.
type BackupEntry struct {
	OriginalPath string `json:"original_path"`
	BackupRel    string `json:"backup_rel,omitempty"`
	Existed      bool   `json:"existed"`
	IsSymlink    bool   `json:"is_symlink,omitempty"`
	LinkTarget   string `json:"link_target,omitempty"`
	Mode         uint32 `json:"mode,omitempty"`
}

// StepRecord captures one planned, executed, or reverted step in a journal.
type StepRecord struct {
	ID              string            `json:"id"`
	Target          string            `json:"target"`
	Action          string            `json:"action"`
	Subject         string            `json:"subject"`
	Privilege       string            `json:"privilege"`
	EstateRootVerb  string            `json:"estate_root_verb,omitempty"`
	RootSlot        string            `json:"root_slot,omitempty"`
	RollbackKind    string            `json:"rollback_kind"`
	RequiresBootout bool              `json:"requires_bootout,omitempty"`
	Status          StepStatus        `json:"status"`
	StartedAt       string            `json:"started_at,omitempty"`
	FinishedAt      string            `json:"finished_at,omitempty"`
	Error           string            `json:"error,omitempty"`
	Backups         []BackupEntry     `json:"backups,omitempty"`
	PriorJobState   string            `json:"prior_job_state,omitempty"`
	PriorSubjob     string            `json:"prior_subjob,omitempty"`
	Domain          string            `json:"domain,omitempty"`
	Meta            map[string]string `json:"meta,omitempty"`
	// The process group and start time of the command, saved before it starts.
	ChildPGID  int    `json:"child_pgid,omitempty"`
	ChildStart string `json:"child_start,omitempty"`
}

// HumanGate describes an action stopped with exit 5 for operator intervention.
type HumanGate struct {
	Code    string `json:"code"`
	Reason  string `json:"reason"`
	Command string `json:"command,omitempty"`
}

// Journal persists the state of one mutating minihost transaction on disk.
type Journal struct {
	SchemaVersion int          `json:"schema_version"`
	PlanID        string       `json:"plan_id"`
	Verb          string       `json:"verb"`
	Host          string       `json:"host"`
	State         State        `json:"state"`
	CreatedAt     string       `json:"created_at"`
	UpdatedAt     string       `json:"updated_at"`
	ArchivedAt    string       `json:"archived_at,omitempty"`
	BackupDir     string       `json:"backup_dir,omitempty"`
	ErrorCode     string       `json:"error_code,omitempty"`
	ErrorDetail   string       `json:"error_detail,omitempty"`
	Steps         []StepRecord `json:"steps"`
	RunID         string       `json:"run_id,omitempty"`
	Kind          string       `json:"kind,omitempty"`
	Status        string       `json:"status,omitempty"`
}

func (j *Journal) EffectiveRunID() string {
	if j.RunID != "" {
		return j.RunID
	}
	return j.PlanID
}

func (j *Journal) EffectiveState() State {
	if j.State != "" {
		return j.State
	}
	return State(j.Status)
}

// IsOpen reports whether a non-archived journal blocks subsequent mutations.
func (j *Journal) IsOpen() bool {
	if j.ArchivedAt != "" {
		return false
	}
	if j.State != "" && j.Status != "" {
		return IsUnfinished(j.State) || IsUnfinished(State(j.Status))
	}
	return IsUnfinished(j.EffectiveState())
}

// IsUnfinished reports whether a transaction state blocks subsequent mutations.
// Missing and unknown states count as open.
func IsUnfinished(s State) bool {
	switch s {
	case StateIdle, StatePlanned, StateCommitted, StateRolledBack, State("awaiting_human"), State("refused"), State("failed"):
		return false
	default:
		return true
	}
}

// Transition validates and applies a state change defined in sm-apply.
func (j *Journal) Transition(to State) error {
	next, ok := allowedTransitions[j.State]
	if !ok || !next[to] {
		return fmt.Errorf("illegal tx transition %s -> %s", j.State, to)
	}
	j.State = to
	return nil
}

// Store owns the local state directory holding apply.lock, tx journals, and user backups.
type Store struct {
	StateDir string
	Now      func() time.Time
}

// NewStore returns a Store rooted at <home>/.local/state/minihost.
func NewStore(home string) *Store {
	return &Store{
		StateDir: filepath.Join(home, ".local", "state", "minihost"),
		Now:      func() time.Time { return time.Now().UTC() },
	}
}

var runSeq atomic.Uint64

func (s *Store) NewRunID(verb string) string {
	tag := strings.ReplaceAll(strings.TrimSpace(verb), " ", "-")
	if tag == "" {
		tag = "run"
	}
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	return fmt.Sprintf("%s-%s-%06d-%x", tag, s.now().Format("20060102T150405Z"), runSeq.Add(1), rnd)
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) TxDir() string    { return filepath.Join(s.StateDir, "tx") }
func (s *Store) LockPath() string { return filepath.Join(s.StateDir, "apply.lock") }
func (s *Store) BackupDir(planID string) string {
	return filepath.Join(s.StateDir, "backups", planID)
}

func validatePlanID(planID string) error {
	if planID == "" || planID == "." || planID == ".." || strings.ContainsAny(planID, `/\`) {
		return fmt.Errorf("invalid plan id %q", planID)
	}
	return nil
}

func (s *Store) JournalPath(planID string) string {
	return filepath.Join(s.TxDir(), planID+".json")
}

// SaveJournal atomically writes a journal file with mode 0600 inside a 0700 tx directory.
func (s *Store) SaveJournal(j *Journal) error {
	fileID := j.EffectiveRunID()
	if err := validatePlanID(j.PlanID); err != nil {
		return err
	}
	if err := validatePlanID(fileID); fileID != j.PlanID && err != nil {
		return err
	}
	if err := os.MkdirAll(s.TxDir(), 0o700); err != nil {
		return err
	}
	ts := s.now().Format(time.RFC3339)
	if j.SchemaVersion == 0 {
		j.SchemaVersion = 1
	}
	if j.CreatedAt == "" {
		j.CreatedAt = ts
	}
	if j.Status != "" && j.State != "" {
		j.Status = string(j.State)
	}
	j.UpdatedAt = ts
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomicLocal(s.JournalPath(fileID), data, 0o600)
}

// ArchiveJournal closes a journal in place while keeping unknown fields and exact JSON numbers.
func (s *Store) ArchiveJournal(j *Journal) error {
	fileID := j.EffectiveRunID()
	if err := validatePlanID(fileID); err != nil {
		return err
	}
	path := s.JournalPath(fileID)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var raw map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return corruptJournalErr(path, err)
	}
	if raw == nil {
		return corruptJournalErr(path, errors.New("expected JSON object"))
	}
	ts := s.now().Format(time.RFC3339)
	if j.ArchivedAt == "" {
		j.ArchivedAt = ts
	}
	raw["state"], raw["archived_at"], raw["updated_at"] = string(StateIdle), j.ArchivedAt, ts
	if _, ok := raw["status"]; ok {
		raw["status"] = string(StateIdle)
	}
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicLocal(path, append(out, '\n'), 0o600)
}

func corruptJournalErr(path string, err error) error {
	return fmt.Errorf("corrupt tx journal %s: %w; inspect it and verify host state, then move it aside (mv %s %s.corrupt) to clear", path, err, path, path)
}

// LoadJournal reads and validates a persisted transaction journal.
func (s *Store) loadJournalFile(planID string) (*Journal, error) {
	if err := validatePlanID(planID); err != nil {
		return nil, err
	}
	path := s.JournalPath(planID)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var j Journal
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, corruptJournalErr(path, err)
	}
	if j.PlanID == "" {
		return nil, corruptJournalErr(path, errors.New("missing plan_id"))
	}
	if j.State == "" && j.Status != "" {
		j.State = State(j.Status)
	}
	if j.RunID == "" && planID != j.PlanID {
		j.RunID = planID
	}
	return &j, nil
}

func (s *Store) LoadJournal(id string) (*Journal, error) {
	if j, err := s.loadJournalFile(id); err == nil || !errors.Is(err, os.ErrNotExist) {
		return j, err
	}
	all, lerr := s.ListJournals()
	if lerr != nil {
		return nil, lerr
	}
	var first *Journal
	for _, c := range all {
		if c.PlanID == id && c.ArchivedAt == "" {
			if c.IsOpen() {
				return c, nil
			}
			if first == nil {
				first = c
			}
		}
	}
	if first != nil {
		return first, nil
	}
	return nil, fmt.Errorf("journal %s: %w", id, os.ErrNotExist)
}

// ListJournals returns all journals sorted newest first by UpdatedAt, tie-breaking by PlanID.
func (s *Store) ListJournals() ([]*Journal, error) {
	entries, err := os.ReadDir(s.TxDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []*Journal
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		j, err := s.loadJournalFile(id)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].EffectiveRunID() > out[j].EffectiveRunID()
	})
	return out, nil
}

// LatestJournal returns the newest non-archived journal, or newest overall if all are archived.
func (s *Store) LatestJournal() (*Journal, error) {
	all, err := s.ListJournals()
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, os.ErrNotExist
	}
	for _, j := range all {
		if j.IsOpen() {
			return j, nil
		}
	}
	for _, j := range all {
		if j.ArchivedAt == "" {
			return j, nil
		}
	}
	return all[0], nil
}

// UnfinishedJournals returns non-archived journals in states that block new applies.
func (s *Store) UnfinishedJournals() ([]*Journal, error) {
	all, err := s.ListJournals()
	if err != nil {
		return nil, err
	}
	var out []*Journal
	for _, j := range all {
		if j.IsOpen() {
			out = append(out, j)
		}
	}
	return out, nil
}

func writeFileAtomicLocal(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".minihost-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeFileExclusiveLocal(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".minihost-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Link(tmpName, path)
}
