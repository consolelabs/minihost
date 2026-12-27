package agent

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/fleet"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/home"
	"github.com/consolelabs/minihost/internal/topology"
)

func (s *Server) ask(into any, args ...string) bool {
	return json.Unmarshal(s.Ask(append(args, "--json", "--timeout", "30s")...), into) == nil
}

// status and fleet are read by two parts. --last asks no other machine: the app does that, and each row says from when it is.
func (s *Server) status(a *Answer) (st probe.HostStatus) {
	if !s.ask(&st, "status", "--kept") {
		a.NotRead = append(a.NotRead, "this Mac: Mini Host gave no answer")
	}
	return st
}

func (s *Server) fleet(a *Answer) (rep fleet.Report) {
	if !s.ask(&rep, "fleet", "status", "--last") {
		a.NotRead = append(a.NotRead, "the other machines: Mini Host gave no answer")
	}
	return rep
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *Server) machines(a *Answer) {
	st, rep := s.status(a), s.fleet(a)
	kept := 0
	a.NotRead = append(append(a.NotRead, s.told(&kept, st.ErrorsOf["machine"])...), s.told(&kept, st.ErrorsOf["disks"])...)
	a.NotRead = append(a.NotRead, vaultCount(kept)...)
	if st.CheckedAt != "" {
		a.Rows = append(a.Rows, s.here(a, st))
	}
	for _, n := range rep.Nodes {
		if n.Access == fleet.AccessFull {
			continue // this Mac, read above
		}
		r := Row{Name: n.Name, State: string(n.State), At: deref(n.AsOf), NeedsLook: n.State == fleet.Old || n.State == fleet.Refused || n.Alive != nil && !*n.Alive}
		if n.State == fleet.Unread || n.AsOf == nil {
			r.State, a.NotRead = "not read", append(a.NotRead, n.Name)
		}
		if n.Reason != nil {
			r.Facts = append(r.Facts, s.reason("reason: "+strings.ReplaceAll(*n.Reason, "_", " ")))
		}
		if n.Load != nil {
			r.Facts = append(r.Facts, fmt.Sprintf("load %.1f on %d cores", n.Load.Load1, n.Load.Cores))
		}
		for _, d := range n.Disks {
			r.Facts = append(r.Facts, fmt.Sprintf("disk %s is %d%% full", d.Mount, d.UsedPct))
		}
		a.Rows = append(a.Rows, r)
	}
}

// here is this Mac, with its disks and its memory.
func (s *Server) here(a *Answer, st probe.HostStatus) Row {
	r := Row{Name: st.Host, State: "up", At: st.CheckedAt, Facts: []string{"the Mac that answers"}}
	if len(st.ErrorsOf["machine"]) == 0 {
		r.Facts = append(r.Facts, fmt.Sprintf("load %.1f on %d cores", st.Metrics.Load1, st.CoreCount), fmt.Sprintf("swap %.0f of %.0f MB used", st.Metrics.SwapUsedMB, st.Metrics.SwapTotalMB))
	}
	for _, d := range st.Disks {
		if d.UsedPct != nil {
			r.Facts = append(r.Facts, fmt.Sprintf("disk %s is %d%% full", d.Volume, *d.UsedPct))
		}
		if d.NotRead || d.UsedPct == nil {
			a.NotRead = append(a.NotRead, "disk "+d.Volume)
		} else if !d.OK {
			r.NeedsLook, r.Facts = true, append(r.Facts, "disk "+d.Volume+" is not connected as planned")
		}
	}
	var inside home.Report
	hasMemory := false
	s.ask(&inside, "things", "--only", "inside")
	for _, t := range inside.Things {
		for _, f := range t.Facts {
			if t.ID == home.This && strings.HasPrefix(f.Name, "memory") {
				r.Facts, r.NeedsLook, hasMemory = append(r.Facts, factText(f, inside.At)), r.NeedsLook || f.Look != "", true
			}
		}
	}
	if !hasMemory { // the gaps of this reader name programs too, so they stay in
		a.NotRead = append(a.NotRead, "memory")
	}
	return r
}

