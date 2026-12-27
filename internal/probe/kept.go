package probe

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
)

const (
	keptSchema = 1 // a kept value with another shape or meaning needs a new number
	keptFor    = 10 * time.Minute
	// Today it has 35 KB. A larger answer of a script is not worth to be written again and again, so then there is no file and each read asks for all.
	maxKeptFile = 512 << 10
)

// keptLonger are the parts with a limit of their own. A read can come a moment early, so a limit in minutes ends before the full one.
var keptLonger = map[string]time.Duration{
	// The menu tells a lost internet after 5 minutes at most.
	PartInternet: 5*time.Minute - 10*time.Second,
	// Their key shows each minute that the disk, the address or the file is the same one. The app calls a number old after 15 minutes.
	PartDisks: 15*time.Minute - 10*time.Second, PartTailnet: 15*time.Minute - 10*time.Second, PartJobSystems: 15*time.Minute - 10*time.Second,
	// A service that hangs shows after 5 minutes at most. One that ended has another process, so it shows at once.
	PartChecks: 5*time.Minute - 10*time.Second,
}

// The parts of an answer that can come from an earlier read. Each is a name in read_at, but not the last two: the process
// that runs proves them.
const (
	PartDisks      = "disk_links"
	PartTailnet    = "tailnet"
	PartJobSystems = "job_systems"
	PartSteps      = "steps"
	PartInternet   = "internet"
	PartChecks     = "checks"
	keptRuns       = "running_jobs"
	keptPrograms   = "programs"
)

// KeptPath is where the CLI keeps the slow parts of its last answer.
func KeptPath(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(RunsPath(home)), "kept.json")
}

type keptPart struct {
	At    time.Time       `json:"at"`
	Up    int64           `json:"up_ms"` // how long the Mac was up at At, so a clock that was set shows
	Key   string          `json:"key"`   // a hash of what the value depends on
	Value json.RawMessage `json:"value"`
}

type keptFile struct {
	Schema int                 `json:"schema_version"`
	Boot   string              `json:"boot"`
	Up     int64               `json:"up_ms"` // how long the Mac was up when it was saved
	Parts  map[string]keptPart `json:"parts"`
}

// keeper gives a part from the last read, or reads it and keeps it when it is good.
type keeper struct {
	path   string
	boot   bootInfo
	clock  func() time.Time
	old    map[string]keptPart
	mu     sync.Mutex
	next   map[string]keptPart
	readAt map[string]string
}

// newKeeper loads the file only with use. A file that cannot be used is as good as none: every part is read.
func newKeeper(path string, boot bootInfo, use bool, clock func() time.Time) *keeper {
	k := &keeper{path: path, boot: boot, clock: clock, next: map[string]keptPart{}, readAt: map[string]string{}}
	if !use || !k.keeps() {
		return k
	}
	k.old = k.load().Parts
	return k
}

func (k *keeper) load() keptFile {
	var got keptFile
	if b, err := os.ReadFile(k.path); err != nil || json.Unmarshal(b, &got) != nil || got.Schema != keptSchema || got.Boot != k.boot.ID {
		return keptFile{}
	}
	return got
}

func (k *keeper) up(at time.Time) int64 { return sight{at, k.boot}.up() }

// keeps is false without a file, and when nobody knows if the Mac started again since.
func (k *keeper) keeps() bool { return k.path != "" && k.boot.ID != "" }

