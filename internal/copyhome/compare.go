package copyhome

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

// items are the single things of one part, each with its value, to count and to compare.
func items(body map[string]any, part string) map[string]string {
	out := map[string]string{}
	var walk func(v any, at string)
	walk = func(v any, at string) {
		if f, ok := fields[at]; ok {
			if f.part != part {
				return
			}
			if all, isList := v.([]any); isList {
				for _, one := range all {
					out[at[strings.LastIndex(at, ".")+1:]+" "+fmt.Sprint(one)] = ""
				}
			} else {
				out[at[strings.LastIndex(at, ".")+1:]] = fmt.Sprint(v)
			}
			return
		}
		switch t := v.(type) {
		case map[string]any:
			for k, one := range t {
				walk(one, strings.TrimPrefix(at+"."+k, "."))
			}
		case []map[string]any:
			for _, one := range t {
				switch at {
				case "services", "jobs":
					if at == part {
						out[str(one["label"])] = fmt.Sprint(one["domain"], " ", one["user"])
					}
				case "users":
					if part == "macos" && one["role"] != "operator" { // the person of the new Mac has a name of their own
						out["user "+str(one["name"])] = fmt.Sprint(one["uid"], " ", one["group"])
					}
				case "network.caddy.sites":
					if part == "web" {
						out[str(one["host"])] = ""
					}
				}
			}
		}
	}
	walk(body, "")
	return out
}

// Compared is one part of this Mac against the file.
type Compared struct {
	Part      string   `json:"part"`
	State     string   `json:"state"` // same, different, missing, not_read
	Same      int      `json:"same"`
	Different []string `json:"different"`
	Missing   []string `json:"missing"`
	NotRead   string   `json:"not_read,omitempty"`
}

// Comparison is the answer of `copy compare`.
type Comparison struct {
	SchemaVersion int        `json:"schema_version"`
	From          string     `json:"from"`
	Date          string     `json:"date"`
	Parts         []Compared `json:"parts"`
}

// Compare reads this Mac again and holds it against the file. It reads only. The code is 1 when a part is not the same.
func Compare(ctx context.Context, src string, o Options) (*Comparison, int, error) {
	doc, err := Read(src)
	if err != nil {
		return nil, 2, err
	}
	c, err := doc.compare(ctx, o)
	if err = cmp.Or(ctx.Err(), err); err != nil {
		return nil, 2, err
	}
	if slices.ContainsFunc(c.Parts, func(p Compared) bool { return p.State != "same" }) {
		return c, 1, nil
	}
	return c, 0, nil
}

// Print says each part in one line, and what is not the same below it.
func (c *Comparison) Print(w io.Writer) {
	for _, p := range c.Parts {
		fmt.Fprintf(w, "%-9s %-9s %d the same\n", p.Part, strings.ReplaceAll(p.State, "_", " "), p.Same)
		for _, row := range [][2]string{{"different", strings.Join(p.Different, ", ")}, {"missing", strings.Join(p.Missing, ", ")}, {"not read", p.NotRead}} {
			if row[1] != "" {
				fmt.Fprintf(w, "          %s: %s\n", row[0], row[1])
			}
		}
	}
}

func (d *Doc) compare(ctx context.Context, o Options) (*Comparison, error) {
	raw, notRead, _, err := collect(ctx, o)
	if err != nil {
		return nil, err
	}
	raw["jobs"] = tables(raw["jobs"])
	raw["services"] = raw["jobs"] // how a job starts is in its own file, which is not in this one
	out := &Comparison{SchemaVersion: 1, From: d.From, Date: d.Date, Parts: []Compared{}}
	for _, part := range d.Parts {
		p := Compared{Part: part, State: "same", Different: []string{}, Missing: []string{}, NotRead: notRead[part]}
		if p.NotRead != "" { // the importer fills such a part from the settings, and that says nothing about this Mac
			p.State = "not_read"
			out.Parts = append(out.Parts, p)
			continue
		}
		if slices.Contains(d.NotRead, part) {
			p.NotRead = d.gap()
		}
		here, _ := keep(raw, "", part, func(string) {}).(map[string]any)
		want, is := items(d.body, part), items(here, part)
		for _, key := range slices.Sorted(maps.Keys(want)) {
			switch got, ok := is[key]; {
			case ok && got == want[key]:
				p.Same++
			case ok:
				p.Different = append(p.Different, key)
			default:
				p.Missing = append(p.Missing, key)
			}
		}
		switch {
		case p.NotRead != "":
			p.State = "not_read"
		case len(p.Missing) > 0:
			p.State = "missing"
		case len(p.Different) > 0:
			p.State = "different"
		}
		out.Parts = append(out.Parts, p)
	}
	return out, nil
}

// gap says that the other Mac could not read all of a part. This Mac can do nothing about it.
func (d *Doc) gap() string { return "not read in full on " + d.From }

// check is the last step of the new Mac. What a person does by hand does not hold it up.
func (d *Doc) check(ctx context.Context, o Options) (bool, string) {
	// collect has many probes, and ctx ends after the time of one.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), probe.DoctorRunLimit(max(o.ProbeTimeout, 30*time.Second)))
	defer cancel()
	found, _, err := d.notSame(ctx, o, d.waits(o, true)) // each one is on the list of the answer
	if err != nil {
		return false, err.Error()
	}
	open := []string{}
	for _, part := range d.Parts {
		open = append(open, found[part]...)
	}
	if len(open) > 0 {
		return false, "not the same yet: " + strings.Join(open, ", ")
	}
	return true, "this Mac is like " + d.From
}

// notSame is what a step still has to set, for each part. What a person does by hand is not in it, and no job of waits.
func (d *Doc) notSame(ctx context.Context, o Options, waits []Waits) (open map[string][]string, notRead map[string]string, err error) {
	c, err := d.compare(ctx, o)
	if err != nil {
		return nil, nil, err
	}
	open, notRead = map[string][]string{}, map[string]string{}
	hand := d.byHand()
	for _, w := range waits {
		hand = append(hand, w.Job)
	}
	for _, p := range c.Parts {
		if p.NotRead != "" {
			notRead[p.Part] = p.NotRead
		}
		if p.NotRead != "" && p.NotRead != d.gap() {
			open[p.Part] = append(open[p.Part], p.Part+" was not read")
		}
		for _, key := range slices.Concat(p.Missing, p.Different) {
			if !slices.Contains(hand, key) {
				open[p.Part] = append(open[p.Part], key)
			}
		}
	}
	return open, notRead, nil
}
