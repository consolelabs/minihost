// Package machines tells what the last `minihost fleet status` knew about the other machines.
// It opens no connection and holds no key: only the program that wrote the answers does.
package machines

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/fleet"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

const (
	prefix = "machine:" // then the id in minihost.toml, which has no dot and no colon

	ageState  = 15 * time.Minute // STATE-MACHINES.md: the app calls an answer old after that
	ageDisk   = time.Hour        // KINDS.md
	ageBackup = 24 * time.Hour
	ahead     = time.Minute // a saved time later than this Mac's clock by more is not believed

	older     = "The helper on the laptop is older or could not read it"
	hubSilent = "The Hub did not say it"
	status    = "minihost fleet status"
)

// Reader fulfils things.Reader.
type Reader struct{ Config *config.Config }

// Ours says if a thing is a machine of the config. The IDs of the reader found have a dot or a colon, but for two words.
func Ours(t things.Thing) bool {
	id, ok := strings.CutPrefix(t.ID, prefix)
	return ok && id != "this" && id != "gateway" && config.ValidFleetID(id)
}

// Name of the reader in a result.
func (Reader) Name() string { return "machines" }

// asks gives `fleet status --last` the one thing it needs, commands. The other methods stay nil on purpose:
// a call of one would mean that it does more than to print what it saved.
type asks struct {
	probe.CmdRunner
	env things.Env
}

func (a asks) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	return a.env.Run(ctx, name, args...)
}

// Read gives one thing for each machine of the config, but not for this Mac: the other readers see it themselves.
func (r Reader) Read(ctx context.Context, env things.Env) (res things.Result, _ error) {
	res = things.Result{Reader: r.Name(), At: env.Now()}
	defer func() { res.Sort() }()
	if !slices.ContainsFunc(fleet.Nodes(r.Config), func(n fleet.Node) bool { return n.Access != fleet.AccessFull }) {
		return res, nil
	}
	rep, _, err := fleet.Status(ctx, r.Config, fleet.Options{Runner: asks{env: env}, Home: env.Home, Now: res.At, Last: true})
	if err != nil { // its text can hold names and addresses
		res.Gaps = []things.Gap{{What: "Other machines", Why: "Their names could not be checked on this Mac, `" + status + " --last` says why"}}
		return res, nil
	}
	tailnet := map[string]string{}
	for _, d := range r.Config.Devices {
		tailnet[d.ID] = d.TailscaleName
	}
	names := map[string]int{}
	for _, v := range rep.Nodes {
		names[v.Name]++
	}
	for _, v := range rep.Nodes {
		if names[v.Name] > 1 { // a gap says which machine it means only by the name
			v.Name += " (" + v.ID + ")"
		}
		m := machine{Thing: things.Thing{ID: prefix + v.ID, Kind: "machine", Name: v.Name}, now: res.At}
		if v.Access != fleet.AccessFull && !Ours(m.Thing) { // its facts would land on this Mac or on the router
			m.gap("All", "Mini Host uses the id "+v.ID+" itself, so give the machine another one in minihost.toml")
			res.Gaps = append(res.Gaps, m.gaps...)
			continue
		}
		if v.Access != fleet.AccessLiveness && tailnet[v.ID] != "" { // a rented server is compared with nothing at home
			m.fact("tailscale_name", tailnet[v.ID], "", things.Told, "minihost.toml", res.At, 0)
		}
		if tried, _ := m.times(v); tried.After(m.now.Add(ahead)) {
			m.gap("The saved answer", "Its time is ahead of the clock of this Mac"+
				map[bool]string{true: ", so the word of Watchkeeper does not count"}[v.Access == fleet.AccessLiveness]) // the app knows a rented server by this name
		} else if v.Access == fleet.AccessLiveness {
			m.server(v)
		} else if v.Access != fleet.AccessFull {
			m.node(v)
		} else {
			continue
		}
		res.Things, res.Gaps = append(res.Things, m.Thing), append(res.Gaps, m.gaps...)
	}
	clusters(r.Config.Things.Cluster, &res)
	return res, nil
}

