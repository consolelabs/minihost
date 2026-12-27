package fleet

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/copies"
	"github.com/consolelabs/minihost/internal/things/inside"
)

const (
	maxVMs  = 100
	badFact = "The answer of the laptop could not be understood"
)

// Allowed are the three facts more that the owner said yes to on 24 December 2026, and no other. The ssh key does not
// stop a wider answer, so a new field here needs a new yes of the owner first.
// A nil fact was not in the answer: the helper there is older.
type Allowed struct {
	LastBackup *Fact[string]   `json:"last_backup,omitempty"` // time of the last Time Machine backup
	MemoryFree *Fact[int64]    `json:"memory_free_percent,omitempty"`
	VMs        *Fact[[]string] `json:"virtual_machines,omitempty"` // names only
}

// Fact is a value, or why there is none. A list can have both: then it can miss some.
type Fact[T any] struct {
	Value *T     `json:"value,omitempty"`
	Why   string `json:"why,omitempty"`
}

func told[T any](v T, known bool, why string) *Fact[T] {
	if !known {
		return &Fact[T]{Why: why}
	}
	return &Fact[T]{&v, why}
}

// UnmarshalJSON takes a value of a wrong type as not read, so it costs one fact and not the whole answer.
func (f *Fact[T]) UnmarshalJSON(b []byte) error {
	type plain Fact[T]
	if json.Unmarshal(b, (*plain)(f)) != nil {
		*f = Fact[T]{Why: badFact}
	}
	return nil
}

// readAllowed starts the three reads. At the limit their commands are stopped, and the function that it returns
// waits a quarter longer for what they have. A read that does not end by then is left behind.
func readAllowed(ctx context.Context, env things.Env, limit time.Duration) func() Allowed {
	got := make(chan func(*Allowed), 3)
	ctx, cancel := context.WithTimeout(ctx, limit)
	end := time.After(limit + limit/4)
	go func() {
		at, why := copies.LastTimeMachine(ctx, env)
		got <- func(a *Allowed) { a.LastBackup = told(stamp(at), why == "", why) }
	}()
	go func() {
		n, why := inside.FreeMemory(ctx, env)
		got <- func(a *Allowed) { a.MemoryFree = told(n, why == "", why) }
	}()
	go func() {
		names, why := inside.VMs(ctx, env)
		slices.Sort(names)
		got <- func(a *Allowed) { a.VMs = told(names, len(names) > 0 || why == "", why) }
	}()
	return func() Allowed {
		defer cancel()
		const late = "It did not answer in time"
		a := Allowed{told("", false, late), told(int64(0), false, late), told([]string{}, false, late)}
		for range cap(got) {
			select {
			case set := <-got:
				set(&a)
			case <-end:
				return a
			}
		}
		return a
	}
}

// checked keeps only what an honest helper can say. The rest becomes a reason, so it is shown as not read.
func (a Allowed) checked() Allowed {
	check(a.LastBackup, func(at string) bool { return at != "" && isStamp(at) })
	check(a.MemoryFree, func(n int64) bool { return n >= 0 && n <= 100 })
	check(a.VMs, func(names []string) bool {
		for i, name := range names {
			names[i] = oneLine(name)
		}
		return len(names) <= maxVMs && !slices.Contains(names, "")
	})
	return a
}

func check[T any](f *Fact[T], good func(T) bool) {
	if f == nil {
		return
	}
	if f.Value != nil && !good(*f.Value) {
		f.Value, f.Why = nil, badFact
	}
	if f.Why = oneLine(f.Why); f.Value == nil && f.Why == "" {
		f.Why = badFact
	}
}

// oneLine makes a text of another machine short enough to show.
func oneLine(s string) string {
	if s = strings.Join(strings.Fields(s), " "); len(s) > 200 {
		s = strings.TrimSpace(strings.ToValidUTF8(s[:200], ""))
	}
	return s
}
