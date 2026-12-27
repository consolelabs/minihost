package topology

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

func TestCollectTopology_DiskLinksNotRead(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		j := n + " " + strings.Join(a, " ")
		if strings.Contains(j, "disk-link-check") {
			return probe.CmdResult{ExitCode: 2}
		}
		if strings.Contains(j, "diskutil info /Volumes/Projects") {
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/Projects\nOwners: Enabled\nProtocol: PCI-Express\n"}
		}
		return base(n, a)
	}
	rep, code, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir})
	if err != nil || code != 2 || !strings.Contains(strings.Join(rep.Errors, ";"), "disk links not read") {
		t.Fatalf("code=%d err=%v errors=%v", code, err, rep.Errors)
	}
	for _, d := range rep.Disks {
		if d.ID == "projects" && (!d.OK || !d.OwnersEnabled || d.Bus != "not read") {
			t.Fatalf("projects: %+v", d)
		}
	}
}

func TestCollectTopology_DiskutilThatFailedIsNotRead(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "info /Volumes/TimeMachine") {
			return probe.CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}
		}
		return base(n, a)
	}
	rep, _, _ := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir})
	for _, d := range rep.Disks {
		if d.NotRead != (d.Volume == "TimeMachine") {
			t.Errorf("%+v", d)
		}
	}
	var text bytes.Buffer
	RenderASCII(&text, rep, false)
	if strings.Count(text.String(), " USB          not read\n") != 1 {
		t.Errorf("the text does not say it once:\n%s", text.String())
	}
}

func dfOf(line string) probe.CmdResult {
	return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity Mounted\n/dev/disk3s1s1 1000 " + line + "\n"}
}

func TestCollectTopology_ALevelIsOfTheDiskItself(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	const silent = "exit 1 without the inside disk"
	for name, tc := range map[string]struct {
		df      probe.CmdResult // for each disk
		ask     probe.CmdResult // of diskutil for TimeMachine
		failed  bool
		row     string
		notRead bool
	}{
		"df fails":                  {probe.CmdResult{ExitCode: 1}, probe.CmdResult{Stdout: "Mount Point: /Volumes/TimeMachine\nOwners: Enabled\n"}, true, "used=not read ok=true", false},
		"df and diskutil fail":      {probe.CmdResult{ExitCode: 1}, probe.CmdResult{ExitCode: 1}, true, "USB          not read", true},
		"only the disk below":       {dfOf("950 50 95% /"), probe.CmdResult{ExitCode: 1}, false, "USB          not read", true},
		"not connected":             {dfOf("950 50 95% /"), probe.CmdResult{ExitCode: 1, Stderr: "Could not find disk: x\n"}, false, "not connected", false},
		"its own line, no diskutil": {dfOf("950 50 95% /\n/dev/disk9s1 1000 400 600 40% /Volumes/TimeMachine"), probe.CmdResult{ExitCode: 1}, false, "used=40% not read", true},
	} {
		f := healthyFake(t, repo, home, stateDir)
		base := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			switch {
			case n == "/bin/df":
				return tc.df
			case strings.Contains(strings.Join(a, " "), "info /Volumes/TimeMachine"):
				return tc.ask
			}
			return base(n, a)
		}
		rep, code, _ := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir})
		if strings.Contains(strings.Join(rep.Errors, ";"), silent) != tc.failed || (rep.Disks[0].ID == "internal") == tc.failed || tc.failed && code != 2 {
			t.Errorf("%s: the inside disk: errors %q, exit %d", name, rep.Errors, code)
		}
		var text bytes.Buffer
		RenderASCII(&text, rep, false)
		for _, line := range strings.Split(text.String(), "\n") {
			if strings.Contains(line, " TimeMachine ") && !strings.HasSuffix(line, tc.row) || strings.Contains(line, "used=0%") {
				t.Errorf("%s: %q", name, line)
			}
		}
		for _, d := range rep.Disks {
			if d.Volume == "TimeMachine" && d.NotRead != tc.notRead {
				t.Errorf("%s: %+v", name, d)
			}
		}
	}
}

func TestCollectTopology_ADiskThatIsGoneIsNotFull(t *testing.T) {
	cfg, repo, home, stateDir := testCfg(t), "/repo", "/home/user", "/state"
	f := healthyFake(t, repo, home, stateDir)
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "info /Volumes/TimeMachine") {
			return probe.CmdResult{ExitCode: 1, Stderr: "Could not find disk: /Volumes/TimeMachine\n"}
		}
		if n == "/bin/df" { // the folder of the disk is still there
			mount := a[1]
			if strings.Contains(mount, "TimeMachine") {
				mount = "/"
			}
			return dfOf("950 50 95% " + mount)
		}
		return base(n, a)
	}
	rep, _, _ := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, StateDir: stateDir})
	for _, d := range rep.Disks {
		if isGone := d.Volume == "TimeMachine"; d.Mounted == isGone || (d.UsedPct == 0) != isGone {
			t.Errorf("%+v", d)
		}
	}
}
