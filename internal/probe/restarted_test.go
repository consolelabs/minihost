package probe

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// jobs-check sees only the last exit. Only a job that is always on, runs now and is not in a crash loop may pass.
func TestLastExitOfARestartedJob(t *testing.T) {
	const line = testJob + ": last exit 255"
	cases := []struct {
		name, plist string
		runs, pid   int
		passes      bool
	}{
		{"always on, runs again", alwaysOn, 2, 7, true},
		{"always on, crash loop", alwaysOn, 40, 7, false},
		{"always on, does not run", alwaysOn, 2, 0, false},
		{"on a schedule, the last run failed", timed, 2, 0, false},
		{"on a schedule, runs after a failed run", timed, 2, 7, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newTestMac(t, c.plist)
			base := m.cmds
			m.cmds = func(name string, args []string) CmdResult {
				if strings.Contains(strings.Join(args, " "), "jobs-check.sh") {
					return CmdResult{Stdout: "PASS solar answers\nFAIL " + line + "\n", ExitCode: 1}
				}
				return base(name, args)
			}
			m.job = &JobFacts{Runs: c.runs, PID: c.pid, Exit: intPtr(255)}
			s := m.status()
			failed := slices.Contains(s.Checks.Failures, line)
			told := slices.Contains(s.Checks.Passes, testJob+" running, restarted after exit 255")
			if failed == c.passes || told != c.passes || (s.Status == "red") == c.passes {
				t.Fatalf("status=%s checks=%+v", s.Status, s.Checks)
			}
		})
	}
}

func TestPassRestartedOnlyForAProvenRestart(t *testing.T) {
	row := JobRow{ID: "user:com.noa.x", StartMode: "always_on", State: "running", RunCount: intPtr(2), BootTime: "2026-12-22T00:00:00Z"}
	with := func(change func(*JobRow)) JobRow { r := row; change(&r); return r }
	others := []string{"solar: no answer on 8001", "com.noa.x: not loaded", "com.noa.x: last exit 255 and more", "Mini Host.app: signature check failed"}
	cases := []struct {
		name, line string
		row        JobRow
		want       string // the pass, or empty when the failure stays
	}{
		{"restarted", "com.noa.x: last exit 255", row, "com.noa.x running, restarted after exit 255"},
		{"ended by a signal", "com.noa.x: last exit -9", row, "com.noa.x running, restarted after exit -9"},
		{"no run counter", "com.noa.x: last exit 255", with(func(r *JobRow) { r.RunCount = nil }), ""},
		{"no boot time", "com.noa.x: last exit 255", with(func(r *JobRow) { r.BootTime = "" }), ""},
		{"the row of a root job", "com.noa.x: last exit 255", with(func(r *JobRow) { r.ID = "root:com.noa.x" }), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checks := ChecksResult{[]string{"ok before"}, append([]string{c.line}, others...)}
			passRestarted(&checks, []SystemGroup{{Rows: []JobRow{c.row}}})
			passes, failures := []string{"ok before"}, append([]string{}, others...)
			if c.want == "" {
				failures = append([]string{c.line}, others...)
			} else {
				passes = append(passes, c.want)
			}
			if !slices.Equal(checks.Passes, passes) || !slices.Equal(checks.Failures, failures) {
				t.Fatalf("%+v", checks)
			}
		})
	}
}

// With --system the job may have no row, so nothing proves that it runs again.
func TestARestartedJobOutsideTheSystemFilterStaysFailed(t *testing.T) {
	const line = testJob + ": last exit 255"
	m := newTestMac(t, alwaysOn)
	base := m.cmds
	m.cmds = func(name string, args []string) CmdResult {
		if strings.Contains(strings.Join(args, " "), "jobs-check.sh") {
			return CmdResult{Stdout: "FAIL " + line + "\n", ExitCode: 1}
		}
		return base(name, args)
	}
	m.job = &JobFacts{Runs: 2, PID: 7, Exit: intPtr(255)}
	s, _ := CollectStatus(context.Background(), m.cfg, StatusOptions{Runner: m, RepoRoot: "/repo", Home: "/home/user", SystemFilter: "network-and-remote-access", CoreCount: 14, Now: m.now, RunsPath: m.path})
	if rowOf(s, "user:"+testJob) != nil || !slices.Equal(s.Checks.Failures, []string{line}) {
		t.Fatalf("%+v", s.Checks)
	}
}
