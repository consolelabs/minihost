package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
)

const (
	// An always-on job with 5 new runs in 30 minutes is a crash loop. launchd waits 10 seconds between two starts,
	// so a job that dies at once gets there in about a minute. A planned restart is 1 new run, and an update with
	// a second try or a slow network after a restart of the Mac stays under 5. A job without a new run for
	// 15 minutes is out of the loop.
	loopRuns     = 5
	loopWindow   = 30 * time.Minute
	loopQuiet    = 15 * time.Minute
	sampleEvery  = 5 * time.Minute
	dayLength    = 24 * time.Hour
	mergeStep    = 15 * time.Minute // equal runs in one quarter of an hour are one entry
	maxDayRuns   = 200              // entries per job, the oldest go first
	maxStepRuns  = 300              // runs per step, one every 5 minutes for a day
	maxAnswer    = 1500             // entries in one answer, about 400 KiB. fleet status takes an answer of 1 MiB
	maxRunsFile  = 256 << 10
	forgetAfter  = 30 * 24 * time.Hour // a job that was not seen for so long
	clockSlack   = 2 * time.Minute     // more than two readers at once can differ
	runsLockWait = 2 * time.Second
	runsSchema   = 1
	crashLoop    = "crash_loop"
)

// DayRun is one run, or several equal runs close together. For a whole job launchd gives a counter and no start
// time, so the run began after From and at To at the latest. A step has its exact start in both.
type DayRun struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// it had ended by then
	End  *time.Time `json:"end,omitempty"`
	Runs int        `json:"runs"`
	// ok, failed, running, or unknown when no read saw how it ended
	Status   string `json:"status"`
	ExitCode *int   `json:"exit_code"`
}

func (d DayRun) last() time.Time {
	if d.End != nil {
		return *d.End
	}
	return d.To
}

// JobResult is how the last run that a read saw ended.
type JobResult struct {
	// the first read that saw it, so the run ended at that time or before
	SeenAt   time.Time `json:"seen_at"`
	Status   string    `json:"status"`
	ExitCode int       `json:"exit_code"`
	// it ended before the Mac started
	BeforeRestart bool `json:"before_restart"`
}

// bootInfo names one start of the Mac. ID stays the same when the clock is set, At moves with the clock.
// Read is when At was read, so both are from the same clock.
type bootInfo struct {
	ID       string
	At, Read time.Time
}

var (
	bootTimeRe = regexp.MustCompile(`kern\.boottime:[^\n]*?\bsec = (\d+), usec = (\d+)`)
	bootIDRe   = regexp.MustCompile(`kern\.bootsessionuuid: ([0-9A-Fa-f-]{36})`)
)

func parseBoot(sysctl string, read time.Time) bootInfo {
	at, id := bootTimeRe.FindStringSubmatch(sysctl), bootIDRe.FindStringSubmatch(sysctl)
	if at == nil || id == nil {
		return bootInfo{}
	}
	sec, _ := strconv.ParseInt(at[1], 10, 64)
	usec, _ := strconv.ParseInt(at[2], 10, 64)
	return bootInfo{id[1], time.UnixMicro(sec*1e6 + usec).UTC(), read}
}

// runSample is the counter at one moment, in milliseconds since the Mac started.
type runSample struct {
	Up   int64 `json:"up_ms"`
	Runs int   `json:"runs"`
}

// stepRun is one run of a step. It is never put together with another one, or it could not be compared with the
// other sources of the same run.
type stepRun struct {
	Start int64 `json:"s"` // seconds since 1970
	Dur   *int  `json:"d,omitempty"`
	Exit  *int  `json:"x,omitempty"`
}

// storedJob is what the reads so far know of one job.
type storedJob struct {
	SeenAt time.Time `json:"seen_at"`
	// how long the Mac was up at SeenAt. It orders two reads when the clock moves
	Up   int64  `json:"up_ms"`
	Boot string `json:"boot,omitempty"`
	Runs int    `json:"runs"`
	// the number of the last run that had ended
	Ended int `json:"ended"`
	// the first read that saw the counter at Runs, in milliseconds since the Mac started
	Moved    int64       `json:"moved_ms"`
	Samples  []runSample `json:"samples,omitempty"`
	Last     *JobResult  `json:"last,omitempty"`
	LastBoot string      `json:"last_boot,omitempty"`
	// the first read that saw the job loaded again while the Mac was up, so the load was then or before
	Loaded time.Time `json:"loaded,omitzero"`
	Day    []DayRun  `json:"day,omitempty"`
	Steps  []stepRun `json:"steps,omitempty"`
	// the last save that had to drop runs of its day
	Cut time.Time `json:"cut,omitzero"`
	// the last read that saw a new run end well. Day forgets it after a day, and Last with the next failure
	Good time.Time `json:"good,omitzero"`
	// the last read that saw one run go on for loopQuiet. For an always-on job that is as good as a run that ended well
	Steady time.Time `json:"steady,omitzero"`
}

