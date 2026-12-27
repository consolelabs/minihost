package planner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/probe"
)

const oldPrefix = "com.noa.host."

// renameLive gives every live host job its new label, the way a switch leaves the machine.
func renameLive(files map[string][]byte) {
	for p, b := range files {
		old := strings.TrimSuffix(filepath.Base(p), ".plist")
		if to := jobnames.Other(old); strings.HasPrefix(old, oldPrefix) && to != "" && (strings.Contains(p, "/LaunchAgents/") || strings.Contains(p, "/LaunchDaemons/")) {
			delete(files, p)
			files[filepath.Join(filepath.Dir(p), to+".plist")] = []byte(strings.NewReplacer(old, to, "com.noa.minihost", "so.console.minihost").Replace(string(b)))
		}
	}
}

// With a broken map a switched job looks missing, and a step would install it a second time. The error makes apply stop.
func TestBuildPlan_BrokenNameMapIsAnError(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, jobnames.File), []byte("one name only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	jobnames.Load(dir)
	defer jobnames.Load("../../examples/noa")
	p, _, err := BuildPlan(context.Background(), cfg, Options{Runner: convergedFake(t, cfg, repo, home), RepoRoot: repo, Home: home, Target: "all"})
	if err != nil || len(p.Errors) != 1 || !strings.Contains(p.Errors[0], jobnames.File+" is broken in line 1") {
		t.Fatalf("err=%v errors=%v", err, p.Errors)
	}
}

func TestBuildPlan_RenamedJobs(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	for i := range cfg.Jobs {
		if strings.HasPrefix(cfg.Jobs[i].Label, oldPrefix) && cfg.Jobs[i].AssociatedBundleID != "" {
			cfg.Jobs[i].AssociatedBundleID = "com.noa.minihost" // the old id of the app, which jobnames takes for the new one
		}
	}
	f := convergedFake(t, cfg, repo, home)
	renameLive(f.files)
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		res := base(n, a)
		if strings.Contains(n+" "+strings.Join(a, " "), "launchctl list") {
			for _, j := range cfg.Jobs {
				if to := jobnames.Other(j.Label); to != "" && strings.HasPrefix(j.Label, oldPrefix) {
					res.Stdout = strings.ReplaceAll(res.Stdout, j.Label+"\n", to+"\n")
				}
			}
		}
		return res
	}
	const caddy = "/Library/LaunchDaemons/so.console.minihost.caddy.plist"
	if f.files[caddy] == nil {
		t.Fatal("the fixture holds no renamed Caddy job")
	}
	p, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "all"})
	if err != nil || code != 0 || len(p.Steps) != 0 || len(p.Errors) != 0 {
		t.Fatalf("a renamed host with an old config must plan nothing: code=%d err=%v steps=%+v errors=%v", code, err, p.Steps, p.Errors)
	}
	// Real drift on a renamed job: installing the source would put the old Label back, so it is an error, not a step.
	f.files[caddy] = []byte(strings.ReplaceAll(string(f.files[caddy]), "/usr/local/libexec/", "/tmp/"))
	p, _, _ = BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "all"})
	for _, s := range p.Steps {
		if jobnames.Same(s.Subject, "com.noa.host.caddy") {
			t.Fatalf("a step would undo the rename: %+v", s)
		}
	}
	if !strings.Contains(strings.Join(p.Errors, "\n"), "so.console.minihost.caddy: ") {
		t.Fatalf("the drift is not reported: %v", p.Errors)
	}
}
