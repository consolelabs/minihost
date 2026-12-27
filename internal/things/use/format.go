package use

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// A day has up to two files. The version before wrote <day>.jsonl and drops what it does not know when it makes a day small, so
// new lines never go there: they have a file with a name that it does not list. An old file keeps its form for as long as it stays.
const (
	ext    = ".v2.jsonl"
	oldExt = ".jsonl"
)

// FileOf is the file that a sample of this day goes to.
func FileOf(day time.Time) string { return day.Format(time.DateOnly) + ext }

// row is one line of a day file as it is written. Most of a line was names, so each hour writes a name once, in the first
// line that needs it, and a number stands for it until the hour ends. So a line that is damaged later takes at most its hour away.
// After a line that a crash cut the next writer reads the same whole lines as every reader and writes those names again.
type row struct {
	First int64            `json:"i,omitempty"` // the number of the first new name, from 1. The others follow it
	New   []string         `json:"n,omitempty"`
	From  int64            `json:"from"`
	At    int64            `json:"at"`
	Use   map[string]count `json:"u,omitempty"`
	Disk  [][6]int64       `json:"d,omitempty"` // name, seconds before At, then size, used and free in KB, then 1 for read-only
}

type count struct {
	Spans [][2]int64 `json:"s"`
	By    []int64    `json:"v"` // name, value, name, value
}

// oldRow is a line of the version before. parse knows it too.
type oldRow struct {
	From int64               `json:"from"`
	At   int64               `json:"at"`
	Use  map[string]sum      `json:"use,omitempty"`
	Disk map[string][5]int64 `json:"disk,omitempty"`
}

// names are the numbers of one file. No number is used twice, so an old one can never get another name.
type names struct {
	of   map[int64]string
	ids  map[string]int64
	next int64
}

func newNames() *names { return &names{map[int64]string{}, map[string]int64{}, 1} }

func (n *names) learn(first int64, list []string) {
	for i, name := range list {
		id := first + int64(i)
		n.of[id], n.ids[name], n.next = name, id, max(n.next, id+1)
	}
}

// forget begins a new hour: each name is said again, with a new number.
func (n *names) forget() { n.of, n.ids = map[int64]string{}, map[string]int64{} }

// pack writes a line and learns its new names.
func (n *names) pack(l *line) []byte {
	r := row{From: l.From, At: l.At, Use: map[string]count{}, First: n.next}
	id := func(name string) int64 {
		if n.ids[name] == 0 {
			r.New = append(r.New, name)
			n.learn(n.next, []string{name})
		}
		return n.ids[name]
	}
	for _, m := range slices.Sorted(maps.Keys(l.Use)) {
		c := count{Spans: l.Use[m].Spans, By: []int64{}}
		for _, name := range slices.Sorted(maps.Keys(l.Use[m].By)) {
			c.By = append(c.By, id(name), l.Use[m].By[name])
		}
		r.Use[m] = c
	}
	for _, at := range slices.Sorted(maps.Keys(l.Disk)) {
		d := l.Disk[at]
		r.Disk = append(r.Disk, [6]int64{id(at), l.At - d[0], d[1] >> 10, d[2] >> 10, d[3] >> 10, d[4]})
	}
	if len(r.New) == 0 {
		r.First = 0
	}
	b, _ := json.Marshal(r) // numbers and names, this cannot fail
	return b
}

// unpack gives nil for a line with a number that has no name: its first line is lost.
func (n *names) unpack(r *row) *line {
	l := &line{From: r.From, At: r.At, Use: map[string]sum{}, Disk: map[string][5]int64{}}
	for m, c := range r.Use {
		by := make(map[string]int64, len(c.By)/2)
		for i := 0; i+1 < len(c.By); i += 2 {
			name, ok := n.of[c.By[i]]
			if !ok {
				return nil
			}
			by[name] = c.By[i+1]
		}
		l.Use[m] = sum{c.Spans, by}
	}
	for _, d := range r.Disk {
		name, ok := n.of[d[0]]
		if !ok {
			return nil
		}
		l.Disk[name] = [5]int64{r.At - d[1], d[2] << 10, d[3] << 10, d[4] << 10, d[5]}
	}
	return l
}

// parse reads a day file and leaves out lines that are broken. Lines of a version before have their names in "use" and "disk".
func parse(b []byte) (lines []*line, broken int) {
	if len(b) > maxFile {
		return nil, 1 // nothing that we wrote
	}
	n := newNames()
	for raw := range bytes.SplitSeq(b, []byte{'\n'}) {
		var got struct {
			row
			OldUse  map[string]sum      `json:"use"`
			OldDisk map[string][5]int64 `json:"disk"`
		}
		if len(raw) == 0 {
			continue
		}
		if json.Unmarshal(raw, &got) != nil || got.From <= 0 || got.At < got.From {
			broken++
			continue
		}
		n.learn(got.First, got.New)
		l := &line{got.From, got.At, got.OldUse, got.OldDisk}
		if got.OldUse == nil && got.OldDisk == nil {
			l = n.unpack(&got.row)
		}
		if l == nil {
			broken++
			continue
		}
		lines = append(lines, l)
	}
	return lines, broken
}

// namesIn finds the numbers that a file has for the hour of a line that ends at. Only a line with new names starts with "i", so the others are not read.
func namesIn(b []byte, at int64, loc *time.Location) *names {
	n := newNames()
	for raw := range bytes.SplitSeq(b, []byte{'\n'}) {
		var r row
		if bytes.HasPrefix(raw, []byte(`{"i":`)) && json.Unmarshal(raw, &r) == nil && r.From > 0 && r.At >= r.From {
			if n.learn(r.First, r.New); hourOf(r.At, loc) != hourOf(at, loc) {
				n.forget()
			}
		}
	}
	return n
}

func dayName(at int64, loc *time.Location) string {
	return time.Unix(at-1, 0).In(loc).Format(time.DateOnly)
}
