package probe

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
)

type CmdResult = gate.CmdResult

type PathStat struct {
	Exists, IsDir, IsSymlink bool
	Mode                     fs.FileMode
	UID, GID                 uint32
	ModTime                  time.Time
}
type CmdRunner interface {
	Run(ctx context.Context, name string, args ...string) CmdResult
	HTTPGetStatus(ctx context.Context, url string) (int, error)
	ReadFile(path string) ([]byte, error)
	ReadDir(path string) ([]fs.DirEntry, error)
	Stat(path string) (PathStat, error)
}

// NetProber is an optional read-only extension implemented by OSRunner.
type NetProber interface {
	TCPCheck(ctx context.Context, addr string) bool
	HTTPGetBody(ctx context.Context, url string) (int, string, error)
}

// SymlinkReader is an optional read-only extension implemented by OSRunner.
type SymlinkReader interface {
	Readlink(path string) (string, error)
}

type OSRunner struct {
	EstateRootBin  string
	AllowSpeedTest bool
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
		base == "kcpassword" ||
		strings.HasSuffix(base, "-heartbeat-url") {
		return errors.New("refused read of protected secret path")
	}
	return nil
}

func checkReadOnlyCmd(er string, allowSpeed bool, name string, args []string) error {
	if er == "" {
		er = "/usr/local/libexec/estate-root"
	}
	base := filepath.Base(name)
	if base == "env" {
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
			return checkReadOnlyInEnv(er, allowSpeed, a, args[i+1:])
		}
		if i < len(args) {
			return checkReadOnlyInEnv(er, allowSpeed, args[i], args[i+1:])
		}
		return nil
	}
	if base == "sudo" {
		if len(args) != 3 || args[0] != "-n" || args[1] != er || args[2] != "verify" {
			return errors.New("refused sudo outside estate-root verify")
		}
	}
	if base == "launchctl" && len(args) > 0 {
		switch args[0] {
		case "bootstrap", "bootout", "kickstart", "load", "unload", "enable", "disable":
			return errors.New("refused mutating launchctl command")
		case "print", "dumpstate":
			return errors.New("refused launchctl print, its answer holds the environment of a job: use ReadJob")
		}
	}
	if base == "disk-link-check" {
		for _, a := range args {
			if a == "--speed" || strings.HasPrefix(a, "--speed=") {
				return errors.New("refused disk-link-check --speed")
			}
		}
	}
	if base == "networkQuality" && !allowSpeed {
		return errors.New("refused networkQuality without --speed-test")
	}
	if base == "claude" && !slices.Equal(args, []string{"mcp", "list"}) {
		return errors.New("refused claude other than mcp list")
	}
	if base == "op" {
		return errors.New("refused raw op invocation in read-only mode")
	}
	if base == "brew" && !isBrewOutdated(name, args) {
		if err := checkReadOnlyBrew(args); err != nil {
			return err
		}
	}
	if base == "tailscale" || base == "Tailscale" {
		if err := checkReadOnlyTailscale(args); err != nil {
			return err
		}
	}
	if base == "dscl" {
		if len(args) < 2 || (args[1] != "-read" && args[1] != "-list") {
			return errors.New("refused mutating dscl command")
		}
	}
	if base == "defaults" {
		if len(args) < 1 || args[0] != "read" {
			return errors.New("refused mutating defaults command")
		}
	}
	if base == "mount" && len(args) > 0 {
		return errors.New("refused mount with arguments, only the list is read-only")
	}
	if base == "scutil" && !(len(args) == 2 && args[0] == "--get") && !slices.Equal(args, []string{"--dns"}) && !slices.Equal(args, []string{"--nc", "list"}) {
		return errors.New("refused scutil other than --get, --dns and --nc list")
	}
	return nil
}

// isBrewOutdated is the one call that lists waiting updates. Run keeps Homebrew from updating itself first.
func isBrewOutdated(name string, args []string) bool {
	return name == "/opt/homebrew/bin/brew" && slices.Equal(args, []string{"outdated", "--json=v2"})
}

