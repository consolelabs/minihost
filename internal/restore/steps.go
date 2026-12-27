package restore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/executor"
	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

// step is one ordered restore item. A failing check runs the action (user
// command or estate-root verb) when one exists, else stops at gate or fails.
type step struct {
	id, phase, name string
	gate, command   string // human gate ID and the one command printed for a person
	hardware        bool   // vm-skipped on --vm-target
	security        bool   // checked again on every run, even after its phase finished
	check           func(ctx context.Context) (bool, string)
	user            []string // RunMutate argv
	verb            string   // estate-root verb
	args            []string
	run             func(ctx context.Context) (string, string, *tx.HumanGate)
	ownsTx          bool   // run takes its own apply.lock, so the phase tx closes first
	plan            string // dry-run text for run steps

	after func() string // runs after the action, also a failed one, and says what is missing; empty when nothing is

	commandFor func(detail string) string // another gate command for some failures
}

// probeFailed prefixes a check detail when the probe itself broke. Its human
// gate would point a person at the wrong fix, so the step fails instead.
const probeFailed = "probe failed: "

// connectReadOK is the success line prefix of connect-read-check.sh.
const connectReadOK = "connect-read-check: OK host="

func (s step) gates(detail string) bool {
	return s.gate != "" && !strings.HasPrefix(detail, probeFailed)
}

func (s step) gateCommand(detail string) string {
	if s.commandFor != nil {
		return s.commandFor(detail)
	}
	return s.command
}

func (x *run) securitySteps(phase string) []step {
	out := []step{}
	for _, s := range x.steps(phase) {
		if s.security {
			out = append(out, s)
		}
	}
	return out
}

func (s step) hasAction() bool { return len(s.user) > 0 || s.verb != "" || s.run != nil }

func (s step) actionText() string {
	switch {
	case s.verb != "":
		return strings.TrimSpace("estate-root " + s.verb + " " + strings.Join(s.args, " "))
	case len(s.user) > 0:
		return strings.Join(s.user, " ")
	}
	return s.plan
}

func probeErrMsg(name string, err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf("%s%s timed out (%v)", probeFailed, name, err)
	}
	return fmt.Sprintf("%s%s: %v", probeFailed, name, err)
}

func (x *run) out(ctx context.Context, name string, args ...string) (string, string) {
	res := x.r.Run(ctx, name, args...)
	if res.Err != nil {
		if errors.Is(res.Err, context.DeadlineExceeded) {
			return "", fmt.Sprintf("%s timed out (%v)", name, res.Err)
		}
		return "", name + ": " + res.Err.Error()
	}
	if res.ExitCode != 0 {
		return "", fmt.Sprintf("%s exited %d", name, res.ExitCode)
	}
	return res.Stdout, ""
}

func (x *run) cmdHas(want, name string, args ...string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		o, e := x.out(ctx, name, args...)
		if e != "" {
			return false, e
		}
		if !strings.Contains(o, want) {
			return false, fmt.Sprintf("%s output lacks %q", name, want)
		}
		return true, fmt.Sprintf("%s reports %q", name, want)
	}
}

func (x *run) eqCheck(label, want, name string, args ...string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		res := x.r.Run(ctx, name, args...)
		if res.Err != nil {
			return false, probeErrMsg(name, res.Err)
		}
		if got := strings.TrimSpace(res.Stdout); res.ExitCode != 0 || got == "" {
			return false, fmt.Sprintf("%s is not set (want %q)", label, want)
		} else if got != want {
			return false, fmt.Sprintf("%s is %q, want %q", label, got, want)
		}
		return true, want
	}
}

