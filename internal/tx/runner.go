package tx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/probe"
)

// Runner separates read-only probing from guarded mutations. Tests replace it
// with FakeRunner so no test touches the host.
type Runner interface {
	probe.CmdRunner
	RunMutate(ctx context.Context, name string, args ...string) probe.CmdResult
	EstateRoot(ctx context.Context, dryRun bool, verb string, args ...string) probe.CmdResult
	WriteFileAtomic(path string, data []byte, perm fs.FileMode) error
	RemoveFile(path string) error
	MkdirAll(path string, perm fs.FileMode) error
	Symlink(oldname, newname string) error
}

var (
	allowedEstateRootVerbs = map[string]bool{
		"list": true, "verify": true, "install": true, "rollback": true,
		"restic-stable": true, "restic-grant": true, "caddy-wall": true,
		"hb-url": true, "softwareupdate-auto-os": true, "alert-secret": true,
		"mdutil": true, "tmutil-exclude": true, "setup": true,
		"net-verify": true, "names-unlink": true, "job": true,
		"subjob": true, "deploy-run": true, "run-reviewed": true,
	}
	caddySlots = map[string]bool{
		"caddy-wall":                  true,
		"mini-caddy-launcher":         true,
		"mini-caddy-caddyfile":        true,
		"mini-caddy-cert-renew":       true,
		"mini-caddy-plist":            true,
		"mini-caddy-cert-renew-plist": true,
	}
	allowedJobActions    = map[string]bool{"start": true, "stop": true, "restart": true, "status": true}
	allowedSubjobActions = map[string]bool{"start": true, "stop": true, "restart": true}
)

// IsAllowedEstateRootVerb reports whether verb is present in estate-root.
func IsAllowedEstateRootVerb(verb string) bool { return allowedEstateRootVerbs[verb] }

// IsCaddySlot reports whether slot belongs to the guarded Caddy wall pair.
func IsCaddySlot(slot string) bool { return caddySlots[slot] }

// IsSudoersSlot reports whether slot refers to a sudoers file.
func IsSudoersSlot(slot string) bool {
	return strings.HasSuffix(slot, "-sudoers") || strings.Contains(slot, "sudoers")
}

// IsSudoersPath reports whether path is /etc/sudoers or inside /etc/sudoers.d/.
func IsSudoersPath(path string) bool {
	clean := filepath.Clean(path)
	return clean == "/etc/sudoers" || clean == "/etc/sudoers.d" || strings.HasPrefix(clean, "/etc/sudoers.d/")
}

// ValidateEstateRootCall checks verb, slot, and label allowlists before invoking estate-root.
func ValidateEstateRootCall(verb string, args []string) error {
	if !IsAllowedEstateRootVerb(verb) {
		return fmt.Errorf("%w: %q", ErrMissingEstateRootVerb, verb)
	}
	for _, a := range args {
		if IsSudoersPath(a) {
			return fmt.Errorf("%w: %s", ErrSudoersRefused, a)
		}
	}
	switch verb {
	case "install", "rollback":
		if len(args) != 1 {
			return fmt.Errorf("%w: %s takes exactly one slot", ErrMissingEstateRootVerb, verb)
		}
		if IsCaddySlot(args[0]) {
			return fmt.Errorf("%w: %s %s", ErrCaddySlotDirectRefused, verb, args[0])
		}
		if IsSudoersSlot(args[0]) {
			return fmt.Errorf("%w: %s %s", ErrSudoersRefused, verb, args[0])
		}
	case "job":
		if len(args) != 2 || !allowedJobActions[args[0]] || !jobnames.RootMay(args[1]) {
			return fmt.Errorf("%w: job %s", ErrMissingEstateRootVerb, strings.Join(args, " "))
		}
	case "subjob":
		if len(args) != 3 || !allowedSubjobActions[args[0]] || !jobnames.RootMaySubjob(args[1]) {
			return fmt.Errorf("%w: subjob %s", ErrMissingEstateRootVerb, strings.Join(args, " "))
		}
	}
	return nil
}

