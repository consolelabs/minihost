package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
)

type StatusOptions struct {
	Runner                                     CmdRunner
	ConfigPath, RepoRoot, Home, StateDir       string
	UserAgentsDir, RootDaemonDir, SystemFilter string
	IncludeStages                              bool
	CoreCount                                  int
	Now                                        time.Time
	// RunsPath is the file that keeps the runs of every job between two reads. Empty keeps nothing.
	RunsPath string
	// KeptPath is the file that keeps the slow parts for the next read. Empty keeps nothing.
	KeptPath string
	// UseKept takes a slow part from KeptPath while it is young enough, see keptLonger. Without it everything is read.
	UseKept bool
}
type HostStatus struct {
	SchemaVersion  int                 `json:"schema_version"`
	CheckedAt      string              `json:"checked_at"`
	Host           string              `json:"host"`
	Status         string              `json:"status"`
	CoreCount      int                 `json:"core_count"`
	Metrics        SystemMetrics       `json:"metrics"`
	Checks         ChecksResult        `json:"checks"`
	Disks          []DiskStatus        `json:"disks"`
	Tailnet        []TailnetNodeStatus `json:"tailnet"`
	Groups         []SystemGroup       `json:"groups"`
	PendingScripts []PendingScript     `json:"pending_scripts"`
	Errors         []string            `json:"errors"`
	// ErrorsOf has the same errors by the reader that made them: machine, disks, network, jobs.
	ErrorsOf map[string][]string `json:"errors_of,omitempty"`
	// InternetUp is false when nothing outside answered: no public address and no delay, as for the map. Its time is in ReadAt.
	InternetUp bool `json:"internet_up"`
	// ReadAt is when each slow part was read, by the names in kept.go. It can be before CheckedAt.
	ReadAt map[string]string `json:"read_at,omitempty"`
	// NotSetUp names the parts that this host does not have, by the names in host-tools.toml, and "checks". They are empty and not an error.
	NotSetUp []string `json:"not_set_up,omitempty"`
	// NoSettings: this Mac has no settings, so Mini Host only looks, see config.BuiltIn.
	NoSettings bool `json:"no_settings,omitempty"`
}
type SystemMetrics struct {
	Load1       float64 `json:"load1"`
	Load5       float64 `json:"load5"`
	Load15      float64 `json:"load15"`
	SwapUsedMB  float64 `json:"swap_used_mb"`
	SwapTotalMB float64 `json:"swap_total_mb"`
}
type ChecksResult struct {
	Passes   []string `json:"passes"`
	Failures []string `json:"failures"`
}
type DiskStatus struct {
	ID            string `json:"id"`
	Volume        string `json:"volume"`
	Bus           string `json:"bus"`
	Link          string `json:"link"`
	OwnersEnabled bool   `json:"owners_enabled"`
	Mounted       bool   `json:"mounted"`
	OK            bool   `json:"ok"`
	// NotRead: nobody knows if it is connected, so Mounted and OK say nothing.
	NotRead bool `json:"not_read,omitempty"`
	// UsedPct is as new as the answer, also when the rest is kept. Nil when `df` did not tell it.
	UsedPct *int `json:"used_pct,omitempty"`
}
type TailnetNodeStatus struct {
	Name         string `json:"name"`
	IP           string `json:"ip"`
	Interface    string `json:"interface"`
	Running      bool   `json:"running"`
	AcceptRoutes bool   `json:"accept_routes"`
}
type SystemGroup struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Rows  []JobRow `json:"rows"`
}
type JobRow struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Domain             string `json:"domain"`
	IsStage            bool   `json:"is_stage"`
	IsRoot             bool   `json:"is_root"`
	Running            bool   `json:"running"`
	LastExitCode       *int   `json:"last_exit_code"`
	LastExitText       string `json:"last_exit_text"`
	LogPath            string `json:"log_path,omitempty"`
	CanKickstart       bool   `json:"can_kickstart"`
	Packaging          string `json:"packaging"`
	AssociatedBundleID string `json:"associated_bundle_id,omitempty"`
	State              string `json:"state"`
	// RestartedAfterExit is the previous non-zero exit of a job that is running again.
	RestartedAfterExit *int           `json:"restarted_after_exit"`
	LastRuns           []JobRunRecord `json:"last_runs,omitempty"`
	NextRun            string         `json:"next_run,omitempty"`
	// LaterToday is what the calendar of the plist names until midnight, by ten minutes. IntervalSec is the StartInterval, which has
	// no fixed times. Both are missing for a job that is off or not known to be loaded.
	LaterToday  []DueRuns `json:"later_today,omitempty"`
	IntervalSec int       `json:"interval_sec,omitempty"`
	// DailyAt has the times of a calendar that names nothing but an hour and a minute, so it is due on every day.
	DailyAt         []string `json:"daily_at,omitempty"`
	LastDurationSec *int     `json:"last_duration_sec,omitempty"`
	// StartMode is "scheduled", "always_on" or "on_demand", read from the plist.
	StartMode string `json:"start_mode,omitempty"`
	// RunCount is how often launchd started the job since it was loaded. Nil when launchd gave no answer, and for a step.
	RunCount *int `json:"run_count,omitempty"`
	// MissedRun is the first time a job with a schedule was due since the Mac started or the job was loaded, when it has not run since.
	MissedRun string `json:"missed_run,omitempty"`
	// BootTime is when the Mac started. With another BootTime the counter started again.
	BootTime   string     `json:"boot_time,omitempty"`
	LastResult *JobResult `json:"last_result,omitempty"`
	// the last time a read saw it work: a run that ended well, or an always-on job that ran for 15 minutes without a new start.
	// Failures and days do not take it away
	LastGood *time.Time `json:"last_good,omitempty"`
	// Evidence is what the job really is. Nil when nothing is known.
	Evidence *Evidence `json:"evidence,omitempty"`
	// DayRuns is one day of runs, oldest first.
	DayRuns []DayRun `json:"day_runs,omitempty"`
	// DayRunsCut says that runs of today are not in DayRuns, so a count of them is too low.
	DayRunsCut bool `json:"day_runs_cut,omitempty"`
	// Failure is "crash_loop" for an always-on job that starts again all the time. Its State is "failed", with or without a process.
	Failure string `json:"failure,omitempty"`

	schedule PlistMeta
	plistAt  time.Time // when its plist was written, so not later than the load
	noLoop   bool      // the run history saw it without a loop a short time ago, in this start of the Mac
	// launchctl list was not read, and the history saw it run, without a loop, a short time ago in this start of the Mac
	wasRunning bool
}

