package home

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/machines"
	"github.com/consolelabs/minihost/internal/things/use"
)

var stopped = map[bool]string{true: "It was stopped before it was done, so this is not all.\n"}

const network = "On the home network"

var groups = []struct {
	title string
	kinds []string
}{
	{"This machine", []string{"firewall", "gpu", "ups", "volume", "mount", "job"}},
	{"Virtual machines", []string{"vm"}}, {"Ports", []string{"port"}}, {"Sites", []string{"site"}},
	{"Backup copies", []string{"copy"}}, {"Updates", []string{"update"}},
	{"Use over time", []string{"use", "program"}}, {others, []string{"cluster"}}, {network, nil},
}

func groupOf(t things.Thing) string {
	if t.ID == This {
		return groups[0].title
	} else if machines.Ours(t) {
		return others
	}
	for _, g := range groups {
		if slices.Contains(g.kinds, t.Kind) {
			return g.title
		}
	}
	return network
}

// Print writes the report for a person.
func (r Report) Print(w io.Writer) {
	for _, g := range groups {
		title := g.title + "\n"
		list, more := busiest(r.Things, g.title)
		for _, t := range list {
			if groupOf(t) == g.title {
				fmt.Fprint(w, title)
				say(w, "  "+line(t, r.At))
				title = ""
			}
		}
		if more > 0 {
			fmt.Fprintf(w, "%s  %d more programs, --json shows all\n", title, more)
		}
	}
	printGaps(w, r.Gaps)
	fmt.Fprint(w, stopped[r.Stopped])
}

// say prints one line without what could move the cursor, turn the text around or start a new line.
func say(w io.Writer, text string) {
	fmt.Fprintln(w, strings.Map(func(c rune) rune {
		if unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return c
	}, text))
}

// busiest leaves only the programs that used the most processor time, and counts the others.
func busiest(all []things.Thing, title string) (list []things.Thing, more int) {
	if title != groupOf(things.Thing{Kind: "program"}) {
		return all, 0
	}
	used, programs := map[string]float64{}, []things.Thing{}
	for _, t := range all {
		if t.Kind != "program" {
			list = append(list, t)
			continue
		}
		for _, f := range t.Facts {
			var v float64
			if strings.HasPrefix(f.Name, use.CPU) && json.Unmarshal(f.Value, &v) == nil {
				used[t.ID] = max(used[t.ID], v)
			}
		}
		if used[t.ID] > 1 {
			programs = append(programs, t)
		} else {
			more++
		}
	}
	slices.SortStableFunc(programs, func(a, b things.Thing) int { return cmp.Compare(used[b.ID], used[a.ID]) })
	shown := min(len(programs), 15)
	return append(list, programs[:shown]...), more + len(programs) - shown
}

func printGaps(w io.Writer, gaps []things.Gap) {
	if len(gaps) > 0 {
		fmt.Fprintln(w, "What could not be read")
	}
	for _, g := range gaps {
		text := g.What + ": " + strings.TrimSuffix(g.Why, ".") + "."
		if g.Right != "" {
			text += " What would help: " + strings.TrimSuffix(g.Right, ".") + "."
		}
		say(w, "  "+text)
	}
}

// line is one thing. What needs a look stands at its end.
func line(t things.Thing, now time.Time) string {
	var facts, looks []string
	for _, f := range t.Facts {
		if f.Look != "" {
			looks = append(looks, f.Look)
		}
		v := value(f)
		if v == "" || v == This || slices.Contains([]string{"name", "known", "this_mac"}, f.Name) {
			continue // the line says it already
		}
		if f.Sure == things.Guess {
			v += " (a guess)"
		}
		if f.Old(now) {
			v += " (old)"
		}
		facts = append(facts, strings.ReplaceAll(f.Name, "_", " ")+" "+v)
	}
	if len(t.Needs) > 0 {
		facts = append(facts, "needs "+strings.Join(t.Needs, ", "))
	}
	text := t.Name
	if len(facts) > 0 {
		text += ": " + strings.Join(facts, ", ")
	}
	return strings.Join(append([]string{text}, looks...), " ! ")
}

// value is empty for a small object, which only the JSON shows.
func value(f things.Fact) string {
	var v any
	_ = json.Unmarshal(f.Value, &v)
	switch v := v.(type) {
	case bool:
		return map[bool]string{true: "yes", false: "no"}[v]
	case string:
		return v
	case []any:
		words := make([]string, len(v))
		for i := range v {
			words[i] = fmt.Sprint(v[i])
		}
		return strings.Join(words, " and ")
	case float64:
		if f.Unit != "bytes" {
			return strings.TrimSpace(strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + " " + f.Unit)
		}
		i := 0
		for ; v >= 1000 && i < 4; i++ {
			v /= 1000
		}
		return fmt.Sprintf("%.1f %s", v, []string{"bytes", "kB", "MB", "GB", "TB"}[i])
	}
	return ""
}