func unwrapEnvCmd(name string, args []string) (string, []string) {
	if filepath.Base(name) != "env" {
		return name, args
	}
	i := 0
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
		if strings.HasPrefix(a, "-") || strings.Contains(a, "=") {
			i++
			continue
		}
		return unwrapEnvCmd(a, args[i+1:])
	}
	if i < len(args) {
		return unwrapEnvCmd(args[i], args[i+1:])
	}
	return name, args
}

func shellHasDashC(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return false
		}
		if a == "-o" || a == "+o" {
			i++
			continue
		}
		if strings.HasPrefix(a, "--") || strings.HasPrefix(a, "+") {
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if strings.ContainsRune(a[1:], 'c') {
				return true
			}
			continue
		}
		return false
	}
	return false
}

func checkMutateCmd(erBin, name string, args []string) error {
	if erBin == "" {
		erBin = "/usr/local/libexec/estate-root"
	}
	cmd, cmdArgs := unwrapEnvCmd(name, args)
	base := filepath.Base(cmd)
	if base == "op" {
		return fmt.Errorf("%w: raw op invocation forbidden", ErrRawSudoRefused)
	}
	if base == "sh" || base == "bash" || base == "zsh" {
		if shellHasDashC(cmdArgs) {
			return fmt.Errorf("%w: %s -c shell command forbidden", ErrRawSudoRefused, base)
		}
	}
	for _, a := range cmdArgs {
		if IsSudoersPath(a) {
			return fmt.Errorf("%w: %s", ErrSudoersRefused, a)
		}
	}
	if base == "sudo" {
		if len(cmdArgs) < 3 || cmdArgs[0] != "-n" || cmdArgs[1] != erBin {
			return fmt.Errorf("%w: sudo allowed only for -n %s", ErrRawSudoRefused, erBin)
		}
		rest := cmdArgs[2:]
		if rest[0] == "--dry-run" {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return fmt.Errorf("%w: missing estate-root verb", ErrMissingEstateRootVerb)
		}
		return ValidateEstateRootCall(rest[0], rest[1:])
	}
	return nil
}

// termGrace is the time a command has to clean up after Ctrl-C. A test makes it shorter.
var termGrace = 5 * time.Second