// DueRuns is how often a job is due in one ten minutes, from the first time on. A job that is due every minute has 144 of them a day.
type DueRuns struct {
	At   time.Time `json:"at"`
	Runs int       `json:"runs"`
}

// RunsPath is where the CLI keeps the runs of every job.
func RunsPath(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "state", "minihost", "runs.json")
}

// withState derives State and RestartedAfterExit. A live PID wins over any old exit code.
func (r JobRow) withState() JobRow {
	failedExit := r.LastExitCode != nil && *r.LastExitCode != 0
	switch {
	case r.Running:
		r.State = "running"
		if failedExit {
			r.RestartedAfterExit = r.LastExitCode
		}
	case failedExit:
		r.State = "failed"
	case r.LastExitCode != nil:
		r.State = "ok"
	case r.LastExitText == "never" || r.LastExitText == "never exited":
		r.State = "scheduled"
	default: // unloaded or unreadable
		r.State = "waiting"
	}
	return r
}

type PendingScript struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type miniJobStatus struct {
	Label, LastExitText string
	Running             bool
	LastExitCode        *int
}

// checksWait is how long the checks wait for the list of the jobs, which says if they can be kept.
const checksWait = 3 * time.Second

var (
	swapValRe = regexp.MustCompile(`(total|used)\s*=\s*([0-9.]+)([KMG]?)`)
	colsRe    = regexp.MustCompile(`\s{2,}`)
)

func defStr(v, fb string) string {
	if v != "" {
		return v
	}
	return fb
}

func CollectStatus(ctx context.Context, cfg *config.Config, opts StatusOptions) (*HostStatus, int) {
	r := opts.Runner
	if r == nil {
		r = &OSRunner{}
	}
	stateDir, userDir, rootDir := defStr(opts.StateDir, cfg.StateDir(opts.Home)), defStr(opts.UserAgentsDir, filepath.Join(opts.Home, "Library/LaunchAgents")), defStr(opts.RootDaemonDir, "/Library/LaunchDaemons")
	now, cores := opts.Now, opts.CoreCount
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if cores <= 0 {
		cores = runtime.NumCPU()
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var metrics SystemMetrics
	var boot bootInfo
	var looks jobLooks
	var internetUp bool
	clock := func() time.Time { return opts.Now }
	if opts.Now.IsZero() {
		clock = time.Now
	}
	checks, disks, tailnet, groups, pending, errs := ChecksResult{[]string{}, []string{}}, []DiskStatus{}, []TailnetNodeStatus{}, []SystemGroup{}, []PendingScript{}, []string{}
	errsOf := map[string][]string{}
	errOf := func(reader string) func(string) {
		return func(m string) {
			mu.Lock()
			defer mu.Unlock()
			errs, errsOf[reader] = append(errs, m), append(errsOf[reader], m)
		}
	}
	goFn := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }
	// First and alone: what was kept counts only for the same start of the Mac.
	if res := r.Run(ctx, "/usr/sbin/sysctl", "vm.loadavg", "vm.swapusage", "kern.boottime", "kern.bootsessionuuid"); res.Err == nil && res.ExitCode == 0 {
		metrics, boot = parseSysctl(res.Stdout), parseBoot(res.Stdout, clock())
	} else {
		errOf("machine")("sysctl probe failed")
	}
	kept := newKeeper(opts.KeptPath, boot, opts.UseKept, clock)
	notSetUp, own := cfg.NotSetUp("disk_links", "job_systems", "jobs", "systems", "tailnet"), hasNoJobScripts(cfg)
	if own {
		notSetUp = cfg.NotSetUp("disk_links", "tailnet")
	}
	for _, name := range [][2]string{{"jobs", "job_systems"}, {"jobs", "jobs"}, {"network", "tailnet"}} {
		for _, gone := range cfg.Gone(name[1]) {
			errOf(name[0])(gone)
		}
	}
	if cfg.HostTools == nil {
		notSetUp = append(notSetUp, "checks") // a script of the owner in the state folder
	}
	jobsKey, checkScript := make(chan string, 1), filepath.Join(stateDir, "jobs-check.sh")
	goFn(func() {
		if cfg.HostTools == nil {
			return
		}
		key := ""
		select {
		case key = <-jobsKey:
		case <-time.After(checksWait): // the jobs hang, and that must not take the checks away
		}
		good := func(c ChecksResult) bool { return len(c.Failures) == 0 && len(c.Passes) > 0 }
		checks = ask(kept, PartChecks, key, good, func() ChecksResult {
			res := r.Run(ctx, "/bin/bash", checkScript)
			if res.Err != nil {
				errOf("jobs")("jobs-check probe failed: " + res.Err.Error())
				return ChecksResult{[]string{}, []string{}}
			}
			return parseJobsCheck(res.Stdout, res.ExitCode)
		})
	})
	goFn(func() { disks = collectDiskStatus(ctx, r, cfg, kept, errOf("disks")) })
	goFn(func() {
		internetUp = ask(kept, PartInternet, "internet", func(up bool) bool { return up }, func() bool { return hasInternet(ctx, r) })
	})
	goFn(func() { tailnet = collectTailnetStatus(ctx, r, cfg, kept, errOf("network")) })
	goFn(func() {
		defer close(jobsKey) // without a list of jobs the checks are asked each time
		tell := func(list map[string][2]int, rows map[string]jobLook, modeOf func(string) string) {
			jobsKey <- checksKey(r, checkScript, list, rows, modeOf)
		}
		groups, looks = collectJobGroups(ctx, r, cfg, opts.Home, userDir, rootDir, opts.SystemFilter, opts.IncludeStages, now, clock, kept, tell, errOf("jobs"))
		if !cfg.NoSettings { // nothing here may ask for a password
			pending = scanPendingScripts(r, cfg.PendingDir(opts.Home))
		}
	})
	wg.Wait()
	applyRuns(ctx, opts.RunsPath, boot, groups, looks, clock(), errOf("jobs"))
	if own {
		sayNotRead(groups)
	}
	kept.save()
	held := passRestarted(&checks, groups)
	if looks.noList {
		// One line, with what it holds back: the app counts the lines.
		msg := "launchctl list probe failed"
		if len(held) > 0 {
			msg += ", not judged: " + strings.Join(held, "; ")
		}
		errOf("jobs")(msg)
	}
	sort.Strings(errs)
	snap := &HostStatus{1, now.UTC().Format(time.RFC3339), cfg.Host.Name, "green", cores, metrics, checks, disks, tailnet, groups, pending, errs, errsOf, internetUp, kept.readAt, notSetUp, cfg.NoSettings}
	snap.Status = evalStatus(snap)
	if snap.Status == "green" && len(errs) == 0 {
		return snap, 0
	}
	return snap, 1
}

