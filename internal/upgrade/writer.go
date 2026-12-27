package upgrade

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

var (
	ErrMissingEstateRootVerb = errors.New("estate_root_missing_verb")

	allowedUpgradeEstateRootVerbs = map[string]bool{
		"softwareupdate-auto-os": true,
		"caddy-wall":             true,
		"restic-stable":          true,
		"job":                    true,
	}

	ollamaRefRe  = regexp.MustCompile(`^[A-Za-z0-9._/-]+:[A-Za-z0-9._-]+$`)
	npmPkgVerRe  = regexp.MustCompile(`^(@[A-Za-z0-9._-]+/)?[A-Za-z0-9._-]+@[0-9][A-Za-z0-9._+-]*$`)
	uvPkgRe      = regexp.MustCompile(`^[A-Za-z0-9._-]+(\[[A-Za-z0-9._,-]+\])?$`)
	tmSnapNameRe = regexp.MustCompile(`com\.apple\.TimeMachine\.[0-9-]+(?:\.local)?`)
	snapDateRe   = regexp.MustCompile(`Created local snapshot with date:\s*([0-9-]+)`)
)

type ReadRunner interface {
	RunRead(ctx context.Context, env []string, name string, args ...string) probe.CmdResult
	ReadFile(path string) ([]byte, error)
	ReadDir(path string) ([]fs.DirEntry, error)
	Stat(path string) (probe.PathStat, error)
	HTTPGet(ctx context.Context, url string) (int, []byte, error)
}

type Mutator interface {
	RunSnapshot(ctx context.Context, helperPath string) (string, string, error)
	RunBrew(ctx context.Context, args ...string) probe.CmdResult
	RunOllamaPull(ctx context.Context, modelRef string) probe.CmdResult
	RunAgentUpgrade(ctx context.Context, tool string, args ...string) probe.CmdResult
	RunEstateRoot(ctx context.Context, estateRootBin, verb string, args ...string) probe.CmdResult
	RollbackStep(ctx context.Context, estateRootBin, snapshotName string, step TxStep) error
}

type OSReadRunner struct {
	EstateRootBin string
}

func NewOSReadRunner(estateRootBin string) *OSReadRunner {
	return &OSReadRunner{EstateRootBin: estateRootBin}
}

func checkProtectedReadPath(p string) error {
	clean := filepath.Clean(p)
	base := filepath.Base(clean)
	if strings.HasSuffix(clean, ".xpl") ||
		base == "secrets.env" ||
		base == ".connect-token" ||
		base == "fleet-hub-token" ||
		base == "fleet-connect-token" ||
		base == "fleet-watch-key" ||
		base == "1password-credentials.json" ||
		strings.HasSuffix(base, "-heartbeat-url") {
		return errors.New("refused read of protected secret path")
	}
	return nil
}

func hasEnvValue(env []string, want string) bool {
	for _, e := range env {
		if e == want {
			return true
		}
	}
	return false
}