func (s *Server) jobs(a *Answer, only string) {
	st, rep := s.status(a), s.fleet(a)
	kept := 0
	set, _ := s.Settings()
	if !set.Read[Logs] {
		a.NotRead = append(a.NotRead, "the ends of the logs: the person did not share them")
	}
	add := func(on, at string, j probe.JobRow) {
		if s.isVault(j.Name) || s.isVault(j.ID) {
			kept++
		} else if only == "" || only == j.Name || only == j.ID {
			a.Rows = append(a.Rows, s.job(on, at, j, only != "", set.Read[Logs]))
		}
	}
	for _, g := range st.Groups {
		for _, j := range g.Rows {
			add(st.Host, st.CheckedAt, j)
		}
	}
	nodes := map[string]fleet.NodeView{}
	for _, n := range rep.Nodes {
		nodes[n.ID] = n
		if n.UnknownJobs > 0 {
			a.NotRead = append(a.NotRead, fmt.Sprintf("%d jobs of %s", n.UnknownJobs, n.Name))
		}
	}
	for _, g := range rep.Groups {
		for _, r := range g.Rows {
			if n := nodes[r.Node]; n.Access != fleet.AccessFull {
				r.Job.LogPath = "" // it is a path of the other machine
				add(n.Name, deref(n.AsOf), r.Job)
			}
		}
	}
	a.NotRead = append(a.NotRead, s.told(&kept, st.ErrorsOf["jobs"])...)
	for _, name := range st.NotSetUp {
		if name != "disk_links" && name != "tailnet" { // a name of host-tools.toml
			a.NotRead = append(a.NotRead, name+": not set up on this Mac")
		}
	}
	a.NotRead = append(a.NotRead, vaultCount(kept)...)
	if len(a.Rows) == 0 {
		a.NotRead = append(a.NotRead, "no job was found"+map[bool]string{true: " with this name"}[only != ""])
	}
}

func (s *Server) job(on, at string, j probe.JobRow, whole, logs bool) Row {
	r := Row{Name: j.Name, On: on, State: j.State, At: at, NeedsLook: j.State == "failed"}
	if len(j.LastRuns) > 0 {
		last := slices.MaxFunc(j.LastRuns, func(x, y probe.JobRunRecord) int { return cmp.Compare(unix(x.Start), unix(y.Start)) })
		r.At = last.Start
		r.Facts = append(r.Facts, "last run "+r.At)
		if last.DurationSec != nil {
			r.Facts = append(r.Facts, fmt.Sprintf("it took %d seconds", *last.DurationSec))
		}
	} else if j.LastResult != nil {
		r.At = j.LastResult.SeenAt.UTC().Format(time.RFC3339)
		r.Facts = append(r.Facts, "ended at "+r.At+" or before")
	}
	if j.LastExitCode != nil {
		r.Facts = append(r.Facts, fmt.Sprintf("last exit %d", *j.LastExitCode))
	} else if !j.Running {
		r.Facts = append(r.Facts, "last result: not read")
	}
	for _, f := range [][2]string{{"", s.reason(strings.ReplaceAll(j.Failure, "_", " "))}, {"missed the run of ", j.MissedRun}, {"next run ", j.NextRun}} {
		if f[1] != "" {
			r.Facts = append(r.Facts, f[0]+f[1])
		}
	}
	if j.LogPath != "" && (r.NeedsLook || whole) && logs {
		var why string
		if r.Log, why = s.logTail(j.LogPath, map[bool]int{true: 40, false: 8}[whole]); why != "" {
			r.Facts = append(r.Facts, why)
		}
	}
	return r
}

// told gives the errors of a reader. It leaves out what names the password vault, and counts it.
func (s *Server) told(kept *int, texts []string) []string {
	out := []string{}
	for _, text := range texts {
		if s.isVault(text) {
			*kept++
		} else {
			out = append(out, s.reason(text))
		}
	}
	return out
}

func vaultCount(kept int) []string {
	if kept == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%d left out, because they belong to a password vault", kept)}
}

// toldFacts are the facts of a service, an address or a copy that go out. A reader that learns more tells nothing new here by itself.
var toldFacts = map[string]bool{"machine": true, "port": true, "reach": true, "leads_to": true, "days_left": true, "issuer": true, "place": true, "last_good": true, "last_failed": true, "complete": true, "tested": true}