var jobFailRe = regexp.MustCompile(`^(\S+): (?:last exit (-?\d+)|not loaded)$`)

// passRestarted turns a jobs-check failure into a pass for an always-on job that runs now and is not in a crash loop.
// jobs-check sees only the last exit. A loop is ruled out by the counter of this read, or, when that was missed, by the
// run history. Without both the failure stays.
//
// When launchctl list was not read, the lines of a job that was seen running are neither a pass nor a failure. They
// are returned. A bad last exit counts only for an always-on job: on a schedule it was a failure while it ran, too.
func passRestarted(c *ChecksResult, groups []SystemGroup) (held []string) {
	restarted, unread := map[string]bool{}, map[string]JobRow{}
	for _, g := range groups {
		for _, r := range g.Rows {
			// A crash loop has State "failed", so "running" rules it out.
			if lbl, ok := strings.CutPrefix(r.ID, "user:"); ok && r.StartMode == "always_on" && r.State == "running" && (r.RunCount != nil && r.BootTime != "" || r.noLoop) {
				restarted[lbl] = true
			}
			if lbl, ok := strings.CutPrefix(r.ID, "user:"); ok && r.wasRunning {
				unread[lbl] = r
			}
		}
	}
	failures := []string{}
	for _, f := range c.Failures {
		m := jobFailRe.FindStringSubmatch(f)
		if m == nil {
			failures = append(failures, f)
			continue
		}
		r, seen := unread[m[1]]
		switch {
		case m[2] != "" && restarted[m[1]]:
			c.Passes = append(c.Passes, m[1]+" running, restarted after exit "+m[2])
		case seen && (m[2] == "" || r.StartMode == "always_on"):
			held = append(held, f)
		default:
			failures = append(failures, f)
		}
	}
	c.Failures = failures
	return held
}

func evalStatus(s *HostStatus) string {
	if len(s.Checks.Failures) > 0 {
		return "red"
	}
	for _, d := range s.Disks {
		if !d.OK && !d.NotRead {
			return "red"
		}
	}
	for _, n := range s.Tailnet {
		if !n.Running {
			return "red"
		}
	}
	if len(s.Errors) > 0 || s.Metrics.SwapUsedMB > 4096 || (s.CoreCount > 0 && s.Metrics.Load1 > float64(s.CoreCount)*3) {
		return "amber"
	}
	for _, g := range s.Groups {
		for _, r := range g.Rows {
			if r.State == "failed" {
				return "amber"
			}
		}
	}
	return "green"
}

// ReadVolume asks diskutil about one volume. Without info and without a reason the volume is not connected.
func ReadVolume(ctx context.Context, run func(context.Context, string, ...string) CmdResult, volume string) (info map[string]string, notRead string) {
	di := run(ctx, "/usr/sbin/diskutil", "info", "/Volumes/"+volume)
	switch info = parseKV(di.Stdout); {
	case di.Err != nil:
		return nil, "diskutil probe failed for " + volume + ": " + di.Err.Error()
	case di.ExitCode == 0 && len(info) > 0:
		return info, ""
	// Only this sentence says that the volume is not there. Each other failure says nothing about it.
	case strings.Contains(di.Stdout+di.Stderr, "Could not find disk"):
		return nil, ""
	}
	return nil, fmt.Sprintf("diskutil probe failed for %s: exit %d without an answer", volume, di.ExitCode)
}

