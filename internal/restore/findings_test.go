package restore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

const (
	receiptCmd   = "pkgutil --pkg-info com.tailscale.ipn.macsys" // private-data: allow a public label
	autologinCmd = "defaults read /Library/Preferences/com.apple.loginwindow autoLoginUser"
	keysOnlyFile = "/etc/ssh/sshd_config.d/000-keys-only.conf"
)

// sysadminctl can set the user, exit 0 and write no password file.
func TestAutologinWithoutPasswordFilePrintsWriteStep(t *testing.T) {
	h, cfg := newHost(t)
	delete(h.f.Stats, "/etc/kcpassword")
	want := "sudo python3 " + filepath.Join(h.repo, "tools/home/password-file.py")
	for _, dry := range []bool{false, true} {
		res, _ := h.run(t, cfg, dry, "system", "")
		if len(res.Gates) != 1 || res.Gates[0].Command != want {
			t.Fatalf("dry=%t gates=%+v, want command %q", dry, res.Gates, want)
		}
		for _, need := range []string{"Command Line Tools", "login password of noa"} {
			if !strings.Contains(res.Gates[0].Reason, need) {
				t.Fatalf("reason %q does not say it needs %q", res.Gates[0].Reason, need)
			}
		}
	}
	// With no auto-login user the file alone would not help: sysadminctl stays.
	h.out[autologinCmd] = ""
	res, _ := h.run(t, cfg, false, "system", "")
	if len(res.Gates) != 1 || !strings.HasPrefix(res.Gates[0].Command, "sudo sysadminctl -autologin set ") {
		t.Fatalf("unset user gates=%+v", res.Gates)
	}
}

// A failed cask pkg leaves the app folder behind and no receipt.
func TestTailscaleAppNeedsPackageReceipt(t *testing.T) {
	h, cfg := newHost(t)
	h.exit[receiptCmd] = 1
	res, code := h.run(t, cfg, false, "network", "")
	if code != 5 || status(res, "net-tailscale-app") != StatusGate || res.Gates[0].Command != "brew reinstall --cask tailscale-app" {
		t.Fatalf("no receipt: code=%d gates=%+v", code, res.Gates)
	}
	delete(h.exit, receiptCmd)
	if res, code = h.run(t, cfg, false, "network", ""); code != 0 || status(res, "net-tailscale-app") != StatusPass {
		t.Fatalf("with receipt: code=%d checks=%+v", code, res.Checks)
	}
}

// stoppedAtNetwork leaves system and users finished, with a network gate pending.
func stoppedAtNetwork(t *testing.T) (*fakeHost, func(dry bool, phase string) (*Result, int)) {
	t.Helper()
	h, cfg := newHost(t)
	delete(h.f.Stats, "/Applications/Tailscale.app")
	run := func(dry bool, phase string) (*Result, int) { return h.run(t, cfg, dry, phase, "") }
	if res, code := run(false, ""); code != 5 || strings.Join(res.CompletedPhases, ",") != "system,users" {
		t.Fatalf("setup: code=%d completed=%v gates=%+v", code, res.CompletedPhases, res.Gates)
	}
	h.f.ReadCalls = nil
	return h, run
}

var undoneSecurity = []struct {
	name, id, phase, gate string
	undo                  func(*fakeHost)
}{
	{"sshd keys only", "usr-sshd-keys-only", "users", "HG-03", (*fakeHost).removeDropIn},
	{"server account", "usr-runner", "users", "HG-03", func(h *fakeHost) { h.exit["dscl . -read /Users/runner UniqueID"] = 56 }}, // private-data: allow a made-up account
	{"group", "usr-runners", "users", "HG-03", func(h *fakeHost) { h.exit["dscl . -read /Groups/runners PrimaryGroupID"] = 56 }},
	{"power", "sys-power", "system", "HG-02", func(h *fakeHost) {
		h.out["pmset -g"] = " autorestart 1\n sleep 10\n disksleep 0\n powernap 0\n"
	}},
	{"power autorestart", "sys-power-autorestart", "system", "HG-02", func(h *fakeHost) {
		h.out["pmset -g"] = " autorestart 0\n sleep 0\n disksleep 0\n powernap 0\n"
	}},
	{"auto-login", "sys-autologin", "system", "HG-02", func(h *fakeHost) { delete(h.f.Stats, "/etc/kcpassword") }},
}

