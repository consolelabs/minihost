// Package jobnames maps the old label of a host job to its new one, and back, while both can be live.
package jobnames

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
)

// File is the name of the map in the config folder, next to minihost.toml. Each row is old<TAB>new.
const File = "job-names.tsv"

type names struct {
	other   map[string]string
	renamed map[string]bool // the new names
	problem string
}

// One process serves one host, so the map is set once, when its config is read.
var current atomic.Pointer[names]

func init() { current.Store(&names{}) }

var labelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Load reads the map of a config folder. No file means no job has a second name. A bad row is left out, and Problem says so, also for a file with no row.
func Load(dir string) {
	n := &names{other: map[string]string{}, renamed: map[string]bool{}}
	defer func() { current.Store(n) }()
	path := filepath.Join(dir, File)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// shortcut: a checkout from before the move has the map here. This goes when every host has pulled the move.
		path = filepath.Join(dir, "..", "minihost", "internal", "jobnames", File)
		b, err = os.ReadFile(path)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		n.problem = "the job name map cannot be read: " + err.Error()
		return
	}
	var bad []string
	for i, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		from, to, _ := strings.Cut(line, "\t")
		if !labelRe.MatchString(from) || !labelRe.MatchString(to) || from == to || n.other[from] != "" || n.other[to] != "" {
			bad = append(bad, fmt.Sprint(i+1))
			continue
		}
		n.other[from], n.other[to], n.renamed[to] = to, from, true
	}
	if len(bad) == 0 && len(n.renamed) == 0 {
		n.problem = path + " is empty: it has no row with two job names"
	}
	if len(bad) > 0 {
		n.problem = fmt.Sprintf("%s is broken in line %s: a row is two job names with one tab between them, and each name is there once", path, strings.Join(bad, ", "))
	}
}

// Problem is one line that says what is wrong with the map, or "".
func Problem() string { return current.Load().problem }

// Other is the second name of the same job, or "" when the job has one name.
func Other(label string) string { return current.Load().other[label] }

// OldLabels gives for each new name the old one.
func OldLabels() map[string]string {
	n, out := current.Load(), map[string]string{}
	for label := range n.renamed {
		out[label] = n.other[label]
	}
	return out
}

// Same reports whether two labels name one job.
func Same(a, b string) bool { return a == b || (a != "" && Other(a) == b) }

// Live is the name that is installed: label, or its second name when only that one is.
func Live(label string, installed func(string) bool) string {
	if o := Other(label); o != "" && !installed(label) && installed(o) {
		return o
	}
	return label
}

// LiveStage is Live for the runner part of a "<runner>/<stage>" key.
func LiveStage(key string, installed func(string) bool) string {
	runner, stage, ok := strings.Cut(key, "/")
	if !ok {
		return key
	}
	return Live(runner, installed) + "/" + stage
}

// Host is what host-tools.toml says about the names of this host.
type Host struct {
	OldAppID    string   // the id that the app had before so.console.minihost
	RootJobs    []string // how the labels start, besides so.console., that the root helper starts and stops
	RootSubjobs []string // the labels whose parts the root helper starts and stops
}

var host atomic.Pointer[Host]

func init() { SetHost(Host{}) }

// SetHost is called when the config of the host is read, as Load.
func SetHost(h Host) { host.Store(&h) }

// SameApp reports whether two app ids name the Mini Host app: it changes its id together with the job labels.
func SameApp(a, b string) bool {
	isHost := func(id string) bool { return id != "" && id == host.Load().OldAppID || id == "so.console.minihost" }
	return a == b || (isHost(a) && isHost(b))
}

var rootLabelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(\.[a-z0-9][a-z0-9-]*)+$`)

// RootMay reports whether the root helper starts and stops this job. The helper has its own list and refuses what is not on it.
// It refuses a job of Mini Host: Caddy and 1Password restart only through their own checks.
func RootMay(label string) bool {
	starts := func(start string) bool { return strings.HasPrefix(label, start) }
	return rootLabelRe.MatchString(label) && !IsHostJob(label) && (starts("so.console.") || slices.ContainsFunc(host.Load().RootJobs, starts))
}

// RootMaySubjob is RootMay for one part of a job.
func RootMaySubjob(label string) bool { return slices.Contains(host.Load().RootSubjobs, label) }

// IsHostJob reports whether a label belongs to the host cluster under its new names.
func IsHostJob(label string) bool {
	return strings.HasPrefix(label, "so.console.minihost.") || current.Load().renamed[label]
}
