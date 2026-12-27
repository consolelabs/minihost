package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/fleet/fleetkey"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/probe"
)

const (
	defaultSSHBin    = "/usr/bin/ssh"
	airReadLimit     = 8 * time.Second
	airMaxBytes      = 256 << 10
	airStderrMax     = 16 << 10
	airKnownHosts    = "fleet_known_hosts"
	airPubKeyMax     = 16 << 10
	airKnownHostsMax = 64 << 10
)

var (
	sshUserRe  = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	validJobSt = map[string]bool{"running": true, "ok": true, "failed": true, "scheduled": true, "waiting": true}
)

// AirOptions overrides paths and limits for the SSH node reader (used by tests).
type AirOptions struct {
	SSHBin, AgentBin, AddBin, ConnectURL, SocketDir string
	ReadLimit, HubWindow, HubPoll                   time.Duration
	MaxBytes                                        int64
}

func validateAirTarget(dev config.DeviceSpec) (netip.Addr, error) {
	if !config.ValidFleetID(dev.ID) || !sshUserRe.MatchString(dev.SSHUser) {
		return netip.Addr{}, errors.New("invalid node id or ssh user")
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(dev.TailscaleIP))
	if err != nil {
		return netip.Addr{}, errors.New("invalid tailscale ip")
	}
	return ip, nil
}

func airSSHArgs(dev config.DeviceSpec, pubKeyPath, socketPath, knownHostsPath string) ([]string, error) {
	ip, err := validateAirTarget(dev)
	if err != nil {
		return nil, err
	}
	return []string{
		"-F", "none", "-T",
		"-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
		"-o", "IdentityFile=" + pubKeyPath, "-o", "IdentityAgent=" + socketPath,
		"-o", "PreferredAuthentications=publickey", "-o", "StrictHostKeyChecking=yes",
		"-o", "HostKeyAlias=" + dev.ID, "-o", "UserKnownHostsFile=" + knownHostsPath,
		"-o", "GlobalKnownHostsFile=/dev/null", "-o", "UpdateHostKeys=no",
		"-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no",
		"-o", "ProxyCommand=none", "-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "ConnectTimeout=3", "-o", "ConnectionAttempts=1",
		"-o", "ServerAliveInterval=2", "-o", "ServerAliveCountMax=1",
		"-l", dev.SSHUser, "--", ip.String(),
	}, nil
}

func isIsolatedDevice(cfg *config.Config, id string) bool {
	for _, rule := range cfg.DeviceIsolation {
		if rule.To == id {
			return true
		}
	}
	return false
}

// tryLockNode serializes reads of one node across processes via a non-blocking
// flock in the fleet state folder. The lock file is never unlinked on unlock so
// concurrent processes contend on the same inode.
func tryLockNode(dir, id string) (unlock func(), busy bool, err error) {
	if !config.ValidFleetID(id) {
		return nil, false, fmt.Errorf("invalid node id %q", id)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	lockPath := filepath.Join(dir, id+".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, false, nil
}

func readSafeConfigFile(path string, maxBytes int64, label string) ([]byte, error) {
	lfi, err := os.Lstat(path)
	if err != nil || lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() || lfi.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("%s missing, unsafe, or writable", label)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s missing or unreadable", label)
	}
	defer f.Close()
	ffi, err := f.Stat()
	if err != nil || !os.SameFile(lfi, ffi) || !ffi.Mode().IsRegular() || ffi.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("%s changed or writable", label)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(b)) > maxBytes || len(bytes.TrimSpace(b)) == 0 {
		return nil, fmt.Errorf("%s invalid size or empty", label)
	}
	return b, nil
}

func hubURLForAir(cfg *config.Config, dev config.DeviceSpec) string {
	if dev.RunnerpoolHub != "" {
		return dev.RunnerpoolHub
	}
	for _, d := range cfg.Devices {
		if d.RunnerpoolHub != "" {
			return d.RunnerpoolHub
		}
	}
	return defaultHubURL
}