// covers: P13
func TestUndoneSecurityStepBecomesItsGateAgain(t *testing.T) {
	for _, tc := range undoneSecurity {
		t.Run(tc.name, func(t *testing.T) {
			h, run := stoppedAtNetwork(t)
			tc.undo(h)
			for _, dry := range []bool{true, false} {
				res, code := run(dry, "")
				if status(res, tc.id) != StatusGate || len(res.Gates) == 0 || res.Gates[0].ID != tc.gate || res.Gates[0].Phase != tc.phase {
					t.Fatalf("dry=%t code=%d checks=%+v gates=%+v", dry, code, res.Checks, res.Gates)
				}
				if dry {
					continue
				}
				if code != 5 || res.HostState != StateAwaitingHuman || contains(res.CompletedPhases, tc.phase) || len(res.PhasesRun) != 0 {
					t.Fatalf("code=%d state=%s completed=%v run=%v", code, res.HostState, res.CompletedPhases, res.PhasesRun)
				}
			}
		})
	}
}

// covers: P12
func TestSecurityStepsThatStillHoldLetRestoreGoOn(t *testing.T) {
	_, run := stoppedAtNetwork(t)
	res, code := run(false, "")
	if code != 5 || strings.Join(res.PhasesRun, ",") != "network" || strings.Join(res.CompletedPhases, ",") != "system,users" {
		t.Fatalf("code=%d run=%v completed=%v", code, res.PhasesRun, res.CompletedPhases)
	}
	for _, tc := range undoneSecurity {
		if status(res, tc.id) != StatusPass {
			t.Fatalf("%s = %q, want checked again and pass", tc.id, status(res, tc.id))
		}
	}
	// The other finished steps stay skipped.
	for _, id := range []string{"sys-computer-name", "sys-timezone", "usr-fish"} {
		if status(res, id) != "" {
			t.Fatalf("%s was checked again", id)
		}
	}
}

// A single phase run checks them too, before its own steps.
func TestSecurityRecheckRunsBeforeOnePhase(t *testing.T) {
	h, run := stoppedAtNetwork(t)
	h.removeDropIn()
	res, code := run(false, "disks")
	if code != 5 || res.Gates[0].Phase != "users" || len(res.PhasesRun) != 0 || status(res, "dsk-internal") != "" {
		t.Fatalf("code=%d run=%v checks=%+v", code, res.PhasesRun, res.Checks)
	}
}

// covers: P14
func TestSecurityRecheckProbeFailureStops(t *testing.T) {
	h, run := stoppedAtNetwork(t)
	prev := h.f.OnRun
	h.f.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if n == "pmset" {
			return probe.CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}, true
		}
		return prev(n, a)
	}
	res, code := run(false, "")
	if code != 4 || res.HostState != StateDegraded || contains(res.CompletedPhases, "system") || len(res.PhasesRun) != 0 {
		t.Fatalf("code=%d state=%s completed=%v run=%v", code, res.HostState, res.CompletedPhases, res.PhasesRun)
	}
}

// A password file others can read, or that is not root's, is not set up.
func TestAutologinPasswordFileNeedsModeAndOwner(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		st         probe.PathStat
	}{
		{"wide mode", "mode is 0644, want 0600", probe.PathStat{Exists: true, Mode: 0o644}},
		{"user owned", "owner is 501:0, want 0:0", probe.PathStat{Exists: true, Mode: 0o600, UID: 501}},
		{"staff group", "owner is 0:20, want 0:0", probe.PathStat{Exists: true, Mode: 0o600, GID: 20}},
	} {
		h, cfg := newHost(t)
		h.f.Stats["/etc/kcpassword"] = tc.st
		res, code := h.run(t, cfg, false, "system", "")
		if code != 5 || len(res.Gates) != 1 || !strings.Contains(res.Gates[0].Reason, tc.want) || !strings.HasSuffix(res.Gates[0].Command, "password-file.py") {
			t.Fatalf("%s: code=%d gates=%+v", tc.name, code, res.Gates)
		}
	}
}

