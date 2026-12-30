package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
)

const (
	testJob  = "com.noa.house.notes"
	bootOne  = "11111111-1111-1111-1111-111111111111"
	bootTwo  = "22222222-2222-2222-2222-222222222222"
	alwaysOn = `<key>KeepAlive</key><true/>`
	timed    = `<key>StartInterval</key><integer>300</integer>`
)

// testMac is a Mac with one user job. The test moves its clock, its counter and its starts.
type testMac struct {
	*fakeRunner
	t      *testing.T
	cfg    *config.Config
	path   string
	now    time.Time
	bootID string
	bootAt time.Time
	job    *JobFacts // nil: launchd does not have it
	silent bool      // launchd does not answer about the job
}

func (m *testMac) ReadJob(_ context.Context, target string) (JobFacts, error) {
	switch {
	case !strings.HasSuffix(target, "/"+testJob):
		return JobFacts{Runs: 1, PID: 7}, nil
	case m.silent:
		return JobFacts{}, errNoJobAnswer
	case m.job == nil:
		return JobFacts{}, errJobNotLoaded
	}
	return *m.job, nil
}

func newTestMac(t *testing.T, plist string) *testMac {
	t.Helper()
	boot := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	m := &testMac{t: t, cfg: testCfg(t), path: filepath.Join(t.TempDir(), "minihost", "runs.json"), now: boot.Add(time.Hour), bootID: bootOne, bootAt: boot, job: &JobFacts{}}
	m.fakeRunner = healthyRunner(t, "/repo", "/home/user")
	m.setPlist(plist)
	base := m.cmds
	m.cmds = func(name string, args []string) CmdResult {
		line := name + " " + strings.Join(args, " ")
		switch {
		case strings.Contains(line, "sysctl"):
			return CmdResult{Stdout: fmt.Sprintf("vm.loadavg: { 4.20 3.80 3.50 }\nkern.boottime: { sec = %d, usec = 0 } Sun\nkern.bootsessionuuid: %s\n", m.bootAt.Unix(), m.bootID)}
		case strings.Contains(line, "launchctl list"):
			out := "PID\tStatus\tLabel\n5\t0\tcom.noa.example.other\n"
			if m.job != nil {
				pid, code := "-", 0
				if m.job.PID > 0 {
					pid = fmt.Sprint(m.job.PID)
				}
				if m.job.Exit != nil {
					code = *m.job.Exit
				}
				out += fmt.Sprintf("%s\t%d\t%s\n", pid, code, testJob)
			}
			return CmdResult{Stdout: out}
		}
		return base(name, args)
	}
	return m
}

func (m *testMac) setPlist(body string) {
	m.files[filepath.Join("/home/user/Library/LaunchAgents", testJob+".plist")] = []byte("<plist><dict><key>Label</key><string>" + testJob + "</string>" + body + "</dict></plist>")
}

func (m *testMac) status() *HostStatus {
	snap, _ := CollectStatus(context.Background(), m.cfg, StatusOptions{Runner: m, RepoRoot: "/repo", Home: "/home/user", IncludeStages: true, CoreCount: 14, Now: m.now, RunsPath: m.path})
	return snap
}

func rowOf(s *HostStatus, id string) *JobRow {
	for _, g := range s.Groups {
		for i := range g.Rows {
			if g.Rows[i].ID == id {
				return &g.Rows[i]
			}
		}
	}
	return nil
}

// after moves the clock, sets the answer of launchd and reads.
func (m *testMac) after(d time.Duration, runs, pid int, exit *int) *JobRow {
	m.t.Helper()
	m.now, m.job = m.now.Add(d), &JobFacts{Runs: runs, PID: pid, Exit: exit}
	return m.row()
}

func (m *testMac) row() *JobRow {
	m.t.Helper()
	r := rowOf(m.status(), "user:"+testJob)
	if r == nil {
		m.t.Fatal("no row for the job")
	}
	return r
}

func (m *testMac) restart(d time.Duration) {
	m.now = m.now.Add(d)
	m.bootID, m.bootAt = bootTwo, m.now.Add(-time.Minute)
}

func days(r *JobRow) string {
	out := []string{}
	for _, d := range r.DayRuns {
		code := ""
		if d.ExitCode != nil {
			code = fmt.Sprint(*d.ExitCode)
		}
		out = append(out, fmt.Sprintf("%dx%s%s", d.Runs, d.Status, code))
	}
	return strings.Join(out, " ")
}

func TestJobFactsKeepNumbersOnly(t *testing.T) {
	const head = "gui/501/com.noa.example.sync = {\n\tactive count = 1\n\tstate = running\n\targuments = {\n\t\t/bin/sh\n\t\truns = 98\n\t}\n\n\tenvironment = {\n\t\tAPI_KEY => FAKE_SECRET_DO_NOT_LEAK\nruns = 97\n\truns = 96\n\tpid = 95\n\t\truns = 99\n\t}\n\n"
	cases := []struct {
		name, body string
		want       string
		ok         bool
	}{
		{"never ran", "\truns = 0\n\tlast exit code = (never exited)\n}\n", "0 0 nil", true},
		{"in progress", "\truns = 3\n\tpid = 41\n\tlast exit code = 1\n\tspawn type = daemon (3)\n}\n", "3 41 1", true},
		{"exit with a word", "\truns = 1\n\tlast exit code = 78: EX_CONFIG\n}\n", "1 0 78", true},
		{"ended by a signal", "\truns = 2\n\tlast terminating signal = Terminated: 15\n}\n", "2 0 -15", true},
		{"killed by the system", "\truns = 2\n\tlast exit reason = FAKE_SECRET_DO_NOT_LEAK\n}\n", "2 0 -9", true},
		{"a line that is too long", "\tcomment = " + strings.Repeat("x", 200<<10) + "\n\truns = 4\n}\n", "4 0 nil", true},
		{"only a counter inside a block", "}\n", "0 0 nil", false},
	}
	for _, c := range cases {
		f, ok := parseJobFacts(strings.NewReader(head + c.body))
		exit := "nil"
		if f.Exit != nil {
			exit = fmt.Sprint(*f.Exit)
		}
		if got := fmt.Sprintf("%d %d %s", f.Runs, f.PID, exit); got != c.want || ok != c.ok {
			t.Errorf("%s: %s ok=%v, want %s ok=%v", c.name, got, ok, c.want, c.ok)
		}
	}
	for _, verb := range []string{"print", "dumpstate"} {
		if res := (&OSRunner{}).Run(context.Background(), "/bin/launchctl", verb, "system"); res.Err == nil || res.Stdout != "" {
			t.Errorf("launchctl %s ran through Run", verb)
		}
	}
}

