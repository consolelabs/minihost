package use

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

// Report is what the store knows about a time range. What was not measured is not in it.
type Report struct {
	Use    map[string]Total    // by CPU, In, Out and GPU
	Load   *float64            // of the GPU, mean of the samples in percent
	LoadAt time.Time           // its last sample
	Disk   map[string][5]int64 // unix time, size, used and free in bytes, 1 for read-only
	Levels map[string][]Level  // of each disk, the last one of each local day, oldest first
	Broken int                 // lines that could not be read
}

// Level is how full a disk was at the end of a day.
type Level struct {
	Day  string `json:"day"`
	Used int64  `json:"used"`
	Free int64  `json:"free"`
}

// Total is one counter over the range. Nothing is filled in for a gap.
type Total struct {
	Programs    []Program // most used first
	Sum         int64
	Percent     float64        // how much of the range was measured
	Gaps        [][2]time.Time // where nothing was measured
	Last        time.Time      // end of the last sample
	Best, Worst *Hour          // least and most use, of the hours measured for 80 % or more
	Days        []Day          // the local days with a sample, oldest first
}

// Day is one local day of a counter: what was used, and for how long somebody looked.
type Day struct {
	From           time.Time
	Used, Measured int64   // the second one in seconds
	Top            Program // the one that used the most, empty when nobody can name it
}

// Program is what one program used, Hour what all of them used in one local hour.
type (
	Program struct {
		Name string
		Used int64
	}
	Hour struct {
		From time.Time `json:"from"`
		Used float64   `json:"used"`
	}
)

// History reads the store in dir. The time zone of from decides where an hour starts.
// A stored sum that goes over the edge of the range is left out, and its time is a gap.
func History(env things.Env, dir string, from, to time.Time) (Report, error) {
	return history(dayFiles(env, dir), from, to)
}

type dayFile struct {
	lines  []*line
	broken int
	err    error
}

// dayFiles reads each day once. The last hour, day, week and month share their days, and nobody changes a line that was read.
func dayFiles(env things.Env, dir string) func(day string) dayFile {
	var mu sync.Mutex // a range that came too late can still be at work
	seen := map[string]dayFile{}
	return func(day string) dayFile {
		mu.Lock()
		defer mu.Unlock()
		f, ok := seen[day]
		if !ok {
			for _, e := range []string{oldExt, ext} {
				raw, err := env.File(filepath.Join(dir, day+e))
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					f.err = failed("read the use history", err)
				}
				lines, broken := parse(raw)
				f.lines, f.broken = append(f.lines, lines...), f.broken+broken
			}
			seen[day] = f
		}
		return f
	}
}

// localDay is the day that a line counts for. The sum of a whole day can come from another time zone, so there its middle tells.
func (l *line) localDay(loc *time.Location) time.Time {
	at := l.At - 1
	if l.At-l.From > 3600 {
		at = l.From + (l.At-l.From)/2
	}
	return dayOf(time.Unix(at, 0).In(loc))
}

func history(read func(day string) dayFile, from, to time.Time) (Report, error) {
	r, a, b, loc := Report{Use: map[string]Total{}, Levels: map[string][]Level{}}, from.Unix(), to.Unix(), from.Location()
	if a >= b {
		return r, errors.New("the range ends before it starts")
	}
	all, hours, days := &line{}, map[int64]*line{}, map[time.Time]*line{}
	y, m, d := from.Date()
	// One day more on both sides: the samples can come from another time zone.
	for day := time.Date(y, m, d-1, 12, 0, 0, 0, loc); day.Before(to.AddDate(0, 0, 2)); day = day.AddDate(0, 0, 1) {
		file := read(day.Format(time.DateOnly))
		if file.err != nil {
			return r, file.err
		}
		r.Broken += file.broken
		for _, l := range file.lines {
			if l.From < a || l.At > b {
				continue
			}
			all.merge(l)
			start := l.localDay(loc)
			if days[start] == nil {
				days[start] = &line{}
			}
			days[start].merge(l)
			if h := hourOf(l.At, loc); l.From >= h { // of a whole day the hours are not known any more
				if hours[h] == nil {
					hours[h] = &line{}
				}
				hours[h].merge(l)
			}
		}
	}
	r.Disk = all.Disk
	order := slices.SortedFunc(maps.Keys(days), time.Time.Compare)
	for _, start := range order {
		for at, d := range days[start].Disk {
			r.Levels[at] = append(r.Levels[at], Level{start.Format(time.DateOnly), d[2], d[3]})
		}
	}
	for m, u := range all.Use {
		last := time.Unix(u.Spans[len(u.Spans)-1][1], 0).In(loc)
		if m == load {
			mean := float64(u.By["percent"]) / float64(max(1, u.By["samples"]))
			r.Load, r.LoadAt = &mean, last
			continue
		}
		sum, measured := u.total()
		t := Total{Programs: ranked(u.By), Sum: sum, Last: last, Percent: float64(measured*1000/(b-a)) / 10}
		seen := a
		for _, p := range append(u.Spans, [2]int64{b, b}) {
			if p[0] > seen {
				t.Gaps = append(t.Gaps, [2]time.Time{time.Unix(seen, 0).In(loc), time.Unix(p[0], 0).In(loc)})
			}
			seen = p[1]
		}
		for start := hourOf(a+1, loc); start < b; start += 3600 {
			if hours[start] == nil {
				continue
			}
			used, measured := hours[start].Use[m].total()
			h := &Hour{time.Unix(start, 0).In(loc), float64(used)}
			if measured >= 48*60 && (t.Best == nil || h.Used < t.Best.Used) {
				t.Best = h
			}
			if measured >= 48*60 && (t.Worst == nil || h.Used > t.Worst.Used) {
				t.Worst = h
			}
		}
		for _, start := range order {
			if u := days[start].Use[m]; len(u.Spans) > 0 {
				used, measured := u.total()
				t.Days = append(t.Days, Day{start, used, measured, top(u.By)})
			}
		}
		r.Use[m] = t
	}
	return r, nil
}