func readAirNode(ctx context.Context, cfg *config.Config, opts Options, files store, n Node, f nodeFile) (nodeFile, []string) {
	if n.Access != AccessJobs || !Allow(n.Access, SeeJobs) || !Allow(n.Access, OpenSSH) || isIsolatedDevice(cfg, n.ID) {
		return f, []string{"ssh read refused for node access policy"}
	}
	unlock, busy, lerr := tryLockNode(files.dir, n.ID)
	if lerr != nil {
		return f, []string{"lock node: " + lerr.Error()}
	}
	if busy {
		return files.load(n), nil
	}
	defer unlock()
	f = files.load(n)
	ao := AirOptions{}
	if opts.Air != nil {
		ao = *opts.Air
	}
	if ao.SSHBin == "" {
		ao.SSHBin = defaultSSHBin
	}
	if ao.ConnectURL == "" {
		ao.ConnectURL = cfg.Secrets.OnePasswordConnect.LoopbackURL
	}
	if ao.ReadLimit <= 0 {
		ao.ReadLimit = airReadLimit
	}
	if ao.MaxBytes <= 0 {
		ao.MaxBytes = airMaxBytes
	}
	if ao.HubWindow <= 0 {
		ao.HubWindow = airHubWindow
	}
	if ao.HubPoll <= 0 {
		ao.HubPoll = airHubPoll
	}
	var problems []string
	refuse := func(reason, msg string) (nodeFile, []string) {
		f.State, f.Reason, f.ReadAt = Refused, reason, stamp(opts.Now)
		if err := files.save(f); err != nil {
			problems = append(problems, err.Error())
		}
		return f, append(problems, msg)
	}
	if !filepath.IsAbs(ao.SSHBin) {
		return refuse(reasonKeyRefused, "ssh binary path must be absolute")
	}
	dev := deviceSpec(cfg, n.ID)
	if _, err := validateAirTarget(dev); err != nil {
		return refuse(reasonKeyRefused, err.Error())
	}
	cfgDir := filepath.Join(opts.Home, ".config", "minihost")
	knownHostsPath := filepath.Join(cfgDir, airKnownHosts)
	if _, err := readSafeConfigFile(knownHostsPath, airKnownHostsMax, "fleet_known_hosts"); err != nil {
		return refuse(reasonHostKeyChanged, err.Error())
	}
	pubKeyPath := filepath.Join(cfgDir, "fleet-"+n.ID+".pub")
	pubBytes, err := readSafeConfigFile(pubKeyPath, airPubKeyMax, "fleet public key")
	if err != nil {
		return refuse(reasonKeyRefused, err.Error())
	}
	if pubTrim := strings.TrimSpace(string(pubBytes)); strings.Contains(pubTrim, "PRIVATE KEY") || strings.ContainsAny(pubTrim, "\r\n") {
		return refuse(reasonKeyRefused, "fleet public key file malformed")
	}
	if dev.FleetKeyRef == "" {
		return refuse(reasonKeyRefused, "fleet_key_ref is not set")
	}
	readStarted := time.Now().UTC()
	airCtx, airCancel := context.WithTimeout(ctx, ao.ReadLimit)
	defer airCancel()
	ag, err := fleetkey.Start(airCtx, fleetkey.Options{
		ConnectURL: ao.ConnectURL, Home: opts.Home, KeyRef: dev.FleetKeyRef,
		AgentBin: ao.AgentBin, AddBin: ao.AddBin, SocketDir: ao.SocketDir,
		Timeout: min(3*time.Second, ao.ReadLimit),
	})
	if err != nil {
		if ctx.Err() != nil {
			return f, append(problems, "read canceled")
		}
		if errors.Is(err, fleetkey.ErrConnectUnavailable) {
			f.ReadAt = stamp(opts.Now)
			f.State, f.Reason = afterNoAnswer(f.State, f.Reason, false, readStarted, hubNode{}, false, reasonConnectUnreachable)
			if serr := files.save(f); serr != nil {
				problems = append(problems, serr.Error())
			}
			return f, append(problems, err.Error())
		}
		if errors.Is(err, fleetkey.ErrAgentTimeout) {
			f.ReadAt = stamp(opts.Now)
			f.State, f.Reason = afterNoAnswer(f.State, f.Reason, false, readStarted, hubNode{}, false, reasonNoAnswer)
			if serr := files.save(f); serr != nil {
				problems = append(problems, serr.Error())
			}
			return f, append(problems, err.Error())
		}
		return refuse(reasonKeyRefused, err.Error())
	}
	defer ag.Close()
	args, err := airSSHArgs(dev, pubKeyPath, ag.SocketPath(), knownHostsPath)
	if err != nil {
		_ = ag.Close()
		return refuse(reasonKeyRefused, err.Error())
	}
	res := runAirSSH(airCtx, cfg, opts.Runner, ao.SSHBin, args, opts.Home, ao.MaxBytes)
	_ = ag.Close()
	if ctx.Err() != nil {
		return f, append(problems, "read canceled")
	}
	f.ReadAt = stamp(opts.Now)
	switch {
	case res.tooLarge:
		return refuse(reasonAnswerTooLarge, "node answer exceeds 256 KB")
	case !res.timedOut && res.err == nil && res.exitCode == 0:
		ns, err := decodeAirAnswer(res.stdout)
		if err != nil {
			return refuse(reasonSchemaDiffers, err.Error())
		}
		problems = append(problems, ns.Errors...)
		groups, unknown, err := groupAirJobs(opts.Runner, cfg.Tool("systems"), ns.Jobs)
		if err != nil {
			problems = append(problems, err.Error())
			f.State, f.Reason = afterNoAnswer(f.State, f.Reason, false, readStarted, hubNode{}, false, reasonNoAnswer)
		} else {
			f.State, f.Reason, f.AsOf = Up, "", stamp(opts.Now)
			f.Answer = &Answer{CLIVersion: ns.CLIVersion, Load: ns.Load, Disks: ns.Disks, Groups: groups, UnknownJobs: unknown, ClockOff: clockOff(ns.CheckedAt, opts.Now), Allowed: ns.Allowed, Use: keepUse(f.Answer, ns.Use, opts.Now)}
		}
	case !res.timedOut && res.err == nil && res.exitCode != 255:
		// ssh itself uses exit code 255; any other exit means the Air is awake and answered.
		if reason, msg := classifySSHFailure(res.exitCode, res.stderr); reason != "" {
			return refuse(reason, msg)
		}
		if res.exitCode == 2 {
			return refuse(reasonSchemaDiffers, "minihost CLI on node rejected command (exit 2)")
		}
		if res.exitCode == 1 {
			if ns, err := decodeAirAnswer(res.stdout); err == nil {
				if len(ns.Errors) > 0 {
					problems = append(problems, ns.Errors...)
				} else {
					problems = append(problems, "node status exited 1")
				}
			} else {
				problems = append(problems, "node command exited 1")
			}
		} else {
			problems = append(problems, fmt.Sprintf("node command exited %d", res.exitCode))
		}
		f.State, f.Reason = afterNoAnswer(f.State, f.Reason, false, readStarted, hubNode{}, false, reasonNoAnswer)
	default:
		if !res.timedOut {
			if reason, msg := classifySSHFailure(res.exitCode, res.stderr); reason != "" {
				return refuse(reason, msg)
			}
		}
		h := defaultHubReader(opts.Home, hubURLForAir(cfg, dev))
		h.dial = opts.Dial
		f.State, f.Reason = recheckAirOnHub(ctx, h, dev, f.State, f.Reason, readStarted, ao.HubPoll, ao.HubWindow)
	}
	if err := files.save(f); err != nil {
		problems = append(problems, err.Error())
	}
	return f, problems
}