// The day of runs forgets a good run after a day, and last_result with the next failure. last_good keeps it.
func TestTheLastGoodTimeOutlivesTheDay(t *testing.T) {
	m := newTestMac(t, timed)
	if r := m.after(0, 1, 0, intPtr(1)); r.LastGood != nil {
		t.Fatalf("it never worked: %v", r.LastGood)
	}
	r := m.after(24*time.Hour, 2, 0, intPtr(0))
	good := m.now
	r = m.after(24*time.Hour, 3, 0, intPtr(1))
	for range 30 {
		r = m.after(time.Hour, 3, 0, intPtr(1))
	}
	if r.State != "failed" || strings.Contains(days(r), "ok") || r.LastGood == nil || !r.LastGood.Equal(good) {
		t.Fatalf("%s %v, want %v", days(r), r.LastGood, good)
	}
	m.restart(time.Hour)
	if r = m.after(0, 1, 0, intPtr(1)); r.LastGood == nil || !r.LastGood.Equal(good) {
		t.Fatalf("a restart of the Mac took it away: %v", r.LastGood)
	}
}

func TestAnAlwaysOnJobThatRunsIsGood(t *testing.T) {
	const always = "<key>KeepAlive</key><true/>"
	m := newTestMac(t, always)
	m.after(0, 1, 0, intPtr(1))
	if r := m.after(5*time.Minute, 2, 41, intPtr(1)); r.LastGood != nil {
		t.Fatalf("it only just started: %v", r.LastGood)
	}
	if r := m.after(10*time.Minute, 2, 41, intPtr(1)); r.LastGood != nil {
		t.Fatalf("10 minutes are not enough: %v", r.LastGood)
	}
	for range 40 {
		m.after(30*time.Minute, 2, 41, intPtr(1))
	}
	good := m.now
	if r := m.after(30*time.Minute, 2, 0, intPtr(1)); r.State != "failed" || r.LastGood == nil || !r.LastGood.Equal(good) {
		t.Fatalf("%s %v, want %v", days(r), r.LastGood, good)
	}
	// A crash loop runs again and again, and never for long.
	m = newTestMac(t, always)
	for i := range 40 {
		if r := m.after(2*time.Minute, i+1, 41, intPtr(1)); r.LastGood != nil {
			t.Fatalf("a crash loop is not good: %v", r.LastGood)
		}
	}
	// A long run of a job with a schedule did not end yet.
	m = newTestMac(t, timed)
	m.after(0, 1, 41, nil)
	if r := m.after(3*time.Hour, 1, 41, nil); r.LastGood != nil {
		t.Fatalf("nobody knows how it ends: %v", r.LastGood)
	}
}

// covers: R9 R10 R11
func TestFailedJobIsNotHealthyAfterARestart(t *testing.T) {
	m := newTestMac(t, timed)
	r := m.after(0, 1, 0, intPtr(1))
	failedAt, firstBoot := m.now, r.BootTime
	if r.State != "failed" || *r.RunCount != 1 || r.LastResult == nil || r.LastResult.BeforeRestart || firstBoot != "2026-12-20T01:00:00Z" {
		t.Fatalf("before the restart: %+v %+v", r, r.LastResult)
	}
	m.restart(time.Hour)
	r = m.after(0, 0, 0, intPtr(0)) // launchctl list says 0
	if r.State != "scheduled" || r.LastExitCode != nil || *r.RunCount != 0 || r.BootTime == firstBoot {
		t.Fatalf("after the restart: %+v", r)
	}
	if l := r.LastResult; l == nil || !l.BeforeRestart || l.Status != "failed" || l.ExitCode != 1 || !l.SeenAt.Equal(failedAt) {
		t.Fatalf("the last result is gone: %+v", l)
	}
	if r = m.after(time.Minute, 1, 0, intPtr(0)); r.State != "ok" || r.LastResult.BeforeRestart || r.LastResult.Status != "ok" {
		t.Fatalf("after its first run: %+v %+v", r, r.LastResult)
	}
	// launchd could not start it: no run, and no waiting job.
	if r = m.after(time.Minute, 0, 0, intPtr(78)); r.State != "failed" {
		t.Fatalf("a job that cannot start: %+v", r)
	}
}