// checkReadOnlyInEnv is for a command behind env, which can take away what Run sets for brew outdated.
func checkReadOnlyInEnv(er string, allowSpeed bool, name string, args []string) error {
	if isBrewOutdated(name, args) {
		return errors.New("refused brew outdated behind env")
	}
	return checkReadOnlyCmd(er, allowSpeed, name, args)
}

func checkReadOnlyBrew(args []string) error {
	if len(args) == 0 {
		return errors.New("refused brew command without read-only subcommand")
	}
	switch args[0] {
	case "list", "info":
		return nil
	case "tap":
		if len(args) == 1 {
			return nil
		}
		return errors.New("refused mutating brew tap command")
	case "bundle":
		if len(args) == 6 && slices.Equal(args[1:5], []string{"check", "--verbose", "--no-upgrade", "--file"}) {
			return nil
		}
		if len(args) < 2 || args[1] != "dump" {
			return errors.New("refused brew bundle outside dump --file=-")
		}
		fileStdout := false
		for i := 2; i < len(args); i++ {
			a := args[i]
			if a == "--file=-" {
				fileStdout = true
			} else if a == "--file" && i+1 < len(args) && args[i+1] == "-" {
				fileStdout = true
				i++
			} else if strings.HasPrefix(a, "--file=") || a == "--file" {
				return errors.New("refused brew bundle dump to file path")
			}
		}
		if !fileStdout {
			return errors.New("refused brew bundle dump without --file=-")
		}
		return nil
	}
	return errors.New("refused mutating brew command")
}

func checkReadOnlyTailscale(args []string) error {
	i := 0
	for i < len(args) {
		if args[i] == "--socket" && i+1 < len(args) {
			i += 2
			continue
		}
		if strings.HasPrefix(args[i], "--socket=") {
			i++
			continue
		}
		break
	}
	if i >= len(args) {
		return errors.New("refused tailscale without read-only subcommand")
	}
	switch args[i] {
	case "status", "netcheck", "ping":
		return nil
	case "debug":
		if i+1 < len(args) && args[i+1] == "prefs" {
			return nil
		}
	case "serve", "funnel":
		if i+1 < len(args) && args[i+1] == "status" {
			return nil
		}
	}
	return errors.New("refused mutating tailscale command")
}

// CheckReadOnlyCmd enforces the Phase 1 read-only command boundary before execution.
func CheckReadOnlyCmd(estateRootBin string, allowSpeed bool, name string, args []string) error {
	return checkReadOnlyCmd(estateRootBin, allowSpeed, name, args)
}

func (r *OSRunner) Run(ctx context.Context, name string, args ...string) CmdResult {
	if err := checkReadOnlyCmd(r.EstateRootBin, r.AllowSpeedTest, name, args); err != nil {
		return CmdResult{ExitCode: 2, Err: err}
	}
	if err := gate.Cmd(ctx, config.InUse(), r, name, args...); err != nil {
		return CmdResult{ExitCode: 2, Err: err}
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(gate.Environ(name), "HOMEBREW_NO_AUTO_UPDATE=1")
	// Own process group: a timeout kills grandchildren too, so a stuck probe
	// cannot hold the output pipes open past its deadline.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	res := CmdResult{Stdout: out.String(), Stderr: errb.String()}
	if err != nil {
		if ctx.Err() != nil {
			res.ExitCode, res.Err = 2, ctx.Err()
			return res
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode, res.Err = 2, err
		}
	}
	return res
}

func (r *OSRunner) HTTPGetStatus(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := gate.Get(config.InUse(), req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, nil
}
func (r *OSRunner) TCPCheck(ctx context.Context, addr string) bool {
	if gate.Host(config.InUse(), addr) != nil {
		return false
	}
	d := gate.Dialer(config.InUse())
	d.Timeout = 500 * time.Millisecond
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
func (r *OSRunner) HTTPGetBody(ctx context.Context, url string) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	resp, err := gate.Get(config.InUse(), req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, string(b), err
}
func (r *OSRunner) ReadFile(p string) ([]byte, error) {
	if err := checkProtectedReadPath(p); err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}
func (r *OSRunner) Readlink(p string) (string, error)       { return os.Readlink(p) }
func (r *OSRunner) ReadDir(p string) ([]fs.DirEntry, error) { return os.ReadDir(p) }
func (r *OSRunner) Stat(p string) (PathStat, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PathStat{}, nil
		}
		return PathStat{}, err
	}
	ps := PathStat{Exists: true, IsDir: fi.IsDir(), IsSymlink: fi.Mode()&os.ModeSymlink != 0, Mode: fi.Mode().Perm(), ModTime: fi.ModTime()}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		ps.UID, ps.GID = st.Uid, st.Gid
	}
	return ps, nil
}

