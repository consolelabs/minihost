package probe

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/noa"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

type fakeDir struct{ name string }

func (e fakeDir) Name() string               { return e.name }
func (e fakeDir) IsDir() bool                { return false }
func (e fakeDir) Type() fs.FileMode          { return 0 }
func (e fakeDir) Info() (fs.FileInfo, error) { return nil, errors.New("unused") }

type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	cmds  func(name string, args []string) CmdResult
	files map[string][]byte
	dirs  map[string][]fs.DirEntry
}

func newFake() *fakeRunner {
	return &fakeRunner{files: map[string][]byte{}, dirs: map[string][]fs.DirEntry{}}
}
func (f *fakeRunner) Run(_ context.Context, name string, args ...string) CmdResult {
	f.mu.Lock()
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	f.mu.Unlock()
	if f.cmds != nil {
		return f.cmds(name, args)
	}
	return CmdResult{}
}
func (f *fakeRunner) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) ReadDir(p string) ([]fs.DirEntry, error) {
	if d, ok := f.dirs[p]; ok {
		return d, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (f *fakeRunner) Stat(string) (PathStat, error)                      { return PathStat{}, nil }
func (f *fakeRunner) checkReadOnly(t *testing.T) {
	t.Helper()
	for _, c := range f.calls {
		if strings.Contains(c, "bootstrap") || strings.Contains(c, "bootout") || strings.Contains(c, "kickstart") || strings.Contains(c, "--speed") || strings.HasPrefix(c, "sudo ") {
			t.Fatalf("read-only invariant I8 violated: %s", c)
		}
	}
}
func fix(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func testCfg(t testing.TB) *config.Config {
	t.Helper()
	c, err := config.Load(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	// The scripts are in the answers of the fake runner, not on the disk.
	c.HostTools.Root, c.HostTools.Dir, c.HostTools.Gone = "/repo", "/repo/tools/home", nil
	return c
}

func TestScrubLaunchctlEnv(t *testing.T) {
	got := ScrubLaunchctlEnv(fix(t, "noa-launchctl-print-env.txt"))
	for _, bad := range []string{"FAKE_SECRET_DO_NOT_LEAK", "FAKE_SECOND_SECRET", "FAKE_API_KEY", "FAKE_TOKEN", "/smuggled"} {
		if strings.Contains(got, bad) {
			t.Fatalf("leaked %q:\n%s", bad, got)
		}
	}
	for _, keep := range []string{"path = /Library/LaunchDaemons/com.noa.host.caddy.plist", "state = running", "last exit code = 0"} {
		if !strings.Contains(got, keep) {
			t.Fatalf("dropped %q:\n%s", keep, got)
		}
	}
}

func TestStatusParsers(t *testing.T) {
	if m := parseSysctl(fix(t, "sysctl.txt")); m.Load1 != 21.36 || m.SwapUsedMB != 2189.5 {
		t.Fatalf("sysctl: %+v", m)
	}
	if p := parseDFUsedPct(fix(t, "df-root.txt")); p != 85 {
		t.Fatalf("df=%d", p)
	}
	if parseDiskLinkTable(fix(t, "disk-link-ok.txt"))["Projects"][0] != "Thunderbolt" || parseDiskLinkTable(fix(t, "disk-link-usb.txt"))["Projects"][0] != "USB" {
		t.Fatal("disk-link")
	}
	if up, iface, ar := parseTailnetOutput(fix(t, "noa-tailnet-ok.txt")); !up["noa-mini"] || iface["198.51.100.10"] != "utun0" || ar {
		t.Fatal("tailnet ok")
	}
	if _, _, ar := parseTailnetOutput(fix(t, "tailnet-drift.txt")); !ar {
		t.Fatal("tailnet drift")
	}
	if jc := parseJobsCheck(fix(t, "jobs-check-ok.txt"), 0); len(jc.Passes) != 6 || len(jc.Failures) != 0 {
		t.Fatal("jobs-check")
	}
	if s := parseJobSystemsList(fix(t, "job-systems-list.txt")); len(s) != 3 || s[0].Stages[0] != "com.noa.house.notes/plants-check" {
		t.Fatal("job-systems")
	}
	if st := parseMiniJobsStatus(fix(t, "mini-jobs-status-caddy.txt")); !st.Running || st.LastExitCode != nil {
		t.Fatal("mini-jobs")
	}
	if lc := parseLaunchctlList(fix(t, "noa-launchctl-list.txt")); lc["com.noa.solar"][0] < 0 || lc["com.noa.house.notes"][0] >= 0 {
		t.Fatal("launchctl")
	}
}

func healthyRunner(t *testing.T, repo, home string) *fakeRunner {
	f := newFake()
	f.files[filepath.Join(repo, "tools/watch/systems.json")] = []byte(`{"systems":[{"id":"house","label":"House notes"},{"id":"net","label":"Network and remote access"}]}`)
	f.dirs[filepath.Join(home, "Library/LaunchAgents")] = []fs.DirEntry{fakeDir{"com.noa.house.notes.plist"}}
	f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{fakeDir{"com.noa.host.caddy.plist"}}
	f.dirs[filepath.Join(home, ".local/state/minihost-app/minihost-root")] = []fs.DirEntry{fakeDir{"caddy-apply.sh"}, fakeDir{"done.sh"}, fakeDir{"done.sh.done"}}
	f.files[filepath.Join(home, "Library/LaunchAgents/com.noa.house.notes.plist")] = []byte(`<plist><dict><key>StandardErrorPath</key><string>/tmp/fo.err.log</string></dict></plist>`)
	f.files["/Library/LaunchDaemons/com.noa.host.caddy.plist"] = []byte(`<plist><dict><key>AssociatedBundleIdentifiers</key><array><string>so.console.minihost</string></array></dict></plist>`)
	f.cmds = func(name string, args []string) CmdResult {
		j := name + " " + strings.Join(args, " ")
		for k, v := range map[string]string{
			"sysctl":                              "vm.loadavg: { 4.20 3.80 3.50 }\nvm.swapusage: total = 3072.00M  used = 1228.80M\n",
			"jobs-check.sh":                       fix(t, "jobs-check-ok.txt"),
			"df -k":                               "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 400 400 40% 1 1 0% /\n",
			"disk-link-check":                     fix(t, "disk-link-ok.txt"),
			"diskutil info /Volumes/Projects":     fix(t, "diskutil-projects.txt"),
			"diskutil info /Volumes/TimeMachine":  "Mount Point: /Volumes/TimeMachine\nOwners: Enabled\n",
			"diskutil info /Volumes/Backup":       "Mount Point: /Volumes/Backup\nOwners: Enabled\nFileVault: Yes\n",
			"diskutil info /Volumes/Archive":      "Mount Point: /Volumes/Archive\nOwners: Enabled\n",
			"mini-tailnet-doctor":                 fix(t, "noa-tailnet-ok.txt"),
			"job-systems list":                    fix(t, "job-systems-list.txt"),
			"mini-jobs --json":                    `[{"name":"plants-check","runner":"com.noa.house.notes","rc":0}]`,
			"mini-jobs status com.noa.host.caddy": fix(t, "mini-jobs-status-caddy.txt"),
			"launchctl list":                      fix(t, "noa-launchctl-list.txt"),
		} {
			if strings.Contains(j, k) {
				return CmdResult{Stdout: v}
			}
		}
		return CmdResult{}
	}
	return f
}

func TestCollectStatus_TC_VERB_01(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := healthyRunner(t, repo, home)
	base := f.cmds
	f.cmds = func(name string, args []string) CmdResult {
		j := name + " " + strings.Join(args, " ")
		if strings.Contains(j, "jobs-check.sh") {
			return CmdResult{ExitCode: 124, Err: errors.New("deadline exceeded")}
		}
		if strings.Contains(j, "mini-jobs status com.noa.host.caddy") {
			return CmdResult{Stdout: fix(t, "mini-jobs-status-caddy.txt") + "\n" + fix(t, "noa-launchctl-print-env.txt")}
		}
		return base(name, args)
	}
	snap, code := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, IncludeStages: true, CoreCount: 14, Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)})
	if code != 1 || len(snap.Errors) == 0 {
		t.Fatalf("TC-VERB-01 code=%d errors=%v", code, snap.Errors)
	}
	raw, _ := json.Marshal(snap)
	if strings.Contains(string(raw), "FAKE_SECRET_DO_NOT_LEAK") || strings.Contains(string(raw), "/smuggled") || strings.Contains(string(raw), `"failures":null`) {
		t.Fatalf("TC-VERB-01 bad JSON: %s", raw)
	}
	f.checkReadOnly(t)
}

func TestCollectStatus_GreenAndFilters(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := healthyRunner(t, repo, home)
	snap, code := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, IncludeStages: true, CoreCount: 14})
	if code != 0 || snap.Status != "green" || len(snap.PendingScripts) != 1 || snap.PendingScripts[0].Name != "caddy-apply.sh" {
		t.Fatalf("status=%s code=%d pending=%+v errors=%v", snap.Status, code, snap.PendingScripts, snap.Errors)
	}
	filtered, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, SystemFilter: "house", IncludeStages: false, CoreCount: 14})
	if len(filtered.Groups) != 1 || filtered.Groups[0].ID != "house" || len(filtered.Groups[0].Rows) != 1 {
		t.Fatalf("filtered groups: %+v", filtered.Groups)
	}
}

