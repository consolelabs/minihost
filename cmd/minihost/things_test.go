package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/home"
)

// `things` starts itself once for each reader. Here that is this test program, with a fake Mac.
func TestMain(m *testing.M) {
	if os.Getenv("LOOP_TEST") != "" {
		main() // the real program, for TestAScriptThatCallsMiniHost
	}
	if len(os.Args) > 1 && os.Args[1] == "things" {
		debug.SetMaxStack(1 << 20) // a stack overflow does not need 1 GB to be one
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, &fakeMac{}))
	}
	os.Exit(m.Run())
}

type fakeMac struct{ stubRunner }

// lateText holds a panic after the deferred calls and before the end of the process, so the rest has time to end first.
type lateText struct{}

func (lateText) Error() string { time.Sleep(2 * time.Second); return "made for this test" }

func overflow(n int) int { return overflow(n+1) + 1 }

func (*fakeMac) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	if err := probe.CheckReadOnlyCmd("", false, name, args); err != nil {
		return probe.CmdResult{ExitCode: 2, Err: err} // as the real runner does
	}
	tool := filepath.Base(name)
	switch os.Getenv("FAKE_" + tool) {
	case "panic":
		panic("made for this test")
	case "late panic":
		panic(lateText{})
	case "overflow":
		overflow(0)
	case "stop": // somebody ends the command that asked: in a reader that is its parent
		pid := os.Getpid()
		if len(os.Args) > 1 && os.Args[1] == "things" {
			pid = os.Getppid()
		}
		_ = syscall.Kill(pid, syscall.SIGTERM)
		<-ctx.Done()
		return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
	case "gone":
		return probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist}
	case "hang":
		time.Sleep(time.Minute)
	}
	if b, err := os.ReadFile(os.Getenv("FAKE_ANSWERS")); err == nil { // the samples of the app, see their record.sh
		if _, rest, there := strings.Cut("\n"+string(b), "\n$ "+strings.Join(append([]string{tool}, args...), " ")+"\n"); there {
			out, _, _ := strings.Cut(rest, "\n$ ")
			return probe.CmdResult{Stdout: out + "\n"}
		}
	}
	answers := map[string]string{
		"mount":  "/dev/disk3s5 on /System/Volumes/Data (apfs, local)\n",
		"lsof":   "p1\nccaddy\nLme\nf1\nn*:80\nTST=LISTEN\np2\ncapp\nLme\nf1\nn127.0.0.1:8080\nTST=LISTEN\n",
		"arp":    "? (192.0.2.5) at 0:11:32:0:0:5 on en0 ifscope permanent [ethernet]\n? (192.0.2.9) at 0:11:32:0:0:9 on en0 ifscope [ethernet]\n",
		"sysctl": "17179869184\n",
		"tmutil": "Name          : tm\nKind          : Local\n",
		"brew":   `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0"}],"casks":[]}`,
		"pmset":  "Now drawing from 'AC Power'\n",
		"df":     "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/disk3s5 1000 200 800 20% /System/Volumes/Data\n",
		"ls":     "work\n",
		"env":    "    1 Wed Dec 23 08:00:01 2026      12:34.56 /sbin/launchd\n",
		"route":  "no router here\n",
	}
	out, ok := answers[tool]
	if !ok {
		return probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist}
	}
	return probe.CmdResult{Stdout: out}
}

func (*fakeMac) ReadFile(p string) ([]byte, error) {
	if !strings.HasPrefix(p, os.Getenv("HOME")) {
		return nil, fs.ErrNotExist
	}
	return os.ReadFile(p)
}

