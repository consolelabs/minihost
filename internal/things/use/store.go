package use

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

const (
	// Days with today, and Settings tells them. Reports looks at single samples only in the last 24 hours, and at hours only in the last week: a trip to another
	// time zone moves the days of a week. All else is one sum a day, and a busy Mac writes about 30 KB a day of these.
	hourAfter, dayAfter = 2, 9 // days
	maxStore            = 15 << 20
	maxFile             = 50 << 20    // of one file. The version before could write such a day, and it is read and made small like any other
	squeezeAt           = 12 << 20    // from here old days get small earlier, so maxStore is never reached
	stateName           = "last.json" // the last counters that were read, "pid@start"
	when                = "at"        // next to them: the time they were read
)

// ErrBusy says that another Sample or Fold is at work in the same folder.
var ErrBusy = errors.New("another sample is running")

// ErrNothing says that no line was written: every source failed, or it is the first look at the counters.
var ErrNothing = errors.New("there was nothing to store")

// line is one line of a day file: one sample, one hour or one day. A sample or an hour
// never crosses a full hour, so the sums of hours and days are exact. row is how it is written.
type line struct {
	From int64 // unix seconds
	At   int64 // its end
	Use  map[string]sum
	Disk map[string][5]int64 // when, then size, used and free in bytes, then 1 for read-only
}

type sum struct {
	Spans [][2]int64       `json:"s"` // the time that was measured
	By    map[string]int64 `json:"by"`
}

type store struct {
	env  things.Env
	dir  string
	lock *os.File
}

func open(env things.Env, dir string) (*store, error) {
	_ = os.MkdirAll(dir, 0o700) // when it fails, the next line says so
	if fi, err := os.Stat(dir); err != nil {
		return nil, failed("make the folder of the use history", err)
	} else if fi.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("the folder of the use history must have the mode 0700")
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, failed("lock the use history", err)
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil, ErrBusy
	}
	return &store{env, dir, lock}, nil
}

// failed says what went wrong without the path, which can name a person.
func failed(what string, err error) error {
	var p *fs.PathError
	var l *os.LinkError
	if errors.As(err, &p) {
		err = p.Err
	} else if errors.As(err, &l) {
		err = l.Err
	}
	return fmt.Errorf("%s: %w", what, err)
}

func (s *store) path(name string) string { return filepath.Join(s.dir, name) }

// add stores what was used since the last sample.
func (s *store) add(r *reading, now time.Time) error {
	at, last := now.Unix(), map[string]map[string]int64{}
	b, err := s.env.File(s.path(stateName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failed("read the last counters", err)
	}
	if json.Unmarshal(b, &last) != nil || last == nil {
		last = map[string]map[string]int64{} // the first sample, or a broken file: count from here
	}
	// A step over a full hour is split by time, so each part belongs to one hour.
	hour := hourOf(at, now.Location())
	before, after := &line{From: hour, At: hour, Use: map[string]sum{}}, &line{From: at, At: at, Use: map[string]sum{}, Disk: r.disk}
	for m, counts := range r.counts {
		if len(counts) == 0 {
			continue // not read: the old counters wait for the next sample
		}
		old, by, used := last[m], map[string]int64{when: at}, map[string]int64{}
		for p, v := range counts {
			key := fmt.Sprintf("%d@%d", p.pid, p.start)
			by[key] = v
			was, seen := old[key]
			if !seen && p.start > old[when] && p.start <= at {
				seen = true // started after the last sample, so all of it is new
			}
			if seen && v > was {
				used[p.name] += v - was
			}
		}
		step := at - old[when]
		if last[m] = by; step <= 0 || step > maxStep {
			continue // the first sample, a gap, or a clock that went back: count from here
		}
		if part := hour - old[when]; part > 0 {
			first := map[string]int64{}
			for name, v := range used {
				first[name] = v/step*part + v%step*part/step // v*part/step, but it cannot overflow
				used[name] -= first[name]
			}
			before.From = min(before.From, old[when])
			before.Use[m] = sum{[][2]int64{{old[when], hour}}, first}
		}
		after.From = min(after.From, max(hour, old[when]))
		after.Use[m] = sum{[][2]int64{{max(hour, old[when]), at}}, used}
	}
	if len(r.load) > 0 {
		after.Use[load] = sum{[][2]int64{{at, at}}, map[string]int64{"percent": r.load[0], "samples": 1}}
	}
	if err := s.squeeze(squeezeAt); err != nil {
		return err
	}
	// The counters go first: a crash before the line costs this one line and counts nothing twice.
	b, _ = json.Marshal(last) // maps of numbers, this cannot fail
	err = s.replace(stateName, b)
	if err == nil && len(before.Use)+len(after.Use)+len(after.Disk) == 0 {
		return ErrNothing
	}
	for _, l := range []*line{before, after} {
		if err == nil && (len(l.Use) > 0 || len(l.Disk) > 0) {
			err = s.append(l, now.Location())
		}
	}
	return err
}

// append adds a line to the file of its day.
func (s *store) append(l *line, loc *time.Location) error {
	path := s.path(dayName(l.At, loc) + ext)
	b, err := s.env.File(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failed("read the use history", err)
	}
	// The line end in front keeps this line whole when a crash cut the one before.
	return write(path, os.O_APPEND, append(append([]byte{'\n'}, namesIn(b, l.At, loc).pack(l)...), '\n'))
}

func write(path string, how int, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|how, 0o600)
	if err == nil {
		_, err = f.Write(data)
		err = errors.Join(err, f.Sync(), f.Close())
	}
	if err != nil {
		return failed("write the use history", err)
	}
	return nil
}