func collectDiskStatus(ctx context.Context, r CmdRunner, cfg *config.Config, kept *keeper, addErr func(string)) []DiskStatus {
	out, args := []DiskStatus{}, []string{"-k", cfg.Storage.Internal.Mount}
	for _, ext := range cfg.Storage.External {
		args = append(args, "/Volumes/"+ext.Volume)
	}
	// With a disk that is not there df exits with 1 and prints the others.
	limit, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	df := r.Run(limit, "/bin/df", args...)
	if usedPctOf(df, cfg.Storage.Internal.Mount) == nil {
		// An outer disk that hangs must not hide the inside one.
		df = r.Run(ctx, "/bin/df", args[:2]...)
	}
	if pct := usedPctOf(df, cfg.Storage.Internal.Mount); pct != nil {
		out = append(out, DiskStatus{"internal", cfg.Storage.Internal.Mount, "Internal", fmt.Sprintf("%d%% used", *pct), true, true, *pct < cfg.Storage.Internal.MaxUsedPct, false, pct})
	} else {
		addErr("df probe failed")
	}
	good := func(ds []DiskStatus) bool {
		return len(ds) == len(cfg.Storage.External) && !slices.ContainsFunc(ds, func(d DiskStatus) bool { return !d.OK || d.NotRead || d.Bus == "not read" })
	}
	outer := ask(kept, PartDisks, disksKey(ctx, kept, r, cfg), good, func() []DiskStatus { return readOuterDisks(ctx, r, cfg, addErr) })
	for i := range outer {
		outer[i].UsedPct = usedPctOf(df, "/Volumes/"+outer[i].Volume)
	}
	return append(out, outer...)
}

// usedPctOf finds the line of df for a mount. Nil when there is none: a folder without its disk shows the disk below it.
func usedPctOf(df CmdResult, mount string) *int {
	if df.Err != nil {
		return nil
	}
	for _, line := range strings.Split(df.Stdout, "\n") {
		if strings.HasSuffix(line, " "+mount) {
			pct := parseDFUsedPct("df\n" + line)
			return &pct
		}
	}
	return nil
}

// hasInternet asks what the map asks: a public address from a web page or from Tailscale, else a delay to something outside. The page is cheaper, so it goes first.
func hasInternet(ctx context.Context, r CmdRunner) bool {
	if PublicIP(ctx, r) != "" {
		return true
	}
	res := r.Run(ctx, "/opt/homebrew/opt/tailscale/bin/tailscale", "--socket", "/var/run/tailscaled.socket", "netcheck", "--format=json")
	var nc struct {
		GlobalV4        string
		RegionV4Latency map[string]int
	}
	_, body, ok := strings.Cut(res.Stdout, "{")
	if ok && json.Unmarshal([]byte("{"+body), &nc) == nil && (nc.GlobalV4 != "" || len(nc.RegionV4Latency) > 0) {
		return true
	}
	return strings.Contains(r.Run(ctx, "/sbin/ping", "-c", "3", "-W", "1000", "1.1.1.1").Stdout, "round-trip")
}

// PublicIP asks a web page for the public address of this Mac. Empty without an answer.
func PublicIP(ctx context.Context, r CmdRunner) string {
	np, ok := r.(NetProber)
	if !ok {
		return ""
	}
	status, body, err := np.HTTPGetBody(ctx, "https://1.1.1.1/cdn-cgi/trace")
	if err != nil || status != 200 {
		return ""
	}
	for _, line := range strings.Split(body, "\n") {
		if ip, ok := strings.CutPrefix(strings.TrimSpace(line), "ip="); ok && ip != "" {
			return ip
		}
	}
	return ""
}

func readOuterDisks(ctx context.Context, r CmdRunner, cfg *config.Config, addErr func(string)) []DiskStatus {
	out := []DiskStatus{}
	links := HostDiskLinks(ctx, r.Run, cfg)
	if links.NotRead != "" {
		addErr(links.NotRead)
	}
	for _, ext := range cfg.Storage.External {
		ds := DiskStatus{ID: ext.ID, Volume: ext.Volume, Bus: links.Table[ext.Volume][0], Link: links.Link(ext.Volume)}
		if links.NotRead != "" {
			ds.Bus = "not read"
		}
		info, notRead := ReadVolume(ctx, r.Run, ext.Volume)
		if notRead != "" {
			ds.NotRead = true
			addErr(notRead)
		} else if info != nil {
			ds.Mounted, ds.OwnersEnabled, ds.Bus = info["Mount Point"] != "", strings.EqualFold(info["Owners"], "Enabled"), defStr(ds.Bus, info["Protocol"])
		}
		ds.OK = ds.Mounted && (!links.Judged() || strings.EqualFold(ds.Bus, ext.RequiredBus)) && (!ext.OwnersEnabled || ds.OwnersEnabled)
		out = append(out, ds)
	}
	return out
}

func collectTailnetStatus(ctx context.Context, r CmdRunner, cfg *config.Config, kept *keeper, addErr func(string)) []TailnetNodeStatus {
	script := cfg.Tool("tailnet")
	if script == "" {
		return []TailnetNodeStatus{}
	}
	complete := true
	good := func(nodes []TailnetNodeStatus) bool {
		return complete && len(nodes) > 0 && !slices.ContainsFunc(nodes, func(n TailnetNodeStatus) bool { return !n.Running || n.Interface == "" || n.AcceptRoutes })
	}
	return ask(kept, PartTailnet, tailnetKey(r, script, cfg), good, func() (nodes []TailnetNodeStatus) {
		nodes, complete = readTailnet(ctx, r, cfg, script, addErr)
		return nodes
	})
}

func readTailnet(ctx context.Context, r CmdRunner, cfg *config.Config, script string, addErr func(string)) (out []TailnetNodeStatus, complete bool) {
	args := []string{script}
	if cfg.Network.Tailscale.PeerProbeIP != "" {
		args = append(args, cfg.Network.Tailscale.PeerProbeIP)
	}
	res := r.Run(ctx, "/bin/bash", args...)
	if res.Err != nil {
		addErr("mini-tailnet-doctor probe failed")
	}
	nodesUp, ipIface, ar := parseTailnetOutput(res.Stdout)
	out = make([]TailnetNodeStatus, 0, len(cfg.Network.Tailscale.Nodes))
	for _, n := range cfg.Network.Tailscale.Nodes {
		out = append(out, TailnetNodeStatus{n.Name, n.ExpectedIP, ipIface[n.ExpectedIP], nodesUp[n.Name], n.Kind == "app" && ar})
	}
	// The doctor writes "accept-routes:" only when the app did not say it.
	return out, res.Err == nil && !strings.Contains(res.Stdout, "accept-routes:")
}

