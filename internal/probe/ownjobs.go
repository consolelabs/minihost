package probe

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
)

// The reader of the jobs of a Mac where no script names them. `node status` and `status` share it.

// madeByMacOS is a job of Apple, or one that macOS made for an open app.
func madeByMacOS(label string) bool {
	return slices.ContainsFunc([]string{"com.apple.", "application.", "0x", "[0x"}, func(start string) bool { return strings.HasPrefix(label, start) })
}

// OwnPlists is the plist of each job in a folder, by its label. A file that cannot be read gives its own name. A name of Apple hides none: macOS keeps
// its own files under /System.
func OwnPlists(r CmdRunner, dir string) map[string]string {
	files, out := plistSet(r, dir), map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		label := name
		if b, err := r.ReadFile(files[name]); err == nil {
			label = defStr(ReadPlistMeta(b).Label, name)
		}
		if out[label] == "" {
			out[label] = files[name]
		}
	}
	return out
}

// shipped are the jobs that come with macOS under a name of somebody else, such as the login agent of OpenSSH.
func shipped(r CmdRunner) map[string]bool {
	out := map[string]bool{}
	for name, path := range plistSet(r, "/System/Library/LaunchAgents") {
		if madeByMacOS(name) {
			continue
		}
		out[name] = true
		if b, err := r.ReadFile(path); err == nil {
			out[ReadPlistMeta(b).Label] = true
		}
	}
	return out
}

// OwnLabels is every job of this user, sorted: what has a plist, and what launchd has. The jobs of macOS are no jobs of a person, but a file in the
// folder of the user or in the one for all users says that somebody put the job there.
func OwnLabels(r CmdRunner, plists, forAll map[string]string, list map[string][2]int) []string {
	labels := slices.Collect(maps.Keys(plists))
	ofMacOS := shipped(r)
	for label := range list {
		if _, ok := plists[label]; !ok && (forAll[label] != "" || !madeByMacOS(label) && !ofMacOS[label]) {
			labels = append(labels, label)
		}
	}
	slices.Sort(labels)
	return labels
}

// OwnJob is what is known about one job. Runs is nil when launchd gave no counter.
type OwnJob struct {
	MiniJobStatus
	Runs      *int
	StartMode string // only for a job that waits for its first run
}

// ReadOwnJobs asks launchd about each job that is in its list.
func ReadOwnJobs(ctx context.Context, r CmdRunner, list map[string][2]int, labels []string) map[string]OwnJob {
	targets, reads := map[string]string{}, map[string]jobRead{}
	jr, canRead := r.(JobReader)
	for _, label := range labels {
		if _, ok := list[label]; ok && canRead {
			targets[label] = fmt.Sprintf("gui/%d/%s", os.Getuid(), label)
		}
	}
	if len(targets) > 0 {
		reads = readJobs(ctx, jr, targets, time.Now)
	}
	out := map[string]OwnJob{}
	for _, label := range labels {
		line, loaded := list[label]
		st, _ := ownStatus(line, loaded, canRead, reads[label])
		job := OwnJob{MiniJobStatus: MiniJobStatus{Label: label, LastExitText: st.LastExitText, Running: st.Running, LastExitCode: st.LastExitCode}}
		if reads[label].ok {
			runs := reads[label].facts.Runs
			job.Runs, job.StartMode = &runs, reads[label].startMode(PlistMeta{})
		}
		out[label] = job
	}
	return out
}

// RootPIDs gives the label of each job of the whole Mac that runs, by the number of its process. all is false when launchd did not answer for one.
func RootPIDs(ctx context.Context, r CmdRunner, labels []string) (running map[int]string, all bool) {
	jr, canRead := r.(JobReader)
	if !canRead {
		return nil, len(labels) == 0
	}
	targets := map[string]string{}
	for _, label := range labels {
		targets[label] = "system/" + label
	}
	running, all = map[int]string{}, true
	for label, read := range readJobs(ctx, jr, targets, time.Now) {
		if all = all && (read.ok || read.notLoaded); read.facts.running() {
			running[read.facts.PID] = label
		}
	}
	return running, all
}

// ownStatus takes the answer of launchd about the job, else its line in the list. The 0 of a line is also the 0 of a job that never
// ran, so alone it is no good result.
func ownStatus(line [2]int, loaded, canRead bool, read jobRead) (st miniJobStatus, pid int) {
	switch {
	case read.ok:
		return read.facts.status(), read.facts.PID
	case !loaded || read.notLoaded:
		return miniJobStatus{LastExitText: "unloaded"}, 0
	case canRead && line[0] < 0 && line[1] == 0:
		return miniJobStatus{LastExitText: "unknown"}, 0
	}
	return miniJobStatus{Running: line[0] >= 0, LastExitCode: &line[1], LastExitText: strconv.Itoa(line[1])}, line[0]
}

// hasNoJobScripts: host-tools.toml names no script that knows the jobs. A script that is named and gone is a fault and not this.
func hasNoJobScripts(cfg *config.Config) bool {
	return cfg.Path("jobs") == "" && cfg.Path("job_systems") == ""
}

// ownGroup is the one group of such a Mac: the jobs of this user, then the ones of the whole Mac. A job of the list without a file in
// the folder of the user can have one in the folder for all users. A label that both have stands once here, and gives two rows.
func ownGroup(r CmdRunner, user, root map[string]string, list map[string][2]int) []jobSys {
	all := OwnPlists(r, "/Library/LaunchAgents")
	jobs := OwnLabels(r, user, all, list)
	for _, label := range jobs {
		if _, ok := user[label]; !ok {
			user[label] = all[label]
		}
	}
	for _, label := range slices.Sorted(maps.Keys(root)) {
		if _, ok := user[label]; !ok {
			jobs = append(jobs, label)
		}
	}
	return []jobSys{{Title: "Jobs", Jobs: jobs}}
}

// sayNotRead gives the word for a job that nobody could read. It is neither good nor bad.
func sayNotRead(groups []SystemGroup) {
	for _, g := range groups {
		for i := range g.Rows {
			if g.Rows[i].LastExitText == "unknown" {
				g.Rows[i].LastExitText = "not read"
			}
		}
	}
}
