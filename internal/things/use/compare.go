package use

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

// Top is the program that used the most of a counter on one day.
type Top struct {
	Day     string `json:"day"`
	Program string `json:"program"`
	Used    int64  `json:"used"`
}

// Change is the network data of one program, in and out together: this month, and in the 30 days before when somebody measured then.
type Change struct {
	Program string `json:"program"`
	Used    int64  `json:"used"`
	Before  *int64 `json:"before,omitempty"`
}

func top(by map[string]int64) (p Program) {
	for _, p := range ranked(by) {
		if !ended(p.Name) {
			return p
		}
	}
	return p
}

// compare says what the page needs to call a month usual: how much of it was measured, the first program of each day, and the month before.
func (b *builder) compare(ctx context.Context, read func(string) dayFile, at time.Time, rep *Report) {
	start := dayOf(at).AddDate(0, 0, 1-monthDays)
	before, late := within(ctx, func() *Report {
		r, err := history(read, start.AddDate(0, 0, -monthDays), start)
		if err != nil {
			return nil
		}
		return &r
	})
	add := func(name, unit, tool string, v any, last time.Time) {
		b.add("use", "month", "The last month", v, things.Fact{Name: name, Unit: unit, Sure: things.Read, Source: tool, At: last})
	}
	for _, s := range shown {
		if t := rep.Use[s.key]; len(t.Days) > 0 {
			add(s.key+"_measured", "percent", s.tool, t.Percent, t.Last)
		}
	}
	now, then, has := map[string]int64{}, map[string]int64{}, late == nil && before != nil
	var last time.Time
	for _, s := range shown[1:3] {
		t, tops := rep.Use[s.key], []Top{}
		for _, d := range t.Days {
			if d.Top.Used > 0 {
				tops = append(tops, Top{d.From.Format(time.DateOnly), d.Top.Name, d.Top.Used})
			}
		}
		if len(t.Days) == 0 {
			return
		}
		add(s.key+"_top", s.unit, s.tool, tops, t.Last)
		for _, p := range t.Programs {
			now[p.Name] += p.Used
		}
		last = t.Last
		if !has || len(before.Use[s.key].Days) == 0 {
			has = false
			continue
		}
		for _, p := range before.Use[s.key].Programs {
			then[p.Name] += p.Used
		}
	}
	if has {
		add("network_before_measured", "percent", "nettop", min(before.Use[In].Percent, before.Use[Out].Percent), last)
	}
	// The first ones of both months: what changed the most is one of them.
	names := map[string]bool{}
	for _, by := range []map[string]int64{now, then} {
		n := 0
		for _, p := range ranked(by) {
			if n < monthMost && !ended(p.Name) {
				names[p.Name], n = true, n+1
			}
		}
	}
	all := []Change{}
	for _, name := range slices.Collect(maps.Keys(names)) {
		c := Change{Program: name, Used: now[name]}
		if v := then[name]; has {
			c.Before = &v
		}
		all = append(all, c)
	}
	slices.SortFunc(all, func(a, b Change) int { return cmp.Or(cmp.Compare(b.Used, a.Used), cmp.Compare(a.Program, b.Program)) })
	add("network_programs", "bytes", "nettop", all, last)
}