// clockOff is how many seconds the clock of a node is ahead of this Mac, 0 for less than two minutes: a read takes time.
func clockOff(checkedAt string, now time.Time) int {
	at, err := time.Parse(time.RFC3339, checkedAt)
	if off := at.Sub(now); err == nil && off.Abs() > watchClockAhead {
		return int(off.Seconds())
	}
	return 0
}

type sshRunResult struct {
	stdout             []byte
	stderr             string
	exitCode           int
	tooLarge, timedOut bool
	err                error
}

func runAirSSH(readCtx context.Context, cfg *config.Config, ask probe.CmdRunner, sshBin string, args []string, home string, maxBytes int64) sshRunResult {
	if err := gate.Cmd(readCtx, cfg, ask, "ssh", args...); err != nil {
		return sshRunResult{err: err}
	}
	cmd := exec.Command(sshBin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// SSH_AUTH_SOCK is intentionally excluded so SSH can only use IdentityAgent.
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "LANG=C", "SSH_ASKPASS_REQUIRE=never"}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return sshRunResult{err: err}
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return sshRunResult{err: err}
	}
	if err := cmd.Start(); err != nil {
		return sshRunResult{err: err}
	}
	pgid, done := cmd.Process.Pid, make(chan struct{})
	go func() {
		select {
		case <-readCtx.Done():
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		case <-done:
		}
	}()
	var out, errBytes []byte
	var tooLarge bool
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		b, _ := io.ReadAll(io.LimitReader(stdoutPipe, maxBytes+1))
		if int64(len(b)) > maxBytes {
			tooLarge = true
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			return
		}
		out = b
	}()
	go func() { defer wg.Done(); errBytes, _ = io.ReadAll(io.LimitReader(stderrPipe, airStderrMax)) }()
	wg.Wait()
	waitErr := cmd.Wait()
	close(done)
	res := sshRunResult{stdout: out, stderr: string(errBytes), tooLarge: tooLarge, timedOut: readCtx.Err() != nil}
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			res.exitCode = ee.ExitCode()
		} else {
			res.err = waitErr
		}
	}
	return res
}

