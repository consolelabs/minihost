package fleet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

const wholeLimit = 27 * time.Second

// Options of `minihost fleet status`.
type Options struct {
	Runner                            probe.CmdRunner
	ConfigPath, Home, Version, NodeID string
	Last                              bool          // print the node files, read no node, write nothing
	MiniStatus                        io.Reader     // an answer of `minihost status`, nil when none is handed over
	Air                               *AirOptions   // optional overrides for the SSH reader (tests)
	Watch                             *WatchOptions // optional overrides for the Watchkeeper reader (tests)
	Dial                              dialFunc      // overrides the dialer of the HTTP readers (tests)
	Now                               time.Time
}

// Report is the answer of `minihost fleet status --json`.
type Report struct {
	SchemaVersion int        `json:"schema_version"`
	CheckedAt     string     `json:"checked_at"`
	Nodes         []NodeView `json:"nodes"`
	Groups        []Group    `json:"groups"`
	Errors        []string   `json:"errors"`
	NoSettings    bool       `json:"no_settings,omitempty"` // so no other machine is known
}

// NodeView is one node. A null reason, source or time means there is none.
type NodeView struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Access      Access  `json:"access"`
	State       State   `json:"state"`
	Reason      *string `json:"reason"`
	Source      *string `json:"source"`
	ReadAt      *string `json:"read_at"`
	AsOf        *string `json:"as_of"`
	CLIVersion  string  `json:"cli_version,omitempty"`
	Load        *Load   `json:"load,omitempty"`
	Disks       []Disk  `json:"disks,omitempty"`
	UnknownJobs int     `json:"unknown_jobs,omitempty"`
	Runner      *Runner `json:"runner,omitempty"`
	Alive       *bool   `json:"alive,omitempty"`
	Use         *Use    `json:"use,omitempty"`
	ClockOff    int     `json:"clock_off_s,omitempty"`
	Allowed
}

type Load struct {
	Load1 float64 `json:"load1"`
	Cores int     `json:"cores"`
}

type Disk struct {
	Mount   string `json:"mount"`
	UsedPct int    `json:"used_pct"`
}

// Group is one system with the jobs of every node.
type Group struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Rows  []Row  `json:"rows"`
}

// Row is one job on one node. The node is part of the key, so one label on two nodes is two rows.
type Row struct {
	Key  string       `json:"key"`
	Node string       `json:"node"`
	Job  probe.JobRow `json:"job"`
}

var sources = map[Access]string{AccessFull: "local", AccessJobs: "ssh", AccessRunnerpool: "runnerpool_hub", AccessLiveness: "watchkeeper"}

// Status checks the names in the config against this Mac, reads the nodes and saves what it learned.
// With an error the report has no nodes, and says why in its errors.
func Status(ctx context.Context, cfg *config.Config, opts Options) (*Report, int, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	rep := &Report{SchemaVersion: schemaVersion, CheckedAt: stamp(opts.Now), Nodes: []NodeView{}, Groups: []Group{}, Errors: []string{}}
	if cfg.NoSettings {
		rep.NoSettings = true
		return rep, 0, nil
	}
	refuse := func(err error) (*Report, int, error) {
		rep.Errors = []string{err.Error()}
		return rep, 2, err
	}
	if opts.Home == "" {
		return refuse(errors.New("no home folder for the node files"))
	}
	ctx, cancel := context.WithTimeout(ctx, wholeLimit)
	defer cancel()
	silent, barred, err := checkMachine(ctx, opts.Runner, cfg)
	if err != nil {
		return refuse(err)
	}
	rep.Errors = append(rep.Errors, silent...)
	if opts.Dial == nil {
		opts.Dial = gate.Guarded(barred).DialContext
	}
	nodes := Nodes(cfg)
	if opts.NodeID != "" && !slices.ContainsFunc(nodes, func(n Node) bool { return n.ID == opts.NodeID }) {
		return refuse(fmt.Errorf("no node %q in the config", opts.NodeID))
	}
	files := store{filepath.Join(opts.Home, ".local", "state", "minihost", "fleet")}
	if !opts.Last {
		if err := files.prune(nodes); err != nil {
			rep.Errors = append(rep.Errors, err.Error())
		}
	}
	var selected []Node
	for _, n := range nodes {
		if opts.NodeID == "" || n.ID == opts.NodeID {
			selected = append(selected, n)
		}
	}
	type outcome struct {
		file     nodeFile
		problems []string
	}
	outcomes := make([]outcome, len(selected))
	for i, n := range selected {
		outcomes[i].file = files.load(n)
		if outcomes[i].file.extraUse {
			rep.Errors = append(rep.Errors, n.ID+": "+useExtra)
		}
	}
	if !opts.Last {
		var wg sync.WaitGroup
		for i, n := range selected {
			wg.Add(1)
			go func(i int, n Node, f nodeFile) {
				defer wg.Done()
				outcomes[i].file, outcomes[i].problems = read(ctx, cfg, opts, files, n, f)
			}(i, n, outcomes[i].file)
		}
		wg.Wait()
	}
	code := 0
	for i, n := range selected {
		for _, p := range outcomes[i].problems {
			rep.Errors = append(rep.Errors, n.ID+": "+p)
		}
		if rep.add(n, outcomes[i].file) {
			code = 1
		}
	}
	return rep, code, nil
}