func checkUpgradeReadCmd(estateRootBin string, env []string, name string, args []string) error {
	if estateRootBin == "" {
		estateRootBin = "/usr/local/libexec/estate-root"
	}
	base := filepath.Base(name)
	if base == "env" {
		i := 0
		subEnv := append([]string(nil), env...)
		for i < len(args) {
			a := args[i]
			if a == "--" {
				i++
				break
			}
			if a == "-i" || a == "-S" || a == "-0" || a == "-v" {
				i++
				continue
			}
			if (a == "-u" || a == "-C" || a == "-P") && i+1 < len(args) {
				i += 2
				continue
			}
			if strings.HasPrefix(a, "-") {
				i++
				continue
			}
			if strings.Contains(a, "=") {
				subEnv = append(subEnv, a)
				i++
				continue
			}
			return checkUpgradeReadCmd(estateRootBin, subEnv, a, args[i+1:])
		}
		if i < len(args) {
			return checkUpgradeReadCmd(estateRootBin, subEnv, args[i], args[i+1:])
		}
		return nil
	}
	if base == "sudo" {
		if len(args) != 3 || args[0] != "-n" || args[1] != estateRootBin || args[2] != "verify" {
			return errors.New("refused sudo outside estate-root verify")
		}
		return nil
	}
	if base == "op" {
		return errors.New("refused raw op invocation in read-only mode")
	}
	if base == "snapshot-now.sh" {
		return errors.New("refused snapshot-now.sh in read-only mode")
	}
	if base == "bash" || base == "sh" {
		for _, a := range args {
			if filepath.Base(a) == "snapshot-now.sh" {
				return errors.New("refused snapshot-now.sh in read-only mode")
			}
		}
	}
	if base == "launchctl" && len(args) > 0 {
		switch args[0] {
		case "bootstrap", "bootout", "kickstart", "load", "unload", "enable", "disable":
			return errors.New("refused mutating launchctl command")
		}
	}
	if base == "dscl" && (len(args) < 2 || (args[1] != "-read" && args[1] != "-list")) {
		return errors.New("refused mutating dscl command")
	}
	if base == "defaults" && (len(args) < 1 || args[0] != "read") {
		return errors.New("refused mutating defaults command")
	}
	if base == "ollama" {
		if len(args) == 0 || (args[0] != "list" && args[0] != "--version") {
			return errors.New("refused mutating ollama command")
		}
	}
	if base == "tmutil" {
		if len(args) == 0 || args[0] != "listlocalsnapshots" {
			return errors.New("refused mutating tmutil command")
		}
	}
	if base == "softwareupdate" {
		hasList := false
		for _, a := range args {
			switch a {
			case "-l", "--list":
				hasList = true
			case "--no-scan":
			default:
				return errors.New("refused mutating softwareupdate flag")
			}
		}
		if !hasList {
			return errors.New("refused softwareupdate without -l/--list")
		}
	}
	if base == "npm" {
		if len(args) == 0 || args[0] != "view" {
			return errors.New("refused mutating npm command")
		}
	}
	if base == "brew" {
		return checkUpgradeReadBrew(env, args)
	}
	return nil
}

func checkUpgradeReadBrew(env []string, args []string) error {
	if len(args) == 0 {
		return errors.New("refused brew command without read-only subcommand")
	}
	switch args[0] {
	case "outdated":
		if !hasEnvValue(env, "HOMEBREW_NO_AUTO_UPDATE=1") {
			return errors.New("refused brew outdated without HOMEBREW_NO_AUTO_UPDATE=1")
		}
		return nil
	case "list", "info", "--prefix", "--cellar":
		return nil
	case "tap":
		if len(args) == 1 {
			return nil
		}
		return errors.New("refused mutating brew tap command")
	case "bundle":
		if len(args) < 2 || args[1] != "dump" {
			return errors.New("refused brew bundle outside dump --file=-")
		}
		stdoutOnly := false
		for i := 2; i < len(args); i++ {
			a := args[i]
			if a == "--file=-" {
				stdoutOnly = true
			} else if a == "--file" && i+1 < len(args) && args[i+1] == "-" {
				stdoutOnly = true
				i++
			} else if strings.HasPrefix(a, "--file=") || a == "--file" {
				return errors.New("refused brew bundle dump to file path")
			}
		}
		if !stdoutOnly {
			return errors.New("refused brew bundle dump without --file=-")
		}
		return nil
	}
	return errors.New("refused mutating brew command")
}