// broken says whether an entry holds a number that observe never writes.
func (j *storedJob) broken() bool {
	return j.Runs < 0 || j.Up < 0 || j.Moved < 0 || slices.ContainsFunc(j.Samples, func(o runSample) bool { return o.Up < 0 || o.Runs < 0 })
}

// sight is one look at one job.
type sight struct {
	at   time.Time
	boot bootInfo
}

// up is how long the Mac was up, in milliseconds. The clock counts only up to the read of the boot time, and what
// comes after is the monotonic time of this process, so a clock that is set in between changes nothing.
func (s sight) up() int64 {
	return max(0, (s.boot.Read.Sub(s.boot.At) + s.at.Sub(s.boot.Read)).Milliseconds())
}

// newerThan says whether another reader already saved a later look at this job. Two readers are never further
// apart than clockSlack. A larger distance is a wrong number in the file, which must not stop the history.
func (j *storedJob) newerThan(s sight, runs int) bool {
	ahead := j.Up - s.up()
	return j.Boot == s.boot.ID && ahead <= clockSlack.Milliseconds() && (ahead > 0 || (ahead == 0 && runs < j.Runs))
}

// observe adds what launchd said now. The counter starts again when the Mac starts or the job is loaded again.
func (j *storedJob) observe(s sight, f JobFacts) {
	if j.newerThan(s, f.Runs) {
		return
	}
	at, up, before, from, since := s.at.UTC().Truncate(time.Second), s.up(), j.Runs, j.SeenAt, j.Up
	sameBoot, sameLoad := j.Boot == s.boot.ID, j.Boot == s.boot.ID && f.Runs >= j.Runs
	if !sameBoot {
		from, since = s.boot.At.Truncate(time.Second), 0
	}
	if from.After(at) {
		from = at
	}
	// Only gone leaves a job of this start of the Mac without a sample.
	if sameBoot && (!sameLoad || len(j.Samples) == 0) {
		j.Loaded = at
	}
	if !sameLoad || j.Up > up {
		j.Samples = nil
	}
	if !sameLoad {
		before, j.Ended = 0, 0
	}
	if len(j.Samples) == 0 {
		j.Samples = []runSample{{min(since, up), before}}
	}
	now := 0 // 1 when a run is in progress. Its number is f.Runs, and Exit is of the run before it.
	if f.running() {
		now = 1
	}
	ended, status := f.Runs-now, statusFromExit(f.Exit)
	// A failure without a run counts too: launchd could not start the job.
	known := f.Exit != nil && (ended > 0 || *f.Exit != 0)
	changed := known && (j.Last == nil || j.LastBoot != s.boot.ID || j.Last.ExitCode != *f.Exit)
	if k := len(j.Day) - 1; k >= 0 && j.Day[k].Status == "running" && !(sameLoad && f.Runs == before && now == 1) {
		j.Day[k].Status, j.Day[k].End = "unknown", &at
		if sameLoad && ended == before && known {
			j.Day[k].Status, j.Day[k].ExitCode = status, f.Exit
		}
	}
	add := func(runs int, d DayRun) {
		if runs > 0 {
			d.From, d.To, d.Runs = from, at, runs
			j.Day = append(j.Day, d)
		}
	}
	fresh := f.Runs - before
	if fresh > 0 {
		result := 0
		if known && fresh > now {
			result = 1
		}
		add(fresh-now-result, DayRun{Status: "unknown", End: &at})
		add(result, DayRun{Status: status, ExitCode: f.Exit, End: &at})
		add(now, DayRun{Status: "running"})
	} else if changed && ended == j.Ended {
		add(1, DayRun{Status: status, ExitCode: f.Exit, End: &at}) // a new exit that the counter does not show
	}
	if known && (changed || ended > j.Ended) {
		j.Last, j.LastBoot = &JobResult{SeenAt: at, Status: status, ExitCode: *f.Exit}, s.boot.ID
		if status == "ok" {
			j.Good = at
		}
	}
	if fresh != 0 || j.Moved > up {
		j.Moved = up
	}
	j.SeenAt, j.Up, j.Boot, j.Runs, j.Ended = at, up, s.boot.ID, f.Runs, ended
	if up-j.Moved >= loopQuiet.Milliseconds() {
		if now == 1 {
			j.Steady = at
		}
		j.Samples = nil // the runs before the quiet time do not count for the next loop
	}
	if k := len(j.Samples); k == 0 || up-j.Samples[k-1].Up >= sampleEvery.Milliseconds() {
		j.Samples = append(j.Samples, runSample{up, f.Runs})
	}
	for len(j.Samples) > 1 && up-j.Samples[1].Up >= loopWindow.Milliseconds() {
		j.Samples = j.Samples[1:]
	}
}

