package addmachine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/gate"
)

// Added is the answer of `minihost added`.
type Added struct {
	SchemaVersion int       `json:"schema_version"`
	At            string    `json:"at"`
	Machines      []Machine `json:"machines"`
	Errors        []string  `json:"errors"`
}

// Machine is one machine of the list with its last answer. State follows sm-node: unread, up, old or refused.
type Machine struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Target string  `json:"target"`
	Kind   string  `json:"kind"`
	State  string  `json:"state"`
	Reason *string `json:"reason"`
	ReadAt *string `json:"read_at"`
	AsOf   *string `json:"as_of"`
	Answer
}

// Answer is what one good read gave. A number that was not read is left out.
type Answer struct {
	OS      string   `json:"os,omitempty"`
	Numbers *Numbers `json:"machine,omitempty"`
	Disks   []Disk   `json:"disks"`
	Jobs    []Job    `json:"jobs"`
	Apps    []App    `json:"apps"`
	Gaps    []Gap    `json:"gaps"`
}

type Numbers struct {
	CPUPct      *float64 `json:"cpu_pct,omitempty"`
	MemoryUsed  *int64   `json:"memory_used_bytes,omitempty"`
	MemoryTotal *int64   `json:"memory_total_bytes,omitempty"`
	UptimeS     *int64   `json:"uptime_s,omitempty"`
	DiskUsedPct *int     `json:"disk_used_pct,omitempty"`
	Cores       *int     `json:"cores,omitempty"`
}

type Disk struct {
	Mount   string `json:"mount"`
	UsedPct int    `json:"used_pct"`
}

type Job struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	State        string `json:"state"`
	LastExitCode *int   `json:"last_exit_code,omitempty"`
}

type App struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	CPUPct    *float64  `json:"cpu_pct,omitempty"`
	Memory    int64     `json:"memory_bytes,omitempty"`
	Processes []Process `json:"processes"`
	Ports     []Port    `json:"ports"`
	Jobs      []string  `json:"jobs"`
	Sites     []string  `json:"sites"`
	Guesses   []string  `json:"guesses"`
}

type Process struct {
	PID    int      `json:"pid"`
	Name   string   `json:"name"`
	CPUPct *float64 `json:"cpu_pct,omitempty"`
	Memory int64    `json:"memory_bytes,omitempty"`
}

type Port struct {
	Port    int    `json:"port"`
	Scope   string `json:"scope"`
	Address string `json:"address"`
}

type Gap struct {
	What  string `json:"what"`
	Why   string `json:"why"`
	Right string `json:"right"`
}

// ReadAll reads every machine of the list at the same time, each with its own limit. With onlyKept it connects to nobody.
func (e *Env) ReadAll(ctx context.Context, onlyKept bool) Added {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	list, errs := e.all()
	if !onlyKept {
		var wg sync.WaitGroup
		var mu sync.Mutex
		places := make(chan struct{}, 16) // so many at once
		for _, m := range list {
			wg.Go(func() {
				places <- struct{}{}
				defer func() { <-places }()
				state, kind, answer := e.try(ctx, m)
				m.took(state, kind, answer, e.stamp())
				if err := e.saveAnswer(m); err != nil {
					mu.Lock()
					errs = append(errs, "the answer of "+m.ID+" could not be kept")
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		slices.Sort(errs)
	}
	res := Added{SchemaVersion: schemaVersion, At: e.stamp(), Machines: []Machine{}, Errors: append([]string{}, errs...)}
	for _, m := range list {
		if onlyKept && e.isBarredNow(m) { // the settings can be newer than the answer
			m.took(Barred, "", nil, m.ReadAt)
		}
		res.Machines = append(res.Machines, m.shown())
	}
	return res
}

// isBarredNow looks at the name only, so it asks nobody.
func (e *Env) isBarredNow(m *saved) bool { return gate.Host(e.Cfg, m.Host) != nil }

func (m *saved) shown() Machine {
	orNull := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	s := Machine{ID: m.ID, Name: m.Name, Target: m.address.String(), Kind: m.Kind, State: m.State, Reason: orNull(m.Reason), ReadAt: orNull(m.ReadAt), AsOf: orNull(m.AsOf)}
	if m.Answer != nil {
		s.Answer = *m.Answer
	}
	s.Disks, s.Jobs = append([]Disk{}, s.Disks...), append([]Job{}, s.Jobs...)
	s.Apps, s.Gaps = append([]App{}, s.Apps...), append([]Gap{}, s.Gaps...)
	return s
}

// Code is the exit code of `added`: 1 when a machine is not up or a file could not be used.
func (a Added) Code() int {
	if len(a.Errors) > 0 || slices.ContainsFunc(a.Machines, func(m Machine) bool { return m.State != "up" }) {
		return 1
	}
	return 0
}

// Print writes one line for each machine.
func (a Added) Print(w io.Writer) {
	if len(a.Machines) == 0 {
		fmt.Fprintln(w, "No other machine is added. Add one with: minihost add noa@kitchen-mac")
	}
	for _, m := range a.Machines {
		line := fmt.Sprintf("%-20s %-28s %s", m.Name, m.Target, m.State)
		if m.Reason != nil {
			line += ", " + *m.Reason
		}
		if m.AsOf != nil && m.State != "up" {
			line += ", last read " + *m.AsOf
		}
		if n := m.Numbers; n != nil && n.CPUPct != nil {
			line += fmt.Sprintf("  cpu %.0f%%", *n.CPUPct)
		}
		if n := m.Numbers; n != nil && n.DiskUsedPct != nil {
			line += fmt.Sprintf("  disk %d%%", *n.DiskUsedPct)
		}
		fmt.Fprintln(w, line)
	}
	for _, text := range a.Errors {
		fmt.Fprintln(w, "Error: "+text)
	}
}