func collectJobGroups(ctx context.Context, r CmdRunner, cfg *config.Config, home, userDir, rootDir, sysFilter string, includeStages bool, now time.Time, clock func() time.Time, kept *keeper, tell func(map[string][2]int, map[string]jobLook, func(id string) string), addErr func(string)) ([]SystemGroup, jobLooks) {
	jobSystems, mjBin, own := cfg.Tool("job_systems"), cfg.Tool("jobs"), hasNoJobScripts(cfg)
	if jobSystems == "" && !own {
		return []SystemGroup{}, jobLooks{}
	}
	var sysOut CmdResult
	if !own {
		sysOut.Stdout = ask(kept, PartJobSystems, jobSystemsKey(r, cfg), func(out string) bool { return out != "" && sysOut.Err == nil && sysOut.ExitCode == 0 }, func() string {
			sysOut = r.Run(ctx, "/bin/bash", jobSystems, "list")
			return sysOut.Stdout
		})
	}
	if bad := jobnames.Problem(); bad != "" {
		addErr(bad) // a switched job, and its group, can be off the page
	}
	if sysOut.Err != nil || sysOut.ExitCode != 0 {
		why, _, _ := strings.Cut(strings.TrimSpace(sysOut.Stderr), "\n")
		addErr(strings.TrimSuffix("job-systems list failed: "+why, ": "))
		return []SystemGroup{}, jobLooks{}
	}
	specs, idByLabel := parseJobSystemsList(sysOut.Stdout), map[string]string{}
	if len(specs) == 0 && !own {
		addErr("job-systems list gave no group of jobs")
	}
	if b, err := r.ReadFile(cfg.Tool("systems")); err == nil {
		var doc struct{ Systems []struct{ ID, Label string } }
		if json.Unmarshal(b, &doc) == nil {
			for _, s := range doc.Systems {
				idByLabel[s.Label] = s.ID
			}
		}
	}
	listedAt := clock()
	list := r.Run(ctx, "/bin/launchctl", "list")
	lcMap := parseLaunchctlList(list.Stdout)
	// A Mac always has jobs, so an empty list was not read either. Part of a list says nothing about the rest.
	noList := list.Err != nil || list.ExitCode != 0 || len(lcMap) == 0
	if noList {
		lcMap = map[string][2]int{}
	}
	userPlists, rootPlists := plistSet(r, userDir), plistSet(r, rootDir)
	if own {
		userPlists, rootPlists = OwnPlists(r, userDir), OwnPlists(r, rootDir)
		specs = ownGroup(r, userPlists, rootPlists, lcMap)
	}
	// The user and the whole Mac can each have a job of the same label. The scripts of a host name one of them, and the one of the user comes first.
	rootOf := func(l string) (string, bool) {
		_, ofUser := userPlists[l]
		p, ok := rootPlists[l]
		return p, ok && (own || !ofUser)
	}
	installed := func(l string) bool { return userPlists[l] != "" || rootPlists[l] != "" }
	for _, sp := range specs {
		for i := range sp.Jobs {
			sp.Jobs[i] = jobnames.Live(sp.Jobs[i], installed)
		}
		for i := range sp.Stages {
			sp.Stages[i] = jobnames.LiveStage(sp.Stages[i], installed)
		}
	}
	systemID := func(sp jobSys) string {
		id := strings.ToLower(strings.ReplaceAll(sp.Title, " ", "-"))
		if i := strings.Index(sp.Title, " / "); i >= 0 {
			id = defStr(idByLabel[strings.TrimSpace(sp.Title[i+3:])], id)
		}
		return id
	}
	looks := jobLooks{rows: map[string]jobLook{}, at: listedAt, noList: noList}
	if len(lcMap) > 0 {
		looks.gone = func(id string) bool {
			if lbl, ok := strings.CutPrefix(id, "user:"); ok {
				_, loaded := lcMap[lbl]
				return !loaded
			}
			lbl, ok := strings.CutPrefix(id, "root:")
			return ok && len(rootPlists) > 0 && rootPlists[lbl] == ""
		}
	}
	metas := map[string]PlistMeta{} // each file is read once
	metaOf := func(path string) PlistMeta {
		meta, ok := metas[path]
		if !ok {
			b, _ := r.ReadFile(path)
			meta = ReadPlistMeta(b)
			metas[path] = meta
		}
		return meta
	}
	plistOf := func(id string) string {
		if lbl, ok := strings.CutPrefix(id, "user:"); ok {
			return userPlists[lbl]
		}
		return rootPlists[strings.TrimPrefix(id, "root:")]
	}
	// launchd is asked before mini-jobs, which can use up the time of the whole read on a busy Mac. The order also makes
	// the steps at least as new as the counters in their key.
	jr, canRead := r.(JobReader)
	if canRead {
		targets := map[string]string{}
		for _, sp := range specs {
			if sysFilter != "" && systemID(sp) != sysFilter {
				continue
			}
			for _, lbl := range sp.Jobs {
				if _, ok := userPlists[lbl]; ok {
					if _, loaded := lcMap[lbl]; loaded {
						targets["user:"+lbl] = fmt.Sprintf("gui/%d/%s", os.Getuid(), lbl)
					} else if len(lcMap) > 0 {
						looks.rows["user:"+lbl] = jobLook{read: jobRead{at: listedAt, notLoaded: true}}
					}
				}
				if _, ok := rootOf(lbl); ok {
					targets["root:"+lbl] = "system/" + lbl
				}
			}
		}
		own, canLook := r.(OwnReader)
		// began is 0 for a user job: the list gives its number by name.
		began := func(id string, pid int) int64 {
			if strings.HasPrefix(id, "user:") || !canLook {
				return 0
			}
			return own.StartOf(pid)
		}
		runs := func(id string, was keptJob) bool {
			if lbl, ok := strings.CutPrefix(id, "user:"); ok {
				return lcMap[lbl][0] == was.PID
			}
			return was.Start != 0 && was.Start == began(id, was.PID)
		}
		for id, read := range readRuns(ctx, kept, jr, targets, began, runs, listedAt, clock) {
			looks.rows[id] = jobLook{read: read}
		}
		tell(lcMap, looks.rows, func(id string) string { return metaOf(plistOf(id)).StartMode() })
	}
	running := map[int]string{}
	for id, l := range looks.rows {
		if l.read.facts.running() {
			running[l.read.facts.PID] = metaOf(plistOf(id)).Label
		}
	}
	evidence := newJobEvidence(ctx, r, home, kept, running)
	defer evidence.Wait()
	stages, stageInfos, wantedHashes := map[string]*int{}, map[string]stageMeta{}, map[string]string{}
	if includeStages && mjBin != "" {
		key := ""
		if canRead {
			key = stepsKey(specs, userPlists, metaOf, looks.rows)
		}
		rows := ask(kept, PartSteps, key, func(rows []stageMeta) bool { return len(rows) > 0 }, func() (rows []stageMeta) {
			// Without the list no step is shown, so each way to lose it is an error.
			if st := r.Run(ctx, "/bin/bash", mjBin, "--json"); st.Err != nil || st.ExitCode != 0 || json.Unmarshal([]byte(st.Stdout), &rows) != nil {
				addErr("mini-jobs --json failed")
				return nil
			}
			return rows
		})
		for _, sr := range rows {
			key := sr.Runner + "/" + sr.Name
			stages[key] = sr.RC
			stageInfos[key] = sr
			wantedHashes[opaqueLaunchdJobID(sr.Name)] = key
		}
	}
	hlHistory := loadHomelabRunsHistory(r, home, now, wantedHashes)
	stepLog := cfg.Setting("step_log")
	runnerLogHist := map[string]map[string][]JobRunRecord{}
	// covers: the log has all of today. short: the limit of the reader stopped it before that.
	type logSpan struct{ covers, short bool }
	runnerLogSpan := map[string]logSpan{}
	rootSt := map[string]miniJobStatus{}
	for _, sp := range specs {
		for _, lbl := range sp.Jobs {
			if _, ok := rootPlists[lbl]; ok && !canRead && mjBin != "" {
				if _, seen := rootSt[lbl]; !seen {
					res := r.Run(ctx, "/bin/bash", mjBin, "status", lbl)
					if res.Err == nil && res.ExitCode == 0 {
						rootSt[lbl] = parseMiniJobsStatus(ScrubLaunchctlEnv(res.Stdout))
					} else {
						rootSt[lbl] = miniJobStatus{}
					}
				}
			}
		}
	}
	jobNext := func(meta PlistMeta) string {
		if t, ok := nextCalendarRun(meta.StartCalendarIntervals, now, time.Local); ok {
			return t.Format(time.RFC3339)
		}
		return ""
	}
	midnight := now.In(time.Local)
	midnight = time.Date(midnight.Year(), midnight.Month(), midnight.Day()+1, 0, 0, 0, 0, time.Local)
	// plan gives nothing for a job that launchd will not start.
	plan := func(meta PlistMeta, loaded bool) (out []DueRuns, interval int, daily []string) {
		if !loaded || meta.Disabled {
			return nil, 0, nil
		}
		for at := now; ; {
			next, ok := nextCalendarRun(meta.StartCalendarIntervals, at, time.Local)
			if !ok || !next.Before(midnight) {
				return out, meta.StartInterval, dailyAt(meta.StartCalendarIntervals)
			}
			if k := len(out) - 1; k >= 0 && next.Sub(out[k].At) < 10*time.Minute && next.Local().Minute()/10 == out[k].At.Local().Minute()/10 {
				out[k].Runs++
			} else {
				out = append(out, DueRuns{next, 1})
			}
			at = next
		}
	}
	groups := []SystemGroup{}
	for _, sp := range specs {
		sysID := systemID(sp)
		if sysFilter != "" && sysID != sysFilter {
			continue
		}
		rows := []JobRow{}
		for _, lbl := range sp.Jobs {
			if p, ok := userPlists[lbl]; ok {
				meta := metaOf(p)
				logPath := expandPath(defStr(meta.StandardErrorPath, meta.StandardOutPath), home)
				if _, seen := runnerLogHist[lbl]; !seen && stepLog != "" && strings.HasSuffix(logPath, stepLog) {
					data, first, capped := runnerLogTail(r, logPath, dayStart(now), time.Local)
					covers := !first.IsZero() && first.Before(localDay(now))
					runnerLogHist[lbl], runnerLogSpan[lbl] = parseRunnerLogHistory(data, time.Local), logSpan{covers, capped && !covers}
				}
				e, loaded := lcMap[lbl]
				var code *int
				text, running, pid := "unloaded", false, e[0]
				if noList {
					text = "unknown"
				}
				if loaded {
					c := e[1]
					code, text, running = &c, strconv.Itoa(c), e[0] >= 0
				}
				if read := looks.rows["user:"+lbl].read; read.ok {
					st := read.facts.status()
					code, text, running, pid = st.LastExitCode, st.LastExitText, st.Running, read.facts.PID
				}
				pkg, bid := pkgInfo(meta)
				later, every, daily := plan(meta, loaded && !looks.rows["user:"+lbl].read.notLoaded)
				rows = append(rows, JobRow{ID: "user:" + lbl, Name: lbl, Domain: cfg.GUIDomain(), Running: running, LastExitCode: code, LastExitText: text, LogPath: logPath, CanKickstart: !cfg.NoSettings, Packaging: pkg, AssociatedBundleID: bid, NextRun: jobNext(meta), LaterToday: later, IntervalSec: every, DailyAt: daily, StartMode: looks.rows["user:"+lbl].read.startMode(meta), Evidence: evidence.Job(meta, running, pid), schedule: meta, plistAt: fileTime(p)}.withState())
			}
			if p, ok := rootOf(lbl); ok {
				meta := metaOf(p)
				pkg, bid := pkgInfo(meta)
				st := rootSt[lbl]
				read := looks.rows["root:"+lbl].read
				if read.ok {
					st = read.facts.status()
				}
				// Without the counter mini-jobs says if launchd has it, and gives no label when it does not.
				later, every, daily := plan(meta, looks.rows["root:"+lbl].read.ok || (!canRead && rootSt[lbl].Label != ""))
				logPath := ""
				if own {
					logPath = expandPath(defStr(meta.StandardErrorPath, meta.StandardOutPath), home)
				}
				rows = append(rows, JobRow{ID: "root:" + lbl, Name: lbl, Domain: "system", IsRoot: true, LogPath: logPath, Running: st.Running, LastExitCode: st.LastExitCode, LastExitText: defStr(st.LastExitText, "unknown"), Packaging: pkg, AssociatedBundleID: bid, NextRun: jobNext(meta), LaterToday: later, IntervalSec: every, DailyAt: daily, StartMode: read.startMode(meta), Evidence: evidence.Job(meta, st.Running, read.facts.PID), schedule: meta, plistAt: fileTime(p)}.withState())
			}
		}
		for _, key := range sp.Stages {
			if rc, ok := stages[key]; includeStages && ok {
				text := "never"
				if rc != nil {
					text = strconv.Itoa(*rc)
				}
				sr := stageInfos[key]
				var recs []JobRunRecord
				recs = append(recs, hlHistory[key]...)
				if rHist, ok := runnerLogHist[sr.Runner]; ok {
					recs = append(recs, rHist[sr.Name]...)
				}
				if st, ok := parseFlexTime(sr.LastRun); ok {
					rec := JobRunRecord{Start: st.Format(time.RFC3339), Status: statusFromExit(sr.RC), ExitCode: sr.RC, DurationSec: sr.DurSec, Source: "mini-jobs"}
					if sr.DurSec != nil && *sr.DurSec >= 0 {
						rec.End = st.Add(time.Duration(*sr.DurSec) * time.Second).Format(time.RFC3339)
					}
					recs = append(recs, rec)
				}
				look := jobLook{stage: true, recs: recs, covers: runnerLogSpan[sr.Runner].covers, short: runnerLogSpan[sr.Runner].short}
				if len(recs) > 0 && recs[len(recs)-1].Source == "mini-jobs" {
					look.newest = &recs[len(recs)-1]
				}
				looks.rows["stage:"+key] = look
				merged := mergeRunHistory(recs, maxRunsPerJob)
				var lastDur *int = sr.DurSec
				if lastDur == nil && len(merged) > 0 {
					lastDur = merged[len(merged)-1].DurationSec
				}
				next := ""
				if nt, ok := parseFlexTime(sr.NextDue); ok && nt.After(now) {
					next = nt.Format(time.RFC3339)
				}
				rows = append(rows, JobRow{ID: "stage:" + key, Name: key, Domain: "stage", IsStage: true, LastExitCode: rc, LastExitText: text, Packaging: "stage", LastRuns: merged, NextRun: next, LastDurationSec: lastDur}.withState())
			}
		}
		if len(rows) > 0 {
			groups = append(groups, SystemGroup{sysID, sp.Title, rows})
		}
	}
	return groups, looks
}