// covers: R14 R15
func TestCrashLoop(t *testing.T) {
	type look struct {
		after time.Duration
		runs  int
		loop  bool
	}
	cases := []struct {
		name, plist string
		looks       []look
	}{
		{"starts all the time", alwaysOn, []look{{0, 1, false}, {time.Minute, 6, true}, {time.Minute, 11, true}}},
		{"a few between each two reads", alwaysOn, []look{{0, 1, false}, {time.Minute, 3, false}, {time.Minute, 5, false}, {time.Minute, 7, true}}},
		{"one planned restart", alwaysOn, []look{{0, 1, false}, {time.Minute, 2, false}, {time.Hour, 2, false}}},
		{"an update loads it again", alwaysOn, []look{{0, 4, false}, {time.Minute, 1, false}, {time.Minute, 2, false}}},
		{"loops after it is loaded again", alwaysOn, []look{{0, 40, true}, {time.Minute, 1, false}, {time.Minute, 7, true}}},
		{"many runs on the first look", alwaysOn, []look{{0, 300, true}}},
		{"one restart a day, on the first look", alwaysOn, []look{{71 * time.Hour, 4, false}}},
		{"reads far apart, a few runs", alwaysOn, []look{{0, 1, false}, {8 * time.Hour, 7, false}}},
		{"reads far apart, many runs", alwaysOn, []look{{0, 1, false}, {8 * time.Hour, 400, true}}},
		{"it stops", alwaysOn, []look{{0, 1, false}, {5 * time.Minute, 30, true}, {14 * time.Minute, 30, true}, {time.Minute, 30, false}}},
		{"15 quiet minutes end it", alwaysOn, []look{{0, 1, false}, {5 * time.Minute, 30, true}, {4 * time.Minute, 31, true}, {4 * time.Minute, 31, true}, {4 * time.Minute, 31, true}, {4 * time.Minute, 31, true}, {4 * time.Minute, 31, false}}},
		{"one restart after it ended", alwaysOn, []look{{0, 1, false}, {5 * time.Minute, 30, true}, {16 * time.Minute, 30, false}, {time.Minute, 31, false}, {time.Minute, 36, true}}},
		{"the first start counts", alwaysOn, []look{{0, 0, false}, {time.Minute, 4, false}, {time.Minute, 5, true}}},
		{"the first start after a new load counts", alwaysOn, []look{{0, 9, false}, {time.Minute, 4, false}, {time.Minute, 5, true}}},
		{"a job on a timer", timed, []look{{0, 1, false}, {time.Minute, 60, false}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newTestMac(t, c.plist)
			for i, l := range c.looks {
				m.now, m.job = m.now.Add(l.after), &JobFacts{Runs: l.runs, PID: 100 + l.runs, Exit: intPtr(1)}
				if l.runs == 0 {
					m.job = &JobFacts{}
				}
				s := m.status()
				r := rowOf(s, "user:"+testJob)
				if got := r.Failure == "crash_loop" && r.State == "failed" && s.Status == "amber"; got != l.loop {
					t.Fatalf("read %d: loop=%v, want %v (state=%s failure=%q host=%s)", i, got, l.loop, r.State, r.Failure, s.Status)
				}
				if !l.loop && l.runs > 0 && r.State != "running" {
					t.Fatalf("read %d: state=%s", i, r.State)
				}
			}
		})
	}
}

func TestDayRunsOfAWholeJob(t *testing.T) {
	m := newTestMac(t, timed)
	steps := []struct {
		after     time.Duration
		runs, pid int
		exit      *int
		want      string
	}{
		{0, 1, 0, intPtr(1), "1xfailed1"},
		{time.Hour, 2, 0, intPtr(1), "1xfailed1 1xfailed1"}, // the same exit code twice is two runs
		{time.Hour, 3, 9, intPtr(1), "1xfailed1 1xfailed1 1xrunning"},
		{time.Hour, 3, 0, intPtr(0), "1xfailed1 1xfailed1 1xok0"},
		{time.Hour, 6, 0, intPtr(2), "1xfailed1 1xfailed1 1xok0 2xunknown 1xfailed2"},
		{time.Hour, 8, 9, intPtr(0), "1xfailed1 1xfailed1 1xok0 2xunknown 1xfailed2 1xok0 1xrunning"},
		{time.Hour, 8, 9, intPtr(0), "1xfailed1 1xfailed1 1xok0 2xunknown 1xfailed2 1xok0 1xrunning"},
		{24 * time.Hour, 8, 9, intPtr(0), "1xrunning"}, // a day later only the run in progress is left
		{time.Hour, 8, 0, intPtr(4), "1xfailed4"},
	}
	for i, s := range steps {
		if r := m.after(s.after, s.runs, s.pid, s.exit); days(r) != s.want {
			t.Fatalf("read %d: %q, want %q", i, days(r), s.want)
		}
	}
	m.restart(time.Hour)
	r := m.after(0, 2, 0, intPtr(0))
	if days(r) != "1xfailed4 1xunknown 1xok0" || !r.DayRuns[1].From.Equal(m.bootAt) || !r.DayRuns[1].To.Equal(m.now) {
		t.Fatalf("after a restart: %s %+v", days(r), r.DayRuns)
	}
}

func TestDayRunsHaveACap(t *testing.T) {
	m := newTestMac(t, timed)
	var r *JobRow
	for i := range 40 { // one good run every minute
		r = m.after(time.Minute, i+1, 0, intPtr(0))
	}
	total := 0
	for _, d := range r.DayRuns {
		total += d.Runs
	}
	if total != 40 || len(r.DayRuns) > 4 {
		t.Fatalf("%d runs in %d entries", total, len(r.DayRuns))
	}
	many, full := []DayRun{}, runsFile{Schema: runsSchema, Jobs: map[string]*storedJob{}}
	for i := range 3 * maxDayRuns {
		at := m.now.Add(time.Duration(i-3*maxDayRuns) * time.Minute)
		many = append(many, DayRun{From: at, To: at, Runs: 1, Status: "failed", ExitCode: intPtr(i)})
	}
	if got, cut := tidyDay(many, m.now, maxDayRuns); cut || len(got) != maxDayRuns || *got[maxDayRuns-1].ExitCode != 3*maxDayRuns-1 {
		t.Fatalf("%d entries, the newest has to stay", len(got))
	}
	for i := range 100 {
		full.Jobs[fmt.Sprint("user:com.noa.example.", i)] = &storedJob{SeenAt: m.now, Day: many}
	}
	if err := saveRuns(m.path, full, m.now); err != nil {
		t.Fatal(err)
	}
	back, err := loadRuns(m.path, m.now, "")
	if fi, _ := os.Stat(m.path); err != nil || fi.Size() > maxRunsFile || len(back.Jobs) != 100 || len(back.Jobs["user:com.noa.example.0"].Day) == 0 {
		t.Fatalf("size=%d jobs=%d err=%v", fi.Size(), len(back.Jobs), err)
	}
	if late, _ := loadRuns(m.path, m.now.Add(forgetAfter+time.Hour), bootOne); len(late.Jobs) != 0 {
		t.Fatalf("%d old jobs are still there", len(late.Jobs))
	}
}