func deviceSpec(cfg *config.Config, id string) config.DeviceSpec {
	for _, d := range cfg.Devices {
		if d.ID == id {
			return d
		}
	}
	return config.DeviceSpec{ID: id}
}

// read asks one node and saves the result. A read that failed changes neither the rows nor their time.
func read(ctx context.Context, cfg *config.Config, opts Options, files store, n Node, f nodeFile) (nodeFile, []string) {
	switch {
	case n.Access == AccessNone:
		return f, nil
	case n.Access == AccessFull && Allow(n.Access, SeeJobs):
		return readMiniNode(ctx, cfg, opts, files, f)
	case n.Access == AccessJobs && Allow(n.Access, SeeJobs) && Allow(n.Access, OpenSSH):
		return readAirNode(ctx, cfg, opts, files, n, f)
	case n.Access == AccessRunnerpool && Allow(n.Access, SeeRunner):
		return readRunnerpoolNode(ctx, cfg, opts, files, n, f)
	case n.Access == AccessLiveness && Allow(n.Access, SeeAlive) && cfg.Fleet.WatchkeeperURL == "":
		return f, []string{"not read, fleet.watchkeeper_url is not set"}
	case n.Access == AccessLiveness && Allow(n.Access, SeeAlive):
		return readWatchNode(ctx, cfg, opts, files, n, f)
	default:
		return f, []string{fmt.Sprintf("not read, this version has no reader for access %q", n.Access)}
	}
}

func readMiniNode(ctx context.Context, cfg *config.Config, opts Options, files store, f nodeFile) (nodeFile, []string) {
	var problems []string
	s := readMini(ctx, cfg, opts)
	f.State, f.ReadAt = afterRead(f.State, s != nil), stamp(opts.Now)
	if s != nil {
		f.Reason, f.ReadAt, f.AsOf, f.Answer = "", s.CheckedAt, s.At(probe.PartSteps, probe.PartJobSystems), miniAnswer(s, opts.Version)
		problems = append(problems, s.Errors...)
	} else if f.State != Refused {
		f.Reason = reasonNoAnswer
	}
	if err := files.save(f); err != nil {
		problems = append(problems, err.Error())
	}
	return f, problems
}

func readRunnerpoolNode(ctx context.Context, cfg *config.Config, opts Options, files store, n Node, f nodeFile) (nodeFile, []string) {
	var problems []string
	dev := deviceSpec(cfg, n.ID)
	h := defaultHubReader(opts.Home, dev.RunnerpoolHub)
	h.dial = opts.Dial
	res := h.read(ctx)
	f.ReadAt = stamp(opts.Now)
	switch {
	case res.denied:
		f.State, f.Reason = Refused, res.reason
		if res.err != "" {
			problems = append(problems, res.err)
		}
	case !res.answered:
		f.State, f.Reason = afterNoAnswer(f.State, f.Reason, false, opts.Now, hubNode{}, false, res.reason)
		if res.err != "" {
			problems = append(problems, res.err)
		}
	default:
		node, match, msg := findHubNode(res.rawNodes, dev, true)
		switch match {
		case matchMissing:
			f.State, f.Reason = afterNoAnswer(f.State, f.Reason, false, opts.Now, hubNode{}, false, reasonNoAnswer)
			problems = append(problems, msg)
		case matchAmbiguous, matchBadSchema:
			f.State, f.Reason = Refused, reasonSchemaDiffers
			problems = append(problems, msg)
		default:
			if node.extraUse {
				problems = append(problems, useExtra)
			}
			r := node.Runner
			f.State, f.Reason, f.AsOf, f.Answer = Up, "", stamp(opts.Now), &Answer{Runner: &r}
		}
	}
	if err := files.save(f); err != nil {
		problems = append(problems, err.Error())
	}
	return f, problems
}