func TestSSHDKeysOnlyReadsDropInAndEffectiveConfig(t *testing.T) {
	const off = "PasswordAuthentication no\nKbdInteractiveAuthentication no\n"
	for _, tc := range []struct {
		name, dropIn, effective string
		exit, code              int
		want                    string
	}{
		{"both off", "# keys only\npasswordauthentication=no\nKbdInteractiveAuthentication no\n", off, 0, 0, "in effect"},
		{"says yes", "PasswordAuthentication yes\nKbdInteractiveAuthentication no\n", off, 0, 5, "does not set PasswordAuthentication no"},
		{"commented out", "#PasswordAuthentication no\nKbdInteractiveAuthentication no\n", off, 0, 5, "does not set PasswordAuthentication no"},
		{"one option", "PasswordAuthentication no\n", off, 0, 5, "does not set KbdInteractiveAuthentication no"},
		{"conditional", "Match User nobody\n" + off, off, 0, 5, "does not set PasswordAuthentication no"},
		{"later line loses", "PasswordAuthentication yes\n" + off, off, 0, 5, "does not set PasswordAuthentication no"},
		{"overridden elsewhere", off, "PasswordAuthentication yes\nKbdInteractiveAuthentication no\n", 0, 5, "effective config does not have PasswordAuthentication no"},
	} {
		h, cfg := newHost(t)
		h.f.Files[keysOnlyFile] = []byte(tc.dropIn)
		h.out["/usr/sbin/sshd -G"] = tc.effective
		if tc.exit != 0 {
			h.exit["/usr/sbin/sshd -G"] = tc.exit
		}
		res, code := h.run(t, cfg, false, "users", "")
		detail := ""
		for _, c := range res.Checks {
			if c.ID == "usr-sshd-keys-only" {
				detail = c.Detail
			}
		}
		if code != tc.code || !strings.Contains(detail, tc.want) {
			t.Errorf("%s: code=%d detail=%q, want %d and %q", tc.name, code, detail, tc.code, tc.want)
		}
	}
}

// sshdStep runs the users phase and returns its exit code and the sshd step.
func sshdStep(t *testing.T, edit func(*fakeHost)) (int, CheckResult) {
	t.Helper()
	h, cfg := newHost(t)
	edit(h)
	res, code := h.run(t, cfg, false, "users", "")
	for _, c := range res.Checks {
		if c.ID == "usr-sshd-keys-only" {
			return code, c
		}
	}
	t.Fatalf("no sshd step: %+v", res.Checks)
	return 0, CheckResult{}
}

const (
	sshdLater = "/etc/ssh/sshd_config.d/100-macos.conf"
	bothNo    = "PasswordAuthentication no\nKbdInteractiveAuthentication no\n"
	include   = "Include /etc/ssh/sshd_config.d/*\n"
)

func setFiles(files map[string]string) func(*fakeHost) {
	return func(h *fakeHost) {
		for p, text := range files {
			h.f.Files[p] = []byte(text)
		}
	}
}

// A Match block can open password login for some logins, and sshd -G without a
// user does not show it.
func TestSSHDMatchBlockIsAGate(t *testing.T) {
	for _, tc := range []struct {
		name, file, option string // file and option "" mean the step passes
		files              map[string]string
	}{
		{"in the drop-in", keysOnlyFile, "PasswordAuthentication",
			map[string]string{keysOnlyFile: bothNo + "Match User bob\n  PasswordAuthentication yes\n"}},
		{"in a later file", sshdLater, "KbdInteractiveAuthentication",
			map[string]string{sshdLater: "Match User bob\n\tKbdInteractiveAuthentication=yes # why\n"}},
		{"in sshd_config, old name", sshdMain, "KbdInteractiveAuthentication",
			map[string]string{sshdMain: include + "match address 10.0.0.0/8\nChallengeResponseAuthentication yes\n"}},
		{"file included inside a Match", "/etc/ssh/extra.conf", "PasswordAuthentication",
			map[string]string{sshdMain: include + "Match User bob\n Include extra.conf\n", "/etc/ssh/extra.conf": "PasswordAuthentication yes\n"}},
		{"Match that keeps both off", "", "",
			map[string]string{sshdLater: "Match User bob\n PasswordAuthentication no\n X11Forwarding yes\n"}},
		{"Match ends with its file", "", "",
			map[string]string{sshdLater: "Match User bob\n X11Forwarding yes\n", sshdMain: include + "PasswordAuthentication yes\n"}},
	} {
		code, c := sshdStep(t, setFiles(tc.files))
		if tc.file == "" {
			if code != 0 || c.Status != StatusPass {
				t.Errorf("%s: code=%d %+v, want pass", tc.name, code, c)
			}
			continue
		}
		if code != 5 || c.Status != StatusGate || c.Command != "sudo vi "+tc.file || !strings.Contains(c.Detail, tc.file+": a Match block sets "+tc.option) {
			t.Errorf("%s: code=%d %+v", tc.name, code, c)
		}
	}
}