func classifySSHFailure(exitCode int, stderr string) (string, string) {
	low := strings.ToLower(stderr)
	for _, pat := range []string{"remote host identification has changed", "host key verification failed", "offending ", "host key is known", "are you sure you want to continue connecting"} {
		if strings.Contains(low, pat) {
			return reasonHostKeyChanged, "host key verification failed"
		}
	}
	for _, pat := range []string{"permission denied", "authentication failed", "no more authentication methods", "load key", "agent refused operation"} {
		if strings.Contains(low, pat) {
			return reasonKeyRefused, "ssh key refused"
		}
	}
	if exitCode == 127 || exitCode == 126 || (strings.Contains(low, "minihost") && (strings.Contains(low, "not found") || strings.Contains(low, "no such file or directory") || strings.Contains(low, "cannot execute"))) {
		return reasonCLIMissing, "minihost CLI missing on node"
	}
	if exitCode == 2 && strings.Contains(low, "not in this build") {
		return reasonCLIMissing, "minihost CLI on node does not support node status"
	}
	return "", ""
}

func decodeAirAnswer(b []byte) (*NodeStatus, error) {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 {
		return nil, errors.New("node answer empty")
	}
	var env struct {
		SchemaVersion int               `json:"schema_version"`
		CheckedAt     string            `json:"checked_at"`
		CLIVersion    string            `json:"cli_version"`
		Load          *Load             `json:"load"`
		Disks         []Disk            `json:"disks"`
		Jobs          []json.RawMessage `json:"jobs"`
		Errors        []string          `json:"errors"`
		Use           json.RawMessage   `json:"use"`
		Allowed
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(&env); err != nil {
		return nil, errors.New("node answer invalid JSON")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, errors.New("node answer has trailing data")
	}
	if env.SchemaVersion != nodeSchemaVersion || env.Jobs == nil {
		return nil, errors.New("node answer schema differs")
	}
	if _, err := time.Parse(time.RFC3339, env.CheckedAt); err != nil {
		return nil, errors.New("node answer invalid checked_at")
	}
	if env.Load != nil && env.Load.Cores < 0 {
		return nil, errors.New("node answer invalid load")
	}
	for _, d := range env.Disks {
		if d.Mount == "" || d.UsedPct < 0 || d.UsedPct > 100 {
			return nil, errors.New("node answer invalid disk")
		}
	}
	jobs := make([]NodeJob, 0, len(env.Jobs))
	for _, rawRow := range env.Jobs {
		var row NodeJob
		if json.Unmarshal(rawRow, &row) != nil || row.Label == "" || !validJobSt[row.State] {
			return nil, errors.New("node answer job row schema differs")
		}
		if row.RunCount != nil && *row.RunCount < 0 {
			return nil, errors.New("node answer invalid run_count")
		}
		if row.NextRun != "" {
			if _, err := time.Parse(time.RFC3339, row.NextRun); err != nil {
				return nil, errors.New("node answer invalid job next_run")
			}
		}
		jobs = append(jobs, row)
	}
	var errs []string
	for _, e := range env.Errors {
		if len(errs) >= 16 {
			break
		}
		if e = oneLine(e); e != "" {
			errs = append(errs, e)
		}
	}
	return &NodeStatus{SchemaVersion: env.SchemaVersion, CheckedAt: env.CheckedAt, CLIVersion: env.CLIVersion, Load: env.Load, Disks: env.Disks, Jobs: jobs, Errors: errs, Use: readUse(env.Use), Allowed: env.Allowed.checked()}, nil
}

func groupAirJobs(r probe.CmdRunner, systems string, jobs []NodeJob) ([]probe.SystemGroup, int, error) {
	if systems == "" {
		return nil, len(jobs), nil // not set up: no job has a group
	}
	if r == nil {
		r = &probe.OSRunner{}
	}
	b, err := r.ReadFile(systems)
	if err != nil {
		return nil, 0, errors.New("systems.json unreadable")
	}
	var reg struct {
		Kinds   map[string]string
		Systems []struct{ ID, Kind, Label string }
		Jobs    map[string]string
	}
	if json.Unmarshal(b, &reg) != nil {
		return nil, 0, errors.New("systems.json invalid")
	}
	titles, order := map[string]string{}, make([]string, 0, len(reg.Systems))
	for _, s := range reg.Systems {
		title := s.Label
		if k := reg.Kinds[s.Kind]; k != "" {
			title = k + " / " + s.Label
		}
		titles[s.ID], order = title, append(order, s.ID)
	}
	bySys, unknown := map[string][]probe.JobRow{}, 0
	for _, j := range jobs {
		sysID, ok := reg.Jobs[j.Label]
		if !ok {
			sysID, ok = reg.Jobs[jobnames.Other(j.Label)]
		}
		if !ok || titles[sysID] == "" {
			unknown++
			continue
		}
		bySys[sysID] = append(bySys[sysID], probe.JobRow{
			ID: "user:" + j.Label, Name: j.Label, Domain: "user", Running: j.Running,
			LastExitCode: j.LastExitCode, LastExitText: j.LastExitText, Packaging: j.Packaging,
			AssociatedBundleID: j.AssociatedBundleID, State: j.State, RestartedAfterExit: j.RestartedAfterExit,
			NextRun: j.NextRun, StartMode: j.StartMode, RunCount: j.RunCount,
		})
	}
	var groups []probe.SystemGroup
	for _, sysID := range order {
		if rows := bySys[sysID]; len(rows) > 0 {
			sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
			groups = append(groups, probe.SystemGroup{ID: sysID, Title: titles[sysID], Rows: rows})
		}
	}
	return groups, unknown, nil
}
