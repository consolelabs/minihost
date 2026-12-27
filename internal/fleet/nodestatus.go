package fleet

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

const (
	nodeStatusLimit   = 6 * time.Second
	nodeSchemaVersion = 1
)

// NodeStatusOptions configures `minihost node status`. No config file is read.
type NodeStatusOptions struct {
	Runner                       probe.CmdRunner
	Home, UserAgentsDir, Version string
	CoreCount                    int
	Now                          time.Time
	Timeout                      time.Duration
}

// NodeStatus is the answer of `minihost node status --json`. It never carries log paths.
type NodeStatus struct {
	SchemaVersion int       `json:"schema_version"`
	CheckedAt     string    `json:"checked_at"`
	CLIVersion    string    `json:"cli_version"`
	Load          *Load     `json:"load,omitempty"`
	Disks         []Disk    `json:"disks,omitempty"`
	Jobs          []NodeJob `json:"jobs"`
	Errors        []string  `json:"errors,omitempty"`
	Use           *Use      `json:"use,omitempty"`
	Allowed
}

// NodeJob is one user launchd job reported by a remote node without any log path.
type NodeJob struct {
	Label              string `json:"label"`
	Running            bool   `json:"running"`
	LastExitCode       *int   `json:"last_exit_code"`
	LastExitText       string `json:"last_exit_text"`
	State              string `json:"state"`
	RestartedAfterExit *int   `json:"restarted_after_exit"`
	Packaging          string `json:"packaging,omitempty"`
	AssociatedBundleID string `json:"associated_bundle_id,omitempty"`
	NextRun            string `json:"next_run,omitempty"`
	StartMode          string `json:"start_mode,omitempty"`
	RunCount           *int   `json:"run_count,omitempty"`
}

func deriveNodeJobState(j NodeJob) NodeJob {
	failed := j.LastExitCode != nil && *j.LastExitCode != 0
	switch {
	case j.Running:
		j.State = "running"
		if failed {
			j.RestartedAfterExit = j.LastExitCode
		}
	case failed:
		j.State = "failed"
	case j.LastExitCode != nil:
		j.State = "ok"
	case j.LastExitText == "never" || j.LastExitText == "never exited":
		j.State = "scheduled"
	default:
		j.State = "waiting"
	}
	return j
}

func parseLoad1(raw string) (float64, bool) {
	for _, line := range strings.Split(raw, "\n") {
		if s, e := strings.IndexByte(line, '{'), strings.IndexByte(line, '}'); strings.Contains(line, "vm.loadavg") && s >= 0 && e > s {
			if f := strings.Fields(line[s+1 : e]); len(f) >= 1 {
				v, err := strconv.ParseFloat(f[0], 64)
				return v, err == nil
			}
		}
	}
	return 0, false
}