func fileTime(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

func plistSet(r CmdRunner, dir string) map[string]string {
	out := map[string]string{}
	if list, err := r.ReadDir(dir); err == nil {
		for _, e := range list {
			if strings.HasSuffix(e.Name(), ".plist") {
				out[strings.TrimSuffix(e.Name(), ".plist")] = filepath.Join(dir, e.Name())
			}
		}
	}
	return out
}

func pkgInfo(m PlistMeta) (string, string) {
	if len(m.AssociatedBundleIdentifiers) > 0 {
		return "app-starter", m.AssociatedBundleIdentifiers[0]
	}
	if len(m.ProgramArguments) > 0 && strings.Contains(m.ProgramArguments[0], "/libexec/jobs/") {
		return "app-starter", ""
	}
	return "direct", ""
}

func scanPendingScripts(r CmdRunner, dir string) []PendingScript {
	out := []PendingScript{}
	if dir == "" {
		return out
	}
	entries, err := r.ReadDir(dir)
	if err != nil {
		return out
	}
	done := map[string]bool{}
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".done"); ok {
			done[n] = true
		}
	}
	for _, e := range entries {
		if n := e.Name(); !strings.HasPrefix(n, ".") && strings.HasSuffix(n, ".sh") && !done[n] {
			out = append(out, PendingScript{n, filepath.Join(dir, n), "pending_root_script"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func parseSysctl(raw string) SystemMetrics {
	var m SystemMetrics
	for _, line := range strings.Split(raw, "\n") {
		if s, e := strings.IndexByte(line, '{'), strings.IndexByte(line, '}'); strings.Contains(line, "vm.loadavg") && s >= 0 && e > s {
			if f := strings.Fields(line[s+1 : e]); len(f) >= 3 {
				m.Load1, _ = strconv.ParseFloat(f[0], 64)
				m.Load5, _ = strconv.ParseFloat(f[1], 64)
				m.Load15, _ = strconv.ParseFloat(f[2], 64)
			}
		} else if strings.Contains(line, "vm.swapusage") {
			for _, h := range swapValRe.FindAllStringSubmatch(line, -1) {
				v, _ := strconv.ParseFloat(h[2], 64)
				v *= map[string]float64{"G": 1024, "K": 1.0 / 1024, "M": 1, "": 1}[h[3]]
				if h[1] == "total" {
					m.SwapTotalMB = v
				} else {
					m.SwapUsedMB = v
				}
			}
		}
	}
	return m
}

func parseDFUsedPct(raw string) int {
	if lines := strings.Split(strings.TrimSpace(raw), "\n"); len(lines) >= 2 {
		if f := strings.Fields(lines[1]); len(f) >= 4 {
			t, e1 := strconv.ParseFloat(f[1], 64)
			a, e2 := strconv.ParseFloat(f[3], 64)
			if e1 == nil && e2 == nil && t > 0 && t >= a {
				return int(((t-a)*100.0)/t + 0.5)
			}
		}
	}
	return 0
}

func parseDiskLinkTable(raw string) map[string][2]string {
	out := map[string][2]string{}
	for _, line := range strings.Split(raw, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "DISK") || strings.HasPrefix(line, "ok:") || strings.HasPrefix(line, "FLAG:") {
			continue
		}
		if cols := colsRe.Split(line, 5); len(cols) >= 5 {
			for _, vp := range strings.Split(cols[4], ",") {
				if f := strings.Fields(vp); len(f) > 0 && f[0] != "none" {
					out[f[0]] = [2]string{cols[2], cols[3]}
				}
			}
		}
	}
	return out
}

func parseKV(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func parseTailnetOutput(raw string) (map[string]bool, map[string]string, bool) {
	up, iface, ar := map[string]bool{}, map[string]string{}, false
	for _, line := range strings.Split(StripANSI(raw), "\n") {
		line = strings.TrimSpace(line)
		ok := strings.HasPrefix(line, "✓ ")
		if !ok && !strings.HasPrefix(line, "✗ ") && !strings.HasPrefix(line, "! ") {
			continue
		}
		body := strings.TrimSpace(line[strings.IndexByte(line, ' ')+1:])
		if i := strings.Index(body, "Homebrew tailscaled up (node "); i >= 0 {
			up[strings.TrimSuffix(body[i+29:], ")")] = ok
		} else if i := strings.Index(body, "Tailscale.app node up ("); i >= 0 {
			up[strings.TrimSuffix(body[i+23:], ")")] = ok
		} else if strings.Contains(body, "accept-routes=true") {
			ar = true
		} else if p := strings.Fields(body); strings.Contains(body, " on utun") && len(p) >= 3 && p[1] == "on" {
			iface[p[0]] = p[2]
		}
	}
	return up, iface, ar
}

func parseJobsCheck(raw string, exitCode int) ChecksResult {
	res := ChecksResult{[]string{}, []string{}}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if p, ok := strings.CutPrefix(line, "PASS "); ok {
			res.Passes = append(res.Passes, p)
		} else if f, ok := strings.CutPrefix(line, "FAIL "); ok {
			res.Failures = append(res.Failures, f)
		}
	}
	if exitCode != 0 && len(res.Failures) == 0 {
		res.Failures = append(res.Failures, fmt.Sprintf("jobs-check exited %d", exitCode))
	}
	return res
}

type jobSys struct {
	Title        string
	Jobs, Stages []string
}

func parseJobSystemsList(raw string) []jobSys {
	var specs []jobSys
	var cur *jobSys
	inHB := false
	for _, line := range strings.Split(raw, "\n") {
		if tr := strings.TrimSpace(line); tr == "" {
			continue
		} else if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			if cur != nil {
				specs, cur = append(specs, *cur), nil
			}
			inHB = tr == "Heartbeats with no launchd job"
			if !inHB {
				cur = &jobSys{Title: tr}
			}
		} else if !inHB && cur != nil {
			if p := strings.Fields(tr); len(p) >= 2 && p[0] == "job" {
				cur.Jobs = append(cur.Jobs, p[1])
			} else if len(p) >= 2 && p[0] == "stage" {
				cur.Stages = append(cur.Stages, p[1])
			}
		}
	}
	if cur != nil {
		specs = append(specs, *cur)
	}
	return specs
}

func parseMiniJobsStatus(raw string) miniJobStatus {
	f := map[string]string{}
	for k, v := range parseKV(raw) {
		f[strings.ToLower(k)] = v
	}
	rawExit := defStr(f["last exit"], "-")
	var code *int
	if n, err := strconv.Atoi(rawExit); err == nil {
		code = &n
	}
	return miniJobStatus{f["label"], strings.Trim(rawExit, "()"), f["state"] == "running", code}
}

// nextWord cuts the first word off. The rest keeps the blanks inside it.
func nextWord(text string) (word, rest string) {
	text = strings.TrimSpace(text)
	if i := strings.IndexAny(text, " \t"); i >= 0 {
		return text[:i], strings.TrimSpace(text[i:])
	}
	return text, ""
}

// parseLaunchctlList returns label -> [pid (-1 if unloaded/stopped), lastExit]. A label can have a blank in it.
func parseLaunchctlList(raw string) map[string][2]int {
	out := map[string][2]int{}
	for _, line := range strings.Split(raw, "\n") {
		first, rest := nextWord(line)
		status, label := nextWord(rest)
		if label == "" || first == "PID" {
			continue
		}
		pid := -1
		if n, err := strconv.Atoi(first); err == nil {
			pid = n
		}
		code, _ := strconv.Atoi(status)
		out[label] = [2]int{pid, code}
	}
	return out
}

// dailyAt gives nothing when one of the entries names a day, a month, or no hour: that job is not due once at that time on every day.
func dailyAt(entries []CalendarInterval) []string {
	var out []string
	for _, e := range entries {
		if e.Month != nil || e.Day != nil || e.Weekday != nil || e.Hour == nil || e.Minute == nil {
			return nil
		}
		out = append(out, fmt.Sprintf("%02d:%02d", *e.Hour, *e.Minute))
	}
	slices.Sort(out)
	return slices.Compact(out)
}