// thingsHome makes a home with a virtual machine and settings, and gives the path of the settings.
func thingsHome(t *testing.T) string {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	base, err := os.ReadFile(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ := bytes.Cut(base, []byte("\n[things]\n")) // the last part of the live file: this home brings its own
	for name, text := range map[string]string{
		"minihost.toml":        string(host) + "\n[things]\ncaddyfile = \"~/Caddyfile\"\ncloudflared = \"~/config.yml\"\nups = \"ups@nas\"\n[[things.restic]]\nname = \"far\"\nplace = \"far\"\nlog = \"~/restic.log\"\n[[things.restic]]\nname = \"laptop job\"\nplace = \"home\"\nmachine = \"laptop\"\nlog = \"~/restic.log\"\n",
		"Caddyfile":            "http://a.test {\n reverse_proxy localhost:8080\n}\n",
		"config.yml":           "ingress:\n  - hostname: b.test\n    service: http://localhost:8080\n",
		"restic.log":           `{"message_type":"summary","snapshot_id":"x","backup_end":"2026-12-01T00:00:00Z"}` + "\n",
		".lima/work/lima.yaml": "memory: 4GiB\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "minihost.toml")
}

func runThingsJSON(t *testing.T, args ...string) (home.Report, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(append([]string{"things", "--json"}, args...), &out, &errOut, &fakeMac{})
	var rep home.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("exit %d, %v: %s%s", code, err, out.String(), errOut.String())
	}
	return rep, code
}

func readers(rep home.Report) (ok []string) {
	for _, r := range rep.Readers {
		if r.OK {
			ok = append(ok, r.Reader)
		}
	}
	return ok
}

func TestThingsJoinsAllReaders(t *testing.T) {
	cfg := thingsHome(t)
	if code := run([]string{"things", "sample", "--json"}, &bytes.Buffer{}, &bytes.Buffer{}, &fakeMac{}); code != 0 {
		t.Fatalf("sample: exit %d", code)
	}
	rep, code := runThingsJSON(t, "--config", cfg)
	if code != 0 || rep.SchemaVersion != 1 || !slices.Equal(readers(rep), home.Names) {
		t.Fatalf("exit %d, version %d, readers %v", code, rep.SchemaVersion, rep.Readers)
	}
	if err := (things.Result{Reader: "all", At: rep.At, Things: rep.Things, Gaps: rep.Gaps}).Check(); err != nil {
		t.Fatal(err)
	}
	at := map[string]things.Thing{}
	for _, th := range rep.Things {
		at[th.ID] = th
	}
	for id, want := range map[string]string{ // what it stands on, then what it needs
		"port:8080:app": home.This, "vm:lima/work": home.This, "update:brew:age": home.This, "volume:/System/Volumes/Data": home.This,
		"site:a.test": " port:8080:app", "site:b.test": " port:8080:app", "copy:" + home.This + ":far": "", "copy:" + home.This + ":itself": "", "copy:machine:laptop:home": "", home.This: "",
	} {
		th, there := at[id]
		if got := strings.TrimSpace(th.On + " " + strings.Join(th.Needs, " ")); !there || got != strings.TrimSpace(want) {
			t.Errorf("%s: there %v, linked to %q, want %q", id, there, got, want)
		}
	}
	names := ""
	for _, f := range at[home.This].Facts {
		names += f.Name + " "
	}
	if !strings.Contains(names, "memory_total") || !strings.Contains(names, "this_mac") {
		t.Errorf("this machine is not one thing: %s", names)
	}
	ranges := map[string]int{}
	for _, g := range rep.Gaps {
		for _, r := range []string{"the last hour", "the last day"} {
			if strings.HasSuffix(g.What, r) && strings.Contains(g.Right, "`minihost things sample`") {
				ranges[r]++
			}
		}
		if strings.Contains(g.What, "Homebrew") && strings.Contains(g.Why, "started") {
			t.Errorf("brew was refused: %v", g)
		}
	}
	if ranges["the last hour"] != 1 || ranges["the last day"] != 1 {
		t.Errorf("want one gap for each range, got %v", ranges)
	}
	for path, mode := range map[string]fs.FileMode{"found.json": 0o600, "use": 0o700} {
		if fi, err := os.Stat(filepath.Join(filepath.Dir(cfg), ".local/state/minihost", path)); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v", path, fi, err)
		}
	}
	var text bytes.Buffer
	rep.Print(&text)
	for _, want := range []string{"Ports\n", "\n  app: addresses 127.0.0.1, port 8080, reach this_mac\n", "memory 4.3 GB (a guess)", "needs port:8080:app", "! The last good copy is", "\n  laptop job: ", "machine machine:laptop"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("text has no %q:\n%s", want, text.String())
		}
	}
	if gaps := strings.Index(text.String(), "What could not be read\n"); gaps < strings.LastIndex(text.String(), "On the home network\n") {
		t.Error("the gaps are not at the end")
	}
}

