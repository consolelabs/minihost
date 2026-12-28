package storage

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

const (
	schema   = 1
	keepDays = 8 // today and 7 days before
	atHour   = 2 // the next measurement, in local time
	maxTimes = 8 // so many times the Limit is the longest that a place gets
)

// Env is all that this package touches. New makes it.
type Env struct {
	Home       string
	Now        func() time.Time
	Run        func(ctx context.Context, name string, args ...string) probe.CmdResult
	Space      func() (total, free int64, err error)
	Disk       string // a folder on the disk that is measured
	FullAccess bool
	Limit      time.Duration // for each place at its first try, see plan
	Places     []Place

	TrashProgram string // empty: the one of macOS

	self   id          // the home folder
	closed map[id]bool // the guarded folders
}

// New gives the Env of a home folder, which the environment can write in many ways.
func New(home string, run func(ctx context.Context, name string, args ...string) probe.CmdResult) (Env, error) {
	const disk = "/System/Volumes/Data" // where macOS keeps all that is not macOS
	home = filepath.Clean(home)
	if !filepath.IsAbs(home) || home == "/" || strings.HasPrefix(home, "/.") { // /.nofollow and /.vol are other ways to a file
		return Env{}, errors.New("the home folder of this user is not known")
	}
	return Env{Home: home, Now: time.Now, Run: run, Disk: disk, Space: func() (int64, int64, error) { return Space(disk) }, Limit: time.Minute}, nil
}

// Space reads the size of the disk with this folder, and what is free on it.
func Space(folder string) (total, free int64, err error) {
	var st syscall.Statfs_t
	err = syscall.Statfs(folder, &st)
	return int64(st.Blocks) * int64(st.Bsize), int64(st.Bavail) * int64(st.Bsize), err
}

// BeQuiet gives this process and what it starts the lowest priority, so every other program goes first. The background class of macOS
// is no use here: it takes more than twice as long, and then a large place never fits into its time.
func BeQuiet() { _ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 19) }

type day struct {
	Day    string           `json:"day"`
	Total  int64            `json:"total"`
	Free   int64            `json:"free"`
	Groups map[string]int64 `json:"groups"` // only what was measured on that day
}

type result struct {
	Tried string    `json:"tried"` // the day of the last try
	Why   string    `json:"why,omitempty"`
	At    time.Time `json:"at"` // of Parts, which stay when a later try fails
	Parts []Part    `json:"parts"`
	Times int       `json:"times"` // the last try had so many times the Limit
	Next  int       `json:"next"`  // and the next one gets so many
}

// plan doubles the time of a place that ran out of it. One that needed more than the Limit keeps its time until it fits into the Limit again.
func (r *result) plan(ranOut bool, took, limit time.Duration) {
	if ranOut {
		r.Next = min(maxTimes, 2*r.Times)
	} else if took <= limit {
		r.Next = 1
	}
}

func (r *result) bytes() (sum int64) {
	for _, p := range r.Parts {
		sum += p.Bytes
	}
	return sum
}

type kept struct {
	Schema int                `json:"schema_version"`
	Days   []day              `json:"days"`
	Round  string             `json:"round"` // the day of the last measurement
	Of     []string           `json:"of"`    // the places in it
	Places map[string]*result `json:"places"`
}

func (k *kept) done() (n int) {
	for _, id := range k.Of {
		if r := k.Places[id]; r != nil && r.Tried == k.Round {
			n++
		}
	}
	return n
}

func (e Env) path() string { return filepath.Join(e.Home, ".local/state/minihost/storage.json") }

// load gives what is kept. A file that is damaged or of another version is as good as none.
func (e Env) load() (*kept, error) {
	k := &kept{}
	b, err := os.ReadFile(e.path())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("the kept sizes cannot be read")
	}
	if json.Unmarshal(b, k) != nil || k.Schema != schema || k.Places == nil {
		k = &kept{Schema: schema, Places: map[string]*result{}}
	}
	for i := range k.Days {
		if k.Days[i].Groups == nil {
			k.Days[i].Groups = map[string]int64{}
		}
	}
	return k, nil
}

// save swaps the whole file, under the lock. The names in it are private, so only this user can read it.
func (e Env) save(k *kept) error {
	b, _ := json.Marshal(k) // plain values, this cannot fail
	if os.WriteFile(e.path()+".new", b, 0o600) != nil || os.Rename(e.path()+".new", e.path()) != nil {
		return errors.New("the sizes cannot be kept") // the error itself names a folder
	}
	return nil
}