// add puts a node and its rows into the answer. It returns true when the node or one of its jobs failed.
func (rep *Report) add(n Node, f nodeFile) bool {
	v := NodeView{ID: n.ID, Name: n.Name, Access: n.Access, State: f.State, Reason: orNull(f.Reason), ReadAt: orNull(f.ReadAt), AsOf: orNull(f.AsOf), Alive: f.Alive}
	if f.ReadAt != "" {
		v.Source = orNull(sources[n.Access])
	}
	failed := f.State == Old || f.State == Refused || f.Reason == reasonWatchKeyRefused || (f.Alive != nil && !*f.Alive)
	if f.Answer != nil && Allow(n.Access, SeeJobs) {
		v.CLIVersion, v.Load, v.Disks, v.UnknownJobs = f.Answer.CLIVersion, f.Answer.Load, f.Answer.Disks, f.Answer.UnknownJobs
		v.ClockOff, v.Allowed = f.Answer.ClockOff, f.Answer.Allowed
		for _, g := range f.Answer.Groups {
			out := rep.group(g.ID, g.Title)
			if n.Access == AccessFull && g.Title != "" {
				out.Title = g.Title
			}
			for _, job := range g.Rows {
				if !Allow(n.Access, ReadLog) {
					job.LogPath = ""
				}
				out.Rows = append(out.Rows, Row{Key: n.ID + "/" + job.ID, Node: n.ID, Job: job})
				// The rows of a node that did not answer do not count as failed.
				failed = failed || (f.State == Up && job.State == "failed")
			}
		}
	}
	if f.Answer != nil && Allow(n.Access, SeeUse) {
		v.Use = f.Answer.Use
	}
	if f.Answer != nil && f.Answer.Runner != nil && Allow(n.Access, SeeRunner) {
		r := *f.Answer.Runner
		if r.RunningJobs != nil {
			jobs := *r.RunningJobs
			r.RunningJobs = &jobs
		}
		v.Runner = &r
		job := runnerJobRow(r)
		out := rep.group("ci", "CI runners")
		out.Rows = append(out.Rows, Row{Key: n.ID + "/" + job.ID, Node: n.ID, Job: job})
		failed = failed || (f.State == Up && job.State == "failed")
	}
	rep.Nodes = append(rep.Nodes, v)
	return failed
}

func (rep *Report) group(id, title string) *Group {
	for i := range rep.Groups {
		if rep.Groups[i].ID == id {
			return &rep.Groups[i]
		}
	}
	rep.Groups = append(rep.Groups, Group{ID: id, Title: title, Rows: []Row{}})
	return &rep.Groups[len(rep.Groups)-1]
}

// Print writes the answer for a person, one line per node.
func (rep *Report) Print(w io.Writer) {
	if rep.NoSettings {
		fmt.Fprintln(w, "Only this Mac: it has no settings that name another machine.")
	}
	rows := map[string]int{}
	for _, g := range rep.Groups {
		for _, r := range g.Rows {
			rows[r.Node]++
		}
	}
	for _, n := range rep.Nodes {
		line := fmt.Sprintf("%-22s %-9s access=%-10s jobs=%d", n.ID, n.State, n.Access, rows[n.ID])
		if n.Alive != nil {
			line += map[bool]string{true: "  up", false: "  down"}[*n.Alive]
		}
		if n.AsOf != nil {
			line += "  as of " + *n.AsOf
		}
		if n.Reason != nil {
			line += "  " + *n.Reason
		}
		fmt.Fprintln(w, line+n.Use.line())
	}
	for _, e := range rep.Errors {
		fmt.Fprintf(w, "Error: %s\n", e)
	}
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