// ask gives the kept value while its key is the same, it is good and not too old. An empty key keeps nothing.
func ask[T any](k *keeper, name, key string, good func(T) bool, read func() T) T {
	sum, now := fmt.Sprintf("%x", sha256.Sum256([]byte(key))), k.clock()
	at, up := now.UTC().Truncate(time.Second), k.up(now)
	part, ok := k.old[name]
	var v T
	limit := cmp.Or(keptLonger[name], keptFor)
	age := time.Duration(up-part.Up) * time.Millisecond
	// The clock was set since: its time would say another age.
	isSet := (at.Sub(part.At) - age).Abs() > 2*time.Second
	hit := ok && key != "" && part.Key == sum && age >= 0 && age < limit && !isSet && json.Unmarshal(part.Value, &v) == nil && good(v)
	if !hit {
		v = read()
		raw, err := json.Marshal(v)
		part, ok = keptPart{at, up, sum, raw}, err == nil && key != "" && good(v)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if ok {
		k.next[name] = part
	}
	if name != keptRuns && name != keptPrograms {
		k.readAt[name] = part.At.Format(time.RFC3339)
	}
	return v
}

// change gives a part of this read another value. It is as old as before.
func (k *keeper) change(name string, v any) {
	raw, err := json.Marshal(v)
	k.mu.Lock()
	defer k.mu.Unlock()
	part, ok := k.next[name]
	if part.Value = raw; ok && err == nil {
		k.next[name] = part
	} else {
		delete(k.next, name)
	}
}

// save writes the file for the next read. An error costs only time: the next read asks for everything.
// What another read saved since this one began is newer and stays, or an older good part would hide the failure that it saw.
// But a part that it only took over from before is dropped, because this read may have seen that one fail.
func (k *keeper) save() {
	// With every part from before there is nothing new to write.
	same := func(a, b keptPart) bool { return a.Up == b.Up && a.At.Equal(b.At) && bytes.Equal(a.Value, b.Value) }
	if !k.keeps() || maps.EqualFunc(k.next, k.old, same) && len(k.old) > 0 {
		return
	}
	unlock, err := lockRuns(context.Background(), k.path)
	if err != nil {
		return
	}
	defer unlock()
	began, up := k.up(k.boot.Read), k.up(k.clock())
	if got := k.load(); got.Up > began && got.Up <= up {
		k.next = got.Parts
		maps.DeleteFunc(k.next, func(_ string, p keptPart) bool { return p.Up < began })
	}
	if b, err := json.Marshal(keptFile{keptSchema, k.boot.ID, up, k.next}); err == nil && len(b) <= maxKeptFile {
		_ = replaceFile(k.path, b)
	} else {
		_ = os.Remove(k.path) // or an older good part would hide what this read saw
	}
}

// At is the time of the oldest fact in the answer itself and the named parts.
func (s *HostStatus) At(parts ...string) string {
	at := s.CheckedAt
	for _, p := range parts {
		got, err := time.Parse(time.RFC3339, s.ReadAt[p])
		if now, nerr := time.Parse(time.RFC3339, at); err == nil && nerr == nil && got.Before(now) {
			at = s.ReadAt[p]
		}
	}
	return at
}

// disksKey is the line of `mount` for each outer disk. It has the device and "noowners", so a disk that is not there
// or is mounted another way gives another key. A disk that came back on another port can get the same line: then its old link
// stays for up to keptFor, with its time. Empty when a disk is not mounted, or when the script is gone: then nothing old may hide it.
func disksKey(ctx context.Context, k *keeper, r CmdRunner, cfg *config.Config) string {
	if !k.keeps() || len(cfg.Storage.External) == 0 || len(cfg.Gone("disk_links")) > 0 {
		return ""
	}
	res := r.Run(ctx, "/sbin/mount")
	if res.Err != nil || res.ExitCode != 0 {
		return ""
	}
	key, lines := fmt.Sprintf("%+v %s", cfg.Storage.External, cfg.Tool("disk_links")), strings.Split(res.Stdout, "\n")
	for _, ext := range cfg.Storage.External {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, " on /Volumes/"+ext.Volume+" (") })
		if i < 0 {
			return ""
		}
		key += "\n" + lines[i]
	}
	return key
}

// tailnetKey has the interface that holds the address of each node now. A node that stops takes its address away, so that shows at once.
func tailnetKey(r CmdRunner, script string, cfg *config.Config) string {
	ts, now := cfg.Network.Tailscale, map[string]string{}
	if own, ok := r.(OwnReader); ok {
		now = own.OwnAddresses()
	}
	key := fmt.Sprintf("%s %q %+v", script, ts.PeerProbeIP, ts.Nodes)
	for _, n := range ts.Nodes {
		key += "\n" + now[n.ExpectedIP]
	}
	return key
}