// dayOf gives the start of the local day that holds t.
func dayOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func (u sum) total() (used, measured int64) {
	for _, v := range u.By {
		used += v
	}
	for _, p := range u.Spans {
		measured += p[1] - p[0]
	}
	return used, measured
}

// Reader gives the last hour, day, week and month from the store in Dir. It runs no command.
type Reader struct{ Dir string }

// Name is the name of this part of the home.
func (Reader) Name() string { return "use" }

// HowToSample is what helps against missing samples when the app does not take them.
const HowToSample = "Run `minihost things sample` every 1 to 5 minutes"

const dataVolume = "/System/Volumes/Data"

// How each counter is shown. Apple does not say the unit of GPU time, so it stays a guess.
var shown = []struct {
	key, unit, tool, what string
	div                   float64
	sure                  things.Sure
}{
	{CPU, "seconds", "ps", "Processor time", 1e3, things.Read},
	{In, "bytes", "nettop", "Network data that came in", 1, things.Read},
	{Out, "bytes", "nettop", "Network data that went out", 1, things.Read},
	{GPU, "seconds", "ioreg", "GPU time", 1e9, things.Guess},
}

// readLimit is a variable for the tests alone: with the race check on a busy machine a month of samples takes over 40 s.
var readLimit = 15 * time.Second

// Read fulfils things.Reader.
func (r Reader) Read(ctx context.Context, env things.Env) (things.Result, error) {
	ctx, stop := context.WithTimeout(ctx, readLimit)
	defer stop()
	b := builder{things.Result{Reader: r.Name(), At: env.Now(), Things: []things.Thing{}}, map[string]*things.Thing{}}
	read := dayFiles(env, r.Dir)
	b.window(ctx, read, "hour", time.Hour, 5*time.Minute)
	b.window(ctx, read, "day", 24*time.Hour, time.Hour)
	b.week(ctx, env, r.Dir, read)
	b.month(ctx, read)
	for _, t := range b.things {
		b.Things = append(b.Things, *t)
	}
	b.Sort()
	return b.Result, nil
}

type builder struct {
	things.Result
	things map[string]*things.Thing
}

func (b *builder) gap(what, why, right string) {
	b.Gaps = append(b.Gaps, things.Gap{What: what, Why: why, Right: right})
}

func (b *builder) add(kind, id, name string, v any, f things.Fact) {
	id, f.Value, f.Source = kind+":"+id, things.Val(v), "history of "+f.Source
	if b.things[id] == nil {
		b.things[id] = &things.Thing{ID: id, Kind: kind, Name: name}
	}
	b.things[id].Facts = append(b.things[id].Facts, f)
}

