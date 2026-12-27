package probe

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestReadDiskLinks_OnlyExit0And1AreAnswers(t *testing.T) {
	for _, tc := range []struct {
		res  CmdResult
		want string
	}{
		{CmdResult{Stdout: fix(t, "disk-link-ok.txt")}, ""},
		{CmdResult{Stdout: fix(t, "disk-link-usb.txt"), ExitCode: 1}, ""},
		{CmdResult{ExitCode: 2, Stderr: "disk-link-check: disk probe failed at x\n"}, "disk links not read: disk-link-check exit 2: disk-link-check: disk probe failed at x"},
		{CmdResult{ExitCode: 127}, "disk links not read: disk-link-check exit 127"},
		{CmdResult{Err: errors.New("timed out")}, "disk links not read: timed out"},
	} {
		got := ReadDiskLinks(context.Background(), func(context.Context, string, ...string) CmdResult { return tc.res }, "/repo")
		if got.NotRead != tc.want || (tc.want == "") != (len(got.Table) > 0) {
			t.Errorf("%+v: not read %q table %v", tc.res, got.NotRead, got.Table)
		}
	}
}

func unreadLinks(f *fakeRunner) {
	base := f.cmds
	f.cmds = func(n string, a []string) CmdResult {
		j := n + " " + strings.Join(a, " ")
		if strings.Contains(j, "disk-link-check") {
			return CmdResult{ExitCode: 2}
		}
		if strings.Contains(j, "diskutil info /Volumes/Projects") {
			return CmdResult{Stdout: "Mount Point: /Volumes/Projects\nOwners: Enabled\nProtocol: PCI-Express\n"}
		}
		return base(n, a)
	}
}

func TestCollectStatus_DiskLinksNotRead(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := healthyRunner(t, repo, home)
	unreadLinks(f)
	snap, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, CoreCount: 14})
	if snap.Status == "red" || !strings.Contains(strings.Join(snap.Errors, ";"), "disk links not read") {
		t.Fatalf("status=%s errors=%v", snap.Status, snap.Errors)
	}
	for _, d := range snap.Disks {
		if d.ID == "projects" && (!d.OK || !d.Mounted || !d.OwnersEnabled || d.Bus != "not read") {
			t.Fatalf("projects: %+v", d)
		}
	}
}

func TestCollectStatus_DiskutilThatFailedIsNotAMissingDisk(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	for name, tc := range map[string]struct {
		res          CmdResult
		read, status string
	}{
		"timed out":     {CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}, "not read", "amber"},
		"exit 1":        {CmdResult{ExitCode: 1, Stderr: "Unable to run because the disk service is busy\n"}, "not read", "amber"},
		"no words":      {CmdResult{}, "not read", "amber"},
		"not connected": {CmdResult{ExitCode: 1, Stderr: "Could not find disk: /Volumes/TimeMachine\n"}, "", "red"},
	} {
		f := healthyRunner(t, repo, home)
		base := f.cmds
		f.cmds = func(n string, a []string) CmdResult {
			if strings.Contains(strings.Join(a, " "), "info /Volumes/TimeMachine") {
				return tc.res
			}
			return base(n, a)
		}
		snap, _ := CollectStatus(context.Background(), cfg, StatusOptions{Runner: f, RepoRoot: repo, Home: home, CoreCount: 14})
		if snap.Status != tc.status || strings.Contains(strings.Join(snap.Errors, ";"), "diskutil probe failed for TimeMachine") != (tc.read != "") {
			t.Errorf("%s: status=%s errors=%v", name, snap.Status, snap.Errors)
		}
		for _, d := range snap.Disks {
			if d.NotRead != (d.Volume == "TimeMachine" && tc.read != "") || (d.Volume == "TimeMachine") == (d.Mounted || d.OK) {
				t.Errorf("%s: %+v", name, d)
			}
		}
	}
}

func TestCollectDoctor_DiskLinksNotRead(t *testing.T) {
	cfg := testCfg(t)
	f := newDocFake()
	f.cmds = func(n string, a []string) CmdResult {
		if strings.Contains(strings.Join(a, " "), "disk-link-check") {
			return CmdResult{ExitCode: 2}
		}
		return CmdResult{}
	}
	rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", Section: "disks", NoSudo: true})
	if err != nil || !strings.Contains(strings.Join(rep.Errors, ";"), "disk links not read") {
		t.Fatalf("err=%v errors=%v", err, rep.Errors)
	}
	for _, fn := range rep.Findings {
		if fn.Name == "projects-link" {
			if fn.Status != "warn" || fn.Code != "" {
				t.Fatalf("projects-link: %+v", fn)
			}
			return
		}
	}
	t.Fatal("no projects-link finding")
}