// What cannot be checked is a gate, with the one root command that settles it.
func TestSSHDCheckThatCannotReadIsAGate(t *testing.T) {
	const rootCheck = "sudo sshd -T -C user=noa,host=localhost,addr=127.0.0.1"
	for _, tc := range []struct {
		name, want string
		edit       func(*fakeHost)
	}{
		{"sshd -G exits 255", "sshd -G exited 255", func(h *fakeHost) { h.exit["/usr/sbin/sshd -G"] = 255 }},
		{"sshd -G times out", "sshd -G: context deadline exceeded", func(h *fakeHost) {
			prev := h.f.OnRun
			h.f.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
				if n == "/usr/sbin/sshd" {
					return probe.CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}, true
				}
				return prev(n, a)
			}
		}},
		{"drop-in", "cannot read " + keysOnlyFile, func(h *fakeHost) {
			delete(h.f.Files, keysOnlyFile)
			h.f.Stats[keysOnlyFile] = probe.PathStat{Exists: true, Mode: 0o600}
		}},
		{"sshd_config", "cannot read " + sshdMain, func(h *fakeHost) { delete(h.f.Files, sshdMain) }},
		{"included file", "cannot read " + sshdLater, func(h *fakeHost) { delete(h.f.Files, sshdLater) }},
		{"Include it cannot expand", "cannot follow Include", setFiles(map[string]string{sshdMain: include + "Include /etc/*/x.conf\n"})},
	} {
		code, c := sshdStep(t, tc.edit)
		if code != 5 || c.Status != StatusGate || c.Command != rootCheck || !strings.Contains(c.Detail, tc.want) {
			t.Errorf("%s: code=%d %+v", tc.name, code, c)
		}
	}
}

// A link or a folder is not the password file, whatever its mode says.
func TestAutologinLinkOrFolderIsNotTheFile(t *testing.T) {
	for _, tc := range []struct {
		want, command string
		st            probe.PathStat
	}{
		{"it is a link", "password-file.py", probe.PathStat{Exists: true, Mode: 0o600, IsSymlink: true}},
		{"it is a folder", "sudo mv /etc/kcpassword /etc/kcpassword.folder", probe.PathStat{Exists: true, Mode: 0o600, IsDir: true}},
	} {
		h, cfg := newHost(t)
		h.f.Stats["/etc/kcpassword"] = tc.st
		res, code := h.run(t, cfg, false, "system", "")
		if code != 5 || len(res.Gates) != 1 || !strings.Contains(res.Gates[0].Reason, tc.want) || !strings.HasSuffix(res.Gates[0].Command, tc.command) {
			t.Errorf("%s: code=%d gates=%+v", tc.want, code, res.Gates)
		}
	}
}

// FileVault and the security steps of later phases are checked again too.
func TestLaterSecurityStepsAreCheckedAgain(t *testing.T) {
	for _, tc := range []struct {
		name, id, phase, status string
		undo                    func(*fakeHost)
	}{
		{"FileVault on", "sys-filevault-off", "system", StatusGate, func(h *fakeHost) { h.out["fdesetup status"] = "FileVault is On.\n" }},
		{"token readable", "sec-connect-credentials", "secrets", StatusGate, func(h *fakeHost) {
			h.f.Stats["/Users/noa/op-connect/.connect-token"] = probe.PathStat{Exists: true, Mode: 0o644}
		}},
		{"root helper gone", "dmn-estate-root", "daemons", StatusGate, func(h *fakeHost) { delete(h.f.Stats, "/usr/local/libexec/estate-root") }},
		{"root helper changed", "dmn-estate-root-verify", "daemons", StatusFail, func(h *fakeHost) { h.exit["sudo -n /usr/local/libexec/estate-root verify"] = 1 }},
		{"root wall gone", "dmn-root-wall", "daemons", StatusGate, func(h *fakeHost) { delete(h.f.Stats, "/usr/local/libexec/mini-root") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cfg := newHost(t)
			h.doctor = false // leaves every phase but verify finished
			if res, code := h.run(t, cfg, false, "", ""); code != 4 || len(res.CompletedPhases) != len(Phases)-1 {
				t.Fatalf("setup: code=%d completed=%v", code, res.CompletedPhases)
			}
			tc.undo(h)
			res, _ := h.run(t, cfg, false, "", "")
			if status(res, tc.id) != tc.status || contains(res.CompletedPhases, tc.phase) || len(res.PhasesRun) != 0 {
				t.Fatalf("%s=%q completed=%v run=%v", tc.id, status(res, tc.id), res.CompletedPhases, res.PhasesRun)
			}
			if tc.phase == "secrets" && res.SecretsReady {
				t.Fatal("secrets reopened but still reported ready")
			}
		})
	}
}
