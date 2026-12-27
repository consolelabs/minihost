package probe

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func intPtr(v int) *int { return &v }

func TestPlistSchedulesAndNextRun(t *testing.T) {
	single := ReadPlistMeta([]byte(`<plist><dict><key>Label</key><string>a</string><key>StartInterval</key><integer>300</integer><key>StartCalendarInterval</key><dict><key>Hour</key><integer>3</integer><key>Minute</key><integer>30</integer><key>Weekday</key><integer>7</integer></dict></dict></plist>`))
	if single.StartInterval != 300 || len(single.StartCalendarIntervals) != 1 || *single.StartCalendarIntervals[0].Weekday != 7 {
		t.Fatalf("single plist parse failed: %+v", single)
	}
	arr := ReadPlistMeta([]byte(`<plist><dict><key>StartCalendarInterval</key><array><dict><key>Hour</key><integer>8</integer><key>Minute</key><integer>0</integer></dict><dict><key>Day</key><integer>1</integer><key>Hour</key><integer>9</integer><key>Minute</key><integer>15</integer></dict></array></dict></plist>`))
	now := time.Date(2026, 12, 22, 8, 30, 0, 0, time.UTC)
	if got, ok := nextCalendarRun(single.StartCalendarIntervals, now, time.UTC); !ok || got.Format(time.RFC3339) != "2026-12-27T03:30:00Z" {
		t.Fatalf("sunday calendar next=%v ok=%v", got, ok)
	}
	if got, ok := nextCalendarRun(arr.StartCalendarIntervals, now, time.UTC); !ok || len(arr.StartCalendarIntervals) != 2 || got.Format(time.RFC3339) != "2026-12-23T08:00:00Z" {
		t.Fatalf("multi calendar next=%v ok=%v", got, ok)
	}
	if got, ok := nextIntervalRun(300, now.Add(-2*time.Minute), now); !ok || got.Format(time.RFC3339) != "2026-12-22T08:33:00Z" {
		t.Fatalf("fresh interval next=%v ok=%v", got, ok)
	}
	if _, ok := nextIntervalRun(300, now.Add(-5*time.Minute), now); ok {
		t.Fatal("past or due interval must not report next_run")
	}
	dayOrWD := ReadPlistMeta([]byte(`<plist><dict><key>StartCalendarInterval</key><dict><key>Day</key><integer>25</integer><key>Weekday</key><integer>3</integer><key>Hour</key><integer>9</integer><key>Minute</key><integer>0</integer></dict></dict></plist>`))
	// 2026-12-22 is Tuesday; Wednesday Dec 23 fires before Day 25 (cron OR rule).
	if got, ok := nextCalendarRun(dayOrWD.StartCalendarIntervals, now, time.UTC); !ok || got.Format(time.RFC3339) != "2026-12-23T09:00:00Z" {
		t.Fatalf("day+weekday OR next=%v ok=%v", got, ok)
	}
}

func TestHistoryParsingDedupeAndHash(t *testing.T) {
	if got := opaqueLaunchdJobID("plants-check"); got != "job-86696997-0a6d6a8a-00d5f287" {
		t.Fatalf("hash=%s want job-86696997-0a6d6a8a-00d5f287", got)
	}
	now, f, home := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), newFake(), "/home/user"
	hash := opaqueLaunchdJobID("plants-check")
	f.files[filepath.Join(home, ".local/state/homelab-runs/2026-12.jsonl")] = []byte(`{"engine":"orca","job":"` + hash + `","ts_start":"2026-12-21T00:00:00Z","status":"ok"}` + "\n" + `{"engine":"launchd","job":"` + hash + `","ts_start":"2026-12-21T00:30:00Z","wall_ms":7000,"status":"fail"}` + "\n")
	hl := loadHomelabRunsHistory(f, home, now, map[string]string{hash: "com.noa.house.notes/plants-check"})
	if recs := hl["com.noa.house.notes/plants-check"]; len(recs) != 1 || recs[0].ExitCode != nil || recs[0].Status != "failed" {
		t.Fatalf("homelab history: %+v", hl)
	}
	rl := parseRunnerLogHistory([]byte("[2026-12-22 07:33:56] house-notes: plants-check: start\n[2026-12-22 07:34:02] house-notes: plants-check: done (rc=2)\n"), time.UTC)
	if len(rl["plants-check"]) != 1 || *rl["plants-check"][0].DurationSec != 6 || *rl["plants-check"][0].ExitCode != 2 || rl["plants-check"][0].Status != "failed" {
		t.Fatalf("runner log history: %+v", rl)
	}
	merged := mergeRunHistory([]JobRunRecord{
		{Start: "2026-12-20T01:00:00Z", ExitCode: intPtr(0), Source: "homelab-runs"},
		{Start: "2026-12-20T02:00:00Z", ExitCode: intPtr(0), Source: "homelab-runs"},
		{Start: "2026-12-20T03:00:00Z", ExitCode: intPtr(0), Source: "homelab-runs"},
		{Start: "2026-12-20T04:00:00Z", ExitCode: intPtr(0), Source: "homelab-runs"},
		{Start: "2026-12-20T05:00:00Z", Status: "failed", Source: "homelab-runs"},
		{Start: "2026-12-20T06:00:00Z", Status: "failed", DurationSec: intPtr(6), Source: "mini-jobs"},
		{Start: "2026-12-20T06:00:06Z", ExitCode: intPtr(2), DurationSec: intPtr(5), Source: "runner-log"},
	}, maxRunsPerJob)
	if len(merged) != 5 || merged[4].Source != "mini-jobs" || merged[4].Status != "failed" {
		t.Fatalf("merged=%+v", merged)
	}
}

