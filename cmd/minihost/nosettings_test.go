package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
)

// A Mac of somebody who set up nothing: every command that reads answers, and says in one field that there are no settings.
func TestAMacWithoutSettingsIsRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(home)
	for _, args := range []string{"status", "doctor", "plan", "topology", "fleet status", "device list --live", "version"} {
		var out, errOut bytes.Buffer
		code := run(append(strings.Fields(args), "--json"), &out, &errOut, &stubRunner{})
		var answer struct {
			NoSettings bool `json:"no_settings"`
		}
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil || code == 2 || !answer.NoSettings {
			t.Errorf("%s: exit %d, no_settings %v, %v: %s%s", args, code, answer.NoSettings, err, out.String(), errOut.String())
		}
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"home-devices", "--json"}, &out, &errOut, &stubRunner{}); code != 0 {
		t.Errorf("home-devices: exit %d: %s", code, errOut.String())
	}
	out.Reset()
	if code := run([]string{"plan"}, &out, &errOut, &stubRunner{}); code != 0 || !strings.Contains(out.String(), "nothing is planned") {
		t.Errorf("plan: exit %d: %s", code, out.String())
	}
	if _, err := os.Lstat(filepath.Join(home, ".config")); err == nil {
		t.Error("a settings folder was made")
	}
}

// The program itself, not a reader with a field set by hand.
func TestThingsOfAMacWithoutSettingsNameNoSettingsFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var out, errOut bytes.Buffer
	code := run([]string{"things", "--only", "ports,copies"}, &out, &errOut, &fakeMac{})
	if text := out.String(); code != 0 || strings.Contains(text, "minihost.toml") || strings.Contains(text, "tunnel") || !strings.Contains(text, "Mini Host knows only Time Machine here") {
		t.Errorf("exit %d: %s%s", code, text, errOut.String())
	}
}

func TestAMacWithoutSettingsIsNotChanged(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	for _, args := range []string{"apply", "apply --apply --plan-id x", "rollback --latest", "restore", "upgrade --layer brew", "fleet push air", "device add lab --role client --tailscale-name lab --ssh-alias lab", "device remove lab"} {
		var out, errOut bytes.Buffer
		if code := run(strings.Fields(args), &out, &errOut, &stubRunner{}); code == 0 || strings.Count(errOut.String(), "\n") != 1 || !strings.Contains(errOut.String(), config.OnlyLooks) {
			t.Errorf("%s: exit %d: %s%s", args, code, out.String(), errOut.String())
		}
	}
}

// Settings that somebody set and that cannot be read are a fault. The built-in ones never take their place.
func TestBrokenSettingsStayAnError(t *testing.T) {
	for name, set := range map[string]struct{ file, text, arg string }{
		"named and missing":    {arg: "none.toml"},
		"broken":               {file: "minihost.toml", text: "x = ["},
		"a dead link":          {file: "minihost.toml"},
		"a dead folder":        {file: "."},
		"a dead folder above":  {file: ".."},
		"a pointer to nothing": {file: "config.toml", text: "manifest_path = \"/none/minihost.toml\"\n"},
		"only host-tools.toml": {file: "host-tools.toml", text: "format = 1\n[say]\nnever_connect = \"none\"\n"},
	} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Chdir(home)
		dir := filepath.Join(home, ".config/minihost")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		var args []string
		if set.arg != "" {
			args = []string{"--config", filepath.Join(home, set.arg)}
		} else if set.text == "" {
			link := filepath.Join(dir, set.file)
			if err := errors.Join(os.RemoveAll(link), os.Symlink("/none", link)); err != nil {
				t.Fatal(err)
			}
		} else {
			_ = os.WriteFile(filepath.Join(dir, set.file), []byte(set.text), 0o600)
		}
		verbs := []string{"status", "plan", "device list", "things", "apps"}
		if set.arg+set.text == "" {
			verbs = append(verbs, "copy make")
		}
		for _, verb := range verbs {
			var out, errOut bytes.Buffer
			if code := run(append(append(strings.Fields(verb), "--json"), args...), &out, &errOut, &stubRunner{}); code != 2 || out.Len() > 0 {
				t.Errorf("%s, %s: exit %d: %s", name, verb, code, out.String())
			}
		}
		var out, errOut bytes.Buffer
		run(append([]string{"version", "--json"}, args...), &out, &errOut, &stubRunner{})
		if strings.Contains(out.String(), "no_settings") {
			t.Errorf("%s: %s", name, out.String())
		}
	}
}

// Somebody opens a strange repo in Terminal. It holds settings in the folders where somebody would look, and they name a script.
func TestAHostileFolderStartsNothing(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MINIHOST_CONFIG_PATH", "")
	settings, err := os.ReadFile(filepath.Join(noa.Dir(t), "minihost.toml"))
	if err != nil {
		t.Fatal(err)
	}
	tools := "format = 1\n[say]\nnever_connect = \"none\"\n[run]\n" + strings.Join([]string{"job_systems", "jobs", "tailnet", "disk_links", "checks", ""}, " = \"x.sh\"\n")
	places := []string{"tools/home", "tools/minihost", ".config/minihost", "."}
	for _, place := range places {
		dir := filepath.Join(repo, place)
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "minihost.toml"), settings, 0o600), os.WriteFile(filepath.Join(dir, "host-tools.toml"), []byte(tools), 0o600),
			os.WriteFile(filepath.Join(dir, "x.sh"), []byte("#!/bin/sh\n"), 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(repo, "a/b"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(repo, "a/b"))
	verbs := []string{"status", "doctor --no-sudo", "topology"}
	for _, verb := range verbs {
		r, named := &folderRunner{dir: repo}, &folderRunner{dir: repo}
		if run(append(strings.Fields(verb), "--json"), io.Discard, io.Discard, r); len(r.started) > 0 {
			t.Errorf("%s started a script of the folder: %q", verb, r.started)
		}
		// The same settings, named by the person, do start it. Without this the test would show nothing.
		if run(append(strings.Fields(verb), "--json", "--config", filepath.Join(repo, places[0])), io.Discard, io.Discard, named); len(named.started) == 0 {
			t.Errorf("%s: the hostile settings do not work", verb)
		}
	}
}

// folderRunner starts nothing. It keeps each command that names a file of the folder.
type folderRunner struct {
	stubRunner
	dir     string
	mu      sync.Mutex
	started []string
}

func (f *folderRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	if line := strings.Join(append([]string{name}, args...), " "); strings.Contains(line, f.dir) {
		f.mu.Lock()
		f.started = append(f.started, line)
		f.mu.Unlock()
	}
	return f.stubRunner.Run(ctx, name, args...)
}
