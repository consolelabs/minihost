package copyhome

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/restore"
)

// Step is one of the eight rows of the new Mac.
type Step struct {
	Number  int    `json:"number"`
	Phase   string `json:"phase"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	State   string `json:"state"` // done, needs_you, would_change, nothing_to_do, failed, not_read, waiting, waits_for_files
	IsStop  bool   `json:"is_stop"`
	Detail  string `json:"detail,omitempty"`  // what a stop waits for, or what went wrong
	Command string `json:"command,omitempty"` // for a person to type, never run
}

// Waits is a job that is not set up, because files of it are not on this Mac. Each file says where it comes from.
type Waits struct {
	Job   string   `json:"job"`
	Files []string `json:"files"`
}

// Report is the answer of `copy look` and `copy run`.
type Report struct {
	SchemaVersion int      `json:"schema_version"`
	From          string   `json:"from"`
	Date          string   `json:"date"`
	DryRun        bool     `json:"dry_run"`
	Steps         []Step   `json:"steps"`
	Done          int      `json:"done"`
	Stops         int      `json:"stops"`
	ByHand        []string `json:"by_hand"` // what the file names and Mini Host does not install or set
	WaitsForFiles []Waits  `json:"waits_for_files"`
	Undone        string   `json:"undone,omitempty"`
	Stays         []string `json:"stays,omitempty"` // what --undo cannot take back
	Notice        string   `json:"notice,omitempty"`
	ErrorCode     string   `json:"error_code,omitempty"`
	Error         string   `json:"error,omitempty"`
}

// Print says the eight steps, what a stop waits for, and what a person does by hand.
func (rep *Report) Print(w io.Writer) {
	if len(rep.Steps) > 0 {
		fmt.Fprintf(w, "From %s, %s. %d of %d done.\n", rep.From, rep.Date, rep.Done, len(rep.Steps))
	}
	for _, s := range rep.Steps {
		fmt.Fprintf(w, "%d  %-18s %-15s %s\n", s.Number, s.Title, strings.ReplaceAll(s.State, "_", " "), s.Text)
		if s.State == "needs_you" || s.State == "failed" || s.State == "not_read" {
			fmt.Fprintf(w, "   %s\n", s.Detail)
		}
		if s.Command != "" {
			fmt.Fprintf(w, "   you type: %s\n", s.Command)
		}
	}
	for _, j := range rep.WaitsForFiles {
		fmt.Fprintf(w, "waits for its files: %s\n   %s\n", j.Job, strings.Join(j.Files, "\n   "))
	}
	if n := len(rep.ByHand); n > 5 {
		fmt.Fprintf(w, "%d by hand: %s and %d more, all with --json\n", n, strings.Join(rep.ByHand[:5], ", "), n-5)
	} else if n > 0 {
		fmt.Fprintf(w, "%d by hand: %s\n", n, strings.Join(rep.ByHand, ", "))
	}
	for _, row := range [][2]string{{"open again", rep.Undone}, {"stays as it is", strings.Join(rep.Stays, ", ")}, {"note", rep.Notice}, {"stopped", rep.Error}} {
		if row[1] != "" {
			fmt.Fprintf(w, "%s: %s\n", row[0], row[1])
		}
	}
	if rep.DryRun {
		fmt.Fprintln(w, "nothing was changed")
	}
}

var titles = map[string]string{"system": "Settings of macOS", "users": "Users", "network": "Network", "disks": "Disks", "secrets": "Passwords",
	"packages": "Tools and apps", "daemons": "Services and jobs", "verify": "Check"}

// stopText are the words of the three stops, for the phases where the file has one.
func (d *Doc) stopText() map[string]string {
	out := map[string]string{"secrets": "You sign in to 1Password"}
	if dig(d.body, "network", "tailscale")["tailnet"] != nil {
		out["network"] = "Sign in to Tailscale to go on"
	}
	if len(d.BackupDisks) > 0 {
		out["disks"] = "The backup disk must be plugged in"
	}
	return out
}

func (d *Doc) stops() int { return len(d.stopText()) }

// byHand are the items that no step sets: a tap is code from somebody else, and a web address stays where it is until a person moves it.
func (d *Doc) byHand() []string {
	out := []string{}
	for _, part := range []string{"tools", "macos", "web"} {
		for key := range items(d.body, part) {
			if part == "web" || key == "softwareupdate_auto_os" || part == "tools" && !isHomebrews(key) {
				out = append(out, key)
			}
		}
	}
	slices.Sort(out)
	return out
}

// isHomebrews is true for a formula or a cask of Homebrew itself.
func isHomebrews(key string) bool {
	kind, name, _ := strings.Cut(key, " ")
	return (kind == "brew_formulae" || kind == "brew_casks") && !strings.Contains(name, "/")
}

func (d *Doc) brewfile() string {
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(items(d.body, "tools"))) {
		if kind, name, _ := strings.Cut(key, " "); isHomebrews(key) {
			fmt.Fprintf(&b, "%s %q\n", map[string]string{"brew_formulae": "brew", "brew_casks": "cask"}[kind], name)
		}
	}
	return b.String()
}

// waits are the jobs with a file that is not here. Homebrew comes in a step before the jobs, so until then only the other files count.
func (d *Doc) waits(o Options, hasPackages bool) []Waits {
	out := []Waits{}
	for _, j := range d.jobs() {
		gone := []string{}
		for _, need := range append(texts(j["needs"]), str(j["plist_source"])+" from "+fromBackup) { // a file from outside may leave out its plist
			file, from, _ := strings.Cut(need, " from ")
			if file == "" || from == fromHomebrew && !hasPackages || slices.ContainsFunc(gone, func(g string) bool { return strings.HasPrefix(g, file+" from ") }) {
				continue
			}
			if st, err := o.Runner.Stat(o.place(file)); err != nil || !st.Exists {
				gone = append(gone, need)
			}
		}
		if len(gone) > 0 {
			out = append(out, Waits{str(j["label"]), gone})
		}
	}
	return out
}

func isWaiting(waits []Waits, label string) bool {
	return slices.ContainsFunc(waits, func(w Waits) bool { return w.Job == label })
}

// plan is one file on this Mac: the settings that restore takes, where it stands, and the answer.
type plan struct {
	doc    *Doc
	cfg    *config.Config
	id     string // the sum of the file
	target string // the name that restore has for a virtual Mac, empty on a real one
	brew   string
	st     *restore.State
	rep    *Report
}

func open(ctx context.Context, src string, o Options) (*plan, error) {
	doc, err := Read(src)
	if err != nil {
		return nil, err
	}
	cfg, err := doc.Config(o.Own)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(src))
	p := &plan{doc: doc, cfg: cfg, id: hex.EncodeToString(hash[:]), brew: doc.brewfile()}
	p.rep = &Report{SchemaVersion: 1, From: doc.From, Date: doc.Date, DryRun: true, Steps: []Step{}, Stops: doc.stops(), ByHand: []string{}, WaitsForFiles: []Waits{}}
	for _, key := range doc.byHand() {
		if kind, name, ok := strings.Cut(key, " "); ok {
			if kind == "brew_taps" { // its packages stand here
				continue
			}
			key = name
		}
		p.rep.ByHand = append(p.rep.ByHand, key)
	}
	if res := o.Runner.Run(ctx, "/usr/sbin/sysctl", "-n", "kern.hv_vmm_present"); res.Err == nil && res.ExitCode == 0 && strings.TrimSpace(res.Stdout) == "1" {
		p.target = cmp.Or(o.VMTarget, "virtual Mac")
	}
	if p.brew != "" {
		cfg.Packages.BrewfileSource = filepath.Join(o.Store.StateDir, "copy", "Brewfile")
	}
	p.st, err = restore.LoadState(o.Store)
	return p, err
}

// walk goes through the eight steps of restore and writes them into the answer.
func (p *plan) walk(ctx context.Context, o Options) (int, error) {
	// The jobs are looked at when their step comes, and not before: the steps in front of it bring files.
	all, hasPackages := p.cfg.Jobs, p.brew == "" || p.st.CopyOf == p.id && slices.Contains(p.st.CompletedPhases, "packages")
	ready := func() []config.JobSpec {
		p.rep.WaitsForFiles = p.doc.waits(o, o.Apply || hasPackages)
		return slices.DeleteFunc(slices.Clone(all), func(j config.JobSpec) bool { return isWaiting(p.rep.WaitsForFiles, j.Label) })
	}
	res, code, err := restore.Run(ctx, p.cfg, restore.Options{
		Runner: o.Runner, Store: o.Store, ConfigPath: o.ConfigPath, Home: o.Home, VMTarget: p.target, DryRun: !o.Apply, ProbeTimeout: o.ProbeTimeout,
		Progress: o.Progress, ApplyJobs: o.ApplyJobs,
		Copy:   &restore.Copy{ID: p.id, HasPower: len(dig(p.doc.body, "system_settings", "power")) == 4, SignedIn: o.SignedIn, Jobs: ready},
		Doctor: func(ctx context.Context) (bool, string) { return p.doc.check(ctx, o) },
	})
	if err != nil {
		return code, err
	}
	ready()
	p.rep.Notice, p.rep.ErrorCode, p.rep.Error = res.Notice, res.ErrorCode, res.Error
	p.rep.fill(p.doc, res)
	if !o.Apply {
		return code, p.settle(ctx, o)
	}
	return code, nil
}

// settle holds this Mac against the file, because restore only plans the packages and the jobs and does not look what is here already.
func (p *plan) settle(ctx context.Context, o Options) error {
	open, notRead, err := p.doc.notSame(ctx, o, nil)
	if err = cmp.Or(ctx.Err(), err); err != nil { // a Mac that was read by half is no answer
		return err
	}
	for i := range p.rep.Steps {
		s := &p.rep.Steps[i]
		parts, isPlanned := behind[s.Phase], s.State == "would_change" && slices.Contains([]string{"packages", "daemons", "verify"}, s.Phase)
		if s.Phase == "verify" {
			if len(p.rep.WaitsForFiles) > 0 {
				continue
			}
			parts = p.doc.Parts
		}
		if !isPlanned && s.State != "nothing_to_do" {
			continue // restore looked at this one itself
		}
		gap, isOpen := "", false
		for _, part := range parts {
			gap = cmp.Or(gap, notRead[part])
			isOpen = isOpen || len(open[part]) > 0 && (notRead[part] == "" || notRead[part] == p.doc.gap())
		}
		switch {
		case isPlanned && isOpen:
		case gap != "" && (isPlanned || slices.ContainsFunc(parts, func(part string) bool { return slices.Contains(p.doc.NotRead, part) })):
			s.State, s.Detail = "not_read", gap
		default:
			s.State = "nothing_to_do"
			if isPlanned {
				s.Detail = ""
			}
		}
	}
	return nil
}

// Look says what a file would do on this Mac. It reads only.
func Look(ctx context.Context, src string, o Options) (*Report, int, error) {
	o.Apply, o.SignedIn = false, false
	p, err := open(ctx, src, o)
	if err != nil {
		return nil, 2, err
	}
	code, err := p.walk(ctx, o)
	if err != nil {
		return nil, code, err
	}
	if code == 1 {
		code = 0 // a stop that waits is an answer here, not a fault
	}
	return p.rep, code, nil
}

// parts of the file behind each step.
var behind = map[string][]string{"system": {"macos"}, "users": {"macos"}, "network": {"names"}, "packages": {"tools"}, "daemons": {"services", "jobs"}}

func (rep *Report) fill(doc *Doc, res *restore.Result) {
	stops, texts := doc.stopText(), map[string]string{
		"system": "Sleep, time zone and what starts by itself", "users": "The accounts of " + doc.From, "network": "No network in the file", "disks": "The disk of this Mac",
		"packages": fmt.Sprintf("%d from Homebrew", strings.Count(doc.brewfile(), "\n")), "daemons": "They start one after the other", "verify": "Compares this Mac with " + doc.From,
	}
	for i, p := range restore.Phases {
		s := Step{Number: i + 1, Phase: p, Title: titles[p], Text: texts[p], State: "nothing_to_do"}
		in := func(parts []string) bool {
			return slices.ContainsFunc(behind[p], func(part string) bool { return slices.Contains(parts, part) })
		}
		if behind[p] != nil && !in(doc.Parts) || p == "daemons" && len(doc.jobs()) == 0 {
			s.Text = "Not in the file"
		}
		if text, ok := stops[p]; ok {
			s.Text, s.IsStop = text, true
		}
		if in(doc.NotRead) {
			s.Text += ", " + doc.gap()
		}
		rank := 0 // the worst check of a step says its state
		for _, c := range res.Checks {
			state, n := "", 0
			switch {
			case c.Phase != p:
			case c.Status == restore.StatusWouldFix || c.Status == restore.StatusPlanned:
				state, n = "would_change", 1
			case c.Status == restore.StatusVMSkipped: // a virtual Mac has no such hardware
				state, n = "not_read", 2
			case c.Status == restore.StatusFail && res.DryRun:
				state, n = "not_read", 3
			case c.Status == restore.StatusFail:
				state, n = "failed", 3
			case c.Status == restore.StatusGate:
				state, n = "needs_you", 4
			}
			if n > rank {
				rank, s.State, s.Detail, s.Command = n, state, c.Detail, c.Command
			}
		}
		if n := len(rep.WaitsForFiles); p == "daemons" && n > 0 && rank < 3 {
			s.State, s.Detail = "waits_for_files", fmt.Sprintf("%d of %d wait for their files", n, len(doc.jobs()))
			s.Text += ". " + s.Detail
		} else if slices.Contains(res.CompletedPhases, p) && rank < 3 {
			s.State = "done"
			rep.Done++
		} else if !res.DryRun && !slices.Contains(res.PhasesRun, p) && rank < 3 {
			s.State = "waiting"
		}
		rep.Steps = append(rep.Steps, s)
	}
}