// gone notes that the job is not loaded. When it comes back its counter starts again.
func (j *storedJob) gone(s sight) {
	if j.newerThan(s, 0) {
		return
	}
	at := s.at.UTC().Truncate(time.Second)
	if k := len(j.Day) - 1; k >= 0 && j.Day[k].Status == "running" {
		j.Day[k].Status, j.Day[k].End = "unknown", &at
	}
	j.SeenAt, j.Up, j.Boot, j.Runs, j.Ended, j.Samples = at, s.up(), s.boot.ID, 0, 0, nil
}

// looping compares the counter with every sample. A sample from before the window, which is there when reads are
// far apart and on the first read, has a limit that grows with its age.
func (j *storedJob) looping() bool {
	return slices.ContainsFunc(j.Samples, func(o runSample) bool {
		return j.Runs-o.Runs >= loopRuns*max(1, int((j.Up-o.Up)/loopWindow.Milliseconds()))
	})
}

// addStep keeps the newest run of a step, which mini-jobs gives with its exact start.
func (j *storedJob) addStep(at time.Time, run *JobRunRecord) {
	j.SeenAt = at.UTC().Truncate(time.Second)
	if run == nil {
		return
	}
	start, ok := parseFlexTime(run.Start)
	if ok && run.ExitCode != nil && *run.ExitCode == 0 && start.After(j.Good) {
		j.Good = start.UTC().Truncate(time.Second)
	}
	if ok && !slices.ContainsFunc(j.Steps, func(o stepRun) bool { return o.Start == start.Unix() }) {
		j.Steps = append(j.Steps, stepRun{start.Unix(), run.DurationSec, run.ExitCode})
	}
}

func (r stepRun) record() JobRunRecord {
	start := time.Unix(r.Start, 0).UTC()
	rec := JobRunRecord{Start: start.Format(time.RFC3339), Status: statusFromExit(r.Exit), ExitCode: r.Exit, DurationSec: r.Dur, Source: "mini-jobs"}
	if r.Dur != nil && *r.Dur >= 0 {
		rec.End = start.Add(time.Duration(*r.Dur) * time.Second).Format(time.RFC3339)
	}
	return rec
}

// tidySteps drops what is more than a day away. Above the limit the oldest go: good runs before failures of today, and
// the newest failure of today stays. cut says that a run of today went. The start comes from the stamp of the step, so
// it is not changed when the clock moved: the other sources say the same.
func tidySteps(steps []stepRun, now time.Time, limit int) (out []stepRun, cut bool) {
	since := dayStart(now)
	steps = slices.DeleteFunc(steps, func(r stepRun) bool {
		at := time.Unix(r.Start, 0)
		return at.Before(since) || at.Sub(now) > dayLength
	})
	midnight, over := localDay(now).Unix(), len(steps)-limit
	failed := func(r stepRun) bool { return r.Start >= midnight && r.Exit != nil && *r.Exit != 0 }
	newest := int64(-1)
	for _, r := range steps {
		if failed(r) {
			newest = max(newest, r.Start)
		}
	}
	for _, failuresToo := range []bool{false, true} {
		steps = slices.DeleteFunc(steps, func(r stepRun) bool {
			if over <= 0 || r.Start == newest || (failed(r) && !failuresToo) {
				return false
			}
			over--
			cut = cut || r.Start >= midnight
			return true
		})
	}
	return steps, cut
}