// covers: R1 R3 R4 R5 R6 R7 R8
func TestJobRowStateAndAmber(t *testing.T) {
	code := func(n int) *int { return &n }
	cases := []struct {
		name, text string
		running    bool
		exit       *int
		state      string
		restarted  *int
		status     string
	}{
		{"running with exit 1", "1", true, code(1), "running", code(1), "green"},
		{"running with signal", "-15", true, code(-15), "running", code(-15), "green"},
		{"running clean", "0", true, code(0), "running", nil, "green"},
		{"stopped with exit 1", "1", false, code(1), "failed", nil, "amber"},
		{"stopped with exit 0", "0", false, code(0), "ok", nil, "green"},
		{"never exited", "never exited", false, nil, "scheduled", nil, "green"},
		{"stage never ran", "never", false, nil, "scheduled", nil, "green"},
		{"unloaded", "unloaded", false, nil, "waiting", nil, "green"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := JobRow{Running: c.running, LastExitCode: c.exit, LastExitText: c.text}.withState()
			if row.State != c.state || !reflect.DeepEqual(row.RestartedAfterExit, c.restarted) {
				t.Fatalf("state=%s restarted=%v", row.State, row.RestartedAfterExit)
			}
			got := evalStatus(&HostStatus{Groups: []SystemGroup{{Rows: []JobRow{row}}}})
			if got != c.status {
				t.Fatalf("status=%s want %s", got, c.status)
			}
		})
	}
}

