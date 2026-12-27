// Package found reads what is on the home network: what says its own name, what
// is only there, and the router. It asks and listens, it never logs in anywhere.
package found

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

const (
	whole      = 25 * time.Second
	browseTime = 4 * time.Second
	askTime    = 3 * time.Second // the list of types, one lookup, one address, the router
	tableTime  = 2 * time.Second // arp and route answer at once
	perType    = 32              // names looked up for one type of service
	mostOutput = 4 << 20         // of one command, in bytes

	whatAge  = 24 * time.Hour  // KINDS.md, "What it is"
	thereAge = 5 * time.Minute // KINDS.md has no row for an address: taken from "How many devices"

	GateKey      = "gateway"   // the last known router
	StartKey     = "first run" // of the store: the first run with all sources: what it found is not new
	dnssd        = "/usr/bin/dns-sd"
	localNetwork = "Local Network, in System Settings, Privacy & Security"
)

// Seen is what the store keeps for one key.
type Seen struct {
	ID    string    `json:"id"`
	First time.Time `json:"first_seen"`
	// Last is written once a day, so that the store does not change with each read. Zero: not since this was added.
	Last time.Time `json:"last_seen,omitzero"`
}

// Store remembers things between runs. A key is a hardware address or a host name.
// One thing has several keys, so its ID stays when one of them changes.
type Store interface {
	Load() (map[string]Seen, error)
	Save(map[string]Seen) error
}

// Reader fulfils things.Reader. Without a Store nothing has a first_seen.
type Reader struct {
	Store Store
	Own   []string // the IPv4 addresses of this Mac at home, not those for its virtual machines
	Ask   string   // where the question for the router goes, tests change it
}

func (*Reader) Name() string { return "found" }

type scan struct {
	ctx  context.Context
	env  things.Env
	mu   sync.Mutex
	gaps []things.Gap
	// short says that a whole source is missing in this run.
	short bool
	// silent are the names that did not say their machine.
	silent []string
}

func (s *scan) gap(what, why, right string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gaps = append(s.gaps, things.Gap{What: what, Why: why, Right: right})
}

// run gives the output, and why it is missing or not whole. dns-sd always ends by
// its time limit.
// The error text of the command is left out: it can hold names.
func (s *scan) run(limit time.Duration, name string, args ...string) (out, why string) {
	ctx, cancel := context.WithTimeout(s.ctx, limit)
	defer cancel()
	r := s.env.Run(ctx, name, args...)
	late := errors.Is(r.Err, context.DeadlineExceeded) || errors.Is(r.Err, context.Canceled)
	tool := path.Base(name)
	if len(r.Stdout) > mostOutput {
		s.gap("the end of what "+tool+" printed", "it is longer than such an answer can be", "")
		r.Stdout = r.Stdout[:mostOutput]
	}
	switch {
	case r.Err != nil && !late:
		return "", tool + " could not be started"
	case r.Err == nil && r.ExitCode != 0:
		return "", tool + " stopped with an error"
	case late && r.Stdout == "":
		return "", tool + " gave no answer in time"
	case late && name != dnssd:
		return r.Stdout, tool + " did not finish in time"
	}
	return r.Stdout, ""
}

// each does all at the same time and waits.
func each(n int, do func(int)) {
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { do(i) })
	}
	wg.Wait()
}

func (r *Reader) Read(ctx context.Context, env things.Env) (things.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, whole)
	defer cancel()
	s := &scan{ctx: ctx, env: env}
	res := things.Result{Reader: r.Name(), At: env.Now(), Things: []things.Thing{}}
	gate := make(chan gateway, 1)
	go func() { gate <- s.router(cmp.Or(r.Ask, "239.255.255.250:1900")) }()
	names := s.services()
	out, why := s.run(tableTime, "/usr/sbin/arp", "-an")
	if why != "" {
		s.gap("things that do not say their name", why, "")
		s.short = true
	}
	name, _ := s.run(tableTime, "/usr/sbin/scutil", "--get", "LocalHostName") // without it the addresses are enough
	for _, b := range r.remember(s, names, mine(names, parseARP(out), r.Own, name), <-gate, res.At) {
		res.Things = append(res.Things, b.thing(res.At))
	}
	slices.SortFunc(s.gaps, func(a, b things.Gap) int { return strings.Compare(a.What, b.What) })
	res.Gaps = s.gaps
	res.Sort()
	return res, nil
}