func (x *run) hasCheck(want, missingMsg, wrongFmt, name string, args ...string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		res := x.r.Run(ctx, name, args...)
		if res.Err != nil {
			return false, probeErrMsg(name, res.Err)
		}
		if res.ExitCode != 0 {
			return false, missingMsg
		}
		if !strings.Contains(res.Stdout, want) {
			return false, fmt.Sprintf(wrongFmt, firstLine(res.Stdout))
		}
		return true, fmt.Sprintf("%s reports %q", name, want)
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

func (x *run) exists(path string) func(context.Context) (bool, string) {
	return x.existsMsg(path, path+" missing")
}

func (x *run) existsMsg(path, missingMsg string) func(context.Context) (bool, string) {
	return func(context.Context) (bool, string) {
		if st, err := x.r.Stat(path); err != nil {
			return false, "stat " + path + ": " + err.Error()
		} else if !st.Exists {
			return false, missingMsg
		}
		return true, path + " present"
	}
}

const (
	sshdKeysOnlyConf    = "/etc/ssh/sshd_config.d/000-keys-only.conf"
	sshdKeysOnlyPending = "/etc/ssh/000-keys-only.conf.pending"
	sshdKeysOnlyPrev    = "/etc/ssh/000-keys-only.conf.prev"
	sshdKeysOnlyOld     = "/etc/ssh/000-keys-only.conf.old"
)

// Check details that change which command the gate prints.
const (
	noPasswordFile  = "auto-login password file /etc/kcpassword is missing"
	badPasswordFile = "auto-login password file /etc/kcpassword is not protected"
	passwordFolder  = "/etc/kcpassword is not the auto-login password file"
	noAppReceipt    = "Tailscale.app is there but its package receipt is missing"
)

// tailscaleReceipt is the pkg id the tailscale-app cask installs.
const tailscaleReceipt = "com.tailscale.ipn.macsys" // private-data: allow a public label

// tailscaleAppOK wants the app and its receipt: a failed pkg can leave the app
// folder behind.
func (x *run) tailscaleAppOK() func(context.Context) (bool, string) {
	present := x.existsMsg("/Applications/Tailscale.app", "Tailscale.app is not installed (/Applications/Tailscale.app missing)")
	return func(ctx context.Context) (bool, string) {
		if ok, detail := present(ctx); !ok {
			return false, detail
		}
		res := x.r.Run(ctx, "pkgutil", "--pkg-info", tailscaleReceipt)
		if res.Err != nil {
			return false, probeErrMsg("pkgutil", res.Err)
		}
		if res.ExitCode != 0 {
			return false, fmt.Sprintf("%s (%s), so the install did not finish", noAppReceipt, tailscaleReceipt)
		}
		return true, "Tailscale.app and receipt " + tailscaleReceipt + " present"
	}
}

// autologinOK checks autoLoginUser, and that /etc/kcpassword is a root:wheel
// 0600 file, not a link or a folder (it never reads it).
func (x *run) autologinOK(u string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		res := x.r.Run(ctx, "defaults", "read", "/Library/Preferences/com.apple.loginwindow", "autoLoginUser")
		if res.Err != nil {
			return false, probeErrMsg("defaults", res.Err)
		}
		if got := strings.TrimSpace(res.Stdout); res.ExitCode != 0 || got == "" {
			return false, fmt.Sprintf("auto-login user is not set (want %q)", u)
		} else if got != u {
			return false, fmt.Sprintf("auto-login user is %q, want %q", got, u)
		}
		st, err := x.r.Stat("/etc/kcpassword")
		if err != nil {
			return false, probeFailed + "stat /etc/kcpassword: " + err.Error()
		}
		if st.IsDir {
			return false, fmt.Sprintf("%s: it is a folder; move it away, then run restore again", passwordFolder)
		}
		if !st.Exists {
			return false, fmt.Sprintf("%s for %q; sysadminctl can exit 0 and write none, so %s", noPasswordFile, u, x.cfg.Say("password_file_missing", "turn automatic login on in System Settings, which writes it", "{user}", u))
		}
		wrong := []string{}
		if st.IsSymlink {
			wrong = append(wrong, "it is a link")
		}
		if st.Mode.Perm() != 0o600 {
			wrong = append(wrong, fmt.Sprintf("mode is %04o, want 0600", st.Mode.Perm()))
		}
		if st.UID != 0 || st.GID != 0 {
			wrong = append(wrong, fmt.Sprintf("owner is %d:%d, want 0:0 (root:wheel)", st.UID, st.GID))
		}
		if len(wrong) > 0 {
			return false, fmt.Sprintf("%s: %s; %s", badPasswordFile, strings.Join(wrong, ", "), x.cfg.Say("password_file_wrong", "set its owner and mode, or remove a link and turn automatic login on again", "{user}", u))
		}
		return true, fmt.Sprintf("auto-login configured for %s (/etc/kcpassword is root:wheel 0600)", u)
	}
}

// sshdKeysOnlyOK verifies no unfinished-run marker remains, the drop-in turns
// password logins off, no Match block turns one back on, and sshd's effective
// config agrees. "sshd -G" prints what "sshd -T" prints without needing the
// root-only host keys. Anything it cannot read is a gate, never a pass. fix gets
// the gate command when the step's own command is not the one that helps.
func (x *run) sshdKeysOnlyOK(keyPath, opUser, remoteHost string, fix *string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		*fix = ""
		unread := func(what string) (bool, string) {
			*fix = fmt.Sprintf("sudo sshd -T -C user=%s,host=localhost,addr=127.0.0.1", config.ShellWord(opUser))
			return false, "sshd's password settings could not be checked: " + what + "; the command shows what sshd allows and changes nothing. This step passes once your user can read every sshd config file and \"sshd -G\" works"
		}
		remoteCheck := fmt.Sprintf("ssh -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no %s@%s true", config.ShellWord(opUser), config.ShellWord(remoteHost))
		general, testFirst, keysFirst, verifies := x.sshdCommand(keyPath, opUser) == "", "", "", fmt.Sprintf(" (will verify %s)", keyPath)
		if general {
			verifies = "" // only the command of the host looks at the key
			keysFirst = "; before that, confirm for each of these logins that its key works from another machine, or it is locked out (the test for " + opUser + " is " + remoteCheck + ")"
			testFirst = "; before that, confirm a key from another machine logs in (" + remoteCheck + ")"
		}
		for _, marker := range []string{sshdKeysOnlyPending, sshdKeysOnlyPrev} {
			if mst, err := x.r.Stat(marker); err != nil {
				return false, probeFailed + "stat " + marker + ": " + err.Error()
			} else if mst.Exists {
				// The text of the host sends a person to its command, and only that takes the marker away.
				said := x.cfg.Say("sshd_unfinished", "", "{file}", marker, "{check}", remoteCheck)
				if said == "" || general {
					*fix = "sudo mv " + marker + " " + marker + ".old"
					said = fmt.Sprintf("an earlier change of sshd did not end (%s present); confirm remote key login (%s), then move that file away", marker, remoteCheck)
				}
				return false, said
			}
		}
		if st, err := x.r.Stat(sshdKeysOnlyConf); err != nil {
			return unread("cannot stat " + sshdKeysOnlyConf + ": " + err.Error())
		} else if st.Exists {
			text, err := x.r.ReadFile(sshdKeysOnlyConf)
			if err != nil {
				return unread("cannot read " + sshdKeysOnlyConf + ": " + err.Error())
			}
			if o := passwordLoginLeft(string(text)); o != "" {
				return false, fmt.Sprintf("%s does not set %s no, so password login may be open; run the command to write it again%s", sshdKeysOnlyConf, o, testFirst)
			}
			where, option, err := x.matchPasswordLogin(sshdMain, false, 0)
			if err != nil {
				return unread(err.Error())
			}
			if where != "" {
				*fix = config.Command("Take the line out by hand: the name of the file has a control character, so no command is shown", "sudo vi %s", where)
				return false, fmt.Sprintf("%s: a Match block sets %s to something other than no, so password login is open for the logins it matches; remove that line%s", where, option, keysFirst)
			}
			res := x.r.Run(ctx, "/usr/sbin/sshd", "-G")
			if res.Err != nil {
				return unread("sshd -G: " + res.Err.Error())
			}
			if res.ExitCode != 0 {
				return unread(fmt.Sprintf("sshd -G exited %d: %s", res.ExitCode, firstLine(res.Stderr)))
			}
			if o := passwordLoginLeft(res.Stdout); o != "" {
				return false, fmt.Sprintf("sshd's effective config does not have %s no: a line read before %s wins, so check /etc/ssh/sshd_config and sshd_config.d%s", o, sshdKeysOnlyConf, testFirst)
			}
			return true, "sshd keys-only config present and in effect"
		}
		if keyPath == "" {
			return false, probeFailed + "system_settings.security.sshd_key_path is not set in manifest"
		}
		if kst, err := x.r.Stat(keyPath); err != nil {
			return false, probeFailed + "stat " + keyPath + ": " + err.Error()
		} else if !kst.Exists {
			return false, fmt.Sprintf("sshd keys-only config and manifest SSH key %s are missing; turn on Remote Login, stage your SSH key and authorized_keys, confirm remote key login from another machine (%s), then run the command", keyPath, remoteCheck)
		}
		return false, fmt.Sprintf("sshd still allows password login (%s missing); before closing password login, confirm a key from another machine logs in (%s), then run the command%s", sshdKeysOnlyConf, remoteCheck, verifies)
	}
}

