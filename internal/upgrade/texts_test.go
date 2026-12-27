package upgrade

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
)

func TestUpgradeHints(t *testing.T) {
	r := newFakeReader()
	r.containerVer = "container CLI version 0.8.0 (build: release)\n"
	r.stats["/usr/local/bin/container"] = probe.PathStat{Exists: true}
	url := "https://api.github.com/repos/apple/container/releases?per_page=30"
	answer := r.httpResp[url]
	answer.code, answer.body = 200, []byte(`[{"tag_name":"0.9.0","html_url":"https://example.com/0.9.0"}]`)
	r.httpResp[url] = answer
	hint := func(cfg *config.Config) string {
		ac, err := checkAgents(context.Background(), r, cfg, "")
		if err != nil || len(ac.Items) != 1 {
			t.Fatalf("%v %+v", err, ac)
		}
		return ac.Items[0].Hint
	}
	cfg := &config.Config{}
	if got := hint(cfg); got != "Install the package of version 0.9.0 from https://example.com/0.9.0" {
		t.Errorf("without texts: %q", got)
	}
	cfg.HostTools, _ = config.ReadHostTools(noa.Dir(t))
	if got := hint(cfg); got != "tools/home/container-upgrade" {
		t.Errorf("with texts: %q", got)
	}
	if got := cfg.Say("agent_upgrade", "", "{version}", "1.2.3"); got != "tools/home/agent-upgrade --to v1.2.3" {
		t.Errorf("with texts, agent: %q", got)
	}
}

// Only the agent that the host names is asked for its version.
func TestOnlyTheNamedAgentIsAsked(t *testing.T) {
	r := newFakeReader()
	r.stats["/noa/agent/python"], r.stats[""] = probe.PathStat{Exists: true}, probe.PathStat{Exists: true}
	for python, want := range map[string]int{"/noa/agent/python": 1, "": 0} {
		r.commands = nil
		cfg := &config.Config{HostTools: &config.HostTools{Set: map[string]string{"agent_python": python}}}
		_, err := checkAgents(context.Background(), r, cfg, "")
		asked := slices.DeleteFunc(r.commands, func(c string) bool { return !strings.HasPrefix(c, python+" -m ") })
		if err != nil || len(asked) != want {
			t.Errorf("%q: %v %q", python, err, asked)
		}
	}
}
