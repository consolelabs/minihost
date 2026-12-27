package tx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/consolelabs/minihost/internal/probe"
)

var protectedRootPrefixes = []string{
	"/Library/LaunchDaemons",
	"/usr/local/libexec/mini-root",
	"/etc/sudoers",
	"/etc/sudoers.d",
	"/var/db/estate-root",
}

func isProtectedRootPath(p string) bool {
	clean := filepath.Clean(p)
	for _, pref := range protectedRootPrefixes {
		if clean == pref || strings.HasPrefix(clean, pref+"/") {
			return true
		}
	}
	return false
}

// BackupUserFile saves a user-owned file or symlink record into backups/<plan_id>/.
// Root paths and root-owned files under OSRunner are strictly refused.
func (s *Store) BackupUserFile(planID, origPath string, runner Runner) (BackupEntry, error) {
	clean := filepath.Clean(origPath)
	if isProtectedRootPath(clean) {
		return BackupEntry{}, fmt.Errorf("%w: %s", ErrProtectedRootBackup, clean)
	}
	st, err := runner.Stat(clean)
	if err != nil {
		return BackupEntry{}, err
	}
	if !st.Exists {
		return BackupEntry{OriginalPath: clean, Existed: false}, nil
	}
	if _, isOS := runner.(*OSRunner); isOS && st.UID == 0 {
		return BackupEntry{}, fmt.Errorf("%w: root-owned %s", ErrProtectedRootBackup, clean)
	}
	if st.IsSymlink {
		sr, ok := runner.(probe.SymlinkReader)
		if !ok {
			return BackupEntry{}, fmt.Errorf("runner cannot read symlink %s", clean)
		}
		target, err := sr.Readlink(clean)
		if err != nil {
			return BackupEntry{}, err
		}
		return BackupEntry{
			OriginalPath: clean,
			Existed:      true,
			IsSymlink:    true,
			LinkTarget:   target,
		}, nil
	}
	data, err := runner.ReadFile(clean)
	if err != nil {
		return BackupEntry{}, err
	}
	dir, err := s.ensureBackupDir(planID)
	if err != nil {
		return BackupEntry{}, err
	}
	sum := sha256.Sum256([]byte(clean))
	rel := hex.EncodeToString(sum[:6]) + "-" + filepath.Base(clean)
	dest := filepath.Join(dir, rel)
	if _, err := os.Stat(dest); err != nil {
		if !os.IsNotExist(err) {
			return BackupEntry{}, err
		}
		if err := writeFileExclusiveLocal(dest, data, 0o600); err != nil && !os.IsExist(err) {
			return BackupEntry{}, err
		}
	}
	mode := uint32(st.Mode)
	if mode == 0 {
		mode = 0o644
	}
	return BackupEntry{
		OriginalPath: clean,
		BackupRel:    rel,
		Existed:      true,
		Mode:         mode,
	}, nil
}

// RestoreUserFile restores one BackupEntry through runner.
func (s *Store) RestoreUserFile(planID string, entry BackupEntry, runner Runner) error {
	clean := filepath.Clean(entry.OriginalPath)
	if isProtectedRootPath(clean) {
		return fmt.Errorf("%w: %s", ErrProtectedRootBackup, clean)
	}
	if !entry.Existed {
		err := runner.RemoveFile(clean)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if entry.IsSymlink {
		if err := runner.RemoveFile(clean); err != nil && !os.IsNotExist(err) {
			return err
		}
		return runner.Symlink(entry.LinkTarget, clean)
	}
	if err := validatePlanID(planID); err != nil {
		return err
	}
	if entry.BackupRel == "" || strings.ContainsAny(entry.BackupRel, `/\`) {
		return fmt.Errorf("invalid backup entry relative path %q", entry.BackupRel)
	}
	data, err := os.ReadFile(filepath.Join(s.BackupDir(planID), entry.BackupRel))
	if err != nil {
		return err
	}
	mode := os.FileMode(entry.Mode)
	if mode == 0 {
		mode = 0o644
	}
	return runner.WriteFileAtomic(clean, data, mode)
}