// sshdCommand is the command of this host that closes password login, empty when it has none.
func (x *run) sshdCommand(keyPath, opUser string) string {
	return x.cfg.Say("sshd_keys_only", "", "{key}", keyPath, "{user}", opUser)
}

// closePasswordLogin writes the file on any Mac and takes it back when sshd does not accept it. sshd reads every file in sshd_config.d,
// so the old one waits outside. sh runs it, so it is the same command for bash, zsh and fish.
func closePasswordLogin(isThere bool) string {
	take, back := "", "rm -f "+sshdKeysOnlyConf+` && echo "It did not work: the new file is gone again."`
	if isThere {
		take, back = "cp -p "+sshdKeysOnlyConf+" "+sshdKeysOnlyOld+" || exit; ", "cp -p "+sshdKeysOnlyOld+" "+sshdKeysOnlyConf+` && echo "It did not work: the old file is back."`
	}
	// The trap comes after the first copy: before it nothing has changed, and half a copy may not go back.
	return `sudo sh -c '` + take + `back() { ` + back + ` >&2; exit 1; }; trap back INT HUP TERM; printf "PasswordAuthentication no\nKbdInteractiveAuthentication no\n" > ` + sshdKeysOnlyConf + ` && sshd -t && exit; back'`
}

// typed is a command with values of minihost.toml in it.
func typed(what, format string, words ...string) string {
	return config.Command("Correct "+what+" in minihost.toml first: it has a control character, so no command is shown", format, words...)
}

// tailscaledRunning checks that the Homebrew tailscaled socket exists and answers with a known live state.
func (x *run) tailscaledRunning(sock string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		if st, err := x.r.Stat(sock); err != nil {
			return false, probeFailed + "stat " + sock + ": " + err.Error()
		} else if !st.Exists {
			return false, fmt.Sprintf("Homebrew tailscaled root service is not running (%s missing)", sock)
		}
		res := x.r.Run(ctx, "/opt/homebrew/bin/tailscale", "--socket", sock, "status")
		if res.Err != nil {
			return false, probeErrMsg("tailscale", res.Err)
		}
		combined := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
		if combined == "" {
			return false, fmt.Sprintf("Homebrew tailscaled root service gave an empty answer on %s", sock)
		}
		low := strings.ToLower(combined)
		if strings.Contains(low, "failed to connect") || strings.Contains(low, "connection refused") || strings.Contains(low, "no such file or directory") {
			return false, fmt.Sprintf("Homebrew tailscaled root service is not answering on %s", sock)
		}
		if strings.Contains(low, "logged out") || strings.Contains(low, "tailscale is stopped") || strings.Contains(low, "needslogin") {
			return true, fmt.Sprintf("Homebrew tailscaled answering on %s", sock)
		}
		if res.ExitCode == 0 && (strings.HasPrefix(res.Stdout, "100.") || strings.HasPrefix(res.Stdout, "fd7a:115c:a1e0:")) { // private-data: allow the start of the public range of Tailscale
			return true, fmt.Sprintf("Homebrew tailscaled answering on %s", sock)
		}
		return false, fmt.Sprintf("Homebrew tailscaled root service returned an unknown answer on %s (%s)", sock, firstLine(combined))
	}
}