func TestDayRunsOfAStep(t *testing.T) {
	m := newTestMac(t, timed)
	base, last := m.cmds, ""
	m.cmds = func(name string, args []string) CmdResult {
		if len(args) > 1 && args[1] == "--json" {
			return CmdResult{Stdout: `[{"name":"plants-check","runner":"com.noa.house.notes","rc":0,"last_run":"` + last + `","dur_sec":6}]`}
		}
		return base(name, args)
	}
	var r *JobRow
	for range 7 { // mini-jobs knows the newest run only
		last = m.now.Format(time.RFC3339)
		m.now = m.now.Add(time.Hour)
		m.status()
		r = rowOf(m.status(), "stage:"+testJob+"/plants-check")
	}
	if len(r.DayRuns) != 7 || !r.DayRuns[0].From.Equal(r.DayRuns[0].To) || r.DayRuns[0].Status != "ok" || len(r.LastRuns) != 1 || r.RunCount != nil {
		t.Fatalf("%s %+v", days(r), r)
	}
}

func TestStepRunsCloseTogetherKeepTheirCount(t *testing.T) {
	m := newTestMac(t, timed)
	base, last, rc := m.cmds, "", 0
	m.cmds = func(name string, args []string) CmdResult {
		if len(args) > 1 && args[1] == "--json" {
			return CmdResult{Stdout: fmt.Sprintf(`[{"name":"plants-check","runner":"com.noa.house.notes","rc":%d,"last_run":%q,"dur_sec":6}]`, rc, last)}
		}
		return base(name, args)
	}
	for i := range 3 { // 02:00, 02:05 and 02:10 are in one quarter of an hour
		last = m.now.Add(time.Duration(i) * 5 * time.Minute).Format(time.RFC3339)
		m.status()
	}
	m.now = m.now.Add(20 * time.Minute)
	for range 2 { // a second read changes nothing
		r := rowOf(m.status(), "stage:"+testJob+"/plants-check")
		if days(r) != "3xok0" || r.DayRuns[0].To.Sub(r.DayRuns[0].From) != 10*time.Minute {
			t.Fatalf("%s %+v", days(r), r.DayRuns)
		}
	}
	// Another source knows the run in the middle too: it is still one run.
	m.files[filepath.Join("/home/user/.local/state/homelab-runs", "2026-12.jsonl")] = []byte(`{"engine":"launchd","job":"` + opaqueLaunchdJobID("plants-check") + `","ts_start":"2026-12-20T02:05:00Z","wall_ms":6000,"status":"ok"}` + "\n")
	last, rc = m.now.Format(time.RFC3339), 2
	if r := rowOf(m.status(), "stage:"+testJob+"/plants-check"); days(r) != "3xok0 1xfailed2" {
		t.Fatalf("with a second source: %s", days(r))
	}
}

func TestNewExitWithTheSameCounter(t *testing.T) {
	m := newTestMac(t, timed)
	m.after(0, 1, 0, intPtr(0))
	r := m.after(time.Minute, 1, 0, intPtr(78))
	if r.State != "failed" || r.LastResult.ExitCode != 78 || r.LastResult.Status != "failed" || !r.LastResult.SeenAt.Equal(m.now) || days(r) != "1xok0 1xfailed78" {
		t.Fatalf("%s %+v", days(r), r.LastResult)
	}
	seen := m.now
	if r = m.after(time.Minute, 1, 0, intPtr(78)); !r.LastResult.SeenAt.Equal(seen) || days(r) != "1xok0 1xfailed78" {
		t.Fatalf("the same exit again is nothing new: %s %+v", days(r), r.LastResult)
	}
	// launchd could not start it after a restart: the counter is 0, and this is no result from before.
	m.restart(time.Hour)
	if r = m.after(0, 0, 0, intPtr(78)); r.State != "failed" || r.LastResult.BeforeRestart || !r.LastResult.SeenAt.Equal(m.now) {
		t.Fatalf("%+v %+v", r, r.LastResult)
	}
}