// The texts about the disk that needs Thunderbolt name it as the settings do.
func TestTheDiskThatNeedsThunderboltHasItsName(t *testing.T) {
	cfg := testCfg(t)
	cfg.HostTools.Say = map[string]string{"thunderbolt_disk": "Desk box"}
	for out, want := range map[string]string{
		"FLAG: Desk box not found (no disk holds volume Projects).\n":                                               "fail disk_missing Desk box Projects volume not found",
		"disk6  USB SSD  USB  10 Gb/s  Projects (/Volumes/Projects)\nFLAG: Desk box (disk6) links over USB\n":       "fail disk_usb_fallback Desk box Projects linked over USB instead of Thunderbolt",
		"disk6  USB SSD  Thunderbolt  TB3  Projects (/Volumes/Projects)\nok: Desk box (disk6) is on Thunderbolt.\n": "pass  Desk box Projects linked over Thunderbolt",
	} {
		f := newDocFake()
		f.cmds = func(_ string, a []string) CmdResult {
			if strings.Contains(strings.Join(a, " "), "disk-link-check") {
				return CmdResult{Stdout: out, ExitCode: strings.Count(out, "FLAG")}
			}
			return CmdResult{}
		}
		rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", Section: "disks", NoSudo: true})
		got := ""
		for _, fn := range rep.Findings {
			if fn.Name == "projects-link" {
				got = fn.Status + " " + fn.Code + " " + fn.Message
			}
		}
		if err != nil || got != want {
			t.Errorf("%q: got %q, want %q (%v)", out, got, want, err)
		}
	}
	cfg.HostTools.Say = nil
	if id, name := ThunderboltDisk(cfg); id != "projects" || name != "Projects" {
		t.Errorf("without a name in the settings: %q %q", id, name)
	}
}

// The script judges one disk. The settings name it, also when more than one disk needs Thunderbolt.
func TestTheDiskThatTheScriptJudges(t *testing.T) {
	for _, tc := range []struct{ word, bus, second, id, link string }{
		{"", "Thunderbolt", "USB", "projects", "pass Projects linked over Thunderbolt"},
		{"", "thunderbolt", "USB", "projects", "pass Projects linked over Thunderbolt"},
		{"Projects", "Thunderbolt", "Thunderbolt", "projects", "pass Projects linked over Thunderbolt"},
		{"projects", "Thunderbolt", "Thunderbolt", "projects", "pass Projects linked over Thunderbolt"},
		{"TimeMachine", "Thunderbolt", "Thunderbolt", "timemachine", "pass TimeMachine linked over Thunderbolt"},
		{"", "Thunderbolt", "Thunderbolt", "", "warn thunderbolt_volume in host-tools.toml does not name the one disk that disk-link-check judges"},
		{"Project", "Thunderbolt", "USB", "", "warn thunderbolt_volume in host-tools.toml does not name the one disk that disk-link-check judges"},
		{"", "USB", "USB", "", "pass the settings name no disk that must be on Thunderbolt"},
	} {
		cfg := testCfg(t)
		cfg.HostTools.Say = map[string]string{"thunderbolt_volume": tc.word}
		for i := range cfg.Storage.External {
			switch d := &cfg.Storage.External[i]; d.ID {
			case "projects":
				d.RequiredBus = tc.bus
			case "timemachine":
				d.RequiredBus = tc.second
			}
		}
		if id, _ := ThunderboltDisk(cfg); id != tc.id {
			t.Errorf("%+v: got %q", tc, id)
		}
		f := newDocFake()
		f.cmds = func(string, []string) CmdResult { return CmdResult{} }
		rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", Section: "disks", NoSudo: true})
		got := ""
		for _, fn := range rep.Findings {
			if fn.Name == DefStr(tc.id, "disk")+"-link" {
				got = fn.Status + " " + fn.Message
			}
		}
		if err != nil || got != tc.link {
			t.Errorf("%+v: got %q (%v)", tc, got, err)
		}
	}
}