// checksKey changes when a job was loaded, went away, or ended in another way, and when an always-on job has another process.
// A job on a schedule that ran again and ended well does not change it.
// Jobs of macOS come and go all day and no check asks about them.
func checksKey(r CmdRunner, script string, list map[string][2]int, rows map[string]jobLook, modeOf func(id string) string) string {
	b, err := r.ReadFile(script)
	if err != nil || len(list) == 0 {
		return ""
	}
	lines := []string{}
	for label, e := range list {
		if !strings.HasPrefix(label, "com.apple.") && !strings.HasPrefix(label, "application.") {
			lines = append(lines, fmt.Sprintf("%s %d", label, e[1]))
		}
	}
	for id, l := range rows {
		if !l.read.ok && !l.read.notLoaded {
			return ""
		}
		line := fmt.Sprintf("%s %v %s", id, l.read.notLoaded, l.read.facts.status().LastExitText)
		if modeOf(id) == "always_on" {
			line += fmt.Sprintf(" %d", l.read.facts.PID)
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	return string(b) + "\x00" + strings.Join(lines, "\n")
}

// jobSystemsKey is every file that `job-systems list` prints from.
func jobSystemsKey(r CmdRunner, cfg *config.Config) string {
	key := ""
	for _, p := range []string{cfg.Tool("job_systems"), cfg.Tool("systems"), filepath.Join(cfg.HostTools.Dir, jobnames.File)} {
		b, err := r.ReadFile(p)
		if err != nil {
			return ""
		}
		key += string(b) + "\x00"
	}
	return key
}

// stepsKey changes when a job that holds steps started, ended or ended in another way. For a job that runs all the time or
// more often than keptFor only the exit code counts, or its steps would be read each time.
func stepsKey(specs []jobSys, plists map[string]string, metaOf func(path string) PlistMeta, rows map[string]jobLook) string {
	key, seen := "steps", map[string]bool{}
	for _, sp := range specs {
		for _, st := range sp.Stages {
			runner, _, _ := strings.Cut(st, "/")
			if seen[runner] || plists[runner] == "" {
				continue
			}
			seen[runner] = true
			read := rows["user:"+runner].read
			if !read.ok && !read.notLoaded {
				return ""
			}
			meta := metaOf(plists[runner])
			key += fmt.Sprintf("\n%s %v %s", runner, read.notLoaded, read.facts.status().LastExitText)
			if every := time.Duration(meta.StartInterval) * time.Second; meta.StartMode() != "always_on" && (every == 0 || every > keptFor) {
				key += fmt.Sprintf(" %d %v", read.facts.Runs, read.facts.running())
			}
		}
	}
	return key
}

// keptJob is a job that ran at the last read, and when its process began.
type keptJob struct {
	JobFacts
	Start int64 `json:"start,omitempty"`
}

// readRuns asks launchd about every target. A job that still has the process of the last read had no new run since, so
// its counter and exit code are the same. runs says if a job has that process now, and proves nothing about a job that waits.
func readRuns(ctx context.Context, k *keeper, jr JobReader, targets map[string]string, began func(id string, pid int) int64, runs func(id string, was keptJob) bool, listedAt time.Time, clock func() time.Time) map[string]jobRead {
	out := map[string]jobRead{}
	kept := ask(k, keptRuns, "user jobs", func(m map[string]keptJob) bool { return len(m) > 0 }, func() map[string]keptJob {
		out = readJobs(ctx, jr, targets, clock)
		live := map[string]keptJob{}
		for id, read := range out {
			if read.ok && read.facts.running() {
				live[id] = keptJob{read.facts, began(id, read.facts.PID)}
			}
		}
		return live
	})
	if len(out) > 0 {
		return out
	}
	gone := false
	for id := range targets {
		was, ok := kept[id]
		if ok && was.running() && runs(id, was) {
			out[id] = jobRead{facts: was.JobFacts, at: listedAt, ok: true}
			delete(targets, id)
		} else if ok { // it is over with this process, also when the number comes back
			delete(kept, id)
			gone = true
		}
	}
	if gone {
		k.change(keptRuns, kept)
	}
	maps.Copy(out, readJobs(ctx, jr, targets, clock))
	return out
}