// lock is held for a whole measurement. The kernel frees it when the process dies.
func (e Env) lock() (free func(), isBusy bool, err error) {
	if err := os.MkdirAll(filepath.Dir(e.path()), 0o700); err != nil {
		return nil, false, errors.New("the folder of the kept sizes cannot be made")
	}
	f, err := os.OpenFile(e.path()+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, errors.New("the kept sizes cannot be locked")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, true, nil
	}
	return func() { f.Close() }, false, nil
}

func dayOf(t time.Time) string { return t.Format(time.DateOnly) }

// next is when the measurement after the one of that day begins.
func next(round string, loc *time.Location) time.Time {
	t, _ := time.ParseInLocation(time.DateOnly, round, loc)
	return time.Date(t.Year(), t.Month(), t.Day()+1, atHour, 0, 0, 0, loc)
}

// ErrBusy says that somebody else has the lock.
var ErrBusy = errors.New("another measurement or clean-up runs")

// hold takes the lock. A report has it for a moment, to see if a measurement runs.
func (e Env) hold() (free func(), err error) {
	free, isBusy, err := e.lock()
	for i := 0; isBusy && i < 20; i++ {
		time.Sleep(50 * time.Millisecond)
		free, isBusy, err = e.lock()
	}
	if isBusy {
		return nil, ErrBusy
	}
	return free, err
}

// Measure reads each place that was not tried today, one after the other, and keeps each size at once. So one that was stopped goes on later.
func (e Env) Measure(ctx context.Context) error {
	free, err := e.hold()
	if err != nil {
		return err
	}
	defer free()
	k, err := e.load()
	if err != nil {
		return err
	}
	fi, err := os.Stat(e.Disk)
	if err != nil {
		return errors.New("the inside disk cannot be read")
	}
	disk, _ := statOf(fi)
	if err := e.know(); err != nil {
		return err
	}
	all, today := e.find(disk.dev), dayOf(e.Now())
	total, left, err := e.Space()
	if err != nil {
		return errors.New("the free space cannot be read")
	}
	if k.Round = today; len(k.Days) == 0 || k.Days[len(k.Days)-1].Day != today {
		k.Days = append(k.Days, day{today, total, left, map[string]int64{}})
	}
	k.Days = slices.DeleteFunc(k.Days, func(d day) bool { return d.Day <= dayOf(e.Now().AddDate(0, 0, -keepDays)) || d.Day > today })
	now, places, others := &k.Days[len(k.Days)-1], map[string]*result{}, map[uint64]bool{}
	k.Of = nil
	for _, f := range all {
		k.Of = append(k.Of, f.ID)
		if places[f.ID] = k.Places[f.ID]; places[f.ID] == nil {
			places[f.ID] = &result{}
		}
		for _, r := range f.roots {
			others[r.id] = true
		}
	}
	seen := map[uint64]bool{} // files with more than one name, in the places that are measured
	k.Places = places         // one that is gone, or no place any more, has no size
	for _, f := range all {
		r := places[f.ID]
		if r.Tried == today {
			continue
		}
		if err := e.save(k); err != nil {
			return err
		}
		r.Times = max(1, r.Next)
		began, limited := time.Now(), e
		limited.Limit *= time.Duration(r.Times)
		parts, why := limited.measure(ctx, f, disk.dev, others, seen)
		if ctx.Err() != nil {
			return ctx.Err() // it was stopped, so this one was not tried
		}
		took := time.Since(began)
		r.plan(why == NoTime || took >= limited.Limit, took, e.Limit)
		if r.Tried, r.Why = today, why; why != "" {
			continue
		}
		r.At, r.Parts = e.Now().UTC().Truncate(time.Second), parts
		for _, p := range parts {
			now.Groups[f.ID+"/"+p.Kind] += p.Bytes
		}
		if len(parts) == 0 {
			now.Groups[f.ID+"/"+f.Kind] = 0
		}
	}
	return e.save(k)
}

// measure reads one place in its time.
func (e Env) measure(ctx context.Context, f found, dev uint64, others, seen map[uint64]bool) (all []Part, why string) {
	if f.why != "" {
		return nil, f.why
	}
	ctx, stop := context.WithTimeout(ctx, e.Limit)
	defer stop()
	w := &walker{env: e, dev: dev, others: others, seen: maps.Clone(seen)}
	for _, r := range f.roots {
		parts, err := w.parts(ctx, r.path, f.Copies)
		if ctx.Err() != nil {
			return nil, NoTime
		} else if err != nil {
			return nil, e.why(err)
		}
		all = append(all, parts...)
	}
	for i := range all {
		all[i].Kind = f.Kind
	}
	maps.Copy(seen, w.seen)
	return all, ""
}
