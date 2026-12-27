package follow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/consolelabs/minihost/internal/testenv"
)

var t0 = time.Date(2026, 12, 27, 1, 3, 0, 0, time.UTC)

func TestTextRules(t *testing.T) {
	long := strings.Repeat("ă", 130)
	for _, row := range []struct {
		in, want string
		limit    int
	}{
		{"  the disk\n\n is \t full  ", "the disk is full", 80},
		{"a\x00b\x1bc\u202ed\u2066e\u200bf", "abcdef", 80},
		{" \n ", "", 80},
		{long, strings.Repeat("ă", 60), maxBy},
		{long, strings.Repeat("ă", 80), maxCause},
		{long, strings.Repeat("ă", 120), maxLine},
		{"ab cd", "ab", 3},
		{"the disk is full", "the disk is full", 80},
		{"Allow it to read the disk", "Allow it to read the disk", 120},
	} {
		if got, err := text("--x", row.in, row.limit); err != nil || got != row.want {
			t.Errorf("%q: %q %v, want %q", row.in, got, err, row.want)
		}
	}
}

// The made-up values are put together here, so no scanner of this repo takes them for real ones.
func TestSecretsAreRefused(t *testing.T) {
	home, x := t.TempDir(), strings.Repeat("Ab3d", 9)
	for _, secret := range []string{
		"-----BEGIN " + "OPENSSH PRIVATE KEY-----",
		"password" + "=hunter2", "token" + "=abc", "secret" + "=abc", "pass\u200bword" + "=hunter2",
		"AKIA" + "IOSFODNN7EXAMPLE", "gh" + "p_" + x, "xox" + "b-1234567890-" + x, "sk" + "-proj-" + x,
		strings.Repeat("a ", 100) + "token" + "=abc", // behind the cut
	} {
		for _, e := range []Entry{
			{By: secret}, {By: "a", Cause: secret}, {By: "a", Says: secret}, {By: "a", State: Waits, Todo: secret}, {By: "a", State: Waits, Todo: "x", Steps: []string{secret}},
		} {
			e.Job = "com.noa.backup"
			if e.State == "" {
				e.State = Working
			}
			if _, err := Write(home, e, t0); err == nil || !strings.Contains(err.Error(), "password or a key") || strings.Contains(err.Error(), secret) {
				t.Errorf("%q in %+v: %v", secret, e, err)
			}
		}
	}
	if _, err := os.Stat(dir(home)); err == nil {
		t.Error("a refused write made the folder")
	}
}

func TestStateSinceCauseAndSays(t *testing.T) {
	home, job := t.TempDir(), "com.noa.backup"
	at := func(m int) string { return t0.Add(time.Duration(m) * time.Minute).Format(time.RFC3339) }
	for i, row := range []struct {
		e            Entry
		since, cause string
		says         int
	}{
		{Entry{State: Working, By: "a", Cause: "the disk is full", Says: "1"}, at(0), "the disk is full", 1},
		{Entry{State: Working, By: "a"}, at(0), "the disk is full", 1},
		{Entry{State: Working, By: "b", Says: "2"}, at(2), "the disk is full", 2},
		{Entry{State: Waits, By: "b", Todo: "Free space", Steps: []string{"one"}, Says: "3"}, at(3), "the disk is full", 3},
		{Entry{State: Waits, By: "b", Todo: "Free space", Cause: "no room", Says: "4"}, at(3), "no room", 4},
		{Entry{State: Waits, By: "b", Todo: "Free space", Says: "5"}, at(3), "no room", 5},
		{Entry{State: Working, By: "b", Says: "6"}, at(6), "no room", 5},
	} {
		row.e.Job = job
		n, err := Write(home, row.e, t0.Add(time.Duration(i)*time.Minute))
		if err != nil || n.Since != row.since || n.At != at(i) || n.Cause != row.cause || len(n.Says) != row.says || len(n.Steps) != len(row.e.Steps) {
			t.Errorf("row %d: %+v %v", i, n, err)
		}
	}
	n, ok := load(Path(home, job))
	if !ok || n.Says[0].Text != "2" || n.Says[4].Text != "6" || n.Todo != "" {
		t.Errorf("%v %+v", ok, n)
	}
	// A day later it is another failure, so nothing of the old one is said again.
	if n, err := Write(home, Entry{Job: job, State: Working, By: "b"}, t0.Add(25*time.Hour)); err != nil || n.Cause != "" || len(n.Says) != 0 || n.Since == at(6) {
		t.Errorf("%+v %v", n, err)
	}
}

func TestABadFileIsReplaced(t *testing.T) {
	home, job := t.TempDir(), "com.noa.backup"
	if err := os.MkdirAll(dir(home), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"not json", `{"schema_version":2,"job":"com.noa.backup","cause":"old","says":[{"text":"old"}]}`,
		`{"schema_version":1,"job":"com.noa.other","cause":"old","says":[{"text":"old"}]}`, `{"schema_version":1,"job":"com.noa.backup","says":"old"}`,
	} {
		if err := os.WriteFile(Path(home, job), []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		n, err := Write(home, Entry{Job: job, State: Working, By: "a"}, t0)
		if err != nil || n.Cause != "" || len(n.Says) != 0 {
			t.Errorf("%s: %+v %v", bad, n, err)
		}
	}
	folder, ferr := os.Stat(dir(home))
	file, err := os.Stat(Path(home, job))
	left, _ := os.ReadDir(dir(home))
	if ferr != nil || err != nil || folder.Mode().Perm() != 0o700 || file.Mode().Perm() != 0o600 || len(left) != 1 {
		t.Errorf("%v %v %v %v %d", folder.Mode(), file.Mode(), ferr, err, len(left))
	}
}

func TestJobsListAndClear(t *testing.T) {
	home := t.TempDir()
	for _, job := range []string{"stage:com.noa.sync/step", "com.noa.backup", "a/../../b:c"} {
		if _, err := Write(home, Entry{Job: job, State: Working, By: "a"}, t0); err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(Path(home, job)) != dir(home) || len(filepath.Base(Path(home, job))) != len("0123456789abcdef.json") {
			t.Errorf("%q: %s", job, Path(home, job))
		}
	}
	if notes, err := List(home); err != nil || len(notes) != 3 || notes[0].Job != "a/../../b:c" {
		t.Errorf("%+v %v", notes, err)
	}
	for _, want := range []bool{true, false} {
		if got, err := Clear(home, "com.noa.backup"); err != nil || got != want {
			t.Errorf("%v %v, want %v", got, err, want)
		}
	}
	for _, job := range []string{"", "-x", "a\nb", "a\u202eb", "\xff", strings.Repeat("a", 201)} {
		if _, err := Write(home, Entry{Job: job, State: Working, By: "a"}, t0); err == nil {
			t.Errorf("%q was taken", job)
		}
		if _, err := Clear(home, job); err == nil {
			t.Errorf("%q was cleared", job)
		}
	}
}

func TestALinkedFolderIsRefused(t *testing.T) {
	home, other := t.TempDir(), t.TempDir()
	if os.MkdirAll(filepath.Dir(dir(home)), 0o700) != nil || os.Symlink(other, dir(home)) != nil {
		t.Fatal("no link")
	}
	_, werr := Write(home, Entry{Job: "com.noa.backup", State: Working, By: "a"}, t0)
	_, cerr := Clear(home, "com.noa.backup")
	if left, _ := os.ReadDir(other); werr == nil || cerr == nil || len(left) != 0 {
		t.Errorf("%v %v %d", werr, cerr, len(left))
	}
}
