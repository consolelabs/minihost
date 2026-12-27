// Package home runs all readers side by side and joins what they found.
// A stack overflow cannot be caught in Go, and neither can a panic in a goroutine
// that a reader starts. So each reader runs in a process of its own.
package home

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/copies"
	"github.com/consolelabs/minihost/internal/things/found"
	"github.com/consolelabs/minihost/internal/things/inside"
	"github.com/consolelabs/minihost/internal/things/links"
	"github.com/consolelabs/minihost/internal/things/ports"
	"github.com/consolelabs/minihost/internal/things/use"
)

// This is the ID of this machine in every result.
const This = "machine:this"

// Names of the readers, in the order their facts count when two tell the same.
var Names = []string{"ports", "found", "inside", "copies", "use", "links"}

var looksAt = map[string]string{
	"ports": "Ports, sites and the firewall", "found": "What is on the home network",
	"inside": "Virtual machines, memory, GPU and UPS", "copies": "Backup copies and updates",
	"use": "Use over time", "links": "Which program talks to which",
}

// UseDir is the folder of the use history, for the reader and for Sample.
func UseDir(home string) string { return filepath.Join(home, ".local", "state", "minihost", "use") }

// Reader gives one reader with the settings of this home, nil for a name that is not there.
func Reader(name string, set config.ThingsSpec, home string) things.Reader {
	full := func(p string) string {
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			return filepath.Join(home, rest)
		}
		return p
	}
	switch name {
	case "ports":
		if set.NoSettings {
			return ports.Reader{Caddyfile: ports.Unset, Cloudflared: ports.Unset}
		}
		return ports.Reader{Caddyfile: full(set.Caddyfile), Cloudflared: full(set.Cloudflared)}
	case "found":
		return &found.Reader{Own: ownAddresses(), Store: fileStore(filepath.Join(filepath.Dir(UseDir(home)), "found.json"))}
	case "inside":
		return inside.Reader{UPS: set.UPS}
	case "copies":
		r := copies.Reader{This: This, NoSettings: set.NoSettings, Kept: filepath.Join(filepath.Dir(UseDir(home)), "brew.json"), Cache: filepath.Join(home, "Library", "Caches", "Homebrew")}
		for _, c := range set.Restic {
			r.Copies = append(r.Copies, copies.Copy{Machine: map[bool]string{true: "machine:" + c.Machine}[c.Machine != ""], Name: c.Name, Place: c.Place, Log: full(c.Log), Test: full(c.Test)})
		}
		return r
	case "use":
		return use.Reader{Dir: UseDir(home)}
	case "links":
		return links.Reader{Dir: filepath.Dir(UseDir(home))}
	}
	return nil
}

// ownAddresses are the IPv4 addresses of this Mac on real networks. Those of bridge1xx are
// for virtual machines: another Mac has the same ones.
func ownAddresses() (own []string) {
	cards, _ := net.Interfaces()
	for _, c := range cards {
		if c.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || strings.HasPrefix(c.Name, "bridge1") {
			continue
		}
		list, _ := c.Addrs()
		for _, a := range list {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				own = append(own, n.IP.String())
			}
		}
	}
	return own
}

// Took says how one reader did.
type Took struct {
	Reader string `json:"reader"`
	OK     bool   `json:"ok"`
	MS     int64  `json:"took_ms"`
}

// Report is the answer of `minihost things --json`.
type Report struct {
	SchemaVersion int            `json:"schema_version"`
	At            time.Time      `json:"at"`
	Readers       []Took         `json:"readers"`
	Things        []things.Thing `json:"things"`
	Gaps          []things.Gap   `json:"gaps"`
	Stopped       bool           `json:"stopped,omitempty"` // by a signal, so it is not all
}

// changing are the facts with a warning about a state that changes by itself: of an old one nobody knows if it is
// still so. Every other warning stays until something new is known, like a restore test that failed.
var changing = []string{"disk_free", "memory_room", "memory_free", "on_battery"}

// clock is the time of an answer. Tests set it.
var clock = time.Now

var errLate = errors.New("it did not answer in time")