// replace swaps a whole file in one step: after a crash it is the old one or the new one.
func (s *store) replace(name string, data []byte) error {
	if err := write(s.path(name+".new"), os.O_TRUNC, data); err != nil {
		return err
	}
	if err := os.Rename(s.path(name+".new"), s.path(name)); err != nil {
		return failed("write the use history", err)
	}
	return nil
}

// hourOf gives the start of the local hour that holds the second before at.
func hourOf(at int64, loc *time.Location) int64 {
	_, off := time.Unix(at-1, 0).In(loc).Zone()
	return at - 1 - (at-1+int64(off))%3600
}

// ranked gives the most used first and leaves out what is zero.
func ranked(by map[string]int64) (ps []Program) {
	for n, v := range by {
		if v > 0 {
			ps = append(ps, Program{n, v})
		}
	}
	slices.SortFunc(ps, func(a, b Program) int {
		return cmp.Or(cmp.Compare(b.Used, a.Used), cmp.Compare(a.Name, b.Name))
	})
	return ps
}

// join puts spans that touch together.
func join(spans [][2]int64) (out [][2]int64) {
	slices.SortFunc(spans, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	for _, p := range spans {
		if n := len(out); n > 0 && p[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], p[1])
		} else {
			out = append(out, p)
		}
	}
	return out
}

func (l *line) merge(o *line) {
	if l.Use == nil {
		l.From, l.Use, l.Disk = o.From, map[string]sum{}, map[string][5]int64{}
	}
	for m, from := range o.Use {
		if len(from.Spans) == 0 || from.By == nil {
			continue // broken
		}
		to := l.Use[m]
		if to.By == nil {
			to.By = make(map[string]int64, len(from.By))
		}
		for n, v := range from.By {
			to.By[n] += v
		}
		to.Spans = join(append(to.Spans, from.Spans...))
		l.Use[m] = to
	}
	for k, d := range o.Disk {
		if d[0] >= l.Disk[k][0] {
			l.Disk[k] = d
		}
	}
	l.From, l.At = min(l.From, o.From), max(l.At, o.At)
}

// Fold leaves the samples of today and yesterday, makes one line an hour of the week before, and one a day of all else. Call it once a day.
func Fold(env things.Env, dir string) error {
	s, err := open(env, dir)
	if err != nil {
		return err
	}
	defer s.lock.Close()
	files, _, err := s.files()
	before := func(n int) string { return env.Now().AddDate(0, 0, -n).Format(time.DateOnly) }
	for _, name := range files {
		if day := dayOfFile(name); day <= before(hourAfter) {
			err = errors.Join(err, s.fold(name, day <= before(dayAfter)))
		}
	}
	return err
}

func (s *store) fold(name string, whole bool) error {
	b, err := s.env.File(s.path(name))
	if err != nil {
		return failed("read the use history", err)
	}
	lines, _ := parse(b)
	by, order := map[int64]*line{}, []int64{}
	for _, l := range lines {
		k := int64(0)
		if !whole {
			k = hourOf(l.At, s.env.Now().Location())
		}
		if by[k] == nil {
			by[k], order = &line{}, append(order, k)
		}
		by[k].merge(l)
	}
	if len(order) == len(lines) {
		return nil // small already, or nothing in it can be read: leave it
	}
	var out bytes.Buffer
	n := newNames()
	for _, k := range order {
		if l := by[k]; strings.HasSuffix(name, ext) {
			n.forget()
			out.Write(append(n.pack(l), '\n'))
		} else {
			_ = json.NewEncoder(&out).Encode(oldRow{l.From, l.At, l.Use, l.Disk}) // the same maps that were just read
		}
	}
	return s.replace(name, out.Bytes())
}

// dayOfFile is the date in the name of a day file, and empty for any other file.
func dayOfFile(name string) string {
	for _, e := range []string{ext, oldExt} {
		if day, ok := strings.CutSuffix(name, e); ok {
			if _, err := time.Parse(time.DateOnly, day); err == nil {
				return day
			}
		}
	}
	return ""
}

// files lists the day files, the oldest day first, and the size of our own files. Others are not ours to count.
func (s *store) files() (files []string, size int64, err error) {
	es, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, 0, failed("list the use history", err)
	}
	for _, e := range es {
		name := strings.TrimSuffix(e.Name(), ".new")
		isDay := dayOfFile(name) != ""
		if fi, err := e.Info(); err == nil && (isDay || name == stateName) {
			size += fi.Size()
		}
		if isDay && name == e.Name() {
			files = append(files, name)
		}
	}
	return files, size, nil
}

// squeeze keeps the store below limit: first hours, then days, at last the oldest day goes.
func (s *store) squeeze(limit int64) error {
	files, size, err := s.files()
	for i, n := 0, len(files); err == nil && size > limit && i < 3*n; i++ {
		if i < 2*n {
			err = s.fold(files[i%n], i >= n)
		} else {
			if err = os.Remove(s.path(files[i%n])); err != nil {
				err = failed("remove the oldest day", err)
			}
		}
		if err == nil {
			_, size, err = s.files()
		}
	}
	return err
}
