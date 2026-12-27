package upgrade

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/tx"
)

var ErrProcessKilled = errors.New("process_killed")

type LockInfo struct {
	PID       int    `json:"pid"`
	PlanID    string `json:"plan_id"`
	StartedAt string `json:"started_at"`
}

type TxStep struct {
	ID             string   `json:"id"`
	Layer          string   `json:"layer"`
	Action         string   `json:"action"`
	Subject        string   `json:"subject"`
	Privilege      string   `json:"privilege"`
	EstateRootVerb string   `json:"estate_root_verb,omitempty"`
	RollbackKind   string   `json:"rollback_kind,omitempty"`
	Args           []string `json:"args,omitempty"`
	PriorValue     string   `json:"prior_value,omitempty"`
	TargetVersion  string   `json:"target_version,omitempty"`
	Status         string   `json:"status"`
	Error          string   `json:"error,omitempty"`
}

type TxJournal struct {
	SchemaVersion int      `json:"schema_version"`
	RunID         string   `json:"run_id,omitempty"`
	PlanID        string   `json:"plan_id"`
	Kind          string   `json:"kind"`
	State         string   `json:"state"`
	HostState     string   `json:"host_state"`
	SnapshotName  string   `json:"snapshot_name,omitempty"`
	StartedAt     string   `json:"started_at"`
	UpdatedAt     string   `json:"updated_at"`
	ErrorCode     string   `json:"error_code,omitempty"`
	Steps         []TxStep `json:"steps"`
}

type TxManager interface {
	HasLock() (bool, int, string, error)
	FindUnfinishedTx() (string, string, error)
	AcquireLock(planID string) error
	ReleaseLock(planID string) error
	SaveJournal(j *TxJournal) error
	LoadJournal(planID string) (*TxJournal, error)
}

type FileTxStore struct {
	StateDir   string
	mu         sync.Mutex
	lock       *tx.Lock
	lockPlanID string
}

func NewFileTxStore(stateDir string) *FileTxStore {
	return &FileTxStore{StateDir: stateDir}
}

func (s *FileTxStore) store() *tx.Store { return &tx.Store{StateDir: s.StateDir} }

func (s *FileTxStore) txDir() string { return filepath.Join(s.StateDir, "tx") }

func (s *FileTxStore) HasLock() (bool, int, string, error) {
	held, err := s.store().IsLockHeld()
	return held, 0, "", err
}

func (s *FileTxStore) CheckUnfinishedTx() (string, string) {
	return s.store().CheckUnfinishedTx()
}

func (s *FileTxStore) FindUnfinishedTx() (string, string, error) {
	unfin, err := s.store().UnfinishedJournals()
	if err != nil {
		return "", "", err
	}
	if len(unfin) > 0 {
		return unfin[0].PlanID, string(unfin[0].EffectiveState()), nil
	}
	return "", "", nil
}

func (s *FileTxStore) AcquireLock(planID string) error {
	l, err := s.store().AcquireLock(planID, planID, "upgrade")
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.lock, s.lockPlanID = l, planID
	s.mu.Unlock()
	return nil
}

func (s *FileTxStore) ReleaseLock(planID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil {
		return nil
	}
	if planID != "" && s.lockPlanID != "" && s.lockPlanID != planID {
		return fmt.Errorf("apply.lock held by %s, not %s", s.lockPlanID, planID)
	}
	err := s.lock.Release()
	s.lock, s.lockPlanID = nil, ""
	return err
}

func (s *FileTxStore) SaveJournal(j *TxJournal) error {
	if err := os.MkdirAll(s.txDir(), 0o700); err != nil {
		return err
	}
	fileID := j.PlanID
	if j.RunID != "" {
		fileID = j.RunID
	}
	j.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.txDir(), ".tx-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		cleanup()
		return err
	}
	return os.Rename(tmpName, filepath.Join(s.txDir(), fileID+".json"))
}

func (s *FileTxStore) LoadJournal(planID string) (*TxJournal, error) {
	b, err := os.ReadFile(filepath.Join(s.txDir(), planID+".json"))
	if errors.Is(err, os.ErrNotExist) {
		if j, lerr := s.store().LoadJournal(planID); lerr == nil {
			b, err = os.ReadFile(filepath.Join(s.txDir(), j.EffectiveRunID()+".json"))
		}
	}
	if err != nil {
		return nil, err
	}
	var j TxJournal
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, err
	}
	return &j, nil
}
