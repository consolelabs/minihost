package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

const todaySteps = 17

// todayMac is a Mac whose job runs steps and writes one log, read at now.
func todayMac(t *testing.T, now time.Time, log string) *testMac {
	t.Helper()
	m := newTestMac(t, timed+`<key>StandardErrorPath</key><string>/home/user/Library/Logs/house-notes/launchd.log</string>`)
	m.now, m.bootAt = now, now.Add(-72*time.Hour)
	m.files["/home/user/Library/Logs/house-notes/launchd.log"] = []byte(log)
	list, stages := "House notes\n  job "+testJob+" x\n", []string{}
	for i := range todaySteps {
		list += fmt.Sprintf("  stage %s/step%02d x\n", testJob, i)
		stages = append(stages, fmt.Sprintf(`{"name":"step%02d","runner":"%s","rc":0}`, i, testJob))
	}
	base := m.cmds
	m.cmds = func(name string, args []string) CmdResult {
		switch line := strings.Join(args, " "); {
		case strings.HasSuffix(line, "job-systems list"):
			return CmdResult{Stdout: list}
		case strings.HasSuffix(line, "mini-jobs --json"):
			return CmdResult{Stdout: "[" + strings.Join(stages, ",") + "]"}
		}
		return base(name, args)
	}
	return m
}

// stepLog has a run of every step each five minutes from from to to. The run of step 0 at failAt ends with 1.
func stepLog(from, to, failAt time.Time) string {
	var b strings.Builder
	for at := from; !at.After(to); at = at.Add(5 * time.Minute) {
		for i := range todaySteps {
			rc := 0
			if i == 0 && at.Equal(failAt) {
				rc = 1
			}
			for _, what := range []string{"start", fmt.Sprintf("done (rc=%d)", rc)} {
				fmt.Fprintf(&b, "[%s] house-notes: step%02d: %s\n", at.Format("2006-01-02 15:04:05"), i, what)
			}
		}
	}
	return b.String()
}

func stageRows(t *testing.T, s *HostStatus) []JobRow {
	t.Helper()
	out := []JobRow{}
	for _, g := range s.Groups {
		for _, r := range g.Rows {
			if r.IsStage {
				out = append(out, r)
			}
		}
	}
	if len(out) != todaySteps {
		t.Fatalf("%d step rows", len(out))
	}
	return out
}

func TestTodayIsWholeAtMidnight(t *testing.T) {
	now := time.Date(2026, 12, 22, 23, 59, 0, 0, time.Local)
	midnight := localDay(now)
	m := todayMac(t, now, stepLog(midnight.Add(-24*time.Hour), now, midnight.Add(5*time.Minute)))
	s := m.status()
	entries := 0
	for i, r := range stageRows(t, s) {
		today, failed := 0, 0
		for _, d := range r.DayRuns {
			if localDay(d.From) != localDay(d.To) {
				t.Fatalf("%s: joined across midnight: %+v", r.ID, d)
			}
			if !d.To.Before(midnight) {
				today += d.Runs
				if d.Status == "failed" {
					failed += d.Runs
				}
			}
		}
		entries += len(r.DayRuns)
		if today != 288 || r.DayRunsCut || (i == 0) != (failed == 1) {
			t.Fatalf("%s: %d runs of today, %d failed, cut=%v", r.ID, today, failed, r.DayRunsCut)
		}
	}
	answer, _ := json.MarshalIndent(s, "", "  ")
	if entries > maxAnswer || len(answer) > 1<<19 {
		t.Fatalf("%d entries, %d bytes", entries, len(answer))
	}
	t.Logf("%d entries, %d bytes", entries, len(answer))
}

