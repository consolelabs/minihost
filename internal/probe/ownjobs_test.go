package probe

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
)

// ownMac answers launchctl print too. A job without an answer there cannot be read.
type ownMac struct {
	*fakeRunner
	jobs map[string]JobFacts
}

func (m ownMac) ReadJob(_ context.Context, target string) (JobFacts, error) {
	if f, ok := m.jobs[target]; ok {
		return f, nil
	}
	if f, ok := m.jobs[target[strings.LastIndex(target, "/")+1:]]; ok {
		return f, nil
	}
	return JobFacts{}, errors.New("busy")
}

func (m ownMac) plist(dir, file, label, more string) {
	m.dirs[dir] = append(m.dirs[dir], fakeDir{name: file + ".plist"})
	if label != "" {
		m.files[filepath.Join(dir, file+".plist")] = []byte("<plist><dict><key>Label</key><string>" + label + "</string>" + more + "</dict></plist>")
	}
}

func noaMac() ownMac {
	good, bad := 0, 3
	m := ownMac{newFake(), map[string]JobFacts{
		"com.noa.photos.import": {Runs: 4, Exit: &bad}, "com.noa.orders.sync": {Runs: 2, Exit: &good}, "com.noa.app.helper": {Runs: 1, PID: 77}, "com.noa.disk.watch": {Runs: 1, Exit: &bad}, "com.noa.photo album": {Runs: 9, Exit: &bad},
		"system/com.noa.orders.sync": {Runs: 40, Exit: &bad}, "com.noa.app.sleeper": {}, "com.noa.app.clock": {Timed: true}, "com.noa.app.always": {KeepAlive: true},
	}}
	list := "PID\tStatus\tLabel\n-\t3\tcom.noa.photos.import\n-\t0\tcom.noa.orders.sync\n77\t0\tcom.noa.app.helper\n-\t0\tcom.noa.quiet\n-\t3\tcom.noa.photo album\n-\t0\tcom.apple.mdworker\n88\t0\tapplication.com.noa.editor.1.2\n"
	m.cmds = func(name string, args []string) CmdResult {
		switch name {
		case "/bin/launchctl":
			return CmdResult{Stdout: list}
		case "/usr/sbin/sysctl":
			return CmdResult{Stdout: "vm.loadavg: { 1.00 1.00 1.00 }\nkern.boottime: { sec = 1766600000, usec = 0 }\nkern.bootsessionuuid: B\n"}
		case "/bin/df":
			return CmdResult{Stdout: "FS 1024-blocks Used Available Capacity Mounted\n/dev/disk3s1s1 1000 400 400 40% /\n"}
		}
		return CmdResult{}
	}
	m.dirs["/agents"], m.dirs["/daemons"] = []fs.DirEntry{}, []fs.DirEntry{}
	m.plist("/agents", "com.noa.photos.import", "com.noa.photos.import", "<key>StandardErrorPath</key><string>/logs/import.log</string>")
	m.plist("/agents", "sync", "com.noa.orders.sync", "") // the name of a file is not the name of its job
	m.plist("/agents", "com.noa.off", "com.noa.off", "")
	m.plist("/agents", "album", "com.noa.photo album", "")
	m.plist("/agents", "com.apple.thing", "com.apple.thing", "")
	m.plist("/daemons", "com.noa.disk.watch", "com.noa.disk.watch", "<key>StandardOutPath</key><string>/logs/watch.log</string>")
	m.plist("/daemons", "sync", "com.noa.orders.sync", "") // the same label as a job of the user
	m.dirs[config.BuiltIn("").PendingDir("/home")] = []fs.DirEntry{fakeDir{name: "wait.sh"}}
	m.plist("/daemons", "com.noa.secret", "", "") // only root can read this file
	return m
}

func ownStatusOf(t *testing.T, cfg *config.Config) *HostStatus {
	t.Helper()
	snap, _ := CollectStatus(t.Context(), cfg, StatusOptions{Runner: noaMac(), Home: "/home", StateDir: "/state", UserAgentsDir: "/agents", RootDaemonDir: "/daemons", IncludeStages: true, CoreCount: 8, RunsPath: filepath.Join(t.TempDir(), "runs.json")})
	return snap
}