func TestCollectStatusPopulatesStageHistoryAndReadOnly(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := healthyRunner(t, repo, home)
	start := time.Date(2026, 12, 22, 0, 33, 56, 0, time.UTC).In(time.Local)
	end := start.Add(6 * time.Second)
	f.files[filepath.Join(home, "Library/LaunchAgents/com.noa.house.notes.plist")] = []byte(`<plist><dict><key>StartInterval</key><integer>300</integer><key>StandardErrorPath</key><string>/home/user/Library/Logs/house-notes/launchd.log</string></dict></plist>`)
	f.files["/home/user/Library/Logs/house-notes/launchd.log"] = []byte("[" + start.Format("2006-01-02 15:04:05") + "] house-notes: plants-check: start\n[" + end.Format("2006-01-02 15:04:05") + "] house-notes: plants-check: done (rc=0)\n")
	base := f.cmds
	f.cmds = func(name string, args []string) CmdResult {
		if name == "/bin/bash" && len(args) > 1 && args[1] == "--json" {
			return CmdResult{Stdout: `[{"name":"plants-check","runner":"com.noa.house.notes","rc":0,"last_run":"` + start.Format("2006-01-02T15:04:05-0700") + `","dur_sec":6,"next_due":"2026-12-23T00:30:00Z"}]`}
		}
		return base(name, args)
	}
	snap, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, IncludeStages: true, CoreCount: 14, Now: end.Add(time.Minute)})
	var stageRow, parentRow *JobRow
	for _, g := range snap.Groups {
		for i := range g.Rows {
			if g.Rows[i].ID == "stage:com.noa.house.notes/plants-check" {
				stageRow = &g.Rows[i]
			}
			if g.Rows[i].ID == "user:com.noa.house.notes" {
				parentRow = &g.Rows[i]
			}
		}
	}
	if stageRow == nil || len(stageRow.LastRuns) != 1 || stageRow.LastRuns[0].Source != "mini-jobs" || stageRow.LastRuns[0].Status != "ok" || stageRow.NextRun == "" || stageRow.LastDurationSec == nil || *stageRow.LastDurationSec != 6 {
		t.Fatalf("stageRow=%+v", stageRow)
	}
	if parentRow == nil || parentRow.NextRun != "" {
		t.Fatalf("unanchored StartInterval parent must omit next_run: %+v", parentRow)
	}
	if parentRow.StartMode != "scheduled" {
		t.Fatalf("StartInterval parent start_mode=%q", parentRow.StartMode)
	}
	f.checkReadOnly(t)
}

func TestStartModeComesFromThePlist(t *testing.T) {
	for body, want := range map[string]string{
		`<key>StartInterval</key><integer>300</integer><key>RunAtLoad</key><true/>`:        "scheduled",
		`<key>StartCalendarInterval</key><dict><key>Hour</key><integer>3</integer></dict>`: "scheduled",
		`<key>KeepAlive</key><true/>`:                                                                                     "always_on",
		`<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>`:                                              "always_on",
		`<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict><key>StartInterval</key><integer>60</integer>`: "scheduled",
		`<key>KeepAlive</key><false/><key>RunAtLoad</key><true/>`:                                                         "on_demand",
		`<key>EnvironmentVariables</key><dict><key>KeepAlive</key><string>1</string></dict><key>RunAtLoad</key><false/>`:  "on_demand",
	} {
		if got := ReadPlistMeta([]byte("<plist><dict><key>Label</key><string>a</string>" + body + "</dict></plist>")).StartMode(); got != want {
			t.Errorf("%s: start_mode=%q, want %q", body, got, want)
		}
	}
	if got := ReadPlistMeta(nil).StartMode(); got != "" {
		t.Errorf("unreadable plist: start_mode=%q", got)
	}
}

func TestAStepListThatWasNotReadIsAnError(t *testing.T) {
	for why, answer := range map[string]CmdResult{
		"a full disk":           {ExitCode: 28, Stderr: "mini-jobs: No space left on device\n"},
		"a tab in a name":       {Stdout: "[{\"name\":\"photo\tcheck\",\"runner\":\"com.noa.files\"}]"},
		"no answer at all":      {},
		"half of a good answer": {Stdout: `[{"name":"photo-check","runner":"com.noa.files"},`},
	} {
		f := healthyRunner(t, "/repo", "/home/user")
		base := f.cmds
		f.cmds = func(name string, args []string) CmdResult {
			if len(args) > 1 && args[1] == "--json" {
				return answer
			}
			return base(name, args)
		}
		snap, code := CollectStatus(context.Background(), testCfg(t), StatusOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", IncludeStages: true, CoreCount: 14})
		if code != 1 || !slices.Contains(snap.Errors, "mini-jobs --json failed") {
			t.Errorf("%s: code=%d errors=%q", why, code, snap.Errors)
		}
	}
}