// A log that the reader cannot read back to midnight must not give an exact number that is too low.
func TestTheAnswerSaysWhenTheLogWasCut(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	early := stepLog(localDay(now).Add(-time.Hour), localDay(now).Add(time.Hour), time.Time{})
	late := stepLog(now.Add(-time.Hour), now, time.Time{})
	noise := strings.Repeat("noise of a step, not a start or an end\n", maxRunnerLogTailBytes/39)
	for name, c := range map[string]struct {
		log string
		cut bool
	}{
		"all of today":                    {early + noise[:1<<20] + late, false},
		"more than the reader takes":      {early + noise + late, true},
		"a short log that began at 11:00": {late, false},
	} {
		t.Run(name, func(t *testing.T) {
			for _, r := range stageRows(t, todayMac(t, now, c.log).status()) {
				if r.DayRunsCut != c.cut {
					t.Fatalf("%s: cut=%v", r.ID, r.DayRunsCut)
				}
			}
		})
	}
}

// An entry that began yesterday and ended today stays apart from those of today, however hard they are joined.
func TestAnEntryOverMidnightStaysAlone(t *testing.T) {
	midnight := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	run := func(from, to time.Duration) DayRun {
		return DayRun{From: midnight.Add(from), To: midnight.Add(to), Runs: 1, Status: "failed", ExitCode: intPtr(1)}
	}
	day := []DayRun{run(-10*time.Minute, time.Minute), run(time.Hour, time.Hour), run(2*time.Hour, 2*time.Hour), run(3*time.Hour, 3*time.Hour)}
	out, cut := tidyDay(day, midnight.Add(6*time.Hour), 1)
	if cut || len(out) != 2 || out[0].Runs != 1 || out[1].Runs != 3 || out[1].From.Before(midnight) {
		t.Fatalf("cut=%v %+v", cut, out)
	}
}

// Runs of two days never become one entry, and yesterday goes before anything of today is joined or dropped.
func TestJoiningStopsAtMidnight(t *testing.T) {
	midnight := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	now := midnight.Add(6 * time.Hour)
	day := []DayRun{}
	for at := midnight.Add(-2 * time.Hour); at.Before(now); at = at.Add(5 * time.Minute) {
		day = append(day, DayRun{From: at, To: at, Runs: 1, Status: "ok", ExitCode: intPtr(0)})
	}
	for _, limit := range []int{40, 8, 1} {
		out, cut := tidyDay(day, now, limit)
		today := 0
		for _, d := range out {
			if localDay(d.From) != localDay(d.To) {
				t.Fatalf("limit %d: joined across midnight: %+v", limit, d)
			}
			if !d.To.Before(midnight) {
				today += d.Runs
			}
		}
		if today != 72 || cut || len(out) > limit {
			t.Fatalf("limit %d: %d runs of today in %d entries, cut=%v", limit, today, len(out), cut)
		}
	}
}

func TestAFailureOfTodayIsNeverDropped(t *testing.T) {
	midnight := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	now := midnight.Add(6 * time.Hour)
	at := func(d time.Duration) time.Time { return midnight.Add(d) }
	day := []DayRun{
		{From: at(time.Hour), To: at(time.Hour), Runs: 1, Status: "failed", ExitCode: intPtr(1)},
		{From: at(2 * time.Hour), To: at(2 * time.Hour), Runs: 1, Status: "failed", ExitCode: intPtr(2)},
		{From: at(3 * time.Hour), To: at(3 * time.Hour), Runs: 1, Status: "ok", ExitCode: intPtr(0)},
	}
	if out, cut := tidyDay(day, now, 1); !cut || len(out) != 1 || out[0].Status != "failed" || out[0].Runs != 2 || *out[0].ExitCode != 2 {
		t.Fatalf("cut=%v %+v", cut, out)
	}
	steps := []stepRun{{at(time.Hour).Unix(), nil, intPtr(1)}, {at(2 * time.Hour).Unix(), nil, intPtr(0)}, {at(3 * time.Hour).Unix(), nil, intPtr(0)}}
	if out, cut := tidySteps(steps, now, 0); !cut || len(out) != 1 || *out[0].Exit != 1 {
		t.Fatalf("cut=%v %+v", cut, out)
	}
}