// endGroup ends a process group. With polite it sends SIGTERM first and SIGKILL only to what is left after termGrace.
// It returns when the group is gone, or after SIGKILL when done closes.
func endGroup(pgid int, polite bool, done <-chan struct{}) {
	gone := func(sig syscall.Signal) bool { return errors.Is(syscall.Kill(-pgid, sig), syscall.ESRCH) }
	if polite && !gone(syscall.SIGTERM) {
		for end := time.Now().Add(termGrace); time.Now().Before(end) && !gone(0); {
			time.Sleep(25 * time.Millisecond)
		}
	}
	for !gone(syscall.SIGKILL) {
		select {
		case <-done:
			return
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// RunWithProcessGroup runs a command in its own process group. When ctx is cancelled the entire group gets SIGTERM and
// then SIGKILL, and when it expires SIGKILL at once.
func RunWithProcessGroup(ctx context.Context, name string, args ...string) probe.CmdResult {
	if err := gate.Cmd(ctx, config.InUse(), &probe.OSRunner{}, name, args...); err != nil {
		return probe.CmdResult{ExitCode: 3, Err: err}
	}
	cmd := exec.Command(name, args...)
	cmd.Env = gate.Environ(name)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if w, ok := ctx.Value(outputKey{}).([2]io.Writer); ok {
		cmd.Stdout, cmd.Stderr = io.MultiWriter(&out, w[0]), io.MultiWriter(&errb, w[1])
	}
	if err := startCmd(ctx, cmd); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	pgid := cmd.Process.Pid
	done, ended := make(chan struct{}), make(chan struct{})
	killed := false
	go func() {
		defer close(ended)
		select {
		case <-ctx.Done():
			killed = true
			endGroup(pgid, errors.Is(ctx.Err(), context.Canceled), done)
		case <-done:
		}
	}()
	err := cmd.Wait()
	close(done)
	<-ended
	res := probe.CmdResult{Stdout: out.String(), Stderr: errb.String()}
	// A command can end with 0 after SIGTERM and still not be done.
	if killed && (err != nil || errors.Is(ctx.Err(), context.Canceled)) {
		res.ExitCode, res.Err = 2, ctx.Err()
		return res
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode, res.Err = 2, err
		}
	}
	return res
}

// OSRunner delegates read-only calls to ReadRunner (keeping Phase 1 guards) and
// enforces the estate-root and sudoers boundaries on mutating calls.
type OSRunner struct {
	ReadRunner    probe.CmdRunner
	EstateRootBin string
	ExecFn        func(ctx context.Context, name string, args ...string) probe.CmdResult
}

func (r *OSRunner) execCmd(ctx context.Context, name string, args ...string) probe.CmdResult {
	if r.ExecFn != nil {
		return r.ExecFn(ctx, name, args...)
	}
	return RunWithProcessGroup(ctx, name, args...)
}

func (r *OSRunner) reader() probe.CmdRunner {
	if r.ReadRunner != nil {
		return r.ReadRunner
	}
	return &probe.OSRunner{EstateRootBin: r.estateRootBin()}
}

func (r *OSRunner) estateRootBin() string {
	if r.EstateRootBin != "" {
		return r.EstateRootBin
	}
	return "/usr/local/libexec/estate-root"
}

func (r *OSRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	allowSpeed := false
	if osr, ok := r.ReadRunner.(*probe.OSRunner); ok {
		allowSpeed = osr.AllowSpeedTest
	}
	if err := probe.CheckReadOnlyCmd(r.estateRootBin(), allowSpeed, name, args); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err}
	}
	return r.reader().Run(ctx, name, args...)
}

func (r *OSRunner) HTTPGetStatus(ctx context.Context, url string) (int, error) {
	return r.reader().HTTPGetStatus(ctx, url)
}

func (r *OSRunner) ReadFile(path string) ([]byte, error) { return r.reader().ReadFile(path) }
func (r *OSRunner) ReadDir(path string) ([]fs.DirEntry, error) {
	return r.reader().ReadDir(path)
}
func (r *OSRunner) Stat(path string) (probe.PathStat, error) { return r.reader().Stat(path) }

func (r *OSRunner) Readlink(path string) (string, error) {
	if sr, ok := r.reader().(probe.SymlinkReader); ok {
		return sr.Readlink(path)
	}
	return os.Readlink(path)
}

func (r *OSRunner) RunMutate(ctx context.Context, name string, args ...string) probe.CmdResult {
	if err := checkMutateCmd(r.estateRootBin(), name, args); err != nil {
		return probe.CmdResult{ExitCode: 3, Err: err}
	}
	return r.execCmd(ctx, name, args...)
}

func (r *OSRunner) EstateRoot(ctx context.Context, dryRun bool, verb string, args ...string) probe.CmdResult {
	if err := ValidateEstateRootCall(verb, args); err != nil {
		return probe.CmdResult{ExitCode: 3, Err: err}
	}
	full := []string{"-n", r.estateRootBin()}
	if dryRun {
		full = append(full, "--dry-run")
	}
	full = append(full, verb)
	full = append(full, args...)
	return r.execCmd(ctx, "sudo", full...)
}

func (r *OSRunner) WriteFileAtomic(path string, data []byte, perm fs.FileMode) error {
	if IsSudoersPath(path) {
		return fmt.Errorf("%w: %s", ErrSudoersRefused, path)
	}
	return writeFileAtomicLocal(path, data, perm)
}

func (r *OSRunner) RemoveFile(path string) error {
	if IsSudoersPath(path) {
		return fmt.Errorf("%w: %s", ErrSudoersRefused, path)
	}
	return os.Remove(path)
}

