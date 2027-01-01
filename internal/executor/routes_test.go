package executor

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/tx"
)

// "tailscale set" can end with 0 and change nothing, so the setting is read back. An answer that does not say it is no yes.
func TestAcceptRoutesIsReadBack(t *testing.T) {
	gui := probe.CmdResult{Stdout: testenv.GUILine}
	for what, c := range map[string]struct {
		set, prefs probe.CmdResult
		want       tx.State
		reason     string
	}{
		"it is off":                       {probe.CmdResult{}, probe.CmdResult{Stdout: `{"RouteAll":false}`}, tx.StateCommitted, ""},
		"the app answers as an app":       {gui, gui, tx.StateRolledBack, "not read back: no JSON in its answer"},
		"set answers so, and it is on":    {gui, probe.CmdResult{Stdout: `{"RouteAll":true}`}, tx.StateRolledBack, "still on"},
		"the settings do not say it":      {probe.CmdResult{}, probe.CmdResult{Stdout: `{}`}, tx.StateRolledBack, "not read back: no RouteAll in its answer"},
		"the settings end with an error":  {probe.CmdResult{}, probe.CmdResult{ExitCode: 1, Stdout: `{"RouteAll":false}`}, tx.StateRolledBack, "not read back: exit code 1"},
		"the settings are late":           {probe.CmdResult{}, probe.CmdResult{Err: context.DeadlineExceeded}, tx.StateRolledBack, "not read back: context deadline exceeded"},
		"set ends with an error, as ever": {probe.CmdResult{ExitCode: 1}, probe.CmdResult{Stdout: `{"RouteAll":false}`}, tx.StateRolledBack, "tailscale set failed"},
	} {
		t.Run(what, func(t *testing.T) {
			e := newEnv(t)
			good := e.fr.OnRun
			e.fr.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
				if strings.HasSuffix(name, "/Tailscale") && slices.Equal(args, []string{"debug", "prefs"}) {
					return c.prefs, true
				}
				return good(name, args)
			}
			e.fr.OnMutate = func(name string, args []string) (probe.CmdResult, bool) {
				return c.set, strings.HasSuffix(name, "/Tailscale") && slices.Equal(args, []string{"set", "--accept-routes=false"})
			}
			plan := &planner.Plan{PlanID: "plan-routes", Host: "noa-mini", Target: "network", Steps: []planner.PlanStep{{ID: "s1", Target: "network", Action: "disable_accept_routes", Subject: "Tailscale.app", Privilege: "user", RollbackKind: "none"}}}
			res, code, _ := Apply(context.Background(), e.cfg, e.opts(plan, false))
			if res.FinalState != c.want || (code == 0) != (c.want == tx.StateCommitted) || !strings.Contains(res.Error, c.reason) {
				t.Errorf("exit %d, %s, %q, want %s and %q", code, res.FinalState, res.Error, c.want, c.reason)
			}
		})
	}
}