func (b *builder) window(ctx context.Context, read func(string) dayFile, name string, long, old time.Duration) {
	last, title := "the last "+name, "The last "+name
	at := b.At // the read can outlive its limit, and Sort writes b.At by then
	rep, late := within(ctx, func() *Report {
		r, err := history(read, at.Add(-long), at)
		if err != nil {
			return nil
		}
		return &r
	})
	if late != nil {
		b.gap("Use in "+last, "the disk with the history did not answer in time", "")
		return
	} else if rep == nil {
		b.gap("Use in "+last, "the history could not be read", "Let Mini Host read its own folder")
		return
	} else if len(rep.Use) == 0 && rep.Load == nil && len(rep.Disk) == 0 {
		b.gap("Use in "+last, "no sample was taken in this time", HowToSample)
		return
	}
	if rep.Broken > 0 {
		b.gap(fmt.Sprintf("%d samples near %s", rep.Broken, last), "their lines in the history are broken", "")
	}
	for _, s := range shown {
		t, ok := rep.Use[s.key]
		if !ok {
			b.gap(s.what+" in "+last, s.tool+" gave no two answers close enough to compare", "")
			continue
		}
		f := things.Fact{Name: s.key + "_measured", Unit: "percent", Sure: things.Read, Source: s.tool, At: t.Last, MaxAge: old}
		if t.Percent < 80 {
			f.Look = fmt.Sprintf("%s was measured for only %.0f %% of %s, last on %s. %s to see the rest.", s.what, t.Percent, last, t.Last.Format("2 Jan 15:04"), HowToSample)
		}
		b.add("use", name, title, t.Percent, f)
		f.Name, f.Unit, f.Sure, f.Look = s.key, s.unit, s.sure, ""
		b.add("use", name, title, float64(t.Sum)/s.div, f)
		for part, h := range map[string]*Hour{"_best_hour": t.Best, "_worst_hour": t.Worst} {
			if f.Name = s.key + part; h != nil && name == "day" {
				b.add("use", name, title, Hour{h.From, h.Used / s.div}, f)
			}
		}
		f.Name = s.key + "_" + name
		b.programs(name, title, s.key, t.Programs, s.div, f)
		for _, g := range t.Gaps {
			if g[1].Sub(g[0]) >= maxStep*time.Second {
				b.gap(s.what+" from "+g[0].Format("2 Jan 15:04")+" to "+g[1].Format("2 Jan 15:04"), "no sample for this time: the Mac slept or was off, nothing took samples, or only a longer sum is left", "")
			}
		}
	}
	if rep.Load != nil {
		b.add("use", name, title, *rep.Load, things.Fact{Name: load, Unit: "percent", Sure: things.Read, Source: "ioreg", At: rep.LoadAt, MaxAge: old})
	}
	newest := int64(0)
	for _, d := range rep.Disk {
		newest = max(newest, d[0])
	}
	for at, d := range rep.Disk {
		if name == "day" && d[0] == newest { // the others are gone since then
			b.disk(at, d)
		}
	}
}

// week gives the network of the last seven local days, one by one. A day without a sample is not there.
func (b *builder) week(ctx context.Context, env things.Env, dir string, read func(string) dayFile) {
	at := b.At
	rep, late := within(ctx, func() *Report {
		r, err := history(read, dayOf(at).AddDate(0, 0, -6), at)
		if err != nil {
			return nil
		}
		return &r
	})
	if late != nil || rep == nil {
		return // the last day tells why
	}
	first := at
	for _, s := range shown[1:3] {
		if t := rep.Use[s.key]; len(t.Days) > 0 {
			if first = t.Days[0].From; len(t.Gaps) > 0 && !t.Gaps[0][0].After(first) { // nothing was measured from its start on
				first = t.Gaps[0][1]
			}
			break
		}
	}
	if first == at {
		return
	}
	if files, _, err := (&store{env: env, dir: dir}).files(); err == nil && dayOfFile(files[0]) < first.Format(time.DateOnly) {
		first, _ = time.ParseInLocation(time.DateOnly, dayOfFile(files[0]), at.Location())
	}
	b.add("use", "week", "The last week", first.Format(time.RFC3339), things.Fact{Name: "first_sample", Sure: things.Read, Source: "nettop", At: at})
	for _, s := range shown[1:3] {
		t := rep.Use[s.key]
		for _, d := range t.Days {
			from, end := d.From, d.From.AddDate(0, 0, 1)
			if first.After(from) && first.Before(end) {
				from = first
			}
			if at.Before(end) {
				end = at
			}
			id, name := d.From.Format(time.DateOnly), d.From.Format("2 January")
			f := things.Fact{Name: s.key, Unit: s.unit, Sure: s.sure, Source: s.tool, At: t.Last}
			b.add("use", id, name, float64(d.Used)/s.div, f)
			f.Name, f.Unit = s.key+"_measured", "percent"
			b.add("use", id, name, float64(d.Measured*1000/max(1, end.Unix()-from.Unix()))/10, f)
		}
		b.programs("week", "The last week", s.key, t.Programs, s.div, things.Fact{Name: s.key + "_week", Unit: s.unit, Sure: s.sure, Source: s.tool, At: t.Last, MaxAge: time.Hour})
	}
}