// clusters adds the groups that the settings name, and says in each of their machines what it stands in.
func clusters(all []config.ClusterSpec, res *things.Result) {
	names := map[string]bool{}
	for _, c := range all {
		id, count := "cluster:"+c.Name, 0
		gap := func(why string) {
			res.Gaps = append(res.Gaps, things.Gap{What: strings.TrimSpace("The cluster " + c.Name), Why: why})
		}
		if c.Name == "" || names[c.Name] {
			gap(map[bool]string{true: "It has no name in minihost.toml", false: "Two have this name in minihost.toml, so only the first one counts"}[c.Name == ""])
			continue
		}
		names[c.Name] = true
		for _, m := range c.Machines {
			if i := slices.IndexFunc(res.Things, func(t things.Thing) bool { return t.ID == prefix+m }); i < 0 {
				gap(m + " is no other machine of minihost.toml that can be shown")
			} else if res.Things[i].On != "" {
				gap(m + " stands in it twice or in another one too, so it counts once")
			} else {
				res.Things[i].On, count = id, count+1
			}
		}
		if count == 0 {
			gap("It has no machine that can be shown")
			continue
		}
		t := things.Thing{ID: id, Kind: "cluster", Name: c.Name}
		if c.Agree > 0 && c.Agree <= len(c.Machines) {
			t.Facts = []things.Fact{{Name: "agree", Value: things.Val(c.Agree), Sure: things.Told, Source: "minihost.toml", At: res.At}}
		} else if c.Agree != 0 {
			gap(fmt.Sprintf("%d of its %d machines cannot agree", c.Agree, len(c.Machines)))
		}
		res.Things = append(res.Things, t)
	}
}

type machine struct {
	things.Thing
	now  time.Time
	gaps []things.Gap
}

func (m *machine) gap(what, why string) {
	m.gaps = append(m.gaps, things.Gap{What: what + " of " + m.Name, Why: why})
}

func (m *machine) fact(name string, v any, unit string, sure things.Sure, source string, at time.Time, age time.Duration) *things.Fact {
	m.Facts = append(m.Facts, things.Fact{Name: name, Value: things.Val(v), Unit: unit, Sure: sure, Source: source, At: at, MaxAge: age})
	return &m.Facts[len(m.Facts)-1]
}

// times gives when somebody tried to read the machine, and when its last good answer was true. Zero is never.
func (m *machine) times(v fleet.NodeView) (tried, good time.Time) {
	tried, _ = time.Parse(time.RFC3339, word(v.ReadAt))
	if good, _ = time.Parse(time.RFC3339, word(v.AsOf)); good.After(tried) { // the clock of the other side
		good = tried
	}
	return tried, good
}