func (r JobRunRecord) dayRun() (DayRun, bool) {
	start, ok := parseFlexTime(r.Start)
	d := DayRun{From: start, To: start, Runs: 1, Status: r.Status, ExitCode: r.ExitCode}
	if end, eok := parseFlexTime(r.End); eok {
		d.End = &end
	}
	return d, ok
}

func localDay(t time.Time) time.Time {
	t = t.In(time.Local)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

// dayStart is where the runs of the answer begin: 24 hours ago, or the local midnight when that is earlier, as it is
// late on a day of 25 hours.
func dayStart(now time.Time) time.Time {
	if midnight, ago := localDay(now), now.Add(-dayLength); midnight.After(ago) {
		return ago
	} else {
		return midnight
	}
}

// alike says whether two entries may become one: they ended the same way on one local day. A run that began before the
// local midnight stays apart from one of today, or nobody could tell which day failed. A run in progress stays alone.
func alike(a, b DayRun) bool {
	return a.Status == b.Status && a.Status != "running" && localDay(a.From).Equal(localDay(b.From)) && localDay(a.To).Equal(localDay(b.To))
}

// oneEntry makes one entry of two. The one with the later To says when and how they ended.
func oneEntry(a, b DayRun) DayRun {
	if b.To.Before(a.To) {
		a, b = b, a
	}
	b.Runs += a.Runs
	if a.From.Before(b.From) {
		b.From = a.From
	}
	return b
}

// byEnd puts a day in the order of To. A run in progress goes last, where observe looks for it.
func byEnd(a, b DayRun) int {
	if x, y := a.Status == "running", b.Status == "running"; x != y {
		if x {
			return 1
		}
		return -1
	}
	return a.To.Compare(b.To)
}

// join puts the entries that ended the same way in one span of time together. Those after before stay as they are.
func join(day []DayRun, span time.Duration, before time.Time) []DayRun {
	out := []DayRun{}
	for _, d := range day {
		to, last, isOpen := d.To.Truncate(span), d.last().Truncate(span), d.To.Before(before)
		// alike looks up four local days, so it goes last: this runs for every pair of entries, twice in each read.
		same := func(o DayRun) bool {
			return isOpen && o.Status == d.Status && (o.ExitCode == nil) == (d.ExitCode == nil) &&
				(o.ExitCode == nil || *o.ExitCode == *d.ExitCode) && (o.End == nil) == (d.End == nil) &&
				o.To.Truncate(span).Equal(to) && o.last().Truncate(span).Equal(last) && alike(o, d)
		}
		if i := slices.IndexFunc(out, same); i >= 0 {
			out[i] = oneEntry(out[i], d)
		} else {
			out = append(out, d)
		}
	}
	// A joined entry may now end after one that stands behind it.
	slices.SortStableFunc(out, byEnd)
	return out
}

// tidyDay drops what is older than dayStart and puts equal runs of one quarter of an hour together. Above the limit the
// days before today go first. Then older entries of today are joined over longer times, then whatever their exit code,
// so no run is lost. Only a limit below that drops entries, never a failure, and cut says so.
func tidyDay(day []DayRun, now time.Time, limit int) (out []DayRun, cut bool) {
	since := dayStart(now)
	out = slices.DeleteFunc(slices.Clone(day), func(d DayRun) bool { return d.Status != "running" && d.last().Before(since) })
	out = join(out, mergeStep, now.Add(clockSlack+time.Second))
	midnight, over := localDay(now), len(out)-limit
	out = slices.DeleteFunc(out, func(d DayRun) bool {
		if over <= 0 || d.Status == "running" || !d.To.Before(midnight) {
			return false
		}
		over--
		return true
	})
	for _, span := range []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour} {
		if len(out) <= limit {
			return out, false
		}
		out = join(out, span, now.Add(-time.Hour))
	}
	for i := 0; i < len(out) && len(out) > limit; {
		k := slices.IndexFunc(out[i+1:], func(d DayRun) bool { return alike(out[i], d) })
		if k < 0 {
			i++
			continue
		}
		k += i + 1
		out[k] = oneEntry(out[i], out[k])
		out = slices.Delete(out, i, i+1)
	}
	over = len(out) - limit
	out = slices.DeleteFunc(out, func(d DayRun) bool {
		if over <= 0 || d.Status == "running" || d.Status == "failed" {
			return false
		}
		over--
		cut = cut || !d.To.Before(midnight)
		return true
	})
	return out, cut
}

