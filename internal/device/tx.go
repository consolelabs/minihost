package device

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

type TxManager interface {
	CheckReady() error
	Acquire(planID, verb, target string) (TxHandle, error)
}

type TxHandle interface {
	PlanID() string
	BackupDir() string
	BackupFile(path string) error
	RestoreFile(path string, w Writer) error
	RecordStep(name, status, detail string) error
	SetStatus(status, errCode string) error
	Release() error
}

type Writer interface {
	RunMutating(ctx context.Context, name string, args ...string) probe.CmdResult
	WriteFileAtomic(path string, data []byte, perm os.FileMode) error
	RemoveFile(path string) error
	ReadFile(path string) ([]byte, error)
	MkdirAll(path string, perm os.FileMode) error
}

type txStepRecord struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	At     string `json:"at"`
}

type txJournal struct {
	RunID     string         `json:"run_id,omitempty"`
	PlanID    string         `json:"plan_id"`
	Verb      string         `json:"verb"`
	Target    string         `json:"target"`
	Status    string         `json:"status"`
	ErrorCode string         `json:"error_code,omitempty"`
	UpdatedAt string         `json:"updated_at"`
	Steps     []txStepRecord `json:"steps"`
}

type LocalTxManager struct {
	StateDir string
}

func (m *LocalTxManager) store() *tx.Store { return &tx.Store{StateDir: m.StateDir} }
func (m *LocalTxManager) txDir() string    { return filepath.Join(m.StateDir, "tx") }

func (m *LocalTxManager) CheckReady() error {
	if m.StateDir == "" {
		return errors.New("state directory is empty")
	}
	code, msg := m.store().CheckLockAndTx()
	if code == tx.CodeApplyLockHeld {
		return fmt.Errorf("%w: %s", ErrApplyLockHeld, msg)
	} else if code == tx.CodeUnfinishedTxExists {
		return fmt.Errorf("%w: %s", ErrUnfinishedTx, msg)
	}
	return nil
}

func (m *LocalTxManager) Acquire(planID, verb, target string) (TxHandle, error) {
	if m.StateDir == "" {
		return nil, errors.New("state directory is empty")
	}
	st := m.store()
	runID := st.NewRunID(verb)
	lock, err := st.AcquireLock(runID, planID, verb)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrApplyLockHeld, err)
	}
	if code, msg := st.CheckUnfinishedTx(); code != "" {
		_ = lock.Release()
		return nil, fmt.Errorf("%w: %s", ErrUnfinishedTx, msg)
	}
	backupDir := filepath.Join(m.StateDir, "backups", runID)
	for _, dir := range []string{m.StateDir, m.txDir(), backupDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			_ = lock.Release()
			return nil, err
		}
	}
	h := &localTxHandle{
		mgr:         m,
		lock:        lock,
		planID:      planID,
		backupDir:   backupDir,
		journalPath: filepath.Join(m.txDir(), runID+".json"),
		journal: txJournal{
			RunID: runID, PlanID: planID, Verb: verb, Target: target,
			Status: "preflight_ok", UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			Steps: []txStepRecord{},
		},
	}
	if err := h.flush(); err != nil {
		_ = lock.Release()
		return nil, err
	}
	return h, nil
}

type localTxHandle struct {
	mgr         *LocalTxManager
	lock        *tx.Lock
	planID      string
	backupDir   string
	journalPath string
	journal     txJournal
}

func (h *localTxHandle) PlanID() string    { return h.planID }
func (h *localTxHandle) BackupDir() string { return h.backupDir }

func backupKey(path string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(path)))
	return hex.EncodeToString(sum[:8]) + "-" + filepath.Base(path)
}

func (h *localTxHandle) BackupFile(path string) error {
	key := backupKey(path)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return writeAtomicRaw(filepath.Join(h.backupDir, key+".absent"), []byte(path+"\n"), 0o600)
	}
	if err != nil {
		return err
	}
	return writeAtomicRaw(filepath.Join(h.backupDir, key+".bak"), b, 0o600)
}

func (h *localTxHandle) RestoreFile(path string, w Writer) error {
	key := backupKey(path)
	if _, err := os.Stat(filepath.Join(h.backupDir, key+".absent")); err == nil {
		return w.RemoveFile(path)
	}
	b, err := os.ReadFile(filepath.Join(h.backupDir, key+".bak"))
	if err != nil {
		return fmt.Errorf("missing or unreadable backup for %s: %w", path, err)
	}
	return w.WriteFileAtomic(path, b, 0o600)
}

func (h *localTxHandle) RecordStep(name, status, detail string) error {
	h.journal.Steps = append(h.journal.Steps, txStepRecord{
		Name: name, Status: status, Detail: detail, At: time.Now().UTC().Format(time.RFC3339),
	})
	h.journal.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return h.flush()
}

func (h *localTxHandle) SetStatus(status, errCode string) error {
	h.journal.Status = status
	h.journal.ErrorCode = errCode
	h.journal.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return h.flush()
}