func (s *Server) things(a *Answer, readers string, kinds ...string) {
	var rep home.Report
	if !s.ask(&rep, "things", "--only", readers) {
		a.NotRead = append(a.NotRead, a.Part+": Mini Host gave no answer")
		return
	}
	kept := 0
	for _, t := range rep.Things {
		leads := t.Needs
		for _, f := range t.Facts {
			if f.Name == "leads_to" {
				leads = append(leads, list(f)...)
			}
		}
		if !slices.Contains(kinds, t.Kind) {
			continue
		} else if s.isVault(t.ID) || s.isVault(t.Name) || t.Kind == "site" && slices.ContainsFunc(leads, s.isVault) {
			kept++
			continue
		}
		r, hasDate := Row{Name: t.Name, State: t.Kind}, t.Kind != "copy"
		if len(t.Needs) > 0 {
			r.Facts = append(r.Facts, "needs "+strings.Join(s.without(t.Needs), ", "))
		}
		for _, f := range t.Facts {
			if f.At.UTC().Format(time.RFC3339) > r.At {
				r.At = f.At.UTC().Format(time.RFC3339)
			}
			hasDate = hasDate || f.Name == "last_good"
			if !toldFacts[f.Name] {
				continue
			} else if f.Name == "machine" {
				_ = json.Unmarshal(f.Value, &r.On)
				r.On = strings.Replace(strings.TrimPrefix(r.On, "machine:"), "this", "this Mac", 1)
				continue
			}
			if v := list(f); v != nil {
				f.Value = things.Val(strings.Join(s.without(v), ", "))
			}
			r.Facts, r.NeedsLook = append(r.Facts, factText(f, rep.At)), r.NeedsLook || f.Look != ""
		}
		if !hasDate {
			r.NeedsLook, r.Facts = true, append(r.Facts, "last good copy: not read")
		}
		a.Rows = append(a.Rows, r)
	}
	for _, g := range rep.Gaps { // only the readers of this part were asked, so each gap is about it
		a.NotRead = append(a.NotRead, s.told(&kept, []string{g.What + ": " + g.Why})...)
	}
	a.NotRead = append(a.NotRead, vaultCount(kept)...)
}

func (s *Server) without(list []string) []string {
	return slices.DeleteFunc(slices.Clone(list), s.isVault)
}

func list(f things.Fact) (v []string) { _ = json.Unmarshal(f.Value, &v); return v }

// factText is one fact in words, with how sure it is.
func factText(f things.Fact, now time.Time) string {
	var v any
	_ = json.Unmarshal(f.Value, &v)
	if n, ok := v.(float64); ok && f.Unit == "bytes" {
		v, f.Unit = fmt.Sprintf("%.1f GB", n/1e9), ""
	}
	text := strings.TrimSpace(fmt.Sprintf("%s: %v %s", strings.ReplaceAll(f.Name, "_", " "), v, f.Unit))
	if f.Sure == things.Guess {
		text += " (a guess)"
	}
	if f.Old(now) {
		text += " (old, from " + f.At.UTC().Format(time.RFC3339) + ")"
	}
	if f.Look != "" {
		text += ". " + f.Look
	}
	return text
}

// devices leaves out the hardware address and the address: a name and a place are enough for a question.
func (s *Server) devices(a *Answer) {
	var rep topology.HomeDevicesReport
	if !s.ask(&rep, "home-devices") || rep.State != "ok" {
		a.NotRead = append(a.NotRead, strings.TrimSuffix("the devices at home: "+s.reason(rep.Reason), ": "))
		return
	}
	for _, d := range rep.Devices {
		r := Row{Name: d.Name, On: d.Point, State: map[bool]string{true: "on now", false: "seen before"}[d.IsOn], At: rep.At}
		if r.Name == "" {
			r.Name = "No name yet"
		}
		if d.Maker != "" {
			r.Facts = append(r.Facts, "made by "+d.Maker)
		}
		if d.Band != "" {
			r.Facts = append(r.Facts, map[bool]string{true: "by cable", false: d.Band + " GHz"}[d.Band == "cable"])
		}
		a.Rows = append(a.Rows, r)
	}
}