func word(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// server is a machine that only Watchkeeper speaks about: up or down, and when it was last heard.
func (m *machine) server(v fleet.NodeView) {
	tried, at := m.times(v)
	why, age := map[string]string{"no_answer": "Watchkeeper did not answer",
		"watch_key_refused": "Watchkeeper refused the key of this Mac"}[word(v.Reason)], ageState
	if v.Alive == nil || tried.IsZero() {
		m.gap("The state", cmp.Or(why, "There is no saved answer of Watchkeeper that can be used"))
		return
	}
	if at.IsZero() {
		m.gap("The last sign of life", "Watchkeeper never heard it")
		at = tried
	}
	if why == "" { // the word is as new as the answer of Watchkeeper, not as the last sign of life
		age += min(tried.Sub(at), 100*365*24*time.Hour) // a time of long ago must not run over
	} else {
		m.gap("News", why+", so its last word stays")
	}
	f := m.fact("alive", *v.Alive, "", things.Said, "Watchkeeper", at, age)
	if !*v.Alive && !f.Old(m.now) {
		f.Look = m.Name + " is down, says Watchkeeper."
	}
}

// node is a machine that this Mac may ask, or that the Hub speaks about.
func (m *machine) node(v fleet.NodeView) {
	tried, good := m.times(v)
	if v.Access == fleet.AccessNone {
		m.gap("The state", "The settings give Mini Host no right to read it")
		return
	} else if v.State == fleet.Unread || tried.IsZero() {
		m.fact("state", fleet.Unread, "", things.Read, status+" --last", m.now, 0)
		m.gap("The state", "There is no saved answer that can be used, `"+status+"` makes a new one")
		return
	}
	// The state is as new as the last try, all else as the last good answer.
	f := m.fact("state", v.State, "", things.Read, status+" --last", tried, ageState)
	if reason := word(v.Reason); reason != "" {
		if v.State == fleet.Refused {
			f.Look = fmt.Sprintf("%s cannot be read (%s), and that does not end by itself.", m.Name, reason)
		}
		m.fact("reason", reason, "", things.Read, status+" --last", tried, ageState)
	}
	switch {
	case good.IsZero():
		m.gap("All but the state", "It never gave a good answer")
	case v.Access == fleet.AccessJobs:
		m.laptop(v, good)
	case v.Runner == nil:
		m.gap("The runner", hubSilent)
	default:
		m.runner(*v.Runner, good)
	}
}

func (m *machine) laptop(v fleet.NodeView, at time.Time) {
	const source = "minihost node status over ssh"
	if v.Load != nil {
		m.fact("load", v.Load.Load1, "", things.Read, source, at, ageState)
		m.fact("cores", v.Load.Cores, "", things.Read, source, at, 0)
	} else {
		m.gap("The load", older)
	}
	if i := slices.IndexFunc(v.Disks, func(d fleet.Disk) bool { return d.Mount == "/" }); i >= 0 {
		m.fact("disk_used", v.Disks[i].UsedPct, "percent", things.Read, source, at, ageDisk)
	} else {
		m.gap("The disk", older)
	}
	if f := v.LastBackup; told(m, "The last backup", f) {
		if done, err := time.Parse(time.RFC3339, *f.Value); err != nil || done.After(at.Add(ahead)) {
			m.gap("The last backup", "Its time is ahead of the clock of this Mac")
		} else {
			m.fact("last_backup", *f.Value, "", things.Read, source, at, ageBackup)
		}
	}
	if f := v.MemoryFree; told(m, "The free memory", f) {
		m.fact("memory_free", *f.Value, "percent", things.Read, source, at, ageState)
	}
	if f := v.VMs; told(m, "The virtual machines", f) {
		m.fact("virtual_machines", *f.Value, "", things.Read, source, at, ageState)
	}
	if off := v.ClockOff / 60; off != 0 {
		m.gap("The clock", fmt.Sprintf("It is %d minutes %s the clock of this Mac, so the times here are those of this Mac",
			max(off, -off), map[bool]string{true: "ahead of", false: "behind"}[off > 0]))
	}
}

// told says if the laptop gave this fact. All that is missing becomes a gap: it is never 0 and never "None".
func told[T any](m *machine, what string, f *fleet.Fact[T]) bool {
	if f == nil {
		m.gap(what, older)
		return false
	} else if f.Why != "" || f.Value == nil {
		m.gap(what, cmp.Or(f.Why, older))
	}
	return f.Value != nil
}

func (m *machine) runner(r fleet.Runner, at time.Time) {
	switch { // the Hub keeps the last state of a runner that is gone
	case !r.Connected:
		r.State = "offline"
	case r.Draining:
		r.State = "draining"
	case r.Paused:
		r.State = "paused"
	}
	for _, f := range [][3]string{{"runner_state", r.State, "The state of the runner"}, {"runner_disk", r.Disk, "The disk"}} {
		if f[1] == "unknown" {
			m.gap(f[2], hubSilent)
		} else {
			m.fact(f[0], f[1], "", things.Said, "Runnerpool Hub", at, ageState)
		}
	}
	if r.RunningJobs != nil {
		m.fact("running_jobs", *r.RunningJobs, "", things.Said, "Runnerpool Hub", at, ageState)
	} else {
		m.gap("The number of running jobs", hubSilent)
	}
}
