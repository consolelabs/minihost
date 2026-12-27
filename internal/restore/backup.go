package restore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

func (x *run) backupPlan() string {
	b := x.cfg.Backup
	if b.SamplePath == "" {
		return "no [backup] sample_path declared"
	}
	return fmt.Sprintf("restore %s from %s (latest, --no-lock) into a temp dir and compare sha256 with the live file", b.SamplePath, b.ResticRepo)
}

// checkConfigArg rejects shell metacharacters and control characters. Plain
// spaces stay legal: each value is its own argv item.
func checkConfigArg(field, v string) error {
	if strings.ContainsAny(v, "|&;<>()$`\\\"'*?[]{}#~!") || strings.ContainsFunc(v, unicode.IsControl) {
		return fmt.Errorf("[backup] %s contains a shell metacharacter or control character", field)
	}
	return nil
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// backupCheck restores one declared sample path from the restic repo into a
// temp dir and compares its sha256 with the live file. --no-lock keeps the run
// read-only to the repo; restic resolves the password through op itself, so
// minihost never reads or prints it.
func (x *run) backupCheck(ctx context.Context) (string, string, *tx.HumanGate) {
	b := x.cfg.Backup
	if b.ResticRepo == "" || b.PasswordRef == "" || b.SamplePath == "" {
		return StatusFail, "[backup] needs restic_repo, password_ref, and sample_path", nil
	}
	if !filepath.IsAbs(b.SamplePath) || strings.ContainsFunc(b.PasswordRef, unicode.IsSpace) {
		return StatusFail, "[backup] sample_path must be absolute and password_ref must contain no whitespace", nil
	}
	for _, f := range [][2]string{{"restic_repo", b.ResticRepo}, {"restic_bin", b.ResticBin}, {"password_ref", b.PasswordRef}, {"sample_path", b.SamplePath}} {
		if err := checkConfigArg(f[0], f[1]); err != nil {
			return StatusFail, err.Error(), nil
		}
	}
	mk := x.opts.TempDir
	if mk == nil {
		mk = func() (string, error) { return os.MkdirTemp("", "minihost-restore-check-") }
	}
	dir, err := mk()
	if err != nil {
		return StatusFail, "temp dir: " + err.Error(), nil
	}
	defer os.RemoveAll(dir)
	// restic takes the password command as one value and splits it into words
	// itself, without a shell; the checks above keep the ref a single word.
	res := x.r.RunMutate(ctx, probe.DefStr(b.ResticBin, "restic"), "-r", b.ResticRepo, "--no-lock",
		"--password-command", "op read "+b.PasswordRef,
		"restore", "latest", "--target", dir, "--include", b.SamplePath)
	if res.Err != nil || res.ExitCode != 0 {
		return StatusFail, fmt.Sprintf("restic restore exited %d: %s", res.ExitCode, errText(res)), nil
	}
	got, err := x.r.ReadFile(filepath.Join(dir, b.SamplePath))
	if err != nil {
		return StatusFail, "restored sample missing: " + err.Error(), nil
	}
	want, err := x.r.ReadFile(b.SamplePath)
	if err != nil {
		return StatusFail, "live sample unreadable: " + err.Error(), nil
	}
	if g, w := sum(got), sum(want); g != w {
		return StatusFail, fmt.Sprintf("sha256 mismatch for %s: restored %s, live %s", b.SamplePath, g[:12], w[:12]), nil
	}
	return StatusPass, fmt.Sprintf("sha256 match for %s (%s)", b.SamplePath, sum(got)[:12]), nil
}