func TestJobRowJSONContract(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	snap, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: healthyRunner(t, repo, home), RepoRoot: repo, Home: home, IncludeStages: true, CoreCount: 14})
	raw, _ := json.Marshal(snap)
	var doc struct {
		Groups []struct{ Rows []map[string]any }
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, g := range doc.Groups {
		for _, r := range g.Rows {
			rows++
			for _, k := range []string{"state", "restarted_after_exit", "last_exit_code", "last_exit_text", "running"} {
				if _, ok := r[k]; !ok {
					t.Fatalf("row %v lacks %q", r["id"], k)
				}
			}
			if r["state"] == "" {
				t.Fatalf("row %v has empty state", r["id"])
			}
		}
	}
	if rows == 0 {
		t.Fatal("no rows")
	}
}

// One job under its old and its new name.
const caddyOld, caddyNew = "com.noa.host.caddy", "so.console.minihost.caddy"

func TestCollectStatus_RenamedJobIsNotMissing(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	labels := func(f *fakeRunner) string {
		snap, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, CoreCount: 14})
		out := ""
		for _, g := range snap.Groups {
			for _, r := range g.Rows {
				out += r.Name + "\n"
			}
		}
		return out
	}
	const from, to = caddyOld, caddyNew
	nameMap(t, from+"\t"+to+"\n")
	f := healthyRunner(t, repo, home)
	if got := labels(f); !strings.Contains(got, from+"\n") {
		t.Fatalf("the fixture does not show %s:\n%s", from, got)
	}
	f.files["/Library/LaunchDaemons/"+to+".plist"] = f.files["/Library/LaunchDaemons/"+from+".plist"]
	delete(f.files, "/Library/LaunchDaemons/"+from+".plist")
	f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{fakeDir{to + ".plist"}}
	if got := labels(f); !strings.Contains(got, to+"\n") || strings.Contains(got, from+"\n") {
		t.Fatalf("status must show the installed name once:\n%s", got)
	}
}

