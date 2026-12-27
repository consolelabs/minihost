package planner

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// How macOS shows a job is no work for a person: it is a note, and the plan has no step for it.
func TestAStepThatOnlyChangesHowAJobShowsIsANote(t *testing.T) {
	const label = "com.noa.host.photo-check"
	plist := func(args string) []byte {
		return []byte("<plist><dict><key>Label</key><string>" + label + "</string><key>ProgramArguments</key><array><string>" + args + "</string></array></dict></plist>")
	}
	for name, tc := range map[string]struct {
		live, verb  string
		steps, note int
	}{
		"only its name in macOS":   {"/bin/check", "", 0, 1},
		"it starts something else": {"/bin/other", "", 1, 0},
		"Mini Host can do it":      {"/bin/check", "job", 1, 0},
	} {
		cfg := testCfg(t)
		cfg.Jobs = []config.JobSpec{{Label: label, Domain: "system", Packaging: "app-starter", AssociatedBundleID: "com.noa.minihost", PlistSource: "tools/photo.plist", EstateRootVerb: tc.verb}}
		f := convergedFake(t, cfg, "/repo", "/home/user")
		f.files["/repo/tools/photo.plist"], f.files[filepath.Join("/Library/LaunchDaemons", label+".plist")] = plist("/bin/check"), plist(tc.live)
		p, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", Target: "jobs"})
		if err != nil || len(p.Steps) != tc.steps || len(p.Notes) != tc.note || code != tc.steps || p.DiffEmpty != (tc.steps == 0) {
			t.Errorf("%s: code=%d err=%v errors=%v steps=%+v notes=%+v", name, code, err, p.Errors, p.Steps, p.Notes)
		}
	}
}

// Each command that a person copies runs in any folder: its paths are whole, and a name with a space stays one word.
func TestCopiedCommandsAreWhole(t *testing.T) {
	cfg := testCfg(t)
	cfg.HostTools.Root = "/Users/noa/my tools"
	cfg.HostTools.Say = map[string]string{"reclaim_disk": "bash {root}/tools/clean"}
	cfg.Storage.External[0].Volume = "My Projects"
	cfg.UserList = []config.UserSpec{{Name: "runner", BootstrapCmd: "tools/user.sh"}}
	f := convergedFake(t, cfg, "/Users/noa/my tools", "/home/user")
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		switch j := n + " " + strings.Join(a, " "); {
		case strings.Contains(j, "df -k"):
			return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity Mounted\n/dev/disk3s1s1 1000 900 100 90% /\n"}
		case strings.Contains(j, "My Projects"):
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/My Projects\nOwners: Disabled\nProtocol: Thunderbolt\n"}
		case strings.Contains(j, "/Users/runner"): // private-data: allow a made-up account
			return probe.CmdResult{ExitCode: 56}
		}
		return base(n, a)
	}
	got := map[string]string{}
	for _, target := range []string{"disks", "users"} {
		p, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: "/Users/noa/my tools", Home: "/home/user", Target: target})
		for _, s := range p.Steps {
			got[s.Action] = s.CommandHint
		}
	}
	for action, want := range map[string]string{
		"reclaim_internal_disk": "bash '/Users/noa/my tools'/tools/clean",
		"enable_volume_owners":  "sudo diskutil enableOwnership '/Volumes/My Projects'",
		"bootstrap_user":        "sudo bash '/Users/noa/my tools/tools/user.sh'",
	} {
		if got[action] != want {
			t.Errorf("%s: got %q, want %q", action, got[action], want)
		}
	}
	// Without a cleaner in the settings there is no command that nobody has, only a place that every Mac has.
	cfg.HostTools.Say = nil
	p, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", Target: "disks"})
	for _, s := range p.Steps {
		if s.Action == "reclaim_internal_disk" && s.CommandHint != "See what takes the space in System Settings, General, Storage" {
			t.Errorf("a command from nowhere: %q", s.CommandHint)
		}
	}
}
