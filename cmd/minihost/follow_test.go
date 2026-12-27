package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/follow"
	"github.com/consolelabs/minihost/internal/tx"
)

func followRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	r := tx.NewFakeRunner(t.TempDir())
	code := run(append([]string{"follow"}, args...), &out, &errOut, r)
	if len(r.WriteCalls)+len(r.MutateCalls) > 0 {
		t.Errorf("%q changed something else", args)
	}
	return code, out.String(), errOut.String()
}

// The file that the app tests read is exactly what the command makes.
func TestFollowMakesTheSharedExample(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	at := time.Date(2026, 12, 27, 1, 3, 0, 0, time.UTC)
	followNow = func() time.Time { return at }
	t.Cleanup(func() { followNow = time.Now })
	if code, _, e := followRun(t, "com.noa.backup", "working", "--by", "Bot watch", "--says", "Looking at the log"); code != 0 {
		t.Fatal(e)
	}
	at = at.Add(2 * time.Minute)
	if code, _, e := followRun(t, "com.noa.backup", "waits", "--by", "Bot watch", "--cause", "it may not read the disk", "--says", "Found the cause",
		"--todo", "Allow it to read the disk", "--step", "Open System Settings", "--step", "Open Privacy & Security, then Full Disk Access", "--step", "Turn on the switch of the backup"); code != 0 {
		t.Fatal(e)
	}
	got, err := os.ReadFile(follow.Path(home, "com.noa.backup"))
	want, werr := os.ReadFile(filepath.Join("..", "..", "app", "Tests", "MiniHostCoreTests", "Fixtures", "follow-waits.json"))
	if err != nil || werr != nil || !bytes.Equal(got, want) {
		t.Errorf("%v %v\n%s", err, werr, got)
	}
}

func TestFollowCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, row := range []struct {
		args []string
		code int
		has  string
	}{
		{nil, 0, "Nothing is written."},
		{[]string{"--help"}, 0, "usage: minihost follow"},
		{[]string{"com.noa.backup"}, 2, "usage:"},
		{[]string{"com.noa.backup", "done", "--by", "a"}, 2, "working, waits or clear"},
		{[]string{"com.noa.backup", "working"}, 2, "--by"},
		{[]string{"com.noa.backup", "waits", "--by", "a"}, 2, "--todo"},
		{[]string{"com.noa.backup", "working", "--by", "a", "--todo", "x"}, 2, "only for waits"},
		{[]string{"com.noa.backup", "clear", "--by", "a"}, 2, "no text"},
		{[]string{"--by", "a"}, 2, "usage:"},
		{[]string{"com.noa.backup", "working", "--by", "a", "--apply"}, 2, "apply"},
		{[]string{"--by", "a", "stage:com.noa.sync/step", "working", "--json"}, 0, `"job": "stage:com.noa.sync/step"`},
		{[]string{"--json"}, 0, `"follow": [`},
		{nil, 0, "stage:com.noa.sync/step: working, by a, since "},
		{[]string{"stage:com.noa.sync/step", "clear"}, 0, "Cleared"},
		{[]string{"stage:com.noa.sync/step", "clear", "--json"}, 0, `"cleared": false`},
		{[]string{"--json"}, 0, `"follow": []`},
	} {
		code, out, errOut := followRun(t, row.args...)
		if code != row.code || !strings.Contains(out+errOut, row.has) {
			t.Errorf("%q: exit %d, want %d with %q: %s%s", row.args, code, row.code, row.has, out, errOut)
		}
		if code == 0 && strings.HasPrefix(out, "{") && !json.Valid([]byte(out)) {
			t.Errorf("%q: not JSON: %s", row.args, out)
		}
	}
}