// runsFile is ~/.local/state/minihost/runs.json. It holds job names, times and exit codes, and no text of a job.
type runsFile struct {
	Schema   int                   `json:"schema_version"`
	BootID   string                `json:"boot"`
	BootTime time.Time             `json:"boot_time"`
	Jobs     map[string]*storedJob `json:"jobs"`
}

// loadRuns never fails: a damaged file gives an empty history and a word about it. A job that was seen since the Mac
// started is kept whatever the clock says: a clock that jumps ahead does not make it old.
func loadRuns(path string, now time.Time, bootID string) (runsFile, error) {
	fresh := runsFile{Schema: runsSchema, Jobs: map[string]*storedJob{}}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fresh, nil
	}
	if err != nil {
		return fresh, errors.New("the run history cannot be read and starts again")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 2*maxRunsFile))
	var got runsFile
	if err != nil || json.Unmarshal(b, &got) != nil || got.Schema != runsSchema || got.Jobs == nil {
		return fresh, errors.New("the run history was damaged and starts again")
	}
	// After the clock moved back, what was seen "later" was seen before now.
	latest := now.UTC().Truncate(time.Second)
	fix := func(t *time.Time) {
		if t != nil && t.Sub(latest) > clockSlack {
			*t = latest
		}
	}
	for id, j := range got.Jobs {
		if j == nil || j.broken() || (now.Sub(j.SeenAt) > forgetAfter && (bootID == "" || j.Boot != bootID)) {
			delete(got.Jobs, id)
			continue
		}
		fix(&j.SeenAt)
		fix(&j.Loaded)
		fix(&j.Cut)
		fix(&j.Good)
		fix(&j.Steady)
		for i := range j.Day {
			fix(&j.Day[i].From)
			fix(&j.Day[i].To)
			fix(j.Day[i].End)
		}
		if j.Last != nil {
			fix(&j.Last.SeenAt)
		}
	}
	return got, nil
}

// saveRuns replaces the file in one step. A file that is too large loses its oldest runs.
func saveRuns(path string, rf runsFile, now time.Time) error {
	var b []byte
	for limit := maxDayRuns; ; limit /= 2 {
		for _, j := range rf.Jobs {
			day, cutDay := tidyDay(j.Day, now, limit)
			steps, cutSteps := tidySteps(j.Steps, now, limit*maxStepRuns/maxDayRuns)
			j.Day, j.Steps = day, steps
			if cutDay || cutSteps {
				j.Cut = now.UTC().Truncate(time.Second)
			}
		}
		var err error
		if b, err = json.Marshal(rf); err != nil {
			return fmt.Errorf("encoding the run history: %w", err)
		}
		if len(b) <= maxRunsFile {
			break
		}
		if limit == 0 {
			return errors.New("the run history is too large to save")
		}
	}
	if err := replaceFile(path, b); err != nil {
		return fmt.Errorf("saving the run history: %w", err)
	}
	return nil
}

// replaceFile writes a file next to path and puts it in its place, so a reader never sees half of it.
func replaceFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".runs.tmp-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// lockRuns keeps a second reader out between load and save. The kernel frees the lock when a process dies.
func lockRuns(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("locking the run history: %w", err)
	}
	for end := time.Now().Add(runsLockWait); ; time.Sleep(20 * time.Millisecond) {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return func() { _ = f.Close() }, nil
		}
		if ctx.Err() != nil || time.Now().After(end) {
			_ = f.Close()
			return nil, fmt.Errorf("locking the run history: %w", err)
		}
	}
}

// loopFree says whether a read of this start of the Mac saw the job loaded and without a loop a short time ago. A
// missed read leaves SeenAt as it was, so the history grows old. gone leaves no sample.
func (j *storedJob) loopFree(boot bootInfo, now time.Time) bool {
	return j != nil && boot.ID != "" && j.Boot == boot.ID && now.Sub(j.SeenAt) < loopWindow && len(j.Samples) > 0 && !j.looping()
}

// jobLooks is what one status read learned about the runs, by row ID. gone says whether a job without a row
// is not loaded any more, and is nil when launchd gave no list.
type jobLooks struct {
	rows map[string]jobLook
	gone func(id string) bool
	at   time.Time // when launchd gave the list
	// launchctl list failed or was empty
	noList bool
}

