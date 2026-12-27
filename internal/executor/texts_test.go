package executor

import (
	"context"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/tx"
)

// What apply and rollback tell a person: once with the texts of a host, and once without any.
func TestTextsForAPerson(t *testing.T) {
	tools, err := config.ReadHostTools(noa.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	const (
		install = "sudo bash tools/home/root-helper/install"
		verb    = "; add the step to tools/home/root-helper/"
	)
	tools.Gone = nil
	noTexts := *tools
	noTexts.Say = nil
	for _, tc := range []struct {
		tools                               *config.HostTools
		sudoers, verb, caddyReason, command string
	}{
		{tools, install, verb, "Caddy goes back in git first, then the root helper takes it",
			"bash tools/home/root-helper/pin && " + install},
		{&noTexts, "sudo visudo -f /etc/sudoers.d/noa", "; Mini Host cannot do this step, so do it by hand as root",
			"post-commit Caddy downgrade is refused; put the old version back by hand", "Put the old files of Caddy back as root, then start its job again"},
	} {
		e := newEnv(t)
		e.cfg.HostTools = tc.tools
		apply := func(s planner.PlanStep) *ApplyResult {
			s.ID, s.RollbackKind = "s1", "none"
			res, _, _ := Apply(context.Background(), e.cfg, e.opts(&planner.Plan{PlanID: "plan-text", Steps: []planner.PlanStep{s}}, false))
			return res
		}
		rollback := func(state tx.State, s tx.StepRecord) *tx.HumanGate {
			s.ID, s.Status = "s1", tx.StepApplied
			_ = e.store.SaveJournal(&tx.Journal{PlanID: "plan-rb", Verb: "apply", State: state, Steps: []tx.StepRecord{s}})
			res, _, _ := Rollback(context.Background(), RollbackOptions{Runner: e.fr, Store: e.store, PlanID: "plan-rb", ExpectedPlanID: "plan-rb", UID: "501", Config: e.cfg})
			if res == nil || res.HumanGate == nil {
				t.Fatalf("no gate: %+v", res)
			}
			return res.HumanGate
		}
		if res := apply(planner.PlanStep{Target: "rootwall", Action: "install_sudoers", Subject: "/etc/sudoers.d/noa", Privilege: "human_gate"}); res.HumanGate == nil || res.HumanGate.Command != tc.sudoers {
			t.Errorf("apply, sudoers: %+v", res.HumanGate)
		}
		if res := apply(planner.PlanStep{Target: "jobs", Action: "stage_job", Subject: "com.noa.photos", Privilege: "estate-root", EstateRootVerb: "no-such-verb"}); !strings.HasSuffix(res.Error, tc.verb) {
			t.Errorf("apply, missing verb: %q", res.Error)
		}
		if g := rollback(tx.StatePartialFailed, tx.StepRecord{Target: "rootwall", Action: "install_sudoers", Subject: "/etc/sudoers.d/noa"}); g.Command != tc.sudoers {
			t.Errorf("rollback, sudoers: %+v", g)
		}
		if g := rollback(tx.StateCommitted, tx.StepRecord{Target: "jobs", Action: "update_job", Subject: "com.noa.web", Privilege: "estate-root", EstateRootVerb: "caddy-wall", RootSlot: "caddy-wall", RollbackKind: "caddy-wall-self"}); g.Reason != tc.caddyReason || g.Command != tc.command {
			t.Errorf("rollback, Caddy: %+v", g)
		}
	}
}

func TestThePathOfVisudoIsOneWord(t *testing.T) {
	for path, want := range map[string]string{
		"/etc/sudoers.d/noa's": `sudo visudo -f '/etc/sudoers.d/noa'\''s'`,
		"/etc/sudoers.d/a\x15": "Change the sudoers file by hand with visudo, which checks it before it saves",
	} {
		if got := sudoersText(&config.Config{}, path); got != want {
			t.Errorf("%q: got %s, want %s", path, got, want)
		}
	}
}
