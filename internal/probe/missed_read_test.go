package probe

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// lateMac is a Mac where launchd answers about the job only after the time of the read is over.
type lateMac struct{ *testMac }

func (m lateMac) ReadJob(ctx context.Context, target string) (JobFacts, error) {
	if !strings.HasSuffix(target, "/"+testJob) {
		return m.testMac.ReadJob(ctx, target)
	}
	<-ctx.Done()
	return JobFacts{}, errNoJobAnswer
}

// One missed read of the counter must not fail a restarted job that the history saw without a loop a short time ago.
func TestARestartedJobWithAMissedRead(t *testing.T) {
	const line = testJob + ": last exit 255"
	cases := []struct {
		name    string
		runs    int              // of the read before, 0: there was none
		between func(m *testMac) // after it
		late    bool             // the read gets no answer in time, else it gets an error
		passes  bool
	}{
		{"fresh history", 2, func(m *testMac) { m.now = m.now.Add(29 * time.Minute) }, false, true},
		{"fresh history, the answer is late", 2, func(m *testMac) { m.now = m.now.Add(time.Minute) }, true, true},
		{"stale history", 2, func(m *testMac) { m.now = m.now.Add(30 * time.Minute) }, false, false},
		{"a loop in the history", 40, func(m *testMac) { m.now = m.now.Add(time.Minute) }, false, false},
		{"history from before a restart", 2, func(m *testMac) { m.restart(5 * time.Minute) }, false, false},
		{"the last look saw it not loaded", 2, func(m *testMac) {
			job := m.job
			m.now, m.job = m.now.Add(time.Minute), nil
			m.status()
			m.now, m.job = m.now.Add(time.Minute), job
		}, false, false},
		{"no history", 0, func(*testMac) {}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newTestMac(t, alwaysOn)
			base := m.cmds
			m.cmds = func(name string, args []string) CmdResult {
				if strings.Contains(strings.Join(args, " "), "jobs-check.sh") {
					return CmdResult{Stdout: "FAIL " + line + "\n", ExitCode: 1}
				}
				return base(name, args)
			}
			m.job = &JobFacts{Runs: c.runs, PID: 7, Exit: intPtr(255)}
			if c.runs > 0 {
				m.status()
			}
			c.between(m)
			var runner CmdRunner = m
			ctx := context.Background()
			if c.late {
				var cancel context.CancelFunc
				runner = lateMac{m}
				ctx, cancel = context.WithTimeout(ctx, 200*time.Millisecond)
				defer cancel()
			} else {
				m.silent = true
			}
			s, _ := CollectStatus(ctx, m.cfg, StatusOptions{Runner: runner, RepoRoot: "/repo", Home: "/home/user", IncludeStages: true, CoreCount: 14, Now: m.now, RunsPath: m.path})
			row := rowOf(s, "user:"+testJob)
			if row == nil || row.State != "running" || row.RunCount != nil {
				t.Fatalf("row=%+v", row)
			}
			if !slices.Contains(s.Errors, "the run counter of 1 jobs was not read") {
				t.Fatalf("errors=%v", s.Errors)
			}
			failed := slices.Contains(s.Checks.Failures, line)
			told := slices.Contains(s.Checks.Passes, testJob+" running, restarted after exit 255")
			if failed == c.passes || told != c.passes || (s.Status == "red") == c.passes {
				t.Fatalf("status=%s checks=%+v", s.Status, s.Checks)
			}
		})
	}
}
