package ports

import (
	"context"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

// Held is one port that one program holds at one address.
type Held struct {
	PID, Port int
	Program   string // the name that macOS itself has for it
	Address   string // "*" for every address
	ThisMac   bool   // only this Mac can come in
}

// Site is a web address with what answers behind it.
type Site struct {
	Name string
	PIDs []int
}

// Look gives the ports and the sites with the programs behind them. It connects to nothing, so it knows no certificate.
func (r Reader) Look(ctx context.Context, env things.Env) (held []Held, web []Site, _ []things.Gap) {
	g, s := &gaps{}, sites{}
	lsof := listen(ctx, env)
	jobs := start(ctx, smallMax, func(c context.Context) probe.CmdResult { return env.Run(c, "/bin/launchctl", "list") })
	list, broken := lsof(g)
	r.settings(ctx, env, list, parseJobs(jobs()), s, g)
	var ips []netip.Addr
	for _, p := range list {
		for i, ip := range p.ips {
			if pid, err := strconv.Atoi(p.pids[i]); err == nil {
				held = append(held, Held{pid, p.n, p.name, strings.Trim(p.addrs[i], "[]"), reachOf(ip) == thisMac})
				ips = append(ips, ip)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s)) {
		if strings.Contains(name, "*") {
			continue // a pattern is no address that a person can open
		}
		one := Site{Name: name}
		for _, to := range s[name].leads {
			num, local, is, err := behind(to)
			seen := false
			for i, h := range held {
				if err == nil && strconv.Itoa(h.Port) == num && is(ips[i]) {
					one.PIDs, seen = append(one.PIDs, h.PID), true
				}
			}
			if err == nil && local && !seen && !broken {
				g.add("what answers behind", name, nobody, admin)
			}
		}
		slices.Sort(one.PIDs)
		one.PIDs = slices.Compact(one.PIDs)
		web = append(web, one)
	}
	return held, web, *g
}