// services asks who offers what, then where each one lives.
func (s *scan) services() (all []*box) {
	types := wanted
	if out, why := s.run(askTime, dnssd, "-B", "_services._dns-sd._udp", "local."); why != "" {
		s.gap("the list of service types", why, "")
		s.short = true
	} else {
		have := parseBrowse(s.ctx, out)
		if len(have) == 0 {
			s.gap("names on the network", "nothing said its name, or macOS holds the answers back", localNetwork)
			s.short = true // the first start of all can be before the person gives the right
		}
		types = slices.DeleteFunc(slices.Clone(wanted), func(t string) bool { return !slices.Contains(have, t) })
	}
	silent := 0
	each(len(types), func(i int) {
		out, why := s.run(browseTime, dnssd, "-B", types[i]+"._tcp", "local.")
		if why != "" {
			s.gap("who offers "+types[i][1:], why, "")
		}
		names := parseBrowse(s.ctx, out)
		if more := len(names) - perType; more > 0 {
			s.gap(fmt.Sprintf("%d more that offer %s", more, types[i][1:]), fmt.Sprintf("only %d are looked up in one run", perType), "")
			names = names[:perType]
		}
		each(len(names), func(j int) {
			out, _ := s.run(askTime, dnssd, "-L", names[j], types[i]+"._tcp", "local.")
			host, txt := parseLookup(out)
			var ips []string
			if host != "" {
				out, _ = s.run(askTime, dnssd, "-G", "v4", host)
				ips = parseAddresses(out)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if host != "" {
				all = append(all, &box{hosts: []string{host}, ips: ips, svcs: []service{{types[i], names[j], txt}}})
			} else {
				s.silent = append(s.silent, service{kind: types[i], name: names[j]}.key())
			}
			if len(ips) == 0 {
				silent++
			}
		})
	})
	if silent > 0 {
		s.gap(fmt.Sprintf("the machine or the address of %d names", silent), "they did not answer in time or not in a usable way, so a machine can be there twice", "")
	}
	return all
}

// remember joins what was found and gives each box its ID and the time it was first seen.
func (r *Reader) remember(s *scan, names, table []*box, gate gateway, at time.Time) []*box {
	seen, store := map[string]Seen{}, r.Store
	if store != nil {
		old, err := store.Load()
		if err != nil {
			s.gap("when each thing was first seen", "the list of earlier runs could not be read", "")
			store = nil // to save now would lose that list
		}
		maps.Copy(seen, old)
		forgetMadeUp(seen)
	}
	boxes, liars := join(names, table, gate, seen)
	for _, host := range liars {
		s.gap("the address of "+host, "it answers with addresses of other machines", "")
	}
	start, full := seen[StartKey]
	if !full && !s.short {
		seen[StartKey] = Seen{ID: StartKey, First: at}
	} else if !full && store != nil {
		s.gap("which machines are new here", "no run so far had all its sources, so there is nothing to compare with", "")
	}
	for _, k := range s.silent {
		if _, ok := seen[k]; !ok && !full { // it was there at the start, so it is not new when it speaks
			seen[k] = Seen{ID: StartKey, First: at}
		}
	}
	identify(boxes, seen, at)
	for _, b := range boxes {
		for _, k := range b.keys {
			if v := seen[k]; at.Sub(v.Last) >= 24*time.Hour || at.Before(v.Last) {
				v.Last = at
				seen[k] = v
			}
		}
	}
	passing := 0
	for _, b := range boxes {
		if b.passing {
			delete(seen, b.keys[0]) // the address can be of another thing tomorrow
			passing++
		}
		if store == nil || b.passing {
			b.first = time.Time{}
		} else if full && b.first.After(start.First) && at.Sub(b.first) < whatAge && !b.own {
			b.look = "This is on your network for the first time: say if it is yours."
			if b.borrowed {
				b.look = "A name that you know is on a machine that is new here: say if it is yours."
			}
		}
	}
	if passing > 0 {
		what, why := fmt.Sprintf("if %d things are new here", passing), "they say no name, and their hardware address is hidden or made up"
		if passing == 1 {
			what, why = "if 1 thing is new here", "it says no name, and its hardware address is hidden or made up"
		}
		s.gap(what, why, "")
	}
	if store != nil && store.Save(seen) != nil {
		s.gap("what is new, in the next run", "the list could not be written", "")
	}
	return boxes
}

// identify finds each box in seen by its surest key and adds the keys that are new.
// What seen says of a key is never replaced because of a join: a false answer
// in one run would else stay. Only a box that turns out to be apart gets its own ID.
func identify(boxes []*box, seen map[string]Seen, at time.Time) {
	earliest, used := map[string]time.Time{}, map[string]bool{}
	for _, v := range seen {
		if t, ok := earliest[v.ID]; !ok || v.First.Before(t) {
			earliest[v.ID] = v.First
		}
	}
	most := 0
	for _, b := range boxes {
		most = max(most, len(b.keys))
		b.known = !slices.ContainsFunc(b.keys, func(k string) bool { return seen[k].ID == "" })
	}
	for _, named := range []bool{true, false} { // first the one that the ID was made from
		for i := range most { // the surest keys of all boxes first
			for _, b := range boxes {
				if i < len(b.keys) && b.id == "" {
					v, ok := seen[b.keys[i]]
					if ok && !used[v.ID] && (!named || b.known && v.ID == "machine:"+b.keys[i]) {
						b.id, used[v.ID] = v.ID, true
					}
				}
			}
		}
	}
	for _, b := range boxes {
		apart, since := b.known && b.id == "", at
		for _, v := range b.svcs {
			if early, ok := seen[v.key()]; ok && early.First.Before(since) {
				since = early.First
			}
		}
		maybe := since.Before(at) // a name that had not said its machine: it can be another one
		if b.first = since; b.id == "" {
			for b.id = "machine:" + b.keys[0]; used[b.id]; {
				b.id += "-2"
			}
			used[b.id] = true
		} else {
			b.first, maybe = earliest[b.id], false
		}
		for _, k := range b.keys {
			v, ok := seen[k]
			if apart && !v.First.After(b.first) {
				b.first, maybe = v.First, false
			}
			if !ok || apart {
				seen[k] = Seen{ID: b.id, First: cmp.Or(v.First, since)}
			}
			b.borrowed = b.borrowed || ok && !apart && v.ID != b.id
		}
		if maybe {
			seen["maybe:"+b.id] = Seen{ID: StartKey, First: at}
		}
		_, b.maybe = seen["maybe:"+b.id]
		if b.gate { // so the router keeps its ID in a run without arp
			seen[GateKey] = Seen{ID: b.id, First: b.first}
		}
	}
	for _, b := range boxes {
		for _, v := range b.svcs { // it said its machine: another one with this name later is new
			delete(seen, v.key())
		}
	}
}
