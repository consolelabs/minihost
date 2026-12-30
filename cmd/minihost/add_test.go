package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/addmachine"
	"github.com/consolelabs/minihost/internal/noa"
)

func addRun(args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e, &stubRunner{})
	return code, o.String(), e.String()
}

// No case here connects: each one ends before it, or names a machine that the settings keep apart.
func TestAddCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	settings := filepath.Join(noa.Dir(t), "minihost.toml")
	for _, c := range []struct {
		args string
		code int
		has  string
	}{
		{"add", 2, "usage: minihost add"},
		{"add kitchen-mac", 2, "usage: minihost add"},
		{"add noa@kitchen-mac --json", 2, "usage: minihost add"},
		{"add noa@kitchen-mac eli@attic", 2, "usage: minihost add"},
		{"add added", 2, "usage: minihost add"},
		{"add noa@-oProxyCommand=x", 2, "no plain name"},
		{"add ask", 2, "usage: minihost add"},
		{"add ask 127.9 --json", 2, "is no address"},
		{"add ask work-gateway --json --config " + settings, 3, `"state": "barred"`},
		{"add check noa@work-gateway --json --config " + settings, 3, `"state": "barred"`},
		{"add noa@work-gateway --config " + settings, 3, "must never connect"},
		{"add check kitchen-mac --json", 1, `"state": "no_key"`},
		{"add check kitchen-mac --config /none/minihost.toml", 2, "minihost.toml"},
		{"add forget kitchen-mac --json", 0, `"state": "unknown"`},
		{"add forget kitchen-mac --json --config /none/minihost.toml", 0, `"state": "unknown"`}, // the app gives each command its settings
		{"add script", 2, "usage: minihost add"},
		{"add script --kind windows", 2, "usage: minihost add"},
		{"added --json", 0, `"machines":[]`},
		{"added --json --last", 0, `"errors":[]`},
		{"added", 0, "No other machine is added"},
		{"added kitchen-mac", 2, "usage: minihost add"},
		{"added --name x", 2, "usage: minihost add"},
	} {
		if code, out, e := addRun(strings.Fields(c.args)...); code != c.code || !strings.Contains(out+e, c.has) {
			t.Errorf("%s: exit %d, want %d with %q: %s%s", c.args, code, c.code, c.has, out, e)
		}
	}
	for _, kind := range []string{"mac", "linux"} {
		if code, out, _ := addRun("add", "script", "--kind", kind); code != 0 || out != addmachine.Script(kind) || !strings.HasPrefix(out, "#!/bin/sh\n") {
			t.Errorf("the script for %s: exit %d", kind, code)
		}
	}
	if left, _ := os.ReadDir(home); len(left) != 0 {
		t.Errorf("something was written: %v", left)
	}
}

// Forget works with settings that nobody can read: it only deletes on this Mac.
func TestAddForgetNeedsNoSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	key := filepath.Join(home, ".ssh/minihost_kitchen-mac")
	for path, text := range map[string]string{filepath.Join(home, ".config/minihost/minihost.toml"): "x = [", key: "x", key + ".pub": "x", filepath.Join(home, ".ssh/id_noa"): "x"} {
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code, out, e := addRun("add", "forget", "kitchen-mac", "--json")
	var f addmachine.Forgotten
	if err := json.Unmarshal([]byte(out), &f); err != nil || code != 0 || f.State != "forgotten" || !strings.Contains(f.Undo, "~/.minihost") {
		t.Errorf("exit %d: %s%s", code, out, e)
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".ssh/*")); len(left) != 1 || filepath.Base(left[0]) != "id_noa" {
		t.Errorf("left: %v", left)
	}
}
