package jobnames

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "github.com/consolelabs/minihost/internal/testenv"
)

const from, to = "com.noa.probes", "so.console.watchkeeper.user"

func TestNames(t *testing.T) {
	Load("../../examples/noa")
	if Problem() != "" || len(current.Load().other) != 18 {
		t.Fatalf("want 9 pairs read both ways, got %v, problem %q", current.Load().other, Problem())
	}
	only := func(l string) func(string) bool { return func(s string) bool { return s == l } }
	for _, c := range []struct{ got, want string }{
		{Other(from), to}, {Other(to), from}, {Other("com.noa.backup"), ""},
		{Live(from, only(from)), from}, {Live(from, only(to)), to}, {Live(to, only(from)), from},
		{Live(from, func(string) bool { return true }), from}, {Live(from, func(string) bool { return false }), from},
		{LiveStage(from+"/a-check", only(to)), to + "/a-check"},
	} {
		if c.got != c.want {
			t.Errorf("got %q want %q", c.got, c.want)
		}
	}
	if !Same(from, to) || Same("", "com.x") || Same(from, "com.noa.photos.import") {
		t.Error("Same is wrong")
	}
	SetHost(Host{OldAppID: "com.noa.minihost", RootJobs: []string{"com.noa.work."}, RootSubjobs: []string{"com.noa.work.assistant"}})
	defer SetHost(Host{})
	if !SameApp("com.noa.minihost", "so.console.minihost") || SameApp("com.noa.minihost", "so.console.watchkeeper") {
		t.Error("SameApp is wrong")
	}
	if !IsHostJob(to) || !IsHostJob("so.console.minihost.new") || IsHostJob(from) || IsHostJob("so.console.assistant") || IsHostJob("so.console.watchkeeper") {
		t.Error("IsHostJob is wrong")
	}
}

func TestLoad(t *testing.T) {
	good := from + "\t" + to + "\n"
	for name, c := range map[string]struct {
		text, line string
		rows       int
	}{
		"only a comment":  {"# old<TAB>new\n\n", "is empty", 0},
		"nothing":         {"", "is empty", 0},
		"good":            {good, "", 1},
		"no tab":          {good + "com.noa.a com.noa.b\n", "line 2:", 1},
		"three columns":   {good + "com.noa.a\tcom.noa.b\tx\n", "line 2:", 1},
		"one name":        {good + "com.noa.a\t\n", "line 2:", 1},
		"name used twice": {good + "com.noa.a\t" + to + "\n", "line 2:", 1},
		"windows ends":    {"com.noa.a\tcom.noa.b\r\n" + good, "line 1:", 1},
		"not text":        {"\x00\xff\n\x01\n", "line 1, 2:", 0},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, File), []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		Load(dir)
		if len(current.Load().renamed) != c.rows || (c.line == "") != (Problem() == "") || !strings.Contains(Problem(), c.line) || strings.Contains(Problem(), "\n") {
			t.Errorf("%s: %d rows, problem %q", name, len(current.Load().renamed), Problem())
		}
	}
	Load(t.TempDir()) // no file: the names of the last read are gone, and nothing is wrong
	if Other(from) != "" || Problem() != "" {
		t.Errorf("no file: other %q, problem %q", Other(from), Problem())
	}
	root := t.TempDir() // a checkout from before the move
	old := filepath.Join(root, "minihost", "internal", "jobnames")
	if err := errors.Join(os.MkdirAll(old, 0o700), os.Mkdir(filepath.Join(root, "host"), 0o700), os.WriteFile(filepath.Join(old, File), []byte(good), 0o600)); err != nil {
		t.Fatal(err)
	}
	if Load(filepath.Join(root, "host")); Other(from) != to || Problem() != "" {
		t.Errorf("the old place: other %q, problem %q", Other(from), Problem())
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, File), 0o700); err != nil {
		t.Fatal(err)
	}
	if Load(dir); !strings.Contains(Problem(), File) {
		t.Errorf("a file that cannot be read: problem %q", Problem())
	}
}

// Without the lines of the host only its own prefix is left, and no part of a job.
func TestHostNames(t *testing.T) {
	defer SetHost(Host{})
	for _, tc := range []struct {
		host                                         Host
		oldApp, work, workSub, close, console, caddy bool
	}{
		{Host{}, false, false, false, false, true, false},
		{Host{OldAppID: "com.noa.minihost", RootJobs: []string{"com.noa.work."}, RootSubjobs: []string{"com.noa.work.assistant"}}, true, true, true, false, true, false},
	} {
		SetHost(tc.host)
		got := []bool{SameApp("com.noa.minihost", "so.console.minihost"), RootMay("com.noa.work.assistant"), RootMaySubjob("com.noa.work.assistant"), RootMay("com.noa.workshop") || RootMay("com.noa.work.A;b") || RootMaySubjob("com.noa.work"), RootMay("so.console.assistant"), RootMay("so.console.minihost.caddy")}
		if want := []bool{tc.oldApp, tc.work, tc.workSub, tc.close, tc.console, tc.caddy}; !slices.Equal(got, want) {
			t.Errorf("%+v: got %v, want %v", tc.host, got, want)
		}
	}
	SetHost(Host{})
	if SameApp("", "so.console.minihost") {
		t.Error("an app without an id is not Mini Host")
	}
}