// Three readers go down at once. vm_stat is asked in a goroutine of the reader, where no
// recover of the caller helps, and nothing at all catches a stack overflow.
func TestThingsCrashCostsOneReader(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FAKE_vm_stat", "panic")
	t.Setenv("FAKE_lsof", "overflow")
	t.Setenv("FAKE_arp", "hang")
	rep, code := runThingsJSON(t, "--timeout", "3s")
	if code != 0 || !slices.Equal(readers(rep), []string{"copies", "use", "machines"}) {
		t.Errorf("exit %d, %v", code, rep.Readers)
	}
	for what, why := range map[string]string{"Virtual machines, ": "crashed", "Ports, ": "crashed", "What is on ": "did not answer in time"} {
		if !slices.ContainsFunc(rep.Gaps, func(g things.Gap) bool { return strings.HasPrefix(g.What, what) && strings.Contains(g.Why, why) }) {
			t.Errorf("no gap says that %q %s: %v", what, why, rep.Gaps)
		}
	}
	if rep, code := runThingsJSON(t, "--only", "inside,ports"); code != 4 || len(rep.Things) != 0 || len(rep.Gaps) != 2 {
		t.Errorf("none worked: exit %d, %v", code, rep)
	}
}

func TestThingsCrashOfAPartIsNoGoodAnswer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FAKE_vm_stat", "late panic")
	if rep, code := runThingsJSON(t, "--only", "inside"); code != 4 || len(rep.Gaps) != 1 || !strings.Contains(rep.Gaps[0].Why, "crashed") {
		t.Errorf("exit %d, %v, gaps %v", code, rep.Readers, rep.Gaps)
	}
	// In Go 1.25 wg.Go is itself a deferred Done, so an older Go must not build this.
	var major, minor int
	mod, _ := os.ReadFile("../../go.mod")
	_, line, _ := strings.Cut(string(mod), "\ngo ")
	if _, err := fmt.Sscanf(line, "%d.%d", &major, &minor); err != nil || major == 1 && minor < 26 {
		t.Errorf("go.mod asks for Go %d.%d, want 1.26 or newer (%v)", major, minor, err)
	}
	// The same fault in the other places, where no fake can reach the part.
	files, _ := filepath.Glob("../../internal/things/*/*.go")
	for _, f := range files {
		if b, err := os.ReadFile(f); err != nil || !strings.HasSuffix(f, "_test.go") && strings.Contains(string(b), "wg.Done()") {
			t.Errorf("%s: use wg.Go, a deferred Done hides a crash (%v)", f, err)
		}
	}
	if len(files) == 0 {
		t.Error("no files of the readers")
	}
}

func TestThingsSaysThatItWasStopped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FAKE_arp", "stop")
	t.Setenv("FAKE_nettop", "stop")
	for _, args := range []string{"things", "things sample"} {
		for flag, want := range map[string]string{"": "\nIt was stopped before it was done, so this is not all.\n", " --json": `"stopped":true`} {
			var out bytes.Buffer
			if code := run(strings.Fields(args+flag), &out, &bytes.Buffer{}, &fakeMac{}); code != 4 || !strings.Contains(out.String(), want) {
				t.Errorf("%s%s: exit %d\n%s", args, flag, code, out.String())
			}
		}
	}
}

func TestThingsExitCodes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	for args, want := range map[string]int{
		"things --only use": 0, "things --only use,use": 2, "things --only nothing": 2, "things --only use, --json": 2, "things --timeout 0s": 2,
		"things more": 2, "things sample more": 2, "things sample --only use": 2, "things read": 2, "things read use found": 2, "things read use": 0,
		"things --config /not/there": 2, "status --only use": 2,
	} {
		if code := run(strings.Fields(args), &bytes.Buffer{}, &bytes.Buffer{}, &fakeMac{}); code != want {
			t.Errorf("%s: exit %d, want %d", args, code, want)
		}
	}
	t.Setenv("MINIHOST_CONFIG_PATH", "/not/there")
	if code := run([]string{"things", "--only", "use"}, &bytes.Buffer{}, &bytes.Buffer{}, &fakeMac{}); code != 2 {
		t.Errorf("settings that are set and gone: exit %d, want 2", code)
	}
	t.Setenv("MINIHOST_CONFIG_PATH", "")
	for _, tool := range []string{"env", "nettop", "ioreg", "df", "mount"} {
		t.Setenv("FAKE_"+tool, "gone")
	}
	if code := run([]string{"things", "sample"}, &bytes.Buffer{}, &bytes.Buffer{}, &fakeMac{}); code != 4 {
		t.Errorf("a sample of nothing: exit %d", code)
	}
}