type jobLook struct {
	read   jobRead        // the counter, when launchd gave it
	stage  bool           // a step of a parent job, which launchd does not know
	newest *JobRunRecord  // of a step: its newest run
	recs   []JobRunRecord // of a step: its other sources
	covers bool           // of a step: recs has every run of today
	short  bool           // of a step: a log with runs of today was not read back to midnight
}

// applyRuns puts the counter, the history and the failures that only they show into the rows.
// With an empty path nothing is kept, and the first look at a job is compared with the start of the Mac.
func applyRuns(ctx context.Context, path string, boot bootInfo, groups []SystemGroup, looks jobLooks, now time.Time, addErr func(string)) {
	rf := runsFile{Schema: runsSchema, Jobs: map[string]*storedJob{}}
	save := false
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			addErr("run history: " + err.Error())
		} else if unlock, err := lockRuns(ctx, path); err != nil {
			addErr(err.Error())
			rf, _ = loadRuns(path, now, boot.ID)
		} else {
			defer unlock()
			save = true
			if rf, err = loadRuns(path, now, boot.ID); err != nil {
				addErr(err.Error())
			}
		}
	}
	// The clock is corrected a little all the time. One start of the Mac keeps one time, or a reader takes it for two.
	started := boot.At.Truncate(time.Second)
	if d := rf.BootTime.Sub(started).Abs(); boot.ID != "" && (rf.BootID != boot.ID || d > clockSlack) {
		rf.BootID, rf.BootTime = boot.ID, started
	}
	unread := 0
	for id, l := range looks.rows {
		j := rf.Jobs[id]
		if j == nil {
			j = &storedJob{}
		}
		switch {
		case l.stage:
			j.addStep(now, l.newest)
		case boot.ID == "":
			continue
		case l.read.notLoaded:
			j.gone(sight{l.read.at, boot})
		case l.read.ok:
			j.observe(sight{l.read.at, boot}, l.read.facts)
		default:
			unread++
			continue
		}
		rf.Jobs[id] = j
	}
	for id, j := range rf.Jobs {
		if _, ok := looks.rows[id]; !ok && boot.ID != "" && j.Runs > 0 && looks.gone != nil && looks.gone(id) {
			j.gone(sight{looks.at, boot})
		}
	}
	if unread > 0 {
		addErr(fmt.Sprintf("the run counter of %d jobs was not read", unread))
	}
	if save {
		if err := saveRuns(path, rf, now); err != nil {
			addErr(err.Error())
		}
	}
	entries := 0
	for g := range groups {
		for i := range groups[g].Rows {
			row := &groups[g].Rows[i]
			if l, ok := looks.rows[row.ID]; ok {
				row.addRuns(l, rf, boot, now)
				entries += len(row.DayRuns)
			} else if j := rf.Jobs[row.ID]; looks.noList && j.loopFree(boot, now) {
				row.wasRunning = j.Runs > j.Ended
			}
		}
	}
	for limit := maxDayRuns / 2; entries > maxAnswer && limit > 0; limit /= 2 {
		entries = 0
		for g := range groups {
			for i := range groups[g].Rows {
				row := &groups[g].Rows[i]
				if row.DayRuns != nil {
					day, cut := tidyDay(row.DayRuns, now, limit)
					row.DayRuns, row.DayRunsCut = day, row.DayRunsCut || cut
				}
				entries += len(row.DayRuns)
			}
		}
	}
}

// LoopProven gives a test that is true only when the run history proves that a job is in a crash loop: the file was
// read well, and it saw the job less than 30 minutes ago in this start of the Mac with a counter that loops. The file
// and the start of the Mac are read at the first call. It writes nothing.
func LoopProven(ctx context.Context, r CmdRunner, path string, now time.Time) func(id string) bool {
	read := sync.OnceValues(func() (map[string]*storedJob, string) {
		res := r.Run(ctx, "/usr/sbin/sysctl", "kern.boottime", "kern.bootsessionuuid")
		boot := parseBoot(res.Stdout, now)
		rf, err := loadRuns(path, now, boot.ID)
		if res.Err != nil || res.ExitCode != 0 || boot.ID == "" || err != nil {
			return nil, ""
		}
		return rf.Jobs, boot.ID
	})
	return func(id string) bool {
		jobs, boot := read()
		j := jobs[id]
		return j != nil && j.Boot == boot && now.Sub(j.SeenAt) < loopWindow && j.looping()
	}
}

