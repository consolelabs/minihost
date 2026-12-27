package probe

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/testenv"
)

func TestOSRunnerReadOnlyGuards(t *testing.T) {
	cases := []struct {
		name      string
		runner    OSRunner
		cmd       string
		args      []string
		wantRefus bool
	}{
		{"sudo arbitrary", OSRunner{}, "sudo", []string{"ls"}, true},
		{"sudo install", OSRunner{}, "sudo", []string{"-n", "/usr/local/libexec/estate-root", "install", "slot"}, true},
		{"sudo caddy-wall", OSRunner{}, "sudo", []string{"-n", "/usr/local/libexec/estate-root", "caddy-wall"}, true},
		{"sudo echo", OSRunner{}, "/usr/bin/sudo", []string{"-n", "/bin/echo", "hi"}, true},
		{"sudo verify extra arg", OSRunner{}, "sudo", []string{"-n", "/usr/local/libexec/estate-root", "verify", "extra"}, true},
		{"sudo custom bin mismatch", OSRunner{EstateRootBin: "/opt/custom/estate-root"}, "sudo", []string{"-n", "/usr/local/libexec/estate-root", "verify"}, true},
		{"launchctl bootstrap", OSRunner{}, "launchctl", []string{"bootstrap", "gui/501", "/tmp/a.plist"}, true},
		{"launchctl bootout", OSRunner{}, "/bin/launchctl", []string{"bootout", "gui/501/x"}, true},
		{"launchctl kickstart", OSRunner{}, "launchctl", []string{"kickstart", "-k", "system/x"}, true},
		{"launchctl load", OSRunner{}, "launchctl", []string{"load", "/tmp/a.plist"}, true},
		{"launchctl unload", OSRunner{}, "/bin/launchctl", []string{"unload", "/tmp/a.plist"}, true},
		{"launchctl enable", OSRunner{}, "launchctl", []string{"enable", "system/x"}, true},
		{"launchctl disable", OSRunner{}, "launchctl", []string{"disable", "gui/501/x"}, true},
		{"disk-link-check speed", OSRunner{}, "disk-link-check", []string{"--speed"}, true},
		{"disk-link-check speed eq", OSRunner{}, "/path/to/disk-link-check", []string{"--speed=/tmp"}, true},
		{"networkQuality refused by default", OSRunner{}, "/usr/bin/networkQuality", []string{"-c"}, true},
		{"env wrapper sudo", OSRunner{}, "/usr/bin/env", []string{"FOO=1", "sudo", "ls"}, true},
		{"env wrapper flags sudo", OSRunner{}, "env", []string{"-i", "-u", "HOME", "FOO=bar", "launchctl", "bootout", "gui/501/x"}, true},
		{"brew install", OSRunner{}, "/opt/homebrew/bin/brew", []string{"install", "jq"}, true},
		{"brew outdated ok", OSRunner{}, "/opt/homebrew/bin/brew", []string{"outdated", "--json=v2"}, false},
		{"mount list", OSRunner{}, "/sbin/mount", nil, false},
		{"mount all", OSRunner{}, "/sbin/mount", []string{"-a"}, true},
		{"mount writable", OSRunner{}, "env", []string{"/sbin/mount", "-uw", "/"}, true},
		{"scutil get", OSRunner{}, "/usr/sbin/scutil", []string{"--get", "LocalHostName"}, false},
		{"scutil dns", OSRunner{}, "/usr/sbin/scutil", []string{"--dns"}, false},
		{"scutil vpn list", OSRunner{}, "/usr/sbin/scutil", []string{"--nc", "list"}, false},
		{"scutil vpn start", OSRunner{}, "/usr/sbin/scutil", []string{"--nc", "start", "Work"}, true},
		{"scutil set", OSRunner{}, "/usr/sbin/scutil", []string{"--set", "LocalHostName", "x"}, true},
		{"scutil prompt", OSRunner{}, "/usr/sbin/scutil", nil, true},
		{"brew upgrade", OSRunner{}, "/opt/homebrew/bin/brew", []string{"upgrade"}, true},
		{"brew upgrade json", OSRunner{}, "/opt/homebrew/bin/brew", []string{"upgrade", "--json=v2"}, true},
		{"brew outdated without json", OSRunner{}, "/opt/homebrew/bin/brew", []string{"outdated"}, true},
		{"brew outdated fetch", OSRunner{}, "/opt/homebrew/bin/brew", []string{"outdated", "--fetch-HEAD"}, true},
		{"brew outdated one more", OSRunner{}, "/opt/homebrew/bin/brew", []string{"outdated", "--json=v2", "--fetch-HEAD"}, true},
		{"brew outdated other order", OSRunner{}, "/opt/homebrew/bin/brew", []string{"--json=v2", "outdated"}, true},
		{"brew outdated other program", OSRunner{}, "/tmp/brew", []string{"outdated", "--json=v2"}, true},
		{"brew outdated behind env", OSRunner{}, "env", []string{"-u", "HOMEBREW_NO_AUTO_UPDATE", "/opt/homebrew/bin/brew", "outdated", "--json=v2"}, true},
		{"brew bundle without dump", OSRunner{}, "brew", []string{"bundle", "--file=Brewfile"}, true},
		{"brew bundle check", OSRunner{}, "/opt/homebrew/bin/brew", []string{"bundle", "check", "--verbose", "--no-upgrade", "--file", "/tmp/Brewfile"}, false},
		{"brew bundle check that installs", OSRunner{}, "/opt/homebrew/bin/brew", []string{"bundle", "check", "--install", "--no-upgrade", "--file", "/tmp/Brewfile"}, true},
		{"brew bundle check with one more", OSRunner{}, "/opt/homebrew/bin/brew", []string{"bundle", "check", "--verbose", "--no-upgrade", "--file", "/tmp/Brewfile", "--install"}, true},
		{"brew bundle dump to file", OSRunner{}, "brew", []string{"bundle", "dump", "--file=/tmp/Brewfile"}, true},
		{"brew bundle dump stdout ok", OSRunner{}, "/opt/homebrew/bin/brew", []string{"bundle", "dump", "--taps", "--brews", "--casks", "--file=-", "--force"}, false},
		{"tailscale up", OSRunner{}, "/opt/homebrew/opt/tailscale/bin/tailscale", []string{"--socket", "/var/run/tailscaled.socket", "up"}, true},
		{"tailscale set", OSRunner{}, "/Applications/Tailscale.app/Contents/MacOS/Tailscale", []string{"set", "--accept-routes=false"}, true},
		{"tailscale serve bg", OSRunner{}, "tailscale", []string{"serve", "--bg", "443"}, true},
		{"tailscale serve status ok", OSRunner{}, "tailscale", []string{"--socket", "/var/run/tailscaled.socket", "serve", "status"}, false},
		{"tailscale debug prefs ok", OSRunner{}, "/Applications/Tailscale.app/Contents/MacOS/Tailscale", []string{"debug", "prefs"}, false},
		{"dscl create", OSRunner{}, "/usr/bin/dscl", []string{".", "-create", "/Users/noa"}, true},
		{"dscl read ok", OSRunner{}, "/usr/bin/dscl", []string{".", "-read", "/Users/noa", "UniqueID"}, false},
		{"defaults write", OSRunner{}, "/usr/bin/defaults", []string{"write", "com.apple.SoftwareUpdate", "AutomaticDownload", "-bool", "true"}, true},
		{"defaults read ok", OSRunner{}, "/usr/bin/defaults", []string{"read", "/Library/Preferences/com.apple.loginwindow", "autoLoginUser"}, false},
		{"op refused", OSRunner{}, "/opt/homebrew/bin/op", []string{"read", "op://example/x/y"}, true},
		{"positive true", OSRunner{}, "/usr/bin/true", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkReadOnlyCmd(tc.runner.EstateRootBin, tc.runner.AllowSpeedTest, tc.cmd, tc.args)
			if tc.wantRefus {
				if err == nil || !strings.Contains(err.Error(), "refused") {
					t.Fatalf("expected refusal, got err=%v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected allowed, got err=%v", err)
			}
		})
	}
	// Also verify OSRunner.Run enforces checkReadOnlyCmd without executing sudo.
	res := (&OSRunner{}).Run(context.Background(), "sudo", "ls")
	if res.ExitCode != 2 || res.Err == nil || !strings.Contains(res.Err.Error(), "refused") {
		t.Fatalf("OSRunner.Run did not enforce guard: exit=%d err=%v", res.ExitCode, res.Err)
	}
}

