package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/storage"
)

// openFiles is lsof on a Mac where nobody uses the home, and a Trash that macOS keeps closed.
type openFiles struct {
	stubRunner
	home string
}

func (o *openFiles) Run(_ context.Context, name string, args ...string) probe.CmdResult {
	if strings.Contains(strings.Join(args, " "), "lsof") {
		return probe.CmdResult{Stdout: "p1\nn" + o.home + "/.local/state/minihost/storage.json.lock\n"}
	}
	return probe.CmdResult{ExitCode: 1}
}

func TestStorageClean(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	file, old := home+"/.npm/_cacache/0", time.Now().AddDate(0, 0, -9)
	fill := func() {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		} else if err := os.WriteFile(file, make([]byte, 1<<20), 0o600); err != nil {
			t.Fatal(err)
		}
		for path := file; path != home; path = filepath.Dir(path) {
			_ = os.Chtimes(path, old, old)
		}
	}
	fill()
	call := func(want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := run(append([]string{"storage", "clean"}, args...), &out, &errOut, &openFiles{home: home}); code != want {
			t.Errorf("%q: exit %d, want %d: %s%s", args, code, want, out.String(), errOut.String())
		}
		return out.String()
	}
	for _, args := range []string{"--apply", "--plan-id x", "--only x", "--to-trash --only x", "now", "--yes", "--apply --plan-id="} {
		call(2, strings.Fields(args)...)
	}
	call(3, "--apply", "--plan-id", "x")
	if runtime.GOOS != "darwin" {
		return // the inside disk has another name here
	}
	list := func(args ...string) (l storage.Clean) {
		t.Helper()
		if err := json.Unmarshal([]byte(call(0, append(args, "--json")...)), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	if _, err := os.Stat(storage.Trash); err == nil {
		l := list("--to-trash")
		call(3, "--apply", "--plan-id", l.ID)
		call(4, "--apply", "--plan-id", l.ID, "--to-trash", "--json")
		if _, err := os.Stat(file); err != nil || l.Way != storage.ToTrash {
			t.Fatalf("a Trash that is closed removes nothing: %v %+v", err, l)
		}
	}
	l := list()
	call(3, "--apply", "--plan-id", l.ID, "--only", "JavaScript packages@pnpm")
	out := call(0, "--apply", "--plan-id", l.ID, "--only", "JavaScript packages@npm", "--json")
	var f storage.Folder
	if err := json.Unmarshal([]byte(out), &f); err != nil || f.State != storage.Removed || f.Path != home+"/.npm" {
		t.Errorf("one line for each folder: %v %s", err, out)
	}
	if _, err := os.Stat(home + "/.npm"); err == nil {
		t.Error("it is still there")
	}
	fill()
	if text := call(0); !strings.HasPrefix(text, "Remove at once") || !strings.Contains(text, "JavaScript packages (npm), 1: ready") || strings.Contains(text, home) {
		t.Errorf("for a person: %s", text)
	}
}