func checkUpgradeMutateCmd(estateRootBin, kind string, args []string) error {
	if estateRootBin == "" {
		estateRootBin = "/usr/local/libexec/estate-root"
	}
	switch kind {
	case "snapshot":
		if len(args) != 1 || filepath.Base(args[0]) != "snapshot-now.sh" {
			return errors.New("refused snapshot helper outside snapshot-now.sh")
		}
		return nil
	case "brew":
		if len(args) == 0 {
			return errors.New("refused empty brew command")
		}
		switch args[0] {
		case "upgrade", "install", "pin", "unpin", "tap", "bundle":
			return nil
		default:
			return fmt.Errorf("refused unsupported brew subcommand %q", args[0])
		}
	case "ollama":
		if len(args) != 1 || strings.HasPrefix(args[0], "-") || !ollamaRefRe.MatchString(args[0]) {
			return errors.New("refused invalid ollama model reference")
		}
		return nil
	case "agent":
		if len(args) == 4 && args[0] == "npm" && args[1] == "install" && args[2] == "-g" && npmPkgVerRe.MatchString(args[3]) {
			return nil
		}
		if len(args) == 4 && args[0] == "uv" && args[1] == "tool" && args[2] == "upgrade" && uvPkgRe.MatchString(args[3]) {
			return nil
		}
		return errors.New("refused unsupported agent upgrade command")
	case "estate-root":
		if len(args) == 0 || !allowedUpgradeEstateRootVerbs[args[0]] {
			return fmt.Errorf("%w: %v", ErrMissingEstateRootVerb, args)
		}
		return nil
	default:
		return fmt.Errorf("refused unknown mutator kind %q", kind)
	}
}

func runCmdWithPgid(ctx context.Context, env []string, name string, args ...string) probe.CmdResult {
	if err := ctx.Err(); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	if err := gate.Cmd(ctx, config.InUse(), &probe.OSRunner{}, name, args...); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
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
		return probe.CmdResult{Stdout: out.String(), Stderr: errb.String(), ExitCode: 2, Err: ctx.Err()}
	}
}

func (r *OSReadRunner) RunRead(ctx context.Context, env []string, name string, args ...string) probe.CmdResult {
	if err := checkUpgradeReadCmd(r.EstateRootBin, env, name, args); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	return runCmdWithPgid(ctx, env, name, args...)
}

func (r *OSReadRunner) ReadFile(p string) ([]byte, error) {
	if err := checkProtectedReadPath(p); err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (r *OSReadRunner) ReadDir(p string) ([]fs.DirEntry, error) { return os.ReadDir(p) }

func (r *OSReadRunner) Stat(p string) (probe.PathStat, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return probe.PathStat{}, nil
		}
		return probe.PathStat{}, err
	}
	ps := probe.PathStat{Exists: true, IsDir: fi.IsDir(), IsSymlink: fi.Mode()&os.ModeSymlink != 0, Mode: fi.Mode().Perm()}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		ps.UID, ps.GID = st.Uid, st.Gid
	}
	return ps, nil
}

