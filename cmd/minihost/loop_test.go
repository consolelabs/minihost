package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/noa"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

// The check of the disks calls Mini Host, which would run the check again. The real program and a real script, in a made-up home.
func TestAScriptThatCallsMiniHost(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		inner string
		stops bool
	}{
		{"status --json", true}, {"doctor --json", true}, {"plan", true}, {"apply", true}, {"upgrade", true}, {"restore", true}, {"topology", true},
		{"import", true}, {"fleet status", true}, {"home-devices", true},
		{"fleet status --last", false}, {"device list", false}, {"version", false},
	} {
		t.Run(tc.inner, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			write := func(name, text string) string {
				path := filepath.Join(home, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				return path
			}
			var cfg string
			dir := noa.Dir(t)
			for _, name := range []string{"host-tools.toml", "minihost.toml"} {
				b, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				cfg = write("config/"+name, string(b))
			}
			// Without the stop this ends after 5 rounds.
			write("config/tools/home/disk-link-check", `echo x >> "$HOME/rounds"
[ "$(grep -c x "$HOME/rounds")" -lt 5 ] || exit 1
"$LOOP_TEST" `+tc.inner+` --config "$HOME/config/minihost.toml" > "$HOME/out" 2>&1
echo $? > "$HOME/exit"
`)
			cmd := exec.Command(exe, "status", "--json", "--timeout", "20s", "--config", cfg)
			cmd.Env = append(os.Environ(), "HOME="+home, "LOOP_TEST="+exe)
			out, _ := cmd.CombinedOutput()
			read := func(name string) string {
				b, _ := os.ReadFile(filepath.Join(home, name))
				return strings.TrimSpace(string(b))
			}
			if rounds := strings.Count(read("rounds"), "x"); rounds != 1 {
				t.Errorf("the check ran %d times\n%s", rounds, out)
			}
			said := strings.Contains(read("out"), `a script that "minihost status" runs has called "minihost `)
			if said != tc.stops || tc.stops && read("exit") != "2" {
				t.Errorf("exit %s: %s", read("exit"), read("out"))
			}
			if !strings.Contains(string(out), `"checked_at"`) {
				t.Errorf("the first status gave no answer: %s", out)
			}
		})
	}
}