func TestStoreAndAnswerStayFarBelowTheLimit(t *testing.T) {
	const fleetLimit = 1 << 20 // miniStatusMax of the fleet package
	m := newTestMac(t, timed)
	boot := bootInfo{bootOne, m.bootAt, m.bootAt}
	now := m.bootAt.Add(48 * time.Hour)
	rf := runsFile{Schema: runsSchema, Jobs: map[string]*storedJob{}}
	group, looks := SystemGroup{ID: "example"}, jobLooks{rows: map[string]jobLook{}}
	for i := range 100 {
		id, j := fmt.Sprintf("user:com.noa.example.with.a.long.name.%d", i), &storedJob{SeenAt: now, Boot: bootOne}
		if i%2 == 0 {
			for k := range maxDayRuns {
				at := now.Add(time.Duration(k-maxDayRuns) * 7 * time.Minute)
				j.Day = append(j.Day, DayRun{From: at, To: at, End: &at, Runs: 1, Status: "failed", ExitCode: intPtr(k)})
			}
			looks.rows[id] = jobLook{read: jobRead{facts: JobFacts{Runs: 1}, at: now, ok: true}}
		} else {
			id = "stage:" + id
			for k := range maxStepRuns {
				j.Steps = append(j.Steps, stepRun{now.Add(time.Duration(k-maxStepRuns) * 288 * time.Second).Unix(), intPtr(12), intPtr(k)})
			}
			var recs []JobRunRecord // the other sources know them all, whatever the store had to drop
			for _, run := range j.Steps {
				recs = append(recs, run.record())
			}
			looks.rows[id] = jobLook{stage: true, recs: recs}
		}
		rf.Jobs[id] = j
		group.Rows = append(group.Rows, JobRow{ID: id, Name: id})
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := saveRuns(m.path, rf, now); err != nil {
		t.Fatal(err)
	}
	groups := []SystemGroup{group}
	applyRuns(context.Background(), m.path, boot, groups, looks, now, func(e string) { t.Error(e) })
	answer, _ := json.MarshalIndent(HostStatus{Groups: groups}, "", "  ") // as the CLI prints it
	fi, _ := os.Stat(m.path)
	entries := 0
	for _, r := range groups[0].Rows {
		entries += len(r.DayRuns)
	}
	if len(answer) > fleetLimit/2 || fi.Size() > fleetLimit/4 || entries < maxAnswer/4 {
		t.Fatalf("answer %d bytes with %d entries, store %d bytes", len(answer), entries, fi.Size())
	}
	t.Logf("answer %d bytes with %d entries, store %d bytes", len(answer), entries, fi.Size())
}

func TestTwoReadersAtOnce(t *testing.T) {
	m := newTestMac(t, timed)
	m.after(0, 1, 0, intPtr(0))
	m.now, m.job = m.now.Add(time.Hour), &JobFacts{Runs: 2, PID: 0, Exit: intPtr(1)}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s := m.status(); len(s.Errors) != 0 || days(rowOf(s, "user:"+testJob)) != "1xok0 1xfailed1" {
				t.Errorf("errors=%v days=%s", s.Errors, days(rowOf(s, "user:"+testJob)))
			}
		}()
	}
	wg.Wait()
	entries, _ := os.ReadDir(filepath.Dir(m.path))
	if fi, err := os.Stat(m.path); err != nil || fi.Mode() != fs.FileMode(0o600) || len(entries) != 2 {
		t.Fatalf("mode=%v err=%v, %d files", fi.Mode(), err, len(entries))
	}
	// A reader that looked earlier and saves later changes nothing, and does not see a job that was loaded again.
	j := storedJob{}
	sightAt := func(d time.Duration) sight { return sight{m.bootAt.Add(d), bootInfo{bootOne, m.bootAt, m.bootAt}} }
	j.observe(sightAt(60*time.Minute), JobFacts{Runs: 5, Exit: intPtr(0)})
	j.observe(sightAt(62*time.Minute), JobFacts{Runs: 6, Exit: intPtr(1)})
	before, _ := json.Marshal(j)
	j.observe(sightAt(61*time.Minute), JobFacts{Runs: 5, Exit: intPtr(0)})
	j.gone(sightAt(61 * time.Minute))
	if after, _ := json.Marshal(j); string(after) != string(before) {
		t.Fatalf("a late reader changed the history:\n%s\n%s", before, after)
	}
	// Another process holds the lock for good: the answer comes, and says that nothing was saved.
	unlock, err := lockRuns(context.Background(), m.path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if s := m.status(); len(s.Errors) != 1 || !strings.Contains(s.Errors[0], "locking the run history") || rowOf(s, "user:"+testJob).State != "failed" {
		t.Fatalf("errors=%v", s.Errors)
	}
}

func TestClockMovesBack(t *testing.T) {
	m := newTestMac(t, alwaysOn)
	m.after(0, 1, 9, nil)
	m.after(time.Hour, 2, 9, intPtr(1))
	m.now, m.bootAt = m.now.Add(-50*time.Minute), m.bootAt.Add(-50*time.Minute) // launchd's boot time moves with the clock
	r := m.after(time.Minute, 3, 9, intPtr(1))
	if days(r) != "2xfailed1 1xrunning" || r.State != "running" || *r.RunCount != 3 {
		t.Fatalf("state=%s days=%s", r.State, days(r))
	}
	for _, d := range r.DayRuns {
		if d.From.After(d.To) || d.last().After(m.now) || (d.End != nil && d.End.Before(d.To)) {
			t.Fatalf("a run in the future: %+v", d)
		}
	}
	if r = m.after(2*time.Minute, 9, 9, intPtr(1)); r.Failure != "crash_loop" {
		t.Fatalf("a crash loop after the clock moved is not seen: %+v", r)
	}
	// 6 restarts in an hour are no crash loop, and stay none when the clock then moves back over most of that hour.
	slow := newTestMac(t, alwaysOn)
	slow.after(0, 1, 9, nil)
	if r := slow.after(62*time.Minute, 7, 9, intPtr(1)); r.State != "running" {
		t.Fatalf("6 restarts in an hour: %s", r.State)
	}
	slow.now, slow.bootAt = slow.now.Add(-time.Hour), slow.bootAt.Add(-time.Hour)
	for range 3 {
		if r := slow.after(time.Minute, 7, 9, intPtr(1)); r.State != "running" || r.Failure != "" {
			t.Fatalf("the clock made a crash loop: state=%s failure=%s", r.State, r.Failure)
		}
	}
	// A look with a wrong time in the file does not stop the history.
	far := storedJob{Boot: bootOne, Up: (90 * time.Hour).Milliseconds(), Runs: 3, SeenAt: m.now}
	far.observe(sight{m.bootAt.Add(time.Hour), bootInfo{bootOne, m.bootAt, m.bootAt}}, JobFacts{Runs: 4, Exit: intPtr(0)})
	if far.Runs != 4 || far.Up != time.Hour.Milliseconds() {
		t.Fatalf("%+v", far)
	}
	// The clock jumps 40 days ahead: the counter and the last result of this start of the Mac stay.
	ahead := newTestMac(t, alwaysOn)
	ahead.after(0, 3, 9, intPtr(1))
	seen := ahead.now
	ahead.now, ahead.bootAt = ahead.now.Add(40*24*time.Hour), ahead.bootAt.Add(40*24*time.Hour)
	if r := ahead.after(time.Minute, 3, 9, intPtr(1)); r.LastResult == nil || !r.LastResult.SeenAt.Equal(seen) || days(r) != "1xrunning" {
		t.Fatalf("the jump made the job new: %s %+v", days(r), r.LastResult)
	}
	// A small correction is no new start of the Mac.
	boot := r.BootTime
	m.bootAt = m.bootAt.Add(3 * time.Second)
	if r = m.after(time.Minute, 9, 9, intPtr(1)); r.BootTime != boot {
		t.Fatalf("boot time went from %s to %s", boot, r.BootTime)
	}
}