// missedGrace is how late launchd may start a job before the job counts as missed.
const missedGrace = 10 * time.Minute

// ranSince says whether a run or a result of this start of the Mac is known.
func (j *storedJob) ranSince(boot bootInfo) bool {
	return (j.Last != nil && j.LastBoot == boot.ID) || slices.ContainsFunc(j.Day, func(d DayRun) bool { return d.To.After(boot.At) })
}

// missed finds the first time a job that never ran was due. A run before the last start of the Mac or before the load does not count.
// The counter starts again with each load. When the job ran and no read saw when it was loaded again, nobody knows what was due.
func (r *JobRow) missed(boot bootInfo, j *storedJob, now time.Time) string {
	if r.StartMode != "scheduled" || r.schedule.Disabled || r.Running || r.RunCount == nil || *r.RunCount > 0 {
		return ""
	}
	since := boot.At
	if j != nil && j.Loaded.After(since) {
		since = j.Loaded
	} else if j != nil && j.ranSince(boot) {
		return ""
	}
	if r.plistAt.After(since) {
		since = r.plistAt
	}
	due, ok := nextCalendarRun(r.schedule.StartCalendarIntervals, since, time.Local)
	if n := r.schedule.StartInterval; n > 0 {
		if t := since.Add(time.Duration(n) * time.Second); !ok || t.Before(due) {
			due, ok = t, true
		}
	}
	if !ok || due.Add(missedGrace).After(now) {
		return ""
	}
	return due.UTC().Format(time.RFC3339)
}

// saw puts the last good time into the row, when there is one.
func (r *JobRow) saw(good time.Time) {
	if !good.IsZero() {
		r.LastGood = &good
	}
}

func (r *JobRow) addRuns(l jobLook, rf runsFile, boot bootInfo, now time.Time) {
	j, midnight := rf.Jobs[r.ID], localDay(now)
	lost := j != nil && !j.Cut.Before(midnight) // the file had to drop runs of today
	if l.stage {
		recs := l.recs
		for _, run := range j.Steps {
			recs = append(recs, run.record())
		}
		day := []DayRun{}
		for _, rec := range mergeRunHistory(recs, maxStageDayRuns) {
			if d, ok := rec.dayRun(); ok {
				day = append(day, d)
			}
		}
		full := len(day) == maxStageDayRuns && !day[0].From.Before(midnight)
		good := j.Good
		for _, d := range day {
			if d.Status == "ok" && d.From.After(good) {
				good = d.From.UTC().Truncate(time.Second)
			}
		}
		r.saw(good)
		out, cut := tidyDay(day, now, maxDayRuns)
		r.DayRuns, r.DayRunsCut = out, cut || full || l.short || (lost && !l.covers)
		return
	}
	if l.read.ok {
		r.RunCount = &l.read.facts.Runs
	} else if !l.read.notLoaded && r.State == "ok" {
		// `launchctl list` says 0 for a job that never ran, so without the counter only an earlier read can prove a run.
		switch {
		case j == nil || boot.ID == "" || j.Boot != boot.ID:
			r.State, r.LastExitCode, r.LastExitText = "waiting", nil, "unknown"
		case j.Runs == 0:
			r.State, r.LastExitCode, r.LastExitText = "scheduled", nil, "never exited"
		}
	}
	if boot.ID == "" {
		return
	}
	r.BootTime = rf.BootTime.UTC().Format(time.RFC3339)
	r.MissedRun = r.missed(bootInfo{ID: boot.ID, At: rf.BootTime}, j, now)
	if j == nil {
		return
	}
	r.noLoop = j.loopFree(boot, now)
	out, cut := tidyDay(j.Day, now, maxDayRuns)
	r.DayRuns, r.DayRunsCut = out, cut || lost
	r.saw(j.Good)
	if r.StartMode == "always_on" && j.Steady.After(j.Good) {
		r.saw(j.Steady)
	}
	if j.Last != nil {
		last := *j.Last
		last.BeforeRestart = j.LastBoot != boot.ID
		r.LastResult = &last
	}
	if l.read.ok && r.StartMode == "always_on" && j.looping() {
		r.State, r.Failure = "failed", crashLoop
	}
}