// Child runs one reader in a process of its own. When ctx ends the reader is asked to
// stop its commands and to give what it has. After 3 more seconds it is killed.
func Child(ctx context.Context, exe string, args ...string) (res things.Result, err error) {
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Stdout = &out // what a crash prints is left out: it can hold private text
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	_ = cmd.Run() // a cut or missing answer says more than the exit code
	if json.Unmarshal(out.Bytes(), &res) == nil && res.Check() == nil {
		return res, nil
	} else if ctx.Err() != nil {
		return things.Result{}, errLate
	}
	return things.Result{}, errors.New("this part of Mini Host crashed, the others went on")
}

// Collect asks the readers side by side, each with its own limit, and joins the answers.
func Collect(ctx context.Context, names []string, limit time.Duration, read func(context.Context, string) (things.Result, error)) Report {
	rep := Report{SchemaVersion: 1, At: clock(), Readers: make([]Took, len(names)), Gaps: []things.Gap{}}
	results := make([]things.Result, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() {
			c, stop := context.WithTimeout(ctx, limit)
			defer stop()
			start := time.Now()
			res, err := read(c, name)
			if err != nil {
				res = things.Result{Gaps: []things.Gap{{What: looksAt[name], Why: err.Error()}}}
			}
			results[i], rep.Readers[i] = res, Took{name, err == nil, time.Since(start).Milliseconds()}
		})
	}
	wg.Wait()
	for i, r := range results {
		if names[i] == "use" {
			r.Gaps = perRange(r.Gaps)
		}
		rep.Gaps = append(rep.Gaps, r.Gaps...)
	}
	all := things.Result{At: rep.At, Things: linkMachines(join(results), rep.At)}
	all.Sort()
	rep.At, rep.Things = all.At, all.Things
	for _, t := range rep.Things {
		for i, f := range t.Facts {
			if f.Old(rep.At) && slices.Contains(changing, f.Name) {
				t.Facts[i].Look = ""
			}
		}
	}
	slices.SortStableFunc(rep.Gaps, func(a, b things.Gap) int { return strings.Compare(a.What, b.What) })
	return rep
}

// Worked says if at least one reader gave an answer.
func (r Report) Worked() bool {
	return slices.ContainsFunc(r.Readers, func(t Took) bool { return t.OK })
}

// join makes one list with one ID for this machine, and links the things.
func join(results []things.Result) []things.Thing {
	all, at, linked := things.Result{Things: []things.Thing{}}, map[string]int{}, false
	for _, r := range results {
		for _, t := range r.Things {
			if slices.ContainsFunc(t.Facts, func(f things.Fact) bool { return f.Name == "this_mac" && string(f.Value) == "true" }) {
				t.ID = This // the reader of the network knows it by its hardware address
			}
			switch t.Kind {
			case "port", "firewall", "volume", "program", "use", "job":
				t.On = cmp.Or(t.On, This)
			}
			// A copy far away does not stand on the machine it belongs to: its fact "machine" is the link.
			linked = linked || t.On == This || t.Kind == "copy"
			i, there := at[t.ID]
			if !there {
				at[t.ID], all.Things = len(all.Things), append(all.Things, t)
				continue
			}
			old := &all.Things[i]
			for _, f := range t.Facts {
				if !slices.ContainsFunc(old.Facts, func(o things.Fact) bool { return o.Name == f.Name }) {
					old.Facts = append(old.Facts, f)
				}
			}
		}
	}
	if _, there := at[This]; linked && !there { // no link leads nowhere, also with --only
		all.Things = append(all.Things, things.Thing{ID: This, Kind: "machine", Name: "This machine"})
	}
	return all.Things
}

// perRange makes one gap of all counters that miss the same time.
func perRange(gaps []things.Gap) (out []things.Gap) {
	at := map[string]int{}
	for _, g := range gaps {
		i := max(strings.LastIndex(g.What, " in the last "), strings.LastIndex(g.What, " from "))
		if i < 0 || strings.HasPrefix(g.What, "Use in ") {
			out = append(out, g)
			continue
		}
		counter, span := g.What[:i], g.What[i:]
		if strings.HasPrefix(span, " in ") {
			g.Why, g.Right = "there are no two samples close enough to compare", use.HowToSample
		}
		if n, there := at[span]; there {
			out[n].What = strings.TrimSuffix(out[n].What, span) + ", " + counter + span
			continue
		}
		at[span], out = len(out), append(out, g)
	}
	return out
}