func (r *OSRunner) MkdirAll(path string, perm fs.FileMode) error {
	if IsSudoersPath(path) {
		return fmt.Errorf("%w: %s", ErrSudoersRefused, path)
	}
	return os.MkdirAll(path, perm)
}

func (r *OSRunner) Symlink(oldname, newname string) error {
	if IsSudoersPath(newname) {
		return fmt.Errorf("%w: %s", ErrSudoersRefused, newname)
	}
	return os.Symlink(oldname, newname)
}

// FakeRunner records calls and confines filesystem mutations to AllowedRoot.
type FakeRunner struct {
	mu              sync.Mutex
	AllowedRoot     string
	EstateRootBin   string
	EnforceGuards   bool
	Files           map[string][]byte
	Dirs            map[string][]fs.DirEntry
	Stats           map[string]probe.PathStat
	Symlinks        map[string]string
	ReadCalls       []string
	MutateCalls     []string
	EstateRootCalls []string
	WriteCalls      []string
	OnRun           func(name string, args []string) (probe.CmdResult, bool)
	OnMutate        func(name string, args []string) (probe.CmdResult, bool)
	OnEstateRoot    func(dryRun bool, verb string, args []string) (probe.CmdResult, bool)
	OnWrite         func(path string, data []byte) error
	OnHTTP          func(url string) (int, error)
}

// NewFakeRunner constructs a guard-enforcing FakeRunner confined to allowedRoot.
func NewFakeRunner(allowedRoot string) *FakeRunner {
	return &FakeRunner{
		AllowedRoot:   allowedRoot,
		EstateRootBin: "/usr/local/libexec/estate-root",
		EnforceGuards: true,
		Files:         map[string][]byte{},
		Dirs:          map[string][]fs.DirEntry{},
		Stats:         map[string]probe.PathStat{},
		Symlinks:      map[string]string{},
	}
}

func isWithinRoot(p, root string) bool {
	if root == "" {
		return false
	}
	cleanP := filepath.Clean(p)
	cleanR := filepath.Clean(root)
	return cleanP == cleanR || strings.HasPrefix(cleanP, cleanR+string(filepath.Separator))
}

func (f *FakeRunner) Run(_ context.Context, name string, args ...string) probe.CmdResult {
	f.mu.Lock()
	f.ReadCalls = append(f.ReadCalls, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	f.mu.Unlock()
	if f.OnRun != nil {
		if res, ok := f.OnRun(name, args); ok {
			return res
		}
	}
	return probe.CmdResult{}
}

func (f *FakeRunner) HTTPGetStatus(_ context.Context, url string) (int, error) {
	if f.OnHTTP != nil {
		return f.OnHTTP(url)
	}
	return 200, nil
}

func (f *FakeRunner) ReadFile(p string) ([]byte, error) {
	if b, ok := f.Files[p]; ok {
		return b, nil
	}
	if isWithinRoot(p, f.AllowedRoot) {
		return os.ReadFile(p)
	}
	return nil, os.ErrNotExist
}

func (f *FakeRunner) ReadDir(p string) ([]fs.DirEntry, error) {
	if d, ok := f.Dirs[p]; ok {
		return d, nil
	}
	if isWithinRoot(p, f.AllowedRoot) {
		return os.ReadDir(p)
	}
	return nil, os.ErrNotExist
}

func (f *FakeRunner) Stat(p string) (probe.PathStat, error) {
	if st, ok := f.Stats[p]; ok {
		return st, nil
	}
	if _, ok := f.Files[p]; ok {
		return probe.PathStat{Exists: true, Mode: 0o644}, nil
	}
	if _, ok := f.Symlinks[p]; ok {
		return probe.PathStat{Exists: true, IsSymlink: true, Mode: 0o777}, nil
	}
	if _, ok := f.Dirs[p]; ok {
		return probe.PathStat{Exists: true, IsDir: true, Mode: 0o755}, nil
	}
	if isWithinRoot(p, f.AllowedRoot) {
		fi, err := os.Lstat(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return probe.PathStat{}, nil
			}
			return probe.PathStat{}, err
		}
		ps := probe.PathStat{
			Exists:    true,
			IsDir:     fi.IsDir(),
			IsSymlink: fi.Mode()&os.ModeSymlink != 0,
			Mode:      fi.Mode().Perm(),
		}
		if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
			ps.UID, ps.GID = sys.Uid, sys.Gid
		}
		return ps, nil
	}
	return probe.PathStat{}, nil
}

