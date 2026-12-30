package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

// psMac is the fake Mac with programs that run.
type psMac struct {
	fakeMac
	ps string
}

func (m *psMac) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	if slices.Contains(args, "/bin/ps") {
		return probe.CmdResult{Stdout: m.ps}
	}
	return m.fakeMac.Run(ctx, name, args...)
}

func TestApps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	const ps = "PID PPID UID TTY %CPU RSS STARTED COMM\n    2     1   501 ??   1.0 200000 Tue Dec 22 08:01:00 2026     /opt/homebrew/bin/app\n"
	call := func(out string, args string) (string, string, int) {
		var stdout, stderr bytes.Buffer
		code := run(strings.Fields(args), &stdout, &stderr, &psMac{ps: out})
		return stdout.String(), stderr.String(), code
	}
	for args, want := range map[string]int{
		"apps": 0, "apps --json": 0, "apps --json --timeout 5s": 0, "apps --timeout 0s": 2, "apps more": 2, "apps --apply": 2, "apps --config /not/there": 2, "--json apps": 0,
	} {
		if out, errOut, code := call(ps, args); code != want || (code == 2) != (out == "") {
			t.Errorf("%s: exit %d, want %d: %s%s", args, code, want, out, errOut)
		}
	}
	text, _, _ := call(ps, "apps --json")
	var rep struct {
		Schema int `json:"schema_version"`
		Apps   []struct {
			ID    string
			Ports []struct{ Port int }
		}
	}
	if err := json.Unmarshal([]byte(text), &rep); err != nil || rep.Schema != 1 || len(rep.Apps) != 1 || rep.Apps[0].ID != "program:app" || len(rep.Apps[0].Ports) != 1 || rep.Apps[0].Ports[0].Port != 8080 {
		t.Errorf("%v: %s", err, text)
	}
	if text, _, code := call("", "apps --json"); code != 4 || !strings.Contains(text, `"apps":[]`) || !strings.Contains(text, "the programs that run") {
		t.Errorf("without ps: exit %d: %s", code, text)
	}
}
