package tx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// LockInfo is informational text inside apply.lock; no decision reads it.
type LockInfo struct {
	PID       int    `json:"pid"`
	PlanID    string `json:"plan_id"`
	Verb      string `json:"verb"`
	StartedAt string `json:"started_at"`
	RunID     string `json:"run_id,omitempty"`
}

// Lock holds an open flock(LOCK_EX) descriptor on apply.lock until Release.
type Lock struct {
	mu   sync.Mutex
	file *os.File
}

func (l *Lock) UpdateInfo(info LockInfo) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return errors.New("lock already released")
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	if err = l.file.Truncate(0); err != nil {
		return err
	}
	if _, err = l.file.WriteAt(append(data, '\n'), 0); err != nil {
		return err
	}
	return l.file.Sync()
}

func (l *Lock) Release() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

func (s *Store) AcquireLock(runID, planID, verb string) (*Lock, error) {
	if err := os.MkdirAll(s.StateDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.LockPath(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(int(f.Fd()))
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("%w: %s", ErrApplyLockHeld, s.LockHeldText())
		}
		return nil, err
	}
	l := &Lock{file: f}
	_ = l.UpdateInfo(LockInfo{PID: os.Getpid(), RunID: runID, PlanID: planID, Verb: verb, StartedAt: s.now().Format(time.RFC3339)})
	return l, nil
}

func (s *Store) IsLockHeld() (bool, error) {
	f, err := os.Open(s.LockPath())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return true, nil
		}
		return false, err
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false, nil
}

// LockHeldText says which run holds apply.lock and since when. Mini Host shows both to a person.
func (s *Store) LockHeldText() string {
	var info LockInfo
	data, err := os.ReadFile(s.LockPath())
	if err != nil || json.Unmarshal(data, &info) != nil || info.Verb == "" || info.StartedAt == "" {
		return "another minihost run is in progress (apply.lock held)"
	}
	return fmt.Sprintf("another minihost run is in progress: minihost %s since %s", info.Verb, info.StartedAt)
}

func RollbackHint(j *Journal) string {
	st, flag := j.EffectiveState(), ""
	if j.ErrorCode == "manual_rollback_required" || strings.HasPrefix(j.Verb, "device ") || j.Kind == "upgrade" || (st == StatePartialFailed && j.Kind != "" && j.Kind != "apply") || (st != StatePreflightOK && st != StateApplying && st != StateVerifying && st != StateRollingBack && st != StatePartialFailed) {
		flag = " --ack-reset"
	}
	return fmt.Sprintf("minihost rollback %s%s --apply --plan-id %s", j.EffectiveRunID(), flag, j.PlanID)
}

func (s *Store) CheckUnfinishedTx() (string, string) {
	unfin, err := s.UnfinishedJournals()
	if err != nil {
		return CodeUnfinishedTxExists, err.Error()
	}
	if len(unfin) == 0 {
		return "", ""
	}
	j := unfin[0]
	st := string(j.EffectiveState())
	if st == "" {
		st = "missing"
	}
	return CodeUnfinishedTxExists, fmt.Sprintf("unfinished tx %s (plan %s, %s); run: %s", j.EffectiveRunID(), j.PlanID, st, RollbackHint(j))
}

func (s *Store) CheckLockAndTx() (string, string) {
	if held, err := s.IsLockHeld(); err != nil {
		return CodeApplyLockHeld, err.Error()
	} else if held {
		return CodeApplyLockHeld, s.LockHeldText()
	}
	return s.CheckUnfinishedTx()
}

// EnsureStateDir is unused by read-only paths; callers invoke it only when writing.
func (s *Store) ensureBackupDir(planID string) (string, error) {
	if err := validatePlanID(planID); err != nil {
		return "", err
	}
	dir := s.BackupDir(planID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Clean(dir), nil
}