// covers: R13
func TestJobIsRemovedAndComesBack(t *testing.T) {
	m := newTestMac(t, alwaysOn)
	m.after(0, 2, 9, intPtr(3))
	list, dir := m.dirs["/home/user/Library/LaunchAgents"], "/home/user/Library/LaunchAgents"
	m.now, m.job, m.dirs[dir] = m.now.Add(time.Hour), nil, []fs.DirEntry{fakeDir{"com.noa.example.other.plist"}}
	if s := m.status(); rowOf(s, "user:"+testJob) != nil || len(s.Errors) != 0 {
		t.Fatalf("a removed job has a row, or an error: %v", s.Errors)
	}
	m.dirs[dir] = list
	r := m.after(time.Hour, 3, 9, nil) // more runs than before, all of them new
	if days(r) != "1xfailed3 3xunknown 1xrunning" && days(r) != "1xfailed3 1xunknown 2xunknown 1xrunning" {
		t.Fatalf("days=%s", days(r))
	}
	if r.LastResult == nil || r.LastResult.ExitCode != 3 || r.LastResult.BeforeRestart || r.State != "running" {
		t.Fatalf("%+v %+v", r, r.LastResult)
	}
	// The plist is there and launchd does not have the job.
	m.now, m.job = m.now.Add(time.Minute), nil
	if r = m.row(); r.State != "waiting" || r.LastExitText != "unloaded" || r.RunCount != nil {
		t.Fatalf("%+v", r)
	}
}

func TestDamagedRunHistory(t *testing.T) {
	for name, body := range map[string]string{
		"empty": "", "cut off": `{"schema_version":1,"jobs":{"user:com.noa.hou`, "no object": `[1]`, "other schema": `{"schema_version":9,"jobs":{}}`,
		"no jobs": `{"schema_version":1}`, "too large": `{"schema_version":1,"jobs":{},"x":"` + strings.Repeat("x", 2*maxRunsFile) + `"}`,
	} {
		m := newTestMac(t, timed)
		if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		m.job = &JobFacts{Runs: 1, PID: 0, Exit: intPtr(0)}
		s := m.status()
		if r := rowOf(s, "user:"+testJob); r == nil || r.State != "ok" || len(s.Errors) != 1 || !strings.Contains(s.Errors[0], "starts again") {
			t.Errorf("%s: errors=%v row=%+v", name, s.Errors, r)
		}
		if s = m.status(); len(s.Errors) != 0 {
			t.Errorf("%s: the next read still says %v", name, s.Errors)
		}
	}
	m := newTestMac(t, timed)
	_ = os.MkdirAll(filepath.Dir(m.path), 0o700)
	_ = os.WriteFile(m.path, []byte(`{"schema_version":1,"jobs":{"user:`+testJob+`":null,"user:b":{"runs":-4}}}`), 0o600)
	if r := m.after(0, 1, 0, intPtr(0)); r.State != "ok" || days(r) != "1xok0" {
		t.Fatalf("null job: %+v", r)
	}
}

func TestNegativeTimeInTheHistoryIsRefused(t *testing.T) {
	// Taken as true, a sample from before the start of the Mac makes the limit so high that no loop is seen.
	for name, entry := range map[string]string{
		"up":     `"up_ms":-9000000000,"moved_ms":0,"samples":[{"up_ms":0,"runs":1}]`,
		"moved":  `"up_ms":0,"moved_ms":-9000000000,"samples":[{"up_ms":0,"runs":1}]`,
		"sample": `"up_ms":0,"moved_ms":0,"samples":[{"up_ms":-9000000000,"runs":1}]`,
	} {
		m := newTestMac(t, alwaysOn)
		_ = os.MkdirAll(filepath.Dir(m.path), 0o700)
		body := fmt.Sprintf(`{"schema_version":1,"jobs":{"user:%s":{"seen_at":%q,"boot":%q,"runs":1,%s}}}`, testJob, m.now.Format(time.RFC3339), bootOne, entry)
		_ = os.WriteFile(m.path, []byte(body), 0o600)
		if got, err := loadRuns(m.path, m.now, bootOne); err != nil || len(got.Jobs) != 0 {
			t.Errorf("%s: a negative time was taken, err=%v", name, err)
		}
		if r := m.after(0, 30, 9, intPtr(1)); r.Failure != "crash_loop" {
			t.Errorf("%s: the crash loop is hidden: %s", name, r.State)
		}
	}
	early := sight{time.Unix(100, 0), bootInfo{bootOne, time.Unix(200, 0), time.Unix(100, 0)}}
	if early.up() != 0 {
		t.Errorf("up=%d for a clock before the start of the Mac", early.up())
	}
}

