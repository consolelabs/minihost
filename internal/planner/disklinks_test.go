package planner

import (
	"context"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

func TestBuildPlan_DiskLinks(t *testing.T) {
	for _, tc := range []struct {
		name       string
		link       probe.CmdResult
		infoExit   int
		code       int
		wantAction string
	}{
		{"not read", probe.CmdResult{ExitCode: 2}, 0, 2, ""},
		{"usb fallback", probe.CmdResult{ExitCode: 1, Stdout: probeFix(t, "disk-link-usb.txt")}, 0, 1, "fix_disk_bus"},
		{"projects missing", probe.CmdResult{ExitCode: 1, Stdout: "FLAG: Projects not found\n"}, 1, 1, "mount_volume"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, repo, home := testCfg(t), "/repo", "/home/user"
			f := convergedFake(t, cfg, repo, home)
			base := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				j := n + " " + strings.Join(a, " ")
				if strings.Contains(j, "disk-link-check") {
					return tc.link
				}
				if strings.Contains(j, "diskutil info /Volumes/Projects") {
					return probe.CmdResult{ExitCode: tc.infoExit, Stdout: "Mount Point: /Volumes/Projects\nOwners: Enabled\nProtocol: PCI-Express\n"}
				}
				return base(n, a)
			}
			p, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "disks"})
			if err != nil || code != tc.code {
				t.Fatalf("code=%d err=%v steps=%+v errors=%v", code, err, p.Steps, p.Errors)
			}
			got := ""
			for _, s := range p.Steps {
				if s.Subject == "Projects" {
					got += s.Action
				}
			}
			if got != tc.wantAction {
				t.Fatalf("Projects steps %q, want %q", got, tc.wantAction)
			}
			if tc.code == 2 && !strings.Contains(strings.Join(p.Errors, ";"), "disk links not read") {
				t.Fatalf("errors=%v", p.Errors)
			}
		})
	}
}