// The file drops runs of today only when nothing else helps, and the row says so.
func TestTheAnswerSaysWhenTheFileWasCut(t *testing.T) {
	m := newTestMac(t, timed)
	m.status()
	now := m.now
	rf, err := loadRuns(m.path, now, bootOne)
	if err != nil {
		t.Fatal(err)
	}
	j := rf.Jobs["user:"+testJob]
	for i := range maxStepRuns + 1 {
		j.Steps = append(j.Steps, stepRun{Start: now.Add(time.Duration(i-maxStepRuns) * time.Second).Unix()})
	}
	if err := saveRuns(m.path, rf, now); err != nil {
		t.Fatal(err)
	}
	if r := m.row(); !r.DayRunsCut {
		t.Fatalf("no word about the cut: %+v", r)
	}
	groups := []SystemGroup{{Rows: []JobRow{{ID: "user:" + testJob}}}}
	looks := jobLooks{rows: map[string]jobLook{"user:" + testJob: {read: jobRead{at: now.Add(24 * time.Hour), ok: true}}}}
	applyRuns(context.Background(), m.path, bootInfo{bootOne, m.bootAt, now}, groups, looks, now.Add(24*time.Hour), func(e string) { t.Error(e) })
	if groups[0].Rows[0].DayRunsCut {
		t.Fatal("the cut of yesterday is still told")
	}
}

// A joined entry can end after the one behind it. The newest of them still says when and how they ended.
func TestJoinedEntriesKeepTheNewestEnd(t *testing.T) {
	midnight := time.Date(2026, 12, 22, 0, 0, 0, 0, time.Local)
	run := func(minute int, status string, exit int) DayRun {
		at := midnight.Add(time.Duration(minute) * time.Minute)
		return DayRun{From: at, To: at, Runs: 1, Status: status, ExitCode: intPtr(exit)}
	}
	cases := []struct {
		name string
		day  []DayRun
		cut  bool
		want DayRun
	}{
		{"three failures, exit 1, 2, 1", []DayRun{run(1, "failed", 1), run(5, "failed", 2), run(10, "failed", 1)}, false, DayRun{Runs: 3, Status: "failed"}},
		{"good, unknown, good", []DayRun{run(1, "ok", 0), run(5, "unknown", 0), run(10, "ok", 0)}, true, DayRun{Runs: 2, Status: "ok"}},
	}
	for _, c := range cases {
		out, cut := tidyDay(c.day, midnight.Add(time.Hour), 1)
		newest := c.day[2]
		if cut != c.cut || len(out) != 1 || out[0].Runs != c.want.Runs || out[0].Status != c.want.Status ||
			!out[0].From.Equal(c.day[0].From) || !out[0].To.Equal(newest.To) || *out[0].ExitCode != *newest.ExitCode {
			t.Errorf("%s: cut=%v %+v", c.name, cut, out)
		}
	}
}

// A step list holds 1440 runs. A full one that begins today may have lost a run, so the row says it.
func TestTheAnswerSaysWhenAStepHasTooManyRuns(t *testing.T) {
	now := time.Date(2026, 12, 22, 18, 0, 0, 0, time.Local)
	log := func(from time.Time, runs int) string {
		var b strings.Builder
		for i := range runs {
			at := from.Add(time.Duration(i) * 30 * time.Second).Format("2006-01-02 15:04:05")
			fmt.Fprintf(&b, "[%s] house-notes: step00: start\n[%s] house-notes: step00: done (rc=0)\n", at, at)
		}
		return b.String()
	}
	for name, c := range map[string]struct {
		log string
		cut bool
	}{
		"one below full":                     {log(localDay(now), maxStageDayRuns-1), false},
		"full":                               {log(localDay(now), maxStageDayRuns), true},
		"above full":                         {log(localDay(now), maxStageDayRuns+1), true},
		"full, and it begins the day before": {log(localDay(now).Add(-time.Hour), maxStageDayRuns+1), false},
	} {
		t.Run(name, func(t *testing.T) {
			if r := stageRows(t, todayMac(t, now, c.log).status())[0]; r.DayRunsCut != c.cut {
				t.Fatalf("cut=%v, %d entries", r.DayRunsCut, len(r.DayRuns))
			}
		})
	}
}