func TestOnlyAJobThatWasDueIsMissed(t *testing.T) {
	daily := func(at time.Time) string {
		at = at.In(time.Local)
		return fmt.Sprintf("<key>StartCalendarInterval</key><dict><key>Hour</key><integer>%d</integer><key>Minute</key><integer>%d</integer></dict>", at.Hour(), at.Minute())
	}
	boot := newTestMac(t, timed).bootAt
	for name, c := range map[string]struct {
		plist string
		runs  int
		want  string
	}{
		"on demand":             {"", 0, ""},
		"always on":             {alwaysOn, 0, ""},
		"due later today":       {daily(boot.Add(3 * time.Hour)), 0, ""},
		"due a moment ago":      {daily(boot.Add(55 * time.Minute)), 0, ""},
		"due and did not run":   {daily(boot.Add(30 * time.Minute)), 0, boot.Add(30 * time.Minute).Format(time.RFC3339)},
		"due and ran":           {daily(boot.Add(30 * time.Minute)), 1, ""},
		"interval, did not run": {timed, 0, boot.Add(5 * time.Minute).Format(time.RFC3339)},
	} {
		m := newTestMac(t, c.plist)
		if r := m.after(0, c.runs, 0, intPtr(0)); r.MissedRun != c.want {
			t.Errorf("%s: missed %q, want %q", name, r.MissedRun, c.want)
		}
	}
	// Loaded after the time it was due: a new load starts the counter again, and nothing was missed.
	row := JobRow{StartMode: "scheduled", RunCount: new(int), schedule: PlistMeta{StartInterval: 300}, plistAt: boot.Add(58 * time.Minute)}
	if got := row.missed(bootInfo{At: boot}, nil, boot.Add(time.Hour)); got != "" {
		t.Errorf("a job that was just loaded: missed %q", got)
	}
}

// A new load starts the counter again with no restart of the Mac and with the same plist.
func TestAJobThatWasLoadedAgainIsNotMissed(t *testing.T) {
	hourly := `<key>StartInterval</key><integer>3600</integer>`
	missed := func(r *JobRow, want time.Time, what string) {
		t.Helper()
		text := ""
		if !want.IsZero() {
			text = want.UTC().Format(time.RFC3339)
		}
		if r.MissedRun != text {
			t.Errorf("%s: missed %q, want %q", what, r.MissedRun, text)
		}
	}
	m := newTestMac(t, hourly)
	missed(m.after(5*time.Minute, 1, 0, intPtr(0)), time.Time{}, "it ran")
	missed(m.after(time.Hour, 0, 0, nil), time.Time{}, "loaded again after its run")
	loaded := m.now
	missed(m.after(65*time.Minute, 0, 0, nil), time.Time{}, "due a moment ago")
	missed(m.after(10*time.Minute, 0, 0, nil), loaded.Add(time.Hour), "due after the load and did not run")

	m = newTestMac(t, hourly)
	m.job = nil
	m.row() // not loaded yet, long after the start of the Mac
	missed(m.after(30*time.Minute, 0, 0, nil), time.Time{}, "loaded late")
	loaded = m.now
	missed(m.after(75*time.Minute, 0, 0, nil), loaded.Add(time.Hour), "loaded late, then due")

	// A history of an older CLI has the run and not the time of the load.
	row := JobRow{StartMode: "scheduled", RunCount: new(int), schedule: PlistMeta{StartInterval: 3600}}
	boot := bootInfo{ID: bootOne, At: m.bootAt}
	for name, j := range map[string]*storedJob{
		"a result": {Last: &JobResult{SeenAt: m.bootAt.Add(time.Hour)}, LastBoot: bootOne},
		"a run":    {Day: []DayRun{{From: m.bootAt, To: m.bootAt.Add(time.Hour), Runs: 1, Status: "unknown"}}},
	} {
		if got := row.missed(boot, j, m.now); got != "" {
			t.Errorf("%s of this start and no time of the load: missed %q", name, got)
		}
	}
	old := &storedJob{Last: &JobResult{SeenAt: m.bootAt.Add(-time.Hour)}, LastBoot: bootTwo}
	if got := row.missed(boot, old, m.now); got == "" {
		t.Error("a result from before the restart hides a missed run")
	}
}

func TestTheTimesOfTheRestOfTheDay(t *testing.T) {
	hour := func(h int) string {
		return fmt.Sprintf("<dict><key>Hour</key><integer>%d</integer><key>Minute</key><integer>0</integer></dict>", h)
	}
	three := "<key>StartCalendarInterval</key><array>" + hour(6) + hour(12) + hour(18) + "</array>"
	m := newTestMac(t, three)
	day := func(h int) time.Time { return time.Date(2026, 12, 20, h, 0, 0, 0, time.Local) }
	sum := func(due []DueRuns) (n int) {
		for _, d := range due {
			n += d.Runs
		}
		return n
	}
	m.now = day(12)
	if got := m.row().LaterToday; len(got) != 1 || !got[0].At.Equal(day(18)) || got[0].Runs != 1 {
		t.Errorf("at 12:00: %v", got)
	}
	m.now = day(3)
	if r := m.row(); len(r.LaterToday) != 3 || r.LaterToday[0].At.Format(time.RFC3339) != r.NextRun || r.IntervalSec != 0 {
		t.Errorf("at 03:00: %v, next %s", r.LaterToday, r.NextRun)
	}
	if got := m.row().DailyAt; len(got) != 3 || !slices.IsSorted(got) {
		t.Errorf("three times on every day: %v", got)
	}
	m.now = day(19)
	if got := m.row().LaterToday; got != nil {
		t.Errorf("tomorrow is not today: %v", got)
	}
	m.setPlist("<key>StartCalendarInterval</key><dict><key>Weekday</key><integer>1</integer><key>Hour</key><integer>7</integer><key>Minute</key><integer>34</integer></dict>")
	if got := m.row().DailyAt; got != nil {
		t.Errorf("a day of the week is not every day: %v", got)
	}
	m.now = day(0)
	m.setPlist("<key>StartCalendarInterval</key><dict/>")
	if got := m.row().LaterToday; len(got) != 144 || sum(got) != 24*60-1 {
		t.Errorf("each minute from 00:00: %d entries, %d runs", len(got), sum(got))
	}
	m.setPlist(timed)
	if r := m.row(); r.IntervalSec != 300 || r.LaterToday != nil {
		t.Errorf("an interval: %d %v", r.IntervalSec, r.LaterToday)
	}
	for name, off := range map[string]func(){
		"disabled":   func() { m.setPlist("<key>Disabled</key><true/>" + timed + three) },
		"not loaded": func() { m.setPlist(timed + three); m.job = nil },
	} {
		m.job = &JobFacts{}
		off()
		if r := m.row(); r.IntervalSec != 0 || r.LaterToday != nil || r.DailyAt != nil {
			t.Errorf("%s: %d %v", name, r.IntervalSec, r.LaterToday)
		}
	}
}

