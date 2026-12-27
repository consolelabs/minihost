package probe

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// listMac is a Mac where the test says what `launchctl list` and jobs-check answer.
func listMac(t *testing.T, plist, line string, list *CmdResult) *testMac {
	t.Helper()
	m := newTestMac(t, plist)
	base := m.cmds
	m.cmds = func(name string, args []string) CmdResult {
		all := name + " " + strings.Join(args, " ")
		switch {
		case strings.Contains(all, "jobs-check.sh"):
			return CmdResult{Stdout: "PASS solar answers\nFAIL " + line + "\n", ExitCode: 1}
		case list != nil && *list != (CmdResult{ExitCode: -1}) && strings.Contains(all, "launchctl list"):
			return *list
		}
		return base(name, args)
	}
	return m
}

var (
	goodList  = CmdResult{ExitCode: -1} // the list of testMac
	emptyList = CmdResult{}
	// it stopped before it got to the job
	failedList = CmdResult{Stdout: "PID\tStatus\tLabel\n5\t0\tcom.noa.example.other\n", ExitCode: 1}
	lateList   = CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}
)

// A `launchctl list` that was not read says nothing about a job that the last good read saw running.
func TestAListThatWasNotRead(t *testing.T) {
	exit, gone := testJob+": last exit 255", testJob+": not loaded"
	cases := []struct {
		name, plist, line string
		runs, pid         int // of the good read before, runs 0: there was none
		list              CmdResult
		after             func(m *testMac) // between the two reads
		held              bool
	}{
		{"empty list, last exit", alwaysOn, exit, 2, 7, emptyList, nil, true},
		{"empty list, not loaded", alwaysOn, gone, 2, 7, emptyList, nil, true},
		{"exit code, last exit", alwaysOn, exit, 2, 7, failedList, nil, true},
		{"exit code, not loaded", alwaysOn, gone, 2, 7, failedList, nil, true},
		{"no answer in time", alwaysOn, exit, 2, 7, lateList, nil, true},
		{"a job on a schedule that was running, not loaded", timed, gone, 2, 7, emptyList, nil, true},
		{"a job on a schedule that runs after a failed run", timed, exit, 2, 7, emptyList, nil, false},
		{"seen without a process", alwaysOn, exit, 2, 0, emptyList, nil, false},
		{"a loop in the history", alwaysOn, exit, 40, 7, emptyList, nil, false},
		{"stale history", alwaysOn, exit, 2, 7, emptyList, func(m *testMac) { m.now = m.now.Add(30 * time.Minute) }, false},
		{"history from before a restart", alwaysOn, gone, 2, 7, emptyList, func(m *testMac) { m.restart(5 * time.Minute) }, false},
		{"no history", alwaysOn, gone, 0, 0, emptyList, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list := goodList
			m := listMac(t, c.plist, c.line, &list)
			if c.runs > 0 {
				m.job = &JobFacts{Runs: c.runs, PID: c.pid, Exit: intPtr(255)}
				m.status()
			}
			m.now, list = m.now.Add(time.Minute), c.list
			if c.after != nil {
				c.after(m)
			}
			s := m.status()
			row := rowOf(s, "user:"+testJob)
			if row == nil || row.State != "waiting" || row.LastExitCode != nil || row.LastExitText != "unknown" {
				t.Fatalf("row=%+v", row)
			}
			want := "launchctl list probe failed"
			if c.held {
				want += ", not judged: " + c.line
			}
			if !slices.Equal(s.Errors, []string{want}) {
				t.Fatalf("errors=%q", s.Errors)
			}
			failures, status := []string{c.line}, "red"
			if c.held {
				failures, status = []string{}, "amber"
			}
			if !slices.Equal(s.Checks.Failures, failures) || !slices.Equal(s.Checks.Passes, []string{"solar answers"}) || s.Status != status {
				t.Fatalf("status=%s checks=%+v", s.Status, s.Checks)
			}
		})
	}
}

// Failed reads do not make the history younger, so what was held comes back after 30 minutes.
func TestAListThatStaysUnread(t *testing.T) {
	line, list := testJob+": not loaded", goodList
	m := listMac(t, alwaysOn, line, &list)
	m.job = &JobFacts{Runs: 2, PID: 7, Exit: intPtr(255)}
	m.status()
	list = emptyList
	for _, step := range []struct {
		after  time.Duration
		status string
	}{{time.Minute, "amber"}, {14 * time.Minute, "amber"}, {14 * time.Minute, "amber"}, {time.Minute, "red"}, {time.Hour, "red"}} {
		m.now = m.now.Add(step.after)
		if s := m.status(); s.Status != step.status {
			t.Fatalf("after %s more: status=%s checks=%+v errors=%q", step.after, s.Status, s.Checks, s.Errors)
		}
	}
}

// A list that was read and lacks one job says that this job is not loaded.
func TestAListThatLacksOneJob(t *testing.T) {
	for _, line := range []string{testJob + ": not loaded", testJob + ": last exit 255"} {
		m := listMac(t, alwaysOn, line, nil)
		m.job = &JobFacts{Runs: 2, PID: 7, Exit: intPtr(255)}
		m.status()
		m.now, m.job = m.now.Add(time.Minute), nil // the list still has the other job
		s := m.status()
		row := rowOf(s, "user:"+testJob)
		if row == nil || row.LastExitText != "unloaded" || s.Status != "red" || !slices.Equal(s.Checks.Failures, []string{line}) || len(s.Errors) != 0 {
			t.Fatalf("row=%+v status=%s checks=%+v errors=%q", row, s.Status, s.Checks, s.Errors)
		}
	}
}
