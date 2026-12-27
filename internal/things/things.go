// Package things is the shared shape of everything Mini Host shows about a home:
// a machine, a service, a way in, a backup copy, an update. A reader only looks.
// It returns facts and says how sure each one is; it never changes anything.
package things

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

// Sure says where a fact comes from. A drawing never shows more than this.
type Sure string

const (
	Read  Sure = "read"  // read from the thing itself or from this Mac
	Said  Sure = "said"  // the thing says it about itself on the network
	Guess Sure = "guess" // worked out; shown with "about" or "a guess"
	Told  Sure = "told"  // the person said it
)

// Fact is one attribute of one thing.
type Fact struct {
	Name   string          `json:"name"`           // snake_case, for example "disk_used"
	Value  json.RawMessage `json:"value"`          // number, string, bool or a small object
	Unit   string          `json:"unit,omitempty"` // "bytes", "percent", "days", "watts"
	Sure   Sure            `json:"sure"`           //
	Source string          `json:"source"`         // the command or file, never its secret parts
	At     time.Time       `json:"at"`             // when it was true, not when it was printed; with its time zone
	MaxAge time.Duration   `json:"max_age_ns"`     // older than this is shown as old, 0 for never
	Look   string          `json:"look,omitempty"` // one plain sentence when it needs a look
}

// Old says if the fact is too old to be shown as now.
func (f Fact) Old(now time.Time) bool { return f.MaxAge > 0 && now.Sub(f.At) > f.MaxAge }

// Thing is one box, icon or row.
type Thing struct {
	ID    string   `json:"id"`              // stable over runs, "<kind>:<what names it>"
	Kind  string   `json:"kind"`            // "port", "site", "machine", "copy", "update", "vm", "ups", "gpu", ...
	Name  string   `json:"name"`            // what a person calls it
	On    string   `json:"on,omitempty"`    // ID of the thing it stands on or in
	Needs []string `json:"needs,omitempty"` // IDs it cannot work without
	Facts []Fact   `json:"facts,omitempty"`
}

// Gap is something that could not be read. It is told, never hidden.
type Gap struct {
	What  string `json:"what"`            // "ports of other users"
	Why   string `json:"why"`             // "macOS shows them only to an administrator"
	Right string `json:"right,omitempty"` // what the person could give, empty when nothing helps
}

// Result is what one reader found.
type Result struct {
	Reader string    `json:"reader"`
	At     time.Time `json:"at"`
	Things []Thing   `json:"things"`
	Gaps   []Gap     `json:"gaps,omitempty"`
}

// Env is all a reader may touch. Tests give a fake one.
type Env struct {
	Run  func(ctx context.Context, name string, args ...string) probe.CmdResult
	File func(path string) ([]byte, error)
	Now  func() time.Time
	Home string
}

// Reader is one part of the home. Read must end when ctx ends, and must return
// what it has with a Gap when one source fails.
type Reader interface {
	Name() string
	Read(ctx context.Context, env Env) (Result, error)
}

// Val makes the value of a fact.
func Val(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

// ahead is how much later than the start of the read a fact may be: a reader takes its time.
const ahead = 2 * time.Minute

// Check fails on a result that a view could not show honestly.
func (r Result) Check() error {
	var errs []error
	seen := map[string]bool{}
	if r.Reader == "" || r.At.IsZero() {
		errs = append(errs, errors.New("reader or time is missing"))
	}
	for _, t := range r.Things {
		if t.ID == "" || t.Kind == "" || t.Name == "" {
			errs = append(errs, fmt.Errorf("thing %q: id, kind and name are needed", t.ID))
		}
		if seen[t.ID] {
			errs = append(errs, fmt.Errorf("thing %q is there twice", t.ID))
		}
		seen[t.ID] = true
		names := map[string]bool{}
		for _, f := range t.Facts {
			if names[f.Name] {
				errs = append(errs, fmt.Errorf("%s %s: there twice, a view could show only one", t.ID, f.Name))
			}
			names[f.Name] = true
			if bytes.Equal(bytes.TrimSpace(f.Value), []byte("null")) {
				errs = append(errs, fmt.Errorf("%s %s: no value, tell a gap instead", t.ID, f.Name))
			}
			if f.At.Sub(r.At) > ahead {
				errs = append(errs, fmt.Errorf("%s %s: from the future", t.ID, f.Name))
			}
			if f.MaxAge < 0 {
				errs = append(errs, fmt.Errorf("%s %s: a negative age", t.ID, f.Name))
			}
			switch f.Sure {
			case Read, Said, Guess, Told:
			default:
				errs = append(errs, fmt.Errorf("%s %s: not said how sure", t.ID, f.Name))
			}
			if f.Name == "" || f.Source == "" || f.At.IsZero() || !json.Valid(f.Value) {
				errs = append(errs, fmt.Errorf("%s %s: name, value, source and time are needed", t.ID, f.Name))
			}
		}
	}
	for _, g := range r.Gaps {
		if g.What == "" || g.Why == "" {
			errs = append(errs, errors.New("a gap needs what and why"))
		}
	}
	return errors.Join(errs...)
}

// Sort gives the same order on every run and the form that every view can read:
// a list that is never null, and times in whole seconds.
func (r *Result) Sort() {
	if r.Things == nil {
		r.Things = []Thing{}
	}
	r.At = r.At.Truncate(time.Second)
	sort.Slice(r.Things, func(i, j int) bool { return r.Things[i].ID < r.Things[j].ID })
	for i := range r.Things {
		f := r.Things[i].Facts
		sort.Slice(f, func(a, b int) bool { return f[a].Name < f[b].Name })
		for j := range f {
			f[j].At = f[j].At.Truncate(time.Second)
		}
	}
}