// What the file had to drop is still in a log that has all of today.
func TestACutOfTheFileAndTheLogOfAStep(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	for name, c := range map[string]struct {
		log string
		cut bool
	}{
		"the log has all of today": {stepLog(localDay(now).Add(-time.Hour), now, time.Time{}), false},
		"the log began today":      {stepLog(now.Add(-time.Hour), now, time.Time{}), true},
		"no log":                   {"", true},
	} {
		t.Run(name, func(t *testing.T) {
			m := todayMac(t, now, c.log)
			m.status()
			rf, err := loadRuns(m.path, now, bootOne)
			if err != nil {
				t.Fatal(err)
			}
			rf.Jobs["stage:"+testJob+"/step00"].Cut = now
			if err := saveRuns(m.path, rf, now); err != nil {
				t.Fatal(err)
			}
			if r := stageRows(t, m.status())[0]; r.DayRunsCut != c.cut {
				t.Fatalf("cut=%v", r.DayRunsCut)
			}
		})
	}
}

// Above the limit of the whole answer a row can lose runs, and then it says so.
func TestTheAnswerSaysWhenItsOwnLimitCut(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	at := func(hour int) string {
		return localDay(now).Add(time.Duration(hour) * time.Hour).UTC().Format(time.RFC3339)
	}
	recs := []JobRunRecord{{Start: at(1), Status: "ok", ExitCode: intPtr(0)}, {Start: at(2), Status: "failed", ExitCode: intPtr(1)}}
	for _, c := range []struct {
		rows int
		cut  bool
	}{{maxAnswer / 2, false}, {maxAnswer/2 + 1, true}} {
		group, looks := SystemGroup{}, jobLooks{rows: map[string]jobLook{}}
		for i := range c.rows {
			id := fmt.Sprint("stage:x/", i)
			group.Rows = append(group.Rows, JobRow{ID: id})
			looks.rows[id] = jobLook{stage: true, recs: slices.Clone(recs)}
		}
		applyRuns(context.Background(), "", bootInfo{}, []SystemGroup{group}, looks, now, func(e string) { t.Error(e) })
		for _, r := range group.Rows {
			if r.DayRunsCut != c.cut {
				t.Fatalf("%d rows: cut=%v %+v", c.rows, r.DayRunsCut, r.DayRuns)
			}
		}
	}
}

// After the clock went back, a cut that lies ahead counts as one of now, and ends with today.
func TestACutAfterTheClockWentBack(t *testing.T) {
	m := newTestMac(t, timed)
	m.status()
	rf, err := loadRuns(m.path, m.now, bootOne)
	if err != nil {
		t.Fatal(err)
	}
	rf.Jobs["user:"+testJob].Cut = m.now.Add(48 * time.Hour)
	if err := saveRuns(m.path, rf, m.now); err != nil {
		t.Fatal(err)
	}
	if r := m.row(); !r.DayRunsCut {
		t.Fatalf("today: %+v", r)
	}
	m.now = m.now.Add(24 * time.Hour)
	if r := m.row(); r.DayRunsCut {
		t.Fatalf("a day later: %+v", r)
	}
}

func TestTheStartOfADayOf25HoursIsInTheAnswer(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = local })
	now := time.Date(2026, 11, 1, 23, 59, 0, 0, zone) // the clocks went back at 02:00
	midnight := localDay(now)
	for _, r := range stageRows(t, todayMac(t, now, stepLog(midnight.Add(-24*time.Hour), now, time.Time{})).status()) {
		today := 0
		for _, d := range r.DayRuns {
			if !d.To.Before(midnight) {
				today += d.Runs
			}
		}
		// 24 hours of five-minute stamps: the log has no zone, so the hour that comes twice counts once.
		if today != 288 || r.DayRunsCut {
			t.Fatalf("%s: %d runs of today, cut=%v", r.ID, today, r.DayRunsCut)
		}
	}
}

func TestRunnerLogTailWithoutALocation(t *testing.T) {
	f := newFake()
	f.files["/log"] = []byte("[2026-12-22 01:00:00] house-notes: step00: start\n")
	if _, first, capped := runnerLogTail(f, "/log", time.Time{}, nil); capped || !first.Equal(time.Date(2026, 12, 22, 1, 0, 0, 0, time.Local)) {
		t.Fatalf("first=%v capped=%v", first, capped)
	}
}