// The ten minutes are those of the clock on the wall, also where that clock is 45 minutes off.
func TestTheTenMinutesFollowTheLocalClock(t *testing.T) {
	defer func(l *time.Location) { time.Local = l }(time.Local)
	time.Local = time.FixedZone("Chatham", (12*60+45)*60)
	m := newTestMac(t, "<key>StartCalendarInterval</key><dict/>")
	m.now = time.Date(2026, 12, 20, 23, 45, 0, 0, time.Local)
	if got := m.row().LaterToday; len(got) != 2 || got[0].Runs != 4 || got[1].Runs != 10 {
		t.Errorf("each minute from 23:45: %v", got)
	}
}

func TestARootJobIsPlannedOnlyWhenItIsLoaded(t *testing.T) {
	m := newTestMac(t, timed)
	m.dirs["/home/user/Library/LaunchAgents"] = nil
	m.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{fakeDir{testJob + ".plist"}}
	m.files[filepath.Join("/Library/LaunchDaemons", testJob+".plist")] = []byte("<plist><dict><key>Label</key><string>" + testJob + "</string>" + timed + "</dict></plist>")
	for name, c := range map[string]struct {
		job    *JobFacts
		silent bool
		want   int
	}{"loaded": {&JobFacts{Runs: 1, Exit: intPtr(0)}, false, 300}, "not loaded": {nil, false, 0}, "not read": {&JobFacts{}, true, 0}} {
		m.job, m.silent = c.job, c.silent
		r := rowOf(m.status(), "root:"+testJob)
		if r == nil {
			t.Fatal("no row for the root job")
		}
		if r.IntervalSec != c.want {
			t.Errorf("%s: interval %d, want %d", name, r.IntervalSec, c.want)
		}
	}
}

func TestRunsOfTwoDaysStayApart(t *testing.T) {
	midnight := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	at := func(d time.Duration) time.Time { return midnight.Add(d) }
	run := func(from, to time.Duration) DayRun {
		end := at(to)
		return DayRun{From: at(from), To: at(to), End: &end, Runs: 1, Status: "failed", ExitCode: intPtr(1)}
	}
	got, _ := tidyDay([]DayRun{run(-2*time.Hour, time.Minute), run(time.Minute, 2*time.Minute), run(2*time.Minute, 3*time.Minute)}, at(time.Hour), maxDayRuns)
	if len(got) != 2 || got[0].Runs != 1 || got[1].Runs != 2 || !got[1].From.Equal(at(time.Minute)) {
		t.Errorf("a failure of today is hidden in one of yesterday: %+v", got)
	}
}

func TestCounterThatWasNotRead(t *testing.T) {
	m := newTestMac(t, timed)
	m.job, m.silent = &JobFacts{Runs: 0, PID: 0, Exit: intPtr(0)}, true
	s := m.status()
	if r := rowOf(s, "user:"+testJob); r.State != "waiting" || r.LastExitCode != nil || r.RunCount != nil || len(s.Errors) != 1 {
		t.Fatalf("a 0 without a counter is no good result: %+v errors=%v", r, s.Errors)
	}
	for runs, want := range []string{"scheduled", "ok"} { // an earlier read of this start of the Mac knows it
		m.silent = false
		m.after(time.Minute, runs, 0, intPtr(0))
		m.silent = true
		if r := m.row(); r.State != want {
			t.Fatalf("after a read with %d runs: %s, want %s", runs, r.State, want)
		}
	}
	m.job.Exit = intPtr(1)
	if r := m.row(); r.State != "failed" {
		t.Fatalf("a failure needs no counter: %s", r.State)
	}
}

func TestStatusJSONOnlyGrows(t *testing.T) {
	m := newTestMac(t, alwaysOn)
	m.job = &JobFacts{Runs: 300, PID: 9, Exit: intPtr(1)}
	raw, _ := json.Marshal(m.status())
	var old struct { // what a reader from before these fields decodes
		SchemaVersion int `json:"schema_version"`
		Groups        []struct {
			Rows []struct {
				ID, State    string
				Running      bool
				LastExitCode *int   `json:"last_exit_code"`
				LastExitText string `json:"last_exit_text"`
			}
		}
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.SchemaVersion != 1 {
		t.Fatalf("schema=%d err=%v", old.SchemaVersion, err)
	}
	for _, g := range old.Groups {
		for _, r := range g.Rows {
			if !strings.Contains(" running failed ok scheduled waiting ", " "+r.State+" ") {
				t.Errorf("%s has the state %q, which an old reader does not know", r.ID, r.State)
			}
			if r.ID == "user:"+testJob && (r.State != "failed" || !r.Running || r.LastExitText != "1") {
				t.Errorf("an old reader does not see the crash loop: %+v", r)
			}
		}
	}
	if b, _ := os.ReadFile(m.path); strings.Contains(string(b), "/Users/") || strings.Contains(string(b), "/home/") {
		t.Error("the run history holds a path")
	}
}