// CollectNodeStatus reads user jobs, load, start disk, and CLI version with no config.
// Only when the owner turned the measuring on it writes, into its own state folder.
func CollectNodeStatus(ctx context.Context, opts NodeStatusOptions) (*NodeStatus, int) {
	r, timeout, now, cores := opts.Runner, opts.Timeout, opts.Now, opts.CoreCount
	if r == nil {
		r = &probe.OSRunner{}
	}
	if timeout <= 0 || timeout > nodeStatusLimit {
		timeout = nodeStatusLimit
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if cores <= 0 {
		cores = runtime.NumCPU()
	}
	userDir := opts.UserAgentsDir
	if userDir == "" && opts.Home != "" {
		userDir = filepath.Join(opts.Home, "Library", "LaunchAgents")
	}
	// Half of the time at most: a slow one costs only itself, never the jobs.
	allowed := readAllowed(ctx, things.Env{Run: r.Run, File: r.ReadFile, Now: func() time.Time { return now }, Home: opts.Home}, timeout/2)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var load *Load
	var disks []Disk
	var lcMap map[string][2]int
	var lcFailed bool
	var errs []string
	addErr := func(m string) { mu.Lock(); errs = append(errs, m); mu.Unlock() }
	wg.Go(func() {
		if res := r.Run(ctx, "/usr/sbin/sysctl", "vm.loadavg"); res.Err == nil && res.ExitCode == 0 {
			if l1, ok := parseLoad1(res.Stdout); ok {
				load = &Load{Load1: l1, Cores: cores}
			}
		} else {
			addErr("sysctl probe failed")
		}
	})
	wg.Go(func() {
		if res := r.Run(ctx, "/bin/df", "-k", "/"); res.Err == nil && res.ExitCode == 0 {
			disks = []Disk{{Mount: "/", UsedPct: probe.ParseDFUsedPct(res.Stdout)}}
		} else {
			addErr("df probe failed")
		}
	})
	wg.Go(func() {
		if res := r.Run(ctx, "/bin/launchctl", "list"); res.Err == nil && res.ExitCode == 0 {
			lcMap = probe.ParseLaunchctlList(res.Stdout)
		} else {
			lcFailed = true
			addErr("launchctl list failed")
		}
	})
	wg.Wait()
	userPlists := map[string]string{}
	if userDir != "" {
		userPlists = probe.OwnPlists(r, userDir)
	}
	labels := probe.OwnLabels(r, userPlists, probe.OwnPlists(r, "/Library/LaunchAgents"), lcMap)
	own := probe.ReadOwnJobs(ctx, r, lcMap, labels)
	jobs := make([]NodeJob, 0, len(labels))
	for _, lbl := range labels {
		st := own[lbl]
		j := NodeJob{Label: lbl, Running: st.Running, LastExitCode: st.LastExitCode, LastExitText: st.LastExitText, RunCount: st.Runs, StartMode: st.StartMode}
		if p, ok := userPlists[lbl]; ok {
			if b, err := r.ReadFile(p); err == nil {
				meta := probe.ReadPlistMeta(b)
				j.Packaging, j.AssociatedBundleID = probe.PkgInfo(meta)
				j.StartMode = cmp.Or(meta.StartMode(), j.StartMode)
				if t, ok := probe.NextCalendarRun(meta.StartCalendarIntervals, now, time.Local); ok {
					j.NextRun = t.UTC().Format(time.RFC3339)
				}
			}
		}
		jobs = append(jobs, deriveNodeJobState(j))
	}
	more := allowed()
	sort.Strings(errs)
	if ctx.Err() != nil && len(errs) == 0 {
		errs = append(errs, "node status timed out")
	}
	ns := &NodeStatus{SchemaVersion: nodeSchemaVersion, CheckedAt: stamp(now), CLIVersion: opts.Version, Load: load, Disks: disks, Jobs: jobs, Errors: errs, Allowed: more}
	if ctx.Err() != nil || lcFailed {
		return ns, 1
	}
	// Last, with the exit code already known: it can only add its own part, and never makes the answer too large for the Mini.
	if ns.Use = measuredUse(ctx, r, opts.Home, now); printed(ns) > airMaxBytes {
		ns.Use = nil
	}
	return ns, 0
}

// Print writes a compact text summary of node status.
func (ns *NodeStatus) Print(w io.Writer) {
	loadText, diskText := "unknown", "unknown"
	if ns.Load != nil {
		loadText = fmt.Sprintf("%.2f (%dc)", ns.Load.Load1, ns.Load.Cores)
	}
	if len(ns.Disks) > 0 {
		diskText = fmt.Sprintf("%s %d%% used", ns.Disks[0].Mount, ns.Disks[0].UsedPct)
	}
	fmt.Fprintf(w, "minihost node status: version=%s load=%s disk=%s jobs=%d\n", ns.CLIVersion, loadText, diskText, len(ns.Jobs))
	for _, e := range ns.Errors {
		fmt.Fprintf(w, "Error: %s\n", e)
	}
}