var (
	envStartRe = regexp.MustCompile(`^[ \t]*[A-Za-z0-9_ ]*environment = \{[ \t]*$`)
	ansiRe     = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

// ScrubLaunchctlEnv drops every `... environment = { ... }` block by indentation.
func ScrubLaunchctlEnv(raw string) string {
	lines := strings.Split(raw, "\n")
	out, inEnv, indent := make([]string, 0, len(lines)), false, 0
	for _, line := range lines {
		ws := len(line) - len(strings.TrimLeft(line, " \t"))
		if inEnv {
			inEnv = !(strings.TrimLeft(line, " \t") == "}" && ws <= indent)
			continue
		}
		if envStartRe.MatchString(line) {
			inEnv, indent = true, ws
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func StripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

type CalendarInterval struct {
	Month, Day, Weekday, Hour, Minute *int
}

type PlistMeta struct {
	Label, UserName, StandardErrorPath, StandardOutPath, Program string
	ProgramArguments, AssociatedBundleIdentifiers                []string
	StartInterval                                                int
	StartCalendarIntervals                                       []CalendarInterval
	KeepAlive, Disabled                                          bool
}

// StartMode says how launchd starts the job, whether or not it runs now. Empty when the plist cannot be read.
func (m PlistMeta) StartMode() string {
	switch {
	case m.StartInterval > 0 || len(m.StartCalendarIntervals) > 0:
		return "scheduled"
	case m.KeepAlive:
		return "always_on"
	case m.Label != "":
		return "on_demand"
	}
	return ""
}

func ReadPlistMeta(data []byte) PlistMeta {
	var m PlistMeta
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	depth, key, calKey := 0, "", ""
	inArr, inCal, inCalArr := false, false, false
	var curCal CalendarInterval
	setCal := func(k string, v int) {
		switch k {
		case "Month":
			curCal.Month = &v
		case "Day":
			curCal.Day = &v
		case "Weekday":
			curCal.Weekday = &v
		case "Hour":
			curCal.Hour = &v
		case "Minute":
			curCal.Minute = &v
		}
	}
	for tok, err := dec.Token(); err == nil; tok, err = dec.Token() {
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "dict":
				depth++
				if depth == 2 && key == "StartCalendarInterval" {
					inCal, curCal, calKey = true, CalendarInterval{}, ""
				}
				if depth == 2 && key == "KeepAlive" {
					m.KeepAlive = true
				}
			case "true":
				if depth == 1 && key == "KeepAlive" {
					m.KeepAlive = true
				}
				if depth == 1 && key == "Disabled" {
					m.Disabled = true
				}
			case "key":
				if depth == 1 {
					_ = dec.DecodeElement(&key, &t)
				} else if inCal && depth == 2 {
					_ = dec.DecodeElement(&calKey, &t)
				}
			case "array":
				if depth == 1 {
					inArr = true
					inCalArr = key == "StartCalendarInterval"
				}
			case "integer":
				var raw string
				if dec.DecodeElement(&raw, &t) == nil {
					if n, nerr := strconv.Atoi(strings.TrimSpace(raw)); nerr == nil {
						if depth == 1 && key == "StartInterval" {
							m.StartInterval = n
						} else if inCal && depth == 2 {
							setCal(calKey, n)
						}
					}
				}
			case "string":
				var v string
				if depth == 1 && dec.DecodeElement(&v, &t) == nil {
					switch key {
					case "Label", "UserName", "StandardErrorPath", "StandardOutPath", "Program":
						if !inArr {
							*map[string]*string{"Label": &m.Label, "UserName": &m.UserName, "StandardErrorPath": &m.StandardErrorPath, "StandardOutPath": &m.StandardOutPath, "Program": &m.Program}[key] = v
						}
					case "ProgramArguments":
						if inArr {
							m.ProgramArguments = append(m.ProgramArguments, v)
						}
					case "AssociatedBundleIdentifiers":
						if inArr {
							m.AssociatedBundleIdentifiers = append(m.AssociatedBundleIdentifiers, v)
						}
					}
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				if inCal && depth == 2 {
					m.StartCalendarIntervals = append(m.StartCalendarIntervals, curCal)
					inCal = false
				}
				depth--
			} else if t.Name.Local == "array" && depth == 1 {
				if inCalArr {
					inCalArr = false
				}
				inArr, key = false, ""
			}
		}
	}
	return m
}

func expandPath(p, home string) string {
	if home != "" && strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func repoRootFromConfig(cfgPath, explicit string) string {
	if explicit != "" {
		return explicit
	}
	for dir := filepath.Dir(cfgPath); dir != ""; {
		if filepath.Base(dir) == "tools" {
			return filepath.Dir(dir)
		}
		if p := filepath.Dir(dir); p == dir {
			break
		} else {
			dir = p
		}
	}
	return filepath.Dir(cfgPath)
}

// Exported wrappers keep planner and topology reusing probe parsers cleanly.
func ExpandPath(p, home string) string { return expandPath(p, home) }
func RepoRootFromConfig(cfgPath, explicit string) string {
	return repoRootFromConfig(cfgPath, explicit)
}
func DefStr(v, fb string) string { return defStr(v, fb) }

// ParseDFAvailKB returns the available 1024-byte blocks of df -k.
func ParseDFAvailKB(raw string) (int64, bool) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) < 2 {
		return 0, false
	}
	f := strings.Fields(lines[1])
	if len(f) < 4 {
		return 0, false
	}
	kb, err := strconv.ParseInt(f[3], 10, 64)
	return kb, err == nil
}

func ParseDFUsedPct(raw string) int                      { return parseDFUsedPct(raw) }
func UsedPctOf(df CmdResult, mount string) *int          { return usedPctOf(df, mount) }
func ParseDiskLinkTable(raw string) map[string][2]string { return parseDiskLinkTable(raw) }
func ParseKV(raw string) map[string]string               { return parseKV(raw) }
func ParseTailnetOutput(raw string) (map[string]bool, map[string]string, bool) {
	return parseTailnetOutput(raw)
}
func ParseLaunchctlList(raw string) map[string][2]int { return parseLaunchctlList(raw) }
func IsAllowlisted(label string, prefixes, labels []string) bool {
	return isAllowlisted(label, prefixes, labels)
}
func PlistSet(r CmdRunner, dir string) map[string]string { return plistSet(r, dir) }
func PkgInfo(m PlistMeta) (string, string)               { return pkgInfo(m) }
func NextCalendarRun(ivs []CalendarInterval, after time.Time, loc *time.Location) (time.Time, bool) {
	return nextCalendarRun(ivs, after, loc)
}

type MiniJobStatus struct {
	Label, LastExitText string
	Running             bool
	LastExitCode        *int
}

func ParseMiniJobsStatus(raw string) MiniJobStatus {
	st := parseMiniJobsStatus(raw)
	return MiniJobStatus{Label: st.Label, LastExitText: st.LastExitText, Running: st.Running, LastExitCode: st.LastExitCode}
}

type JobSys struct {
	Title        string
	Jobs, Stages []string
}

func ParseJobSystemsList(raw string) []JobSys {
	src := parseJobSystemsList(raw)
	out := make([]JobSys, len(src))
	for i, s := range src {
		out[i] = JobSys{Title: s.Title, Jobs: s.Jobs, Stages: s.Stages}
	}
	return out
}
