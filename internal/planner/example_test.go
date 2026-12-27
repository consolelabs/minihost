package planner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

// The page "For AI agents" shows an example: the photo job failed, "Run it again.", and an agent prepares one step.
// The step stands in needs-you-agent.json, and AgentPageTests holds the words of the page to it.
func TestBuildPlan_HasTheStepOfTheExample(t *testing.T) {
	text, err := os.ReadFile("../../app/Tests/MiniHostCoreTests/Fixtures/states/needs-you-agent.json")
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		AgentChange struct{ Steps []PlanStep }
	}
	if err := json.Unmarshal(text, &state); err != nil || len(state.AgentChange.Steps) != 1 {
		t.Fatalf("err=%v steps=%+v", err, state.AgentChange.Steps)
	}
	want := state.AgentChange.Steps[0]
	for exit, steps := range map[string]int{"0": 0, "1": 1} {
		cfg, repo, home := testCfg(t), "/repo", t.TempDir()
		f := convergedFake(t, cfg, repo, home)
		f.files[filepath.Join(home, "Library/LaunchAgents", want.Subject+".plist")] = []byte("<plist><dict><key>Label</key><string>" + want.Subject + "</string></dict></plist>")
		base := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			res := base(n, a)
			res.Stdout = strings.Replace(res.Stdout, "123\t0\t"+want.Subject+"\n", "-\t"+exit+"\t"+want.Subject+"\n", 1)
			return res
		}
		plan, _, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs"})
		if err != nil || len(plan.Steps) != steps {
			t.Fatalf("last exit %s: err=%v steps=%+v, want %d", exit, err, plan.Steps, steps)
		}
		if steps == 1 && (plan.Steps[0].Action != want.Action || plan.Steps[0].Subject != want.Subject || plan.Steps[0].Summary != want.Summary || plan.Steps[0].Privilege != "user") {
			t.Fatalf("the plan has %+v, the example says %+v", plan.Steps[0], want)
		}
	}
}
