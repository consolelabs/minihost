// Package testenv keeps the tests away from the person who runs them: from the HOME, the settings, the keys and the programs in PATH.
// Each package with tests imports it. No product code uses it.
package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	// NoHome is no folder, so a test that forgets to make its own home finds nothing and writes nothing.
	NoHome = "/nonexistent/home-of-nobody"
	// Path has the programs of the system, and none that a person installed.
	Path = "/usr/bin:/bin:/usr/sbin:/sbin"
	done = "MINIHOST_TESTENV"
)

var (
	// The last three are switches for a run by hand.
	kept = regexp.MustCompile(`^(TMPDIR|TZ|GO[A-Z]+|MINIHOST_UPS|MINIHOST_WRITE_SAMPLES|RECORD_TEXTS)=`)
	// Somebody chose this environment: the test that started this test program, record.sh, or a person who wants to read the own machine.
	chosen = regexp.MustCompile(`^(` + done + `|[A-Z_]*HELPER_ROLE|MINIHOST_LIVE)=`)
)

func init() {
	env := cleaned(os.Environ())
	os.Clearenv()
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		_ = os.Setenv(name, value)
	}
}

func cleaned(env []string) []string {
	if slices.ContainsFunc(env, chosen.MatchString) {
		return env
	}
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return !kept.MatchString(kv) })
	return append(env, "HOME="+NoHome, "PATH="+Path, done+"=1")
}

// The flags that keep a shell from the settings of a person, also from those of the whole machine.
var bare = map[string][]string{"bash": {"--noprofile", "--norc"}, "zsh": {"-f"}, "fish": {"--no-config"}, "sh": {}}

// Script is a file with text for a shell. The gate takes a script, and no "sh -c" with a text it does not know.
func Script(t testing.TB, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "script.sh")
	if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Shell is a command that runs text in bash, zsh, fish or sh, with home as HOME. It is nil when this machine does not have the shell.
// Name a stand-in for a program with its path in the text: PATH has the programs of the system only.
func Shell(shell, home, text string) *exec.Cmd {
	flags, isKnown := bare[shell]
	for _, dir := range []string{"/bin", "/usr/bin", "/opt/homebrew/bin", "/usr/local/bin"} {
		path := filepath.Join(dir, shell)
		if _, err := os.Stat(path); err == nil && isKnown {
			cmd := exec.Command(path, slices.Concat(flags, []string{"-c", text})...)
			cmd.Env = []string{"HOME=" + home, "PATH=" + Path}
			return cmd
		}
	}
	return nil
}

// KeyHeader is the first line of a private key. It is built from two parts, so no file of the repo holds the whole line and no scanner of
// secrets takes a made-up key for a real one.
const KeyHeader = "-----BEGIN OPENSSH " + "PRIVATE KEY-----"

// KeyFile is a made-up key file with the text in it.
func KeyFile(text string) string {
	return KeyHeader + "\n" + text + "\n" + strings.Replace(KeyHeader, "BEGIN", "END", 1) + "\n"
}

// GUILine is what the binary of the Tailscale app prints, with exit code 0, when nobody told it to be a command line.
const GUILine = "The Tailscale GUI failed to start: Cannot run Tailscale GUI. Another instance is already running.\n"

// TailscaleApp is a stand-in for that binary. Told to be a command line it prints "asked" and its own environment.
func TailscaleApp(t testing.TB) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Tailscale")
	text := "#!/bin/sh\nif [ \"$TAILSCALE_BE_CLI\" = 1 ]; then echo asked; env; else printf '" + strings.TrimSpace(GUILine) + "\\n'; fi\n"
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}