// nameMap gives the process another job name map, or none when text is empty.
func nameMap(t *testing.T, text string) {
	t.Helper()
	dir := t.TempDir()
	if text != "" {
		if err := os.WriteFile(filepath.Join(dir, jobnames.File), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	jobnames.Load(dir)
	t.Cleanup(func() { jobnames.Load("../../examples/noa") })
}

// While every job has the name of the registry, a map that is not there, or is broken, takes no job off the page.
// A broken one is an error in status and a line in doctor. A switched job can go: see the next test.
func TestJobsStayWithoutAGoodNameMap(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	groups := func() []SystemGroup {
		snap, code := CollectStatus(context.Background(), cfg, StatusOptions{Runner: healthyRunner(t, repo, home), RepoRoot: repo, Home: home, IncludeStages: true, CoreCount: 14})
		bad := 0
		if jobnames.Problem() != "" {
			bad = 1
		}
		if code != bad || len(snap.Errors) != bad || len(snap.Groups) == 0 {
			t.Fatalf("code=%d groups=%d errors=%v", code, len(snap.Groups), snap.Errors)
		}
		return snap.Groups
	}
	nameMap(t, caddyOld+"\t"+caddyNew+"\n")
	want := groups()
	for text, lines := range map[string]int{"": 0, "one name only\nx\ty\tz\n": 1} {
		nameMap(t, text)
		if got := groups(); !reflect.DeepEqual(got, want) {
			t.Errorf("map %q: the job groups are not the same", text)
		}
		rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: newDocFake(), RepoRoot: repo, Home: home, Section: "jobs", NoSudo: true})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, f := range rep.Findings {
			if strings.Contains(f.Message, jobnames.File) && f.Status == "fail" {
				n++
			}
		}
		if n != lines {
			t.Errorf("map %q: %d lines in doctor, want %d", text, n, lines)
		}
	}
}

// A job that is live under its new name is off the page when the map does not give that name. Then status names the map.
func TestCollectStatus_BadNameMapWithASwitchedJob(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	const from, to, dir = caddyOld, caddyNew, "/Library/LaunchDaemons/"
	f := healthyRunner(t, repo, home)
	f.files[dir+to+".plist"] = f.files[dir+from+".plist"]
	delete(f.files, dir+from+".plist")
	f.dirs[filepath.Clean(dir)] = []fs.DirEntry{fakeDir{to + ".plist"}}
	good := from + "\t" + to + "\n"
	for _, c := range []struct {
		name, text, says string
		shown            bool
	}{
		{"good", good, "", true},
		{"spaces for the tab", from + "    " + to + "\n", "broken in line 1", false},
		{"windows line ends", from + "\t" + to + "\r\n", "broken in line 1", false},
		{"empty", "\n", "is empty", false},
		{"only a comment", "# old<TAB>new\n", "is empty", false},
		{"every row twice", good + good, "broken in line 2", true},
	} {
		nameMap(t, c.text)
		snap, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, CoreCount: 14})
		shown := slices.ContainsFunc(snap.Groups, func(g SystemGroup) bool {
			return slices.ContainsFunc(g.Rows, func(r JobRow) bool { return r.Name == to })
		})
		said := len(snap.Errors) == 1 && strings.Contains(snap.Errors[0], jobnames.File) && strings.Contains(snap.Errors[0], c.says)
		if shown != c.shown || said != (c.says != "") || (c.says == "" && len(snap.Errors) > 0) {
			t.Errorf("%s: shown=%v errors=%q", c.name, shown, snap.Errors)
		}
	}
}

// No group and no error is no answer: nobody may read "all is well" from it.
func TestCollectStatus_NoGroupIsAnError(t *testing.T) {
	f := healthyRunner(t, "/repo", "/home/user")
	base := f.cmds
	f.cmds = func(n string, a []string) CmdResult {
		if len(a) > 0 && strings.HasSuffix(a[0], "job-systems") {
			return CmdResult{}
		}
		return base(n, a)
	}
	snap, code := CollectStatus(context.Background(), testCfg(t), StatusOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", CoreCount: 14})
	if !slices.Contains(snap.Errors, "job-systems list gave no group of jobs") || code == 0 {
		t.Fatalf("code %d, errors %q", code, snap.Errors)
	}
}

// job-systems stops when its map is gone. The empty job group then comes with the reason.
func TestCollectStatus_SaysWhyThereIsNoJobGroup(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := healthyRunner(t, repo, home)
	base := f.cmds
	f.cmds = func(n string, a []string) CmdResult {
		if len(a) > 0 && strings.HasSuffix(a[0], "job-systems") {
			return CmdResult{ExitCode: 2, Stderr: "job-systems: job name map missing or not readable: /x/job-names.tsv\n"}
		}
		return base(n, a)
	}
	snap, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, CoreCount: 14})
	if !strings.Contains(strings.Join(snap.Errors, "\n"), "job-systems list failed: job-systems: job name map missing or not readable: /x/job-names.tsv") {
		t.Fatalf("errors %q", snap.Errors)
	}
}