// ownFacts is how many programs of a counter get a box with a fact. Each fact needs 170 bytes and most programs used next to nothing, so
// the others stand together in one list of the range, as name and number: "cpu_time_others". Nothing is left out.
const ownFacts = 100

func (b *builder) programs(name, title, key string, all []Program, div float64, f things.Fact) {
	all = slices.DeleteFunc(slices.Clone(all), func(p Program) bool { return ended(p.Name) }) // from a sample of an earlier version
	for _, p := range all[:min(ownFacts, len(all))] {
		b.add("program", p.Name, p.Name, float64(p.Used)/div, f)
	}
	if len(all) > ownFacts {
		others := [][2]any{}
		for _, p := range all[ownFacts:] {
			others = append(others, [2]any{p.Name, float64(p.Used) / div})
		}
		f.Name = key + "_others"
		b.add("use", name, title, others, f)
	}
}

const (
	monthDays = 30
	monthMost = 40 // programs of each counter. A month has thousands of names, most of them seen once
)

// Sum is one day of a counter in the month: what was used, and how much of the 24 hours was measured, in percent.
type Sum struct {
	Day      string  `json:"day"`
	Used     float64 `json:"used"`
	Measured float64 `json:"measured"`
}

// month gives the last 30 local days in few facts: a list of days for each counter and each disk, and the programs that used the most.
// Only today and yesterday are more than a few sums, and the last day has read these two already.
func (b *builder) month(ctx context.Context, read func(string) dayFile) {
	at := b.At
	rep, late := within(ctx, func() *Report {
		r, err := history(read, dayOf(at).AddDate(0, 0, 1-monthDays), at)
		if err != nil {
			return nil
		}
		return &r
	})
	if late != nil || rep == nil {
		return // the last day tells why
	}
	for _, s := range shown {
		t := rep.Use[s.key]
		if len(t.Days) == 0 {
			continue
		}
		days := make([]Sum, 0, len(t.Days))
		for _, d := range t.Days {
			long := d.From.AddDate(0, 0, 1).Unix() - d.From.Unix() // a day has 23 hours when the clock goes forward
			// A sum of a whole day from another time zone can stand beside hours of the same day here.
			days = append(days, Sum{d.From.Format(time.DateOnly), float64(d.Used) / s.div, min(100, float64(d.Measured*1000/long)/10)})
		}
		f := things.Fact{Name: s.key + "_days", Unit: s.unit, Sure: s.sure, Source: s.tool, At: t.Last}
		b.add("use", "month", "The last month", days, f)
		programs := slices.DeleteFunc(t.Programs, func(p Program) bool { return ended(p.Name) })
		f.Name, f.Unit = s.key+"_programs", ""
		b.add("use", "month", "The last month", len(programs), f)
		f.Name, f.Unit = s.key+"_month", s.unit
		for _, p := range programs[:min(monthMost, len(programs))] {
			b.add("program", p.Name, p.Name, float64(p.Used)/s.div, f)
		}
	}
	for at, levels := range rep.Levels {
		// Only of a disk that is there now: one that is gone has no box to stand on.
		if t := b.things["volume:"+at]; t != nil {
			b.add("volume", at, t.Name, levels, things.Fact{Name: "disk_days", Unit: "bytes", Sure: things.Read, Source: "df", At: time.Unix(rep.Disk[at][0], 0)})
		}
	}
	b.compare(ctx, read, at, rep)
}

func (b *builder) disk(at string, d [5]int64) {
	name := map[string]string{dataVolume: "Disk of this Mac", "/": "macOS system"}[at]
	if name == "" {
		name = filepath.Base(at)
	}
	f := things.Fact{Unit: "bytes", Sure: things.Read, Source: "df", At: time.Unix(d[0], 0), MaxAge: time.Hour}
	for i, n := range []string{"disk_size", "disk_used", "disk_free"} {
		if f.Name = n; i == 2 && at != "/" && d[4] == 0 && d[3]*10 < d[1] { // the system volume shares the space of the Data volume
			f.Look = fmt.Sprintf("%s has only %d %% free, move or delete files (a disk image is always full).", name, d[3]*100/d[1])
		}
		b.add("volume", at, name, d[i+1], f)
	}
}