func (h *localTxHandle) Release() error {
	return h.lock.Release()
}

func (h *localTxHandle) flush() error {
	b, err := json.MarshalIndent(h.journal, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicRaw(h.journalPath, append(b, '\n'), 0o600)
}

func isProtectedTarget(cfg *config.Config, raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if _, after, ok := strings.Cut(s, "@"); ok {
		s = after
	}
	if host, _, ok := strings.Cut(s, ":"); ok {
		s = host
	}
	s = strings.TrimSuffix(s, ".")
	if short, _, ok := strings.Cut(s, "."); ok && cfg.Protects(short) {
		return true
	}
	return cfg.Protects(s)
}

// protectedAs says why --apply does not start, or "" when no name of the devices is protected. A command has only one name in it, so
// checkMutatingCmd alone would miss a device that is protected by another one.
func protectedAs(cfg *config.Config, devices ...config.DeviceSpec) string {
	for _, d := range devices {
		for _, name := range []string{d.ID, d.TailscaleName, d.SecondaryTS, d.SSHAlias} {
			if name != "" && isProtectedTarget(cfg, name) {
				return fmt.Sprintf("%s is protected, so --apply does not change it. Protected are the names in protected_devices of %s, or without that line each device of %s", name, config.HostToolsFile, config.ManifestFile)
			}
		}
	}
	return ""
}

func checkMutatingCmd(cfg *config.Config, name string, args []string) error {
	base := filepath.Base(name)
	switch base {
	case "tailscale-admin":
		if len(args) == 0 {
			return errors.New("refused tailscale-admin without subcommand")
		}
		switch args[0] {
		case "devices", "mint-authkey":
			return nil
		case "set-ip", "delete-device":
			if len(args) < 2 || isProtectedTarget(cfg, args[1]) {
				return fmt.Errorf("refused tailscale-admin %s on protected or empty host", args[0])
			}
			return nil
		}
		return fmt.Errorf("refused tailscale-admin subcommand %q", args[0])
	case "runnerpool":
		if len(args) < 2 || args[0] != "node" {
			return errors.New("refused runnerpool outside node subcommands")
		}
		sub := args[1]
		switch sub {
		case "ls", "inspect":
			return nil
		case "drain", "resume", "rm", "add":
			if sub == "rm" {
				for _, a := range args[2:] {
					if a == "--force" || a == "-force" {
						return errors.New("refused runnerpool node rm --force")
					}
				}
			}
			if len(args) < 3 || isProtectedTarget(cfg, args[2]) {
				return fmt.Errorf("refused runnerpool node %s on protected or empty host", sub)
			}
			return nil
		}
		return fmt.Errorf("refused runnerpool node subcommand %q", sub)
	case "ssh":
		batch := false
		for i := 0; i < len(args); i++ {
			a := args[i]
			if a == "-oBatchMode=yes" || (a == "-o" && i+1 < len(args) && args[i+1] == "BatchMode=yes") {
				batch = true
			}
			if a == "-o" && i+1 < len(args) {
				i++
				continue
			}
			if strings.HasPrefix(a, "-") {
				continue
			}
			if !batch {
				return errors.New("refused ssh without -o BatchMode=yes")
			}
			if isProtectedTarget(cfg, a) {
				return fmt.Errorf("refused mutating ssh against protected host %q", a)
			}
			return nil
		}
		return errors.New("refused ssh without target host")
	}
	return fmt.Errorf("refused mutating command %q", base)
}

func runWithProcessGroup(ctx context.Context, cfg *config.Config, name string, args ...string) probe.CmdResult {
	if err := gate.Cmd(ctx, cfg, &probe.OSRunner{}, name, args...); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	cmd := exec.Command(name, args...)
	cmd.Env = gate.Environ(name)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Start(); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		res := probe.CmdResult{Stdout: out.String(), Stderr: errb.String()}
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				res.ExitCode = ee.ExitCode()
			} else {
				res.ExitCode, res.Err = 2, err
			}
		}
		return res
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		<-done
		return probe.CmdResult{Stdout: out.String(), Stderr: errb.String(), ExitCode: -1, Err: ctx.Err()}
	}
}

// OSWriter changes the host. Cfg names the devices that it must leave alone: without it each one is.
type OSWriter struct{ Cfg *config.Config }

func (w *OSWriter) RunMutating(ctx context.Context, name string, args ...string) probe.CmdResult {
	if err := checkMutatingCmd(w.Cfg, name, args); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	return runWithProcessGroup(ctx, w.Cfg, name, args...)
}

func (w *OSWriter) WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := config.ScanSecretsString(string(data)); err != nil {
		return fmt.Errorf("refused write containing raw secret: %w", err)
	}
	return writeAtomicRaw(path, data, perm)
}

func (w *OSWriter) RemoveFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (w *OSWriter) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (w *OSWriter) MkdirAll(path string, perm os.FileMode) error { return os.MkdirAll(path, perm) }

func writeAtomicRaw(path string, data []byte, perm os.FileMode) error {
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
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