func (x *run) http200(url string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		if why := x.cfg.BarredURL(url); why != "" {
			return false, url + " was not asked: " + why
		}
		code, err := x.r.HTTPGetStatus(ctx, url)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return false, fmt.Sprintf("%s timed out (%v)", url, err)
			}
			return false, url + ": " + err.Error()
		}
		if code != 200 {
			return false, fmt.Sprintf("%s returned %d", url, code)
		}
		return true, url + " 200"
	}
}

// rehearsalName appends "-rehearsal" under --vm-target so a VM never takes the real host name.
func rehearsalName(name, vmTarget string) string {
	if vmTarget != "" && name != "" && !strings.HasSuffix(name, "-rehearsal") {
		return name + "-rehearsal"
	}
	return name
}

// pmsetOK checks `pmset -g` columns for the given power keys (all four when omitted).
func (x *run) pmsetOK(cfg *config.Config, keys ...string) func(context.Context) (bool, string) {
	want := map[string]int{
		"autorestart": cfg.SystemSettings.Power.Autorestart, "sleep": cfg.SystemSettings.Power.Sleep,
		"disksleep": cfg.SystemSettings.Power.Disksleep, "powernap": cfg.SystemSettings.Power.Powernap,
	}
	if len(keys) == 0 {
		keys = []string{"autorestart", "sleep", "disksleep", "powernap"}
	}
	return func(ctx context.Context) (bool, string) {
		res := x.r.Run(ctx, "pmset", "-g")
		if res.Err != nil {
			return false, probeErrMsg("pmset", res.Err)
		}
		if res.ExitCode != 0 {
			return false, "power settings unavailable from pmset"
		}
		got := map[string]string{}
		for _, line := range strings.Split(res.Stdout, "\n") {
			if f := strings.Fields(line); len(f) >= 2 {
				got[f[0]] = f[1]
			}
		}
		for _, k := range keys {
			if got[k] != strconv.Itoa(want[k]) {
				v := got[k]
				if v == "" {
					v = "missing"
				}
				return false, fmt.Sprintf("power setting %s is %s, want %d", k, v, want[k])
			}
		}
		return true, "power policy matches"
	}
}

// secretFilesStaged checks Connect credential files exist with no group or
// other bits. It only stats; it never reads a secret file.
func (x *run) secretFilesStaged(paths ...string) func(context.Context) (bool, string) {
	return func(context.Context) (bool, string) {
		for _, p := range paths {
			if p == "" {
				continue
			}
			st, err := x.r.Stat(p)
			if err != nil || !st.Exists {
				return false, fmt.Sprintf("1Password Connect credential file %s is not staged", p)
			}
			if st.Mode.Perm()&0o077 != 0 {
				return false, fmt.Sprintf("1Password Connect credential file %s has mode %o, want 0600", p, st.Mode.Perm())
			}
		}
		return true, "Connect credentials staged (0600)"
	}
}

// packagesFreeGB is an estimate of what the small list for a guest needs.
const packagesFreeGB = 10

// brewfile is the full list, or with --vm-target the small one beside it, which fits in a guest.
func (x *run) brewfile() string {
	p := x.repoPath(x.cfg.Packages.BrewfileSource)
	if p != "" && x.opts.VMTarget != "" && x.opts.Copy == nil {
		p += ".vm"
	}
	return p
}

// missingItem matches a line of "brew bundle check --verbose". A service that is not started is not a missing item.
var missingItem = regexp.MustCompile(`(?m)^→ (.+) needs to be (\w+)`)

// brewMissing asks Homebrew which entries of the Brewfile are not installed, because brew bundle can pass over one with no line.
func (x *run) brewMissing() string {
	ctx, cancel := context.WithTimeout(x.ctx, 5*time.Minute)
	defer cancel()
	if x.opts.Progress != nil {
		fmt.Fprintln(x.opts.Progress, "  pkg-brew-bundle: ended; now asking Homebrew what is not installed")
		defer beatWhile(x.opts.Progress, "  pkg-brew-bundle: still asking Homebrew what is not installed")()
	}
	res := x.r.Run(ctx, "/opt/homebrew/bin/brew", "bundle", "check", "--verbose", "--no-upgrade", "--file", x.brewfile())
	if res.Err == nil && res.ExitCode == 0 {
		return ""
	}
	names, services := []string{}, 0
	for _, m := range missingItem.FindAllStringSubmatch(printable(res.Stdout+"\n"+res.Stderr), -1) {
		switch {
		case strings.HasPrefix(m[1], "Service "):
			services++
		case m[2] == "installed" || m[2] == "tapped":
			names = append(names, m[1])
		default:
			names = append(names, m[1]+" (has to be "+m[2]+")")
		}
	}
	switch {
	case len(names) > 0:
		return "not installed: " + strings.Join(names, ", ")
	case res.Err == nil && services > 0 && res.ExitCode == 1 && !strings.Contains(res.Stdout+res.Stderr, "Error: "):
		return ""
	}
	return "brew bundle check gave no answer, so it is not known what is missing: " + firstLine(errText(res))
}