func TestOSRunnerKeepsBrewFromUpdating(t *testing.T) {
	t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "")
	if res := (&OSRunner{}).Run(context.Background(), "/bin/sh", testenv.Script(t, "echo $HOMEBREW_NO_AUTO_UPDATE")); res.Stdout != "1\n" {
		t.Fatalf("got %q", res.Stdout)
	}
}

func TestOSRunnerReadFileProtectedPaths(t *testing.T) {
	var r OSRunner
	for _, p := range []string{
		"/Library/Application Support/Objective Development/Little Snitch/configuration.xpl",
		"/Users/noa/.caddy/secrets.env",
		"/Users/noa/op-connect/.connect-token",
		"/Users/noa/.config/minihost/fleet-hub-token",
		"/Users/noa/.config/minihost/fleet-connect-token",
		"/Users/noa/.config/minihost/fleet-watch-key",
		"/Users/noa/op-connect/1password-credentials.json",
		"/etc/watchkeeper/caddy-heartbeat-url",
		"/etc/kcpassword",
	} {
		if _, err := r.ReadFile(p); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Fatalf("ReadFile(%q) expected refusal, got err=%v", p, err)
		}
	}
}

// A read probe that hangs is killed with its whole process group on timeout.
// The shell's background child holds stdout open, so without the group kill
// Run would block until the child exits.
func TestOSRunnerRunKillsProcessGroupOnTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := (&OSRunner{}).Run(ctx, "/bin/sh", testenv.Script(t, "sleep 30 & p1=$!; sleep 30 & p2=$!; echo \"$p1 $p2\"; wait"))
	if el := time.Since(start); el > 5*time.Second {
		t.Fatalf("Run blocked %s past its deadline", el)
	}
	if !errors.Is(res.Err, context.DeadlineExceeded) {
		t.Fatalf("want DeadlineExceeded, got exit=%d err=%v", res.ExitCode, res.Err)
	}
	fields := strings.Fields(res.Stdout)
	if len(fields) != 2 {
		t.Fatalf("expected 2 grandchild pids in %q (err=%v exit=%d)", res.Stdout, res.Err, res.ExitCode)
	}
	for _, f := range fields {
		pid, err := strconv.Atoi(f)
		if err != nil || pid <= 0 {
			t.Fatalf("bad grandchild pid %q in %q", f, res.Stdout)
		}
		deadline := time.Now().Add(2 * time.Second)
		alive := true
		for time.Now().Before(deadline) {
			if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || isZombie(pid) {
				alive = false
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if alive {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("grandchild %d survived the timeout", pid)
		}
	}
}

// isZombie reports a killed but unreaped process on Linux; macOS has no /proc.
func isZombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	f := strings.Fields(string(b)[strings.LastIndexByte(string(b), ')')+1:])
	return len(f) > 0 && f[0] == "Z"
}
