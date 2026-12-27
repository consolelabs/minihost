package agent

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/planner"
)

// Prepare is the only tool that writes: one file for the person to look at. It runs nothing, and only "Apply Plan..." in Setup can change the Mac.
const Prepare = "prepare_change"

var prepareTool = map[string]any{"name": Prepare, "annotations": map[string]bool{"readOnlyHint": false, "destructiveHint": false},
	"description": "Prepare a change for the person. It runs nothing: the person sees it in Mini Host and says yes or no there. Call it without steps to see the steps that the plan of Mini Host has now. A new one takes the place of the last one.",
	"inputSchema": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"title": map[string]any{"type": "string", "description": "What changes, in a few words", "maxLength": maxTitle},
		"why":   map[string]any{"type": "string", "description": "One or two sentences for the person", "maxLength": maxWhy},
		"steps": map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": "Names of steps, as the answer without steps gives them"},
	}}}

const maxTitle, maxWhy = 80, 200

// partOf says which switch a step of the plan needs. The other targets (network, users, packages, rootwall) have no switch, so nothing of them goes out.
var partOf = map[string]string{"jobs": Jobs, "disks": Machines}

type proposal struct {
	Title, Why string
	Steps      []string
}

// Change is agent-change.json. The steps are copied from the plan, never from the agent.
type Change struct {
	SchemaVersion int          `json:"schema_version"`
	ID            string       `json:"id"` // so Dismiss takes away only the one that the person saw
	At            string       `json:"at"`
	PlanID        string       `json:"plan_id"`
	Title         string       `json:"title"`
	Why           string       `json:"why"`
	Steps         []ChangeStep `json:"steps"`
}

type ChangeStep struct {
	Action  string `json:"action"`
	Subject string `json:"subject"`
	Summary string `json:"summary"`
}

// prepare gives the answer, and what writes the file once the question is noted.
func (s *Server) prepare(p proposal) (Answer, func() error) {
	a := Answer{Note: note, Part: "plan", ReadAt: s.Now().UTC().Format(time.RFC3339), NotRead: []string{}, Rows: []Row{}}
	nothing := func() error { return nil }
	var plan planner.Plan
	if !s.ask(&plan, "plan") {
		a.NotRead, a.Result = append(a.NotRead, "the plan: Mini Host gave no answer"), "Nothing was prepared."
		return s.finish(a), nothing
	}
	set, _ := s.Settings()
	kept, off, none, unread := 0, 0, 0, len(plan.Errors)
	for _, target := range slices.Sorted(maps.Keys(plan.ErrorsOf)) {
		if part := partOf[target]; part != "" && set.Read[part] {
			unread -= len(plan.ErrorsOf[target])
			a.NotRead = append(a.NotRead, s.told(&kept, plan.ErrorsOf[target])...)
		}
	}
	c := Change{SchemaVersion: 1, ID: rand.Text(), At: a.ReadAt, PlanID: plan.PlanID, Title: s.short(p.Title, maxTitle), Why: s.short(p.Why, maxWhy)}
	steps := map[string]ChangeStep{}
	for _, step := range plan.Steps {
		row := Row{Name: s.clean(step.Action + " " + step.Subject), State: "waits", Facts: []string{s.reason(step.Summary)}}
		switch part := partOf[step.Target]; {
		case s.isVault(step.Subject) || s.isVault(step.Summary):
			kept++
			continue
		case part == "":
			none++
			continue
		case !set.Read[part]:
			off++
			continue
		case step.Privilege == "human_gate":
			row.State = "only a person can do it"
		}
		a.Rows = append(a.Rows, row)
		steps[row.Name] = ChangeStep{s.clean(step.Action), s.clean(step.Subject), s.clean(s.reason(step.Summary))}
	}
	a.NotRead = append(a.NotRead, vaultCount(kept)...)
	for _, left := range []struct {
		n         int
		one, many string
	}{
		{off, "step belongs to a part that is switched off", "steps belong to parts that are switched off"},
		{none, "step belongs to no switch, only the person sees it", "steps belong to no switch, only the person sees them"},
		{unread, "thing of the plan was not read, only the person sees which", "things of the plan were not read, only the person sees which"},
	} {
		if left.n > 0 {
			a.NotRead = append(a.NotRead, fmt.Sprintf("%d more %s", left.n, map[bool]string{true: left.one, false: left.many}[left.n == 1]))
		}
	}
	unknown := 0
	for _, name := range p.Steps[:min(len(p.Steps), len(steps))] {
		if step, there := steps[name]; !there {
			unknown++
		} else if !slices.Contains(c.Steps, step) {
			c.Steps = append(c.Steps, step)
		}
	}
	switch {
	case len(p.Steps) == 0 && len(steps) == 0:
		a.Result = "Nothing was prepared. The plan has no step for you now."
	case len(p.Steps) == 0:
		a.Result = "Nothing was prepared. These are the steps that the plan has now."
	case len(p.Steps) > len(steps):
		a.Result = "Nothing was prepared. These are more steps than the list below has."
	case unknown > 0:
		a.Result = fmt.Sprintf("Nothing was prepared. %d of these steps are not in the list below. Take the names from there.", unknown)
	case c.Title == "" || c.Why == "":
		a.Result = "Nothing was prepared. It needs a title and a why."
	case c.Title == hidden || c.Why == hidden:
		a.Result = "Nothing was prepared. The title or the why has something that looks like a password."
	default:
		a.Rows = slices.DeleteFunc(a.Rows, func(r Row) bool {
			return !slices.Contains(p.Steps, r.Name)
		})
		a.Result = "Prepared, nothing ran. The person sees it in Mini Host, on Needs You, and decides there."
		return s.finish(a), func() error { return s.saveChange(c) }
	}
	return s.finish(a), nothing
}

// A quote of the agent could end ours, and words of its own would look like words of Mini Host.
var quotes = strings.NewReplacer(`"`, "", "\u201c", "", "\u201d", "", "\u201e", "", "\u201f", "", "\u00ab", "", "\u00bb", "", "\u2033", "", "\uff02", "", "\u275d", "", "\u275e", "", "\u2800", " ", "\u3164", " ") // the last two are blanks that no rule counts as one

func (s *Server) short(text string, most int) string {
	text = strings.Join(strings.Fields(quotes.Replace(s.clean(text))), " ") // many blanks could push words to a line of their own
	if r := []rune(text); len(r) > most && text != hidden {
		return string(r[:most-3]) + "..."
	}
	return text
}

// saveChange writes the file whole or not at all, so the app never reads half of it.
func (s *Server) saveChange(c Change) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir(), ".agent-change-*") // 0600
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(s.dir(), "agent-change.json"))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