// landed reads what Homebrew has put in place. It is false when the disk gives no answer in time.
func (x *run) landed() (brewDisk, bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(x.ctx), askLimit)
	defer cancel()
	got := make(chan *brewDisk, 1)
	// shortcut: a read of a dead disk keeps this goroutine, one for each progress line; keep one reader when a run can stall for days
	go func() {
		defer close(got)
		cellar, ok1 := x.countItems("/opt/homebrew/Cellar")
		casks, ok2 := x.countItems("/opt/homebrew/Caskroom")
		o, _ := x.out(ctx, "df", "-Pk", probe.DefStr(x.cfg.Storage.Internal.Mount, "/"))
		if free, ok3 := probe.ParseDFAvailKB(o); ok1 && ok2 && ok3 {
			got <- &brewDisk{cellar, casks, free}
		}
	}()
	select {
	case d := <-got:
		if d != nil {
			return *d, true
		}
	case <-ctx.Done():
	}
	return brewDisk{}, false
}

func (x *run) countItems(dir string) (int, bool) {
	list, err := x.r.ReadDir(dir)
	n := 0
	for _, e := range list {
		if !strings.HasPrefix(e.Name(), ".") {
			n++
		}
	}
	return n, err == nil || errors.Is(err, os.ErrNotExist)
}

// packagesSpaceOK checks the free space once. Packages that landed in an earlier run have taken their part of it.
func (x *run) packagesSpaceOK(mount string) func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		if x.st.PackagesSpaceOK {
			return true, "free space was checked before the first package"
		}
		o, e := x.out(ctx, "df", "-Pk", mount)
		if e != "" {
			return false, probeFailed + e
		}
		kb, ok := probe.ParseDFAvailKB(o)
		if !ok {
			return false, probeFailed + "df gave no free space for " + mount
		}
		free := kb * 1024 / 1e9
		return free >= packagesFreeGB, fmt.Sprintf("%s has %d GB free; the small list needs about %d GB", mount, free, packagesFreeGB)
	}
}

func (x *run) repoPath(rel string) string {
	if rel == "" || filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(x.repo, rel)
}

func (x *run) doctor(ctx context.Context) (bool, string) {
	if x.opts.Doctor != nil {
		return x.opts.Doctor(ctx)
	}
	// ctx ends after one probe limit, and doctor has many probes.
	ctx, cancel := context.WithTimeout(x.ctx, probe.DoctorRunLimit(x.opts.ProbeTimeout))
	defer cancel()
	rep, _, err := probe.CollectDoctor(ctx, x.cfg, probe.DoctorOptions{
		Runner: x.r, ConfigPath: x.opts.ConfigPath, RepoRoot: x.repo, Home: x.opts.Home,
		VMTarget: x.opts.VMTarget, ProbeTimeout: x.opts.ProbeTimeout,
	})
	if err != nil {
		return false, err.Error()
	}
	d := fmt.Sprintf("doctor: %d pass, %d warn, %d fail", rep.Summary.Pass, rep.Summary.Warn, rep.Summary.Fail)
	if rep.Summary.VMSkipped > 0 {
		d += fmt.Sprintf(", %d vm-skipped", rep.Summary.VMSkipped)
	}
	if len(rep.Errors) > 0 {
		d += fmt.Sprintf(", %d errors", len(rep.Errors))
	}
	return rep.Summary.Fail == 0 && len(rep.Errors) == 0, d
}

