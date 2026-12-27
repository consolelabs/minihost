package machines

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/fleet"
	"github.com/consolelabs/minihost/internal/things"
)

func index(t things.Thing, name string) int {
	return slices.IndexFunc(t.Facts, func(f things.Fact) bool { return f.Name == name })
}

// text is the value of a fact that is a word, empty when it is not there.
func text(t things.Thing, name string) (v string) {
	if i := index(t, name); i >= 0 {
		_ = json.Unmarshal(t.Facts[i].Value, &v)
	}
	return v
}

// Link makes one thing of a machine of the config and the thing on the home network that has its name. That is a
// guess, because a Mac picks its host name itself. It keeps the ID of the config, which stays when the laptop leaves
// home. A name that two have links nothing. this is the ID of this Mac.
func Link(all []things.Thing, this string, now time.Time) []things.Thing {
	near := map[int][]int{} // from a machine to the things with its name, and back
	for i, m := range all {
		name := text(m, "tailscale_name")
		for j, t := range all {
			if name != "" && !Ours(t) && slices.ContainsFunc(strings.Split(text(t, "host_name"), ", "), func(host string) bool {
				first, _, _ := strings.Cut(host, ".")
				return strings.EqualFold(first, name)
			}) {
				near[i], near[j] = append(near[i], j), append(near[j], i)
			}
		}
	}
	became := map[string]string{} // ID on the network -> ID of the config
	for i, at := range near {
		if m := &all[i]; Ours(*m) && len(at) == 1 && len(near[at[0]]) == 1 && all[at[0]].ID != this {
			merge(m, all[at[0]], now)
			became[all[at[0]].ID] = m.ID
		}
	}
	all = slices.DeleteFunc(all, func(t things.Thing) bool { return became[t.ID] != "" })
	for i := range all { // no link leads nowhere
		t := &all[i]
		t.On = cmp.Or(became[t.On], t.On)
		for j, id := range t.Needs {
			t.Needs[j] = cmp.Or(became[id], id)
		}
		if id := became[text(*t, "machine")]; id != "" { // of a copy
			t.Facts[index(*t, "machine")].Value = things.Val(id)
		}
	}
	return all
}

// merge adds the facts of the network. Of one fact that both have the newer one counts.
func merge(m *things.Thing, seen things.Thing, now time.Time) {
	here := index(seen, "address")
	if i := index(*m, "state"); fleet.State(text(*m, "state")) == fleet.Away && text(*m, "reason") == "hub_not_connected" && !m.Facts[i].Old(now) && here >= 0 && !seen.Facts[here].Old(now) {
		// shortcut: for a Mac that sleeps another device can answer with its name, so this can be a false alarm.
		m.Facts[i].Look = "Two answers disagree: the Hub says that it sleeps, but something on the home network answers with its name."
	}
	for _, f := range seen.Facts {
		if i := index(*m, f.Name); i < 0 {
			m.Facts = append(m.Facts, f)
		} else if f.At.After(m.Facts[i].At) {
			m.Facts[i] = f
		}
	}
	m.Facts = append(m.Facts, things.Fact{Name: "same_machine", Value: things.Val(true), Sure: things.Guess, Source: "the first part of host_name is its tailscale_name", At: now})
}