func (r *OSReadRunner) HTTPGet(ctx context.Context, url string) (int, []byte, error) {
	if !strings.HasPrefix(url, "https://api.github.com/") &&
		!strings.HasPrefix(url, "http://127.0.0.1:") {
		return 0, nil, errors.New("refused HTTPGet outside allowed endpoints")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "minihost")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := gate.Get(config.InUse(), req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	return resp.StatusCode, b, err
}

func ParseSnapshotName(out string) string {
	if m := tmSnapNameRe.FindString(out); m != "" {
		return m
	}
	if m := snapDateRe.FindStringSubmatch(out); len(m) == 2 {
		return "com.apple.TimeMachine." + m[1] + ".local"
	}
	return ""
}

type OSMutator struct{}

func (m *OSMutator) RunSnapshot(ctx context.Context, helperPath string) (string, string, error) {
	if err := checkUpgradeMutateCmd("", "snapshot", []string{helperPath}); err != nil {
		return "", "", err
	}
	res := runCmdWithPgid(ctx, nil, "/bin/bash", helperPath)
	combined := res.Stdout + res.Stderr
	if res.Err != nil {
		return "", combined, res.Err
	}
	if res.ExitCode != 0 {
		return "", combined, fmt.Errorf("snapshot-now.sh exited %d: %s", res.ExitCode, strings.TrimSpace(combined))
	}
	name := ParseSnapshotName(combined)
	if name == "" {
		return "", combined, errors.New("snapshot-now.sh did not print a snapshot identifier")
	}
	return name, combined, nil
}

func (m *OSMutator) RunBrew(ctx context.Context, args ...string) probe.CmdResult {
	if err := checkUpgradeMutateCmd("", "brew", args); err != nil {
		return probe.CmdResult{ExitCode: 3, Err: err}
	}
	env := []string{
		"HOMEBREW_NO_AUTO_UPDATE=1",
		"HOMEBREW_NO_ANALYTICS=1",
		"HOMEBREW_NO_ENV_HINTS=1",
		"NONINTERACTIVE=1",
	}
	return runCmdWithPgid(ctx, env, "/opt/homebrew/bin/brew", args...)
}

func (m *OSMutator) RunOllamaPull(ctx context.Context, modelRef string) probe.CmdResult {
	if err := checkUpgradeMutateCmd("", "ollama", []string{modelRef}); err != nil {
		return probe.CmdResult{ExitCode: 3, Err: err}
	}
	return runCmdWithPgid(ctx, nil, "/usr/local/bin/ollama", "pull", modelRef)
}

func (m *OSMutator) RunAgentUpgrade(ctx context.Context, tool string, args ...string) probe.CmdResult {
	full := append([]string{tool}, args...)
	if err := checkUpgradeMutateCmd("", "agent", full); err != nil {
		return probe.CmdResult{ExitCode: 3, Err: err}
	}
	return runCmdWithPgid(ctx, nil, tool, args...)
}

func (m *OSMutator) RunEstateRoot(ctx context.Context, estateRootBin, verb string, args ...string) probe.CmdResult {
	if estateRootBin == "" {
		estateRootBin = "/usr/local/libexec/estate-root"
	}
	full := append([]string{verb}, args...)
	if err := checkUpgradeMutateCmd(estateRootBin, "estate-root", full); err != nil {
		return probe.CmdResult{ExitCode: 3, Err: err}
	}
	cmdArgs := append([]string{"-n", estateRootBin, verb}, args...)
	return runCmdWithPgid(ctx, nil, "/usr/bin/sudo", cmdArgs...)
}

func (m *OSMutator) RollbackStep(ctx context.Context, estateRootBin, snapshotName string, step TxStep) error {
	if step.Privilege == "estate-root" && step.EstateRootVerb == "softwareupdate-auto-os" && step.PriorValue != "" {
		res := m.RunEstateRoot(ctx, estateRootBin, "softwareupdate-auto-os", step.PriorValue)
		if res.Err != nil {
			return res.Err
		}
		if res.ExitCode != 0 {
			return fmt.Errorf("estate-root rollback exited %d", res.ExitCode)
		}
		return nil
	}
	if snapshotName == "" {
		return errors.New("missing APFS snapshot name for rollback verification")
	}
	res := runCmdWithPgid(ctx, nil, "/usr/bin/tmutil", "listlocalsnapshots", "/")
	if res.Err != nil || res.ExitCode != 0 {
		return fmt.Errorf("tmutil listlocalsnapshots failed (exit %d, err %v)", res.ExitCode, res.Err)
	}
	if !strings.Contains(res.Stdout, snapshotName) {
		return fmt.Errorf("APFS snapshot %s not found on /", snapshotName)
	}
	return nil
}

type probeAdapter struct{ r probe.CmdRunner }

func AdaptProbeRunner(r probe.CmdRunner) ReadRunner { return &probeAdapter{r: r} }

func (a *probeAdapter) RunRead(ctx context.Context, _ []string, name string, args ...string) probe.CmdResult {
	return a.r.Run(ctx, name, args...)
}
func (a *probeAdapter) ReadFile(p string) ([]byte, error)       { return a.r.ReadFile(p) }
func (a *probeAdapter) ReadDir(p string) ([]fs.DirEntry, error) { return a.r.ReadDir(p) }
func (a *probeAdapter) Stat(p string) (probe.PathStat, error)   { return a.r.Stat(p) }
func (a *probeAdapter) HTTPGet(_ context.Context, _ string) (int, []byte, error) {
	return 0, nil, errors.New("http not supported by probe adapter")
}