func (x *run) applyJobs(ctx context.Context) (string, string, *tx.HumanGate) {
	var code int
	var gate *tx.HumanGate
	var detail string
	if x.opts.ApplyJobs != nil {
		code, gate, detail = x.opts.ApplyJobs(ctx)
	} else {
		res, c, err := executor.Apply(ctx, x.cfg, executor.ApplyOptions{
			Runner: x.r, Store: x.store, ConfigPath: x.opts.ConfigPath, RepoRoot: x.repo, Home: x.opts.Home, Target: "jobs", SkipPlanIDCheck: true,
		})
		code = c
		if err != nil {
			detail = err.Error()
		} else {
			gate = res.HumanGate
			detail = fmt.Sprintf("apply --target jobs: state=%s applied=%d", res.FinalState, len(res.Applied))
			if res.Error != "" {
				detail += ": " + res.Error
			}
		}
	}
	switch {
	case code == 0:
		return StatusApplied, detail, nil
	case code == 5 && gate != nil:
		return StatusGate, detail, gate
	}
	return StatusFail, fmt.Sprintf("exit %d: %s", code, detail), nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func connectText(credentials, credentialsRef, token, tokenRef string) string {
	files := []string{}
	for _, f := range [][2]string{{credentials, credentialsRef}, {token, tokenRef}} {
		if f[0] != "" && f[1] != "" {
			f[0] += " from " + f[1]
		}
		if f[0] != "" {
			files = append(files, f[0])
		}
	}
	return "Put the files of 1Password Connect in place, for its user only (mode 0600): " + strings.Join(files, ", ")
}

// buildSteps returns the ordered steps of one phase.
func buildSteps(x *run, phase string) []step {
	c := x.cfg
	home := x.opts.Home
	var s []step
	add := func(st step) { st.phase = phase; s = append(s, st) }
	switch phase {
	case "system":
		compName := rehearsalName(c.Host.Name, x.opts.VMTarget)
		add(step{id: "sys-computer-name", name: "computer name", gate: "HG-02",
			check:   x.eqCheck("computer name", compName, "scutil", "--get", "ComputerName"),
			command: typed("the name of the host", "sudo scutil --set ComputerName %s", compName)})
		if c.Host.LocalHostname != "" {
			localName := rehearsalName(c.Host.LocalHostname, x.opts.VMTarget)
			add(step{id: "sys-local-hostname", name: "local hostname", gate: "HG-02",
				check:   x.eqCheck("local hostname", localName, "scutil", "--get", "LocalHostName"),
				command: typed("local_hostname", "sudo scutil --set LocalHostName %s", localName)})
		}
		if c.Host.Timezone != "" {
			add(step{id: "sys-timezone", name: "timezone", gate: "HG-02",
				check:   x.hasCheck(c.Host.Timezone, fmt.Sprintf("timezone link /etc/localtime is missing (want %q)", c.Host.Timezone), "timezone is %q, want "+strconv.Quote(c.Host.Timezone), "readlink", "/etc/localtime"),
				command: typed("timezone", "sudo systemsetup -settimezone %s", c.Host.Timezone)})
		}
		if !c.Host.FileVault {
			add(step{id: "sys-filevault-off", name: "FileVault off", gate: "HG-01", hardware: true, security: true,
				check:   x.hasCheck("FileVault is Off.", "FileVault status unavailable (must be Off)", "FileVault is not Off (%s)", "fdesetup", "status"),
				command: "Open System Settings -> Privacy & Security -> FileVault -> Turn Off (verify: fdesetup status)"})
		}
		p := c.SystemSettings.Power
		pmCmd := fmt.Sprintf("sudo pmset -a autorestart %d sleep %d disksleep %d powernap %d", p.Autorestart, p.Sleep, p.Disksleep, p.Powernap)
		if x.opts.VMTarget != "" {
			pmCmd = fmt.Sprintf("sudo pmset -a sleep %d disksleep %d powernap %d", p.Sleep, p.Disksleep, p.Powernap)
		}
		add(step{id: "sys-power", name: "power policy", gate: "HG-02", security: true, check: x.pmsetOK(c, "sleep", "disksleep", "powernap"), command: pmCmd})
		add(step{id: "sys-power-autorestart", name: "power autorestart", gate: "HG-02", hardware: true, security: true, check: x.pmsetOK(c, "autorestart"),
			command: fmt.Sprintf("sudo pmset -a autorestart %d", p.Autorestart)})
		if u := probe.DefStr(c.SystemSettings.Security.AutologinUser, c.Host.AutologinUser); u != "" {
			set := typed("autologin_user", "sudo sysadminctl -autologin set -userName %s -password -", u)
			add(step{id: "sys-autologin", name: "auto-login user", gate: "HG-02", security: true,
				check: x.autologinOK(u), command: set,
				commandFor: func(detail string) string {
					if strings.HasPrefix(detail, noPasswordFile) || strings.HasPrefix(detail, badPasswordFile) {
						other := "Open System Settings -> Users & Groups -> Automatically log in as -> " + u
						switch {
						case strings.Contains(detail, "it is a link"):
							other = "Remove the link with sudo rm /etc/kcpassword. Then: " + other
						case strings.HasPrefix(detail, badPasswordFile):
							other = "sudo chown root:wheel /etc/kcpassword && sudo chmod 600 /etc/kcpassword"
						}
						return x.cfg.Say("password_file", other)
					}
					if strings.HasPrefix(detail, passwordFolder) {
						return "sudo mv /etc/kcpassword /etc/kcpassword.folder"
					}
					return set
				}})
		}
	case "users":
		add(step{id: "usr-fish", name: "fish login shell", check: x.exists("/opt/homebrew/bin/fish"), user: []string{"brew", "install", "fish"}})
		if c.Path("server_user") != "" { // the account that runs the services of this host
			account := func(missing, wrong string) func(string) string {
				return func(detail string) string {
					if strings.Contains(detail, "has wrong") {
						missing = wrong
					}
					return x.cfg.Say("service_account", missing)
				}
			}
			if user, err := c.ServiceUser(); err != nil {
				add(step{id: "usr-service", name: "account of the services", gate: "HG-03", security: true,
					check:   func(context.Context) (bool, string) { return false, err.Error() },
					command: "Write service_user in " + config.HostToolsFile + ", then run this phase again"})
			} else {
				name, group := user.Name, user.Group
				add(step{id: "usr-" + name, name: fmt.Sprintf("%s account uid %d", name, user.UID), gate: "HG-03", security: true,
					check:      x.hasCheck(fmt.Sprintf("UniqueID: %d", user.UID), fmt.Sprintf("service account %q (UID %d) is missing", name, user.UID), fmt.Sprintf("service account %q has wrong UID (%%s, want %d)", name, user.UID), "dscl", ".", "-read", "/Users/"+name, "UniqueID"),
					commandFor: account(fmt.Sprintf("sudo sysadminctl -addUser %s -UID %d -password -", name, user.UID), fmt.Sprintf("Open System Settings -> Users & Groups -> Advanced Options of the account %s and give it the user ID %d. Its files keep the old number", name, user.UID))})
				add(step{id: "usr-" + group, name: fmt.Sprintf("%s group gid %d", group, user.GID), gate: "HG-03", security: true,
					check:      x.hasCheck(fmt.Sprintf("PrimaryGroupID: %d", user.GID), fmt.Sprintf("group %q (GID %d) is missing", group, user.GID), fmt.Sprintf("group %q has wrong GID (%%s, want %d)", group, user.GID), "dscl", ".", "-read", "/Groups/"+group, "PrimaryGroupID"),
					commandFor: account(fmt.Sprintf("sudo dseditgroup -o create -i %d %s", user.GID, group), fmt.Sprintf("sudo dscl . -create /Groups/%s PrimaryGroupID %d", group, user.GID))})
			}
		}
		if c.SystemSettings.Security.SSHDKeysOnly {
			keyPath := probe.ExpandPath(c.SystemSettings.Security.SSHDKeyPath, home)
			opUser := probe.DefStr(probe.DefStr(c.SystemSettings.Security.AutologinUser, c.Host.AutologinUser), filepath.Base(home))
			remoteHost := rehearsalName(c.Host.Name, x.opts.VMTarget)
			if c.Host.LocalHostname != "" {
				remoteHost = rehearsalName(c.Host.LocalHostname, x.opts.VMTarget) + ".local"
			}
			fix := new(string)
			add(step{id: "usr-sshd-keys-only", name: "sshd keys-only", gate: "HG-03", security: true,
				check: x.sshdKeysOnlyOK(keyPath, opUser, remoteHost, fix),
				commandFor: func(detail string) string {
					if *fix != "" {
						return *fix
					}
					if said := x.sshdCommand(keyPath, opUser); said != "" {
						return said
					}
					if strings.Contains(detail, "a line read before") {
						return "Take that line out of its file, then: sudo sshd -t"
					}
					return closePasswordLogin(strings.Contains(detail, "to write it again"))
				}})
		}
	case "network":
		add(step{id: "net-tailscale-brew", name: "tailscale formula", check: x.exists("/opt/homebrew/bin/tailscale"), user: []string{"brew", "install", "tailscale"}})
		cask := "brew install --cask tailscale-app"
		add(step{id: "net-tailscale-app", name: "Tailscale.app cask", gate: "HG-05",
			check: x.tailscaleAppOK(), command: cask,
			commandFor: func(detail string) string {
				if strings.HasPrefix(detail, noAppReceipt) {
					return "brew reinstall --cask tailscale-app"
				}
				return cask
			}})
		seenSock := map[string]bool{}
		for _, n := range c.Network.Tailscale.Nodes {
			if n.Kind == "app" {
				msg := fmt.Sprintf("Tailscale.app node %q is not logged in (expected IP %s)", n.Name, n.ExpectedIP)
				add(step{id: "net-node-" + n.Name, name: "tailnet node " + n.Name, gate: "HG-05",
					check:   x.hasCheck(n.ExpectedIP, msg, msg+": %s", "/Applications/Tailscale.app/Contents/MacOS/Tailscale", "status"),
					command: "open -a Tailscale"})
				continue
			}
			sock := probe.DefStr(n.Socket, "/var/run/tailscaled.socket")
			if !seenSock[sock] {
				seenSock[sock] = true
				add(step{id: "net-tailscaled-service", name: "tailscaled root service", gate: "HG-04",
					check: x.tailscaledRunning(sock), command: "sudo brew services start tailscale"})
			}
			msg := fmt.Sprintf("tailnet node %q is not logged in on %s (expected IP %s)", n.Name, sock, n.ExpectedIP)
			add(step{id: "net-node-" + n.Name, name: "tailnet node " + n.Name, gate: "HG-04",
				check: x.hasCheck(n.ExpectedIP, msg, msg+": %s", "/opt/homebrew/bin/tailscale", "--socket", sock, "status"),
				// Interactive login; the auth key never enters argv.
				command: typed("the socket or the tags of "+strconv.Quote(n.Name), "sudo /opt/homebrew/bin/tailscale --socket %s up --ssh --advertise-tags=%s", sock, strings.Join(n.Tags, ","))})
		}
	case "disks":
		max := c.Storage.Internal.MaxUsedPct
		add(step{id: "dsk-internal", name: "internal disk capacity", check: func(ctx context.Context) (bool, string) {
			o, e := x.out(ctx, "df", "-P", c.Storage.Internal.Mount)
			if e != "" {
				return false, e
			}
			pct := probe.ParseDFUsedPct(o)
			return pct > 0 && pct < max, fmt.Sprintf("%s %d%% used (limit %d%%)", c.Storage.Internal.Mount, pct, max)
		}})
		for _, d := range c.Storage.External {
			mount := probe.DefStr(d.Mount, "/Volumes/"+d.Volume)
			missingMsg := fmt.Sprintf("volume %s is not mounted (%s missing)", d.Volume, mount)
			if d.Encrypted && d.PassphraseRef != "" {
				missingMsg = fmt.Sprintf("encrypted volume %s is locked or not mounted (%s missing)", d.Volume, mount)
			}
			st := step{id: "dsk-" + d.ID, name: "volume " + d.Volume, hardware: true, check: x.existsMsg(mount, missingMsg), gate: "HG-07",
				command: "diskutil mount " + config.ShellWord(d.Volume)}
			if d.Encrypted && d.PassphraseRef != "" {
				// op read pipes into diskutil; minihost prints only the reference.
				st.command = fmt.Sprintf("op read %s | diskutil apfs unlockVolume %s -stdinpassphrase", config.ShellQuote(d.PassphraseRef), config.ShellWord(d.Volume))
			}
			if strings.EqualFold(d.RequiredBus, "Thunderbolt") {
				st.gate = "HG-06"
				st.command = x.cfg.Say("thunderbolt_cable", "Connect the disk of "+d.Volume+" to a Thunderbolt port of this Mac with a Thunderbolt cable")
				model := "volume"
				judged, _ := probe.ThunderboltDisk(x.cfg)
				if d.ID == judged {
					model = x.cfg.Say("thunderbolt_disk", model)
				}
				st.check = func(ctx context.Context) (bool, string) {
					res := probe.ReadDiskLinks(ctx, x.r.Run, x.cfg.Tool("disk_links"))
					o := res.Output
					switch {
					case res.NotRead != "":
						return false, probeFailed + res.NotRead
					case d.ID != judged: // the verdict is about another disk, so only the table counts
						switch bus := res.Table[d.Volume][0]; {
						case bus == "":
							return false, model + " " + d.Volume + " not found"
						case !strings.EqualFold(bus, "Thunderbolt"):
							return false, model + " " + d.Volume + " is not linked over Thunderbolt"
						}
					case res.NotFound():
						return false, model + " " + d.Volume + " not found"
					case strings.Contains(o, "links over "):
						return false, model + " " + d.Volume + " is not linked over Thunderbolt"
					case res.ExitCode != 0 || !strings.Contains(o, "is on Thunderbolt"):
						return false, fmt.Sprintf("%s%s exited %d without a %s verdict", probeFailed, filepath.Base(x.cfg.Path("disk_links")), res.ExitCode, model)
					}
					return true, d.Volume + " on Thunderbolt"
				}
			}
			add(st)
		}
	case "secrets":
		oc := c.Secrets.OnePasswordConnect
		add(step{id: "sec-connect-credentials", name: "Connect credentials staged", gate: "HG-08", security: true, check: x.secretFilesStaged(oc.CredentialsFile, oc.TokenFile),
			command: x.cfg.Say("connect_files", connectText(oc.CredentialsFile, oc.CredentialsRef, oc.TokenFile, oc.TokenRef), "{credentials_ref}", oc.CredentialsRef, "{token_ref}", oc.TokenRef)})
		for _, u := range []string{oc.LoopbackURL, oc.TailnetURL} {
			if u != "" {
				add(step{id: "sec-heartbeat-" + strings.TrimPrefix(strings.TrimPrefix(u, "http://"), "https://"), name: "Connect /heartbeat", check: x.http200(strings.TrimRight(u, "/") + "/heartbeat")})
			}
		}
		if oc.VerifyCmd != "" {
			add(step{id: "sec-connect-read", name: "Connect read check", check: x.cmdHas(connectReadOK, "/bin/bash", x.repoPath(oc.VerifyCmd))})
		}
	case "packages":
		if x.opts.VMTarget != "" && c.Packages.BrewfileSource != "" {
			add(step{id: "pkg-free-space", name: "free space for packages", gate: "HG-16", check: x.packagesSpaceOK(c.Storage.Internal.Mount),
				command: fmt.Sprintf("Give the guest %s a larger disk, so that %s has %d GB free, then run the same restore command again", x.opts.VMTarget, c.Storage.Internal.Mount, packagesFreeGB)})
		}
		if c.Packages.BrewfileSource != "" {
			add(step{id: "pkg-brew-bundle", name: "brew bundle", user: []string{"brew", "bundle", "install", "--file", x.brewfile()}, after: x.brewMissing})
		}
		add(step{id: "pkg-chezmoi", name: "chezmoi apply", user: []string{"chezmoi", "apply"}})
	case "daemons":
		er := c.RootWall.EstateRootBin
		add(step{id: "dmn-estate-root", name: "estate-root installed", gate: "HG-09", security: true,
			check:   x.existsMsg(er, fmt.Sprintf("estate-root helper is not installed (%s missing)", er)),
			command: x.cfg.Say("restore_root_helper", planner.InstallRootHelperText(c), "{home}", home)})
		add(step{id: "dmn-estate-root-verify", name: "estate-root verify", security: true, check: x.cmdHas("", "sudo", "-n", er, "verify")})
		add(step{id: "dmn-root-wall", name: "root wall", gate: "HG-10", security: true,
			check:   x.existsMsg(c.RootWall.LibexecDir, fmt.Sprintf("root wall directory is not set up (%s missing)", c.RootWall.LibexecDir)),
			command: x.cfg.Say("restore_root_wall", config.Command("Make the folder libexec_dir of minihost.toml by hand, owned by root:wheel with mode 0755", "sudo install -d -o root -g wheel -m 755 %s", c.RootWall.LibexecDir))})
		add(step{id: "dmn-restic-stable", name: "pinned restic copy", verb: "restic-stable"})
		add(step{id: "dmn-caddy-wall", name: "caddy wall", verb: "caddy-wall"})
		add(step{id: "dmn-softwareupdate", name: "softwareupdate auto OS", verb: "softwareupdate-auto-os", args: []string{onOff(c.SystemSettings.Security.SoftwareUpdateAutoOS)}})
		wkHost := rehearsalName(c.Host.Name, x.opts.VMTarget)
		add(step{id: "dmn-watchkeeper", name: "watchkeeper agent", gate: "HG-11",
			check:   x.existsMsg("/Library/LaunchDaemons/so.console.watchkeeper.plist", "Watchkeeper agent daemon is not installed (/Library/LaunchDaemons/so.console.watchkeeper.plist missing)"),
			command: x.cfg.Say("watchkeeper_agent", "Install the agent of your Watchkeeper on this Mac as a LaunchDaemon, so that this file is there: /Library/LaunchDaemons/so.console.watchkeeper.plist", "{home}", home, "{host}", wkHost)})
		add(step{id: "dmn-jobs", name: "declared jobs", gate: tx.CodeHumanGateRequired, run: x.applyJobs, ownsTx: true, plan: "minihost apply --target jobs --apply"})
	case "verify":
		add(step{id: "vfy-doctor", name: "minihost doctor", check: x.doctor})
		add(step{id: "vfy-backup", name: "restic sample restore", hardware: true, run: x.backupCheck, plan: x.backupPlan()})
	}
	return s
}