func (f *FakeRunner) Readlink(p string) (string, error) {
	if t, ok := f.Symlinks[p]; ok {
		return t, nil
	}
	if isWithinRoot(p, f.AllowedRoot) {
		return os.Readlink(p)
	}
	return "", os.ErrNotExist
}

func (f *FakeRunner) RunMutate(_ context.Context, name string, args ...string) probe.CmdResult {
	if f.EnforceGuards {
		if err := checkMutateCmd(f.EstateRootBin, name, args); err != nil {
			return probe.CmdResult{ExitCode: 3, Err: err}
		}
	}
	f.mu.Lock()
	f.MutateCalls = append(f.MutateCalls, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	f.mu.Unlock()
	if f.OnMutate != nil {
		if res, ok := f.OnMutate(name, args); ok {
			return res
		}
	}
	return probe.CmdResult{}
}

func (f *FakeRunner) EstateRoot(_ context.Context, dryRun bool, verb string, args ...string) probe.CmdResult {
	if f.EnforceGuards {
		if err := ValidateEstateRootCall(verb, args); err != nil {
			return probe.CmdResult{ExitCode: 3, Err: err}
		}
	}
	call := verb
	if dryRun {
		call = "--dry-run " + call
	}
	if len(args) > 0 {
		call += " " + strings.Join(args, " ")
	}
	f.mu.Lock()
	f.EstateRootCalls = append(f.EstateRootCalls, call)
	f.mu.Unlock()
	if f.OnEstateRoot != nil {
		if res, ok := f.OnEstateRoot(dryRun, verb, args); ok {
			return res
		}
	}
	return probe.CmdResult{}
}

func (f *FakeRunner) checkWritePath(p string) error {
	if f.EnforceGuards && IsSudoersPath(p) {
		return fmt.Errorf("%w: %s", ErrSudoersRefused, p)
	}
	if f.AllowedRoot != "" && !isWithinRoot(p, f.AllowedRoot) {
		return fmt.Errorf("fake runner refused write outside %s: %s", f.AllowedRoot, p)
	}
	return nil
}

func (f *FakeRunner) WriteFileAtomic(path string, data []byte, perm fs.FileMode) error {
	if err := f.checkWritePath(path); err != nil {
		return err
	}
	if f.OnWrite != nil {
		if err := f.OnWrite(path, data); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.WriteCalls = append(f.WriteCalls, path)
	f.mu.Unlock()
	return writeFileAtomicLocal(path, data, perm)
}

func (f *FakeRunner) RemoveFile(path string) error {
	if err := f.checkWritePath(path); err != nil {
		return err
	}
	f.mu.Lock()
	f.WriteCalls = append(f.WriteCalls, "rm "+path)
	f.mu.Unlock()
	return os.Remove(path)
}

func (f *FakeRunner) MkdirAll(path string, perm fs.FileMode) error {
	if err := f.checkWritePath(path); err != nil {
		return err
	}
	return os.MkdirAll(path, perm)
}

func (f *FakeRunner) Symlink(oldname, newname string) error {
	if err := f.checkWritePath(newname); err != nil {
		return err
	}
	f.mu.Lock()
	f.WriteCalls = append(f.WriteCalls, "ln "+newname+" -> "+oldname)
	f.mu.Unlock()
	return os.Symlink(oldname, newname)
}