func TestJobsWithoutAScript(t *testing.T) {
	snap := ownStatusOf(t, config.BuiltIn("Studio mini"))
	if len(snap.Groups) != 1 || snap.Groups[0].Title != "Jobs" || !snap.NoSettings || snap.Host != "Studio mini" {
		t.Fatalf("groups: %+v", snap.Groups)
	}
	got := []string{}
	for _, r := range snap.Groups[0].Rows {
		got = append(got, strings.Join([]string{r.ID, r.State, r.LastExitText, r.LogPath}, " "))
		if r.CanKickstart {
			t.Errorf("%s can be started", r.ID)
		}
	}
	want := []string{
		"user:com.apple.thing waiting unloaded ", // an Apple name in the folder of the user hides nothing
		"user:com.noa.app.helper running never exited ",
		"user:com.noa.off waiting unloaded ",
		"user:com.noa.orders.sync ok 0 ",
		"root:com.noa.orders.sync failed 3 ",
		"user:com.noa.photo album failed 3 ", // one job, not cut at the blank
		"user:com.noa.photos.import failed 3 /logs/import.log",
		"user:com.noa.quiet waiting not read ",
		"root:com.noa.disk.watch failed 3 /logs/watch.log",
		"root:com.noa.secret waiting not read ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if snap.Status != "amber" || len(snap.PendingScripts) > 0 || len(snap.Errors) > 0 || slices.Contains(snap.NotSetUp, "jobs") || slices.Contains(snap.NotSetUp, "job_systems") {
		t.Errorf("status %s, errors %v, not set up %v", snap.Status, snap.Errors, snap.NotSetUp)
	}
}

// With a settings file and no script the jobs are read too, and a person may start one.
func TestSettingsWithoutAJobScript(t *testing.T) {
	cfg := testCfg(t)
	delete(cfg.HostTools.Run, "jobs")
	delete(cfg.HostTools.Run, "job_systems")
	snap := ownStatusOf(t, cfg)
	if len(snap.Groups) != 1 || len(snap.Groups[0].Rows) != 10 || !snap.Groups[0].Rows[0].CanKickstart || snap.NoSettings || len(snap.PendingScripts) != 1 {
		t.Errorf("%+v", snap.Groups)
	}
	if cfg = testCfg(t); len(cfg.NotSetUp("jobs", "job_systems")) > 0 || hasNoJobScripts(cfg) {
		t.Error("a host with its scripts must keep them")
	}
}

func TestDoctorWithoutSettingsNamesNothingMissing(t *testing.T) {
	rep, code, err := CollectDoctor(t.Context(), config.BuiltIn("Studio mini"), DoctorOptions{Runner: noaMac(), Home: "/home"})
	if err != nil || code != 0 || len(rep.Findings) != 1 || rep.Findings[0].Name != "internal-capacity" || !rep.NoSettings {
		t.Errorf("exit %d, %v: %+v", code, err, rep)
	}
}

// OpenSSH comes with macOS under a name that is not of Apple. Here the label is made up. A file of the person with the same label is a job of the person.
func TestAJobOfMacOSIsNoJobOfThePerson(t *testing.T) {
	m := noaMac()
	list := map[string][2]int{"com.noa.ssh-agent": {-1, 0}, "com.noa.other": {-1, 0}, "com.noa.quiet": {-1, 0}}
	m.plist("/System/Library/LaunchAgents", "com.noa.ssh-agent", "com.noa.ssh-agent", "")
	m.plist("/System/Library/LaunchAgents", "other", "com.noa.other", "")
	if got := OwnLabels(m, nil, nil, list); !slices.Equal(got, []string{"com.noa.quiet"}) {
		t.Error(got)
	}
	theirs := map[string]string{"com.noa.ssh-agent": "/agents/x.plist", "com.apple.photosync": "/agents/y.plist"}
	list["com.apple.photosync"] = [2]int{-1, 78}
	if mine, all := OwnLabels(m, theirs, nil, list), OwnLabels(m, nil, theirs, list); len(mine) != 3 || !slices.Equal(mine, all) {
		t.Error(mine, all)
	}
}

// A job inside an app has no file that we know, so launchd says what starts it.
func TestAJobWithoutAFileSaysWhatStartsIt(t *testing.T) {
	list, want := map[string][2]int{}, map[string]string{"com.noa.app.sleeper": "on_demand", "com.noa.app.clock": "scheduled", "com.noa.app.always": "always_on", "com.noa.orders.sync": "", "com.noa.quiet": ""}
	for label := range want {
		list[label] = [2]int{-1, 0}
	}
	for label, job := range ReadOwnJobs(t.Context(), noaMac(), list, OwnLabels(noaMac(), nil, nil, list)) {
		if job.StartMode != want[label] {
			t.Errorf("%s: %q, want %q", label, job.StartMode, want[label])
		}
	}
	const head, foot = "gui/501/com.noa.app = {\n\truns = 0\n\tlast exit code = (never exited)\n", "}\n"
	for text, want := range map[string]string{
		"": "on_demand", "\tproperties = inferred program\n": "on_demand", "\tproperties = keepalive | runatload\n": "always_on", "\trun interval = 3600 seconds\n": "scheduled",
		"\tevent triggers = {\n\t\tcom.noa.app.1 => {\n\t\t\tkeepalive = 0\n\t\t\tstream = com.apple.launchd.calendarinterval\n\t\t}\n\t}\n": "scheduled",
	} {
		f, ok := parseJobFacts(strings.NewReader(head + text + foot))
		if got := (jobRead{facts: f, ok: ok}).startMode(PlistMeta{}); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
