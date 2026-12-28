package storage

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

const (
	perKind = 3   // so many groups of a kind have a row of their own
	least   = 100 // and only from this part of the disk on
	gb      = 1_000_000_000
)

// Report is the answer of `minihost storage --json`.
type Report struct {
	SchemaVersion int      `json:"schema_version"`
	CheckedAt     string   `json:"checked_at"`
	Total         int64    `json:"total_bytes"`
	Free          int64    `json:"free_bytes"`
	Before        []Before `json:"before"`      // the last day with a record, and the one 7 days ago. Empty: the first measurement
	Done          int      `json:"places_done"` // of the last measurement
	Of            int      `json:"places"`
	IsRunning     bool     `json:"is_running"`
	NextAt        string   `json:"next_at"`      // when the next measurement is due
	IsUseKnown    bool     `json:"is_use_known"` // false: nobody could ask which folders are open
	Groups        []Group  `json:"groups"`       // the largest, by kind
	Clean         CanGo    `json:"clean"`        // what a clean-up can take now, as far as the last measurement knows
	Rest          Rest     `json:"rest"`
	NotMeasured   []Unread `json:"not_measured"`
}

// Before is the free space of an earlier day.
type Before struct {
	Days int   `json:"days_ago"`
	Free int64 `json:"free_bytes"`
}

// Group is what one place has of one kind.
type Group struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	By     string   `json:"by"` // job, bot, app or you
	Maker  string   `json:"maker,omitempty"`
	Kind   string   `json:"kind"`
	Bytes  int64    `json:"bytes"`
	Change *int64   `json:"change_bytes,omitempty"` // since the day before, missing when that day has no size
	Copies int      `json:"copies,omitempty"`       // 0: one whole
	InUse  int      `json:"in_use"`                 // copies, or 1 for the whole. All of them when is_use_known is false
	Unused int64    `json:"unused_bytes"`
	Paths  []string `json:"unused_paths,omitempty"` // only of what can be made again, and not when another place lies in it. They stay on this Mac
}

// Rest is what no row names: macOS, and the small groups.
type Rest struct {
	Bytes  int64  `json:"bytes"`
	Change *int64 `json:"change_bytes,omitempty"`
	Groups int    `json:"groups"`
	Under  int64  `json:"under_bytes"` // each of these groups is smaller
}

// Unread is a place that the last try did not measure. It never has a size of 0: LastAt is empty when nobody ever measured it.
type Unread struct {
	Name   string `json:"name"`
	By     string `json:"by"`
	Maker  string `json:"maker,omitempty"`
	Why    string `json:"why"`           // time, no_access, closed, link or error
	Limit  int    `json:"limit_seconds"` // the time that the last try had
	Last   int64  `json:"last_bytes,omitempty"`
	LastAt string `json:"last_at,omitempty"`
}

// openFolders lists what the programs of this user have open or work in, in small letters. ok is false when nobody could ask.
func (e Env) openFolders(ctx context.Context) (all []string, ok bool) {
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	// -b: it asks the kernel only about programs and touches no file. It ends with 1 for a program that ended meanwhile.
	// In another language than UTF-8 it writes each letter with an accent as bytes.
	res := e.Run(ctx, "/usr/bin/env", "LC_ALL=en_US.UTF-8", "/usr/sbin/lsof", "-b", "-w", "-n", "-P", "-u", strconv.Itoa(os.Getuid()), "-Fn")
	home, disk := plain(e.Home), "" // lsof writes the home folder as the disk does, and behind each link
	real, _ := filepath.EvalSymlinks(e.Home)
	for _, name := range strings.Split(strings.Trim(real, "/"), "/") {
		disk += "/" + name
		if fi, err := os.Lstat(disk); err == nil {
			disk = onDisk(disk, fi)
		}
	}
	disk = plain(disk)
	for _, l := range strings.Split(res.Stdout, "\n") {
		if strings.HasPrefix(l, "n/") {
			path := sameName(unescaped.ReplaceAllStringFunc(l[1:], func(x string) string {
				b, _ := hex.DecodeString(strings.TrimPrefix(x[1:], "x"))
				return cmp.Or(string(b), x)
			}))
			if rest, ok := strings.CutPrefix(path+"/", disk+"/"); ok {
				path = strings.TrimSuffix(home+"/"+rest, "/")
			}
			all = append(all, path)
		}
	}
	slices.Sort(all)
	return all, res.Err == nil && (res.ExitCode == 0 || res.ExitCode == 1) && len(all) > 0 // one that was killed gave half an answer
}

// unescaped finds the bytes that lsof wrote as \xe1. A backslash that is part of a name stands there two times.
var unescaped = regexp.MustCompile(`\\\\|\\x[89a-f][0-9a-f]`)

// plain writes a name as lsof does: \\ for a backslash, \n for a new line, ^A for other signs that nobody sees. The other way round is not
// possible, because a name can have the letters ^A too.
func plain(path string) string {
	out := strings.NewReplacer(`\`, `\\`, "\b", `\b`, "\f", `\f`, "\n", `\n`, "\r", `\r`, "\t", `\t`, "\x7f", `\x7f`).Replace(path)
	for c := range rune(' ') {
		out = strings.ReplaceAll(out, string(c), "^"+string(c+'@'))
	}
	return sameName(out)
}

func isOpen(open []string, folder string) bool {
	folder = plain(folder)
	_, isIt := slices.BinarySearch(open, folder)
	i, _ := slices.BinarySearch(open, folder+"/")
	return isIt || i < len(open) && isIn(open[i], folder)
}

// daysAgo counts calendar days.
func daysAgo(day string, now time.Time) int {
	a, _ := time.Parse(time.DateOnly, day)
	b, _ := time.Parse(time.DateOnly, dayOf(now))
	return int(b.Sub(a) / (24 * time.Hour))
}

// Report tells what is kept, with the free space and the open folders of now. It measures no place.
func (e Env) Report(ctx context.Context) (*Report, error) {
	k, err := e.load()
	if err != nil {
		return nil, err
	}
	now := e.Now()
	rep := &Report{SchemaVersion: schema, CheckedAt: now.UTC().Format(time.RFC3339), Before: []Before{}, Groups: []Group{}, Clean: CanGo{Things: []CleanSoon{}}, NotMeasured: []Unread{}, Done: k.done(), Of: len(k.Of)}
	if rep.Total, rep.Free, err = e.Space(); err != nil {
		return nil, fmt.Errorf("the free space cannot be read")
	}
	if free, isBusy, err := e.lock(); err != nil {
		return nil, err
	} else if rep.IsRunning = isBusy; !isBusy {
		free()
	}
	due := now
	if k.Round != "" && rep.Done == rep.Of && k.Round <= dayOf(now) {
		due = next(k.Round, now.Location())
	}
	rep.NextAt = due.UTC().Format(time.RFC3339)
	var base *day // the day before the last measurement
	for i := len(k.Days) - 1; i >= 0; i-- {
		d := &k.Days[i]
		if base == nil && d.Day < k.Round {
			base = d
		}
		if n := daysAgo(d.Day, now); n > 0 && (len(rep.Before) == 0 || n == keepDays-1) {
			rep.Before = append(rep.Before, Before{n, d.Free})
		}
	}
	open, isKnown := e.openFolders(ctx)
	rep.IsUseKnown = isKnown
	all, last, told := []Group{}, int64(0), map[string]bool{}
	stays, isChecked := e.stays()
	rep.Clean.IsChecked = isChecked
	for _, p := range e.Places {
		r := k.Places[p.ID]
		if r == nil || r.Tried == "" || told[p.ID] { // the settings can name one folder twice
			continue
		}
		told[p.ID] = true
		for i, part := range r.Parts {
			r.Parts[i].Holds = part.Holds || e.holdsPlace(part.Path)
		}
		if r.Why != "" {
			u := Unread{Name: p.Name, By: p.By, Maker: p.Maker, Why: r.Why, Limit: r.Times * int(e.Limit.Seconds())}
			if !r.At.IsZero() {
				u.Last, u.LastAt = r.bytes(), r.At.Format(time.RFC3339)
				last += u.Last
			}
			rep.NotMeasured = append(rep.NotMeasured, u)
			continue
		}
		inUse := func(idle int64) func(Part) bool {
			since := min(now.Unix(), r.At.Unix()) - idle
			return func(part Part) bool { return !isKnown || part.Used >= since || isOpen(open, part.Path) }
		}
		all = append(all, p.groups(r, inUse(24*3600))...)
		rep.Clean.takes(p, r, stays, inUse(p.idle()))
	}
	for i := 0; base != nil && i < len(all); i++ {
		g := all[i]
		if then, ok := base.Groups[g.ID]; ok && k.Places[strings.TrimSuffix(g.ID, "/"+g.Kind)].Tried == k.Round {
			change := g.Bytes - then
			all[i].Change = &change
		}
	}
	slices.SortStableFunc(all, func(a, b Group) int { return cmp.Compare(b.Bytes, a.Bytes) })
	slices.SortStableFunc(rep.NotMeasured, func(a, b Unread) int { return cmp.Compare(b.Last, a.Last) })
	rep.split(all, last, base)
	return rep, nil
}

// holdsPlace says that a place of now lies in the folder, also one that the settings got after the measurement.
func (e Env) holdsPlace(folder string) bool {
	return slices.ContainsFunc(e.Places, func(p Place) bool {
		return slices.ContainsFunc(p.Paths, func(path string) bool {
			path = filepath.Clean(probe.ExpandPath(path, e.Home))
			return isIn(path, folder) && !isIn(folder, path)
		})
	})
}

// groups puts the parts of one place together by their kind.
func (p Place) groups(r *result, inUse func(Part) bool) (all []Group) {
	for _, kind := range []string{Again, Costly, Only} {
		g := Group{ID: p.ID + "/" + kind, Name: p.Name, By: p.By, Maker: p.Maker, Kind: kind}
		for _, part := range r.Parts {
			if p.Kind == Only { // the owner can say so after the measurement
				part.Kind = Only
			}
			if part.Kind != kind {
				continue
			}
			g.Bytes += part.Bytes
			if g.Copies++; inUse(part) {
				g.InUse++
			} else if kind != Again {
				g.Unused += part.Bytes
			} else if !part.Holds { // else Finder would lead to a folder that also has something else
				g.Unused += part.Bytes
				g.Paths = append(g.Paths, part.Path)
			}
		}
		if g.Copies == 0 || g.Bytes == 0 {
			continue
		}
		if p.Copies == 0 { // a few folders of one maker are still one whole
			if g.Copies = 0; g.InUse > 0 {
				g.InUse, g.Unused, g.Paths = 1, 0, nil
			}
		}
		all = append(all, g)
	}
	return all
}

// split gives the largest of each kind a row. The rest is what is used and has no row, and never below 0: copies that share their
// bytes on the disk can add up to more than it holds.
func (r *Report) split(all []Group, last int64, base *day) {
	count, used, isWhole := map[string]int{}, r.Total-r.Free-last, base != nil
	then := int64(0)
	if base != nil {
		then = base.Total - base.Free - last
	}
	for _, g := range all {
		if count[g.Kind]++; count[g.Kind] <= perKind && g.Bytes >= r.Total/least {
			r.Groups = append(r.Groups, g)
			used -= g.Bytes
			if g.Change == nil {
				isWhole = false
			} else {
				then -= g.Bytes - *g.Change
			}
			continue
		}
		r.Rest.Groups++
		r.Rest.Under = max(r.Rest.Under, (g.Bytes/gb+1)*gb)
	}
	if r.Rest.Bytes = max(0, used); isWhole && used >= 0 && then >= 0 {
		change := used - then
		r.Rest.Change = &change
	}
}

var words = map[string]string{Again: "can be made again", Costly: "costly to get back", Only: "only copy", NoTime: "needs more time", NoAccess: "no access, Full Disk Access for Mini Host shows its size", IsClosed: "no access", IsLink: "it is a link", NoAnswer: "it gave no answer"}

func size(n int64) string { return fmt.Sprintf("%.0f GB", float64(n)/gb) }

func madeBy(by, maker string) string {
	if by == "app" {
		by = "many apps"
	}
	return cmp.Or(maker, by)
}

// Print writes the answer for a person. It names no folder.
func (r *Report) Print(w io.Writer) {
	fmt.Fprintf(w, "%s free of %s, %d of %d places are measured\n", size(r.Free), size(r.Total), r.Done, r.Of)
	for _, b := range r.Before {
		fmt.Fprintf(w, "  %d days ago: %s free\n", b.Days, size(b.Free))
	}
	for _, g := range r.Groups {
		use := ""
		if !r.IsUseKnown {
			use = ", use not checked"
		} else if g.InUse > 0 {
			use = fmt.Sprintf(", %d of %d in use", g.InUse, max(1, g.Copies))
		}
		fmt.Fprintf(w, "%8s  %s (%s): %s%s\n", size(g.Bytes), g.Name, madeBy(g.By, g.Maker), words[g.Kind], use)
	}
	fmt.Fprintf(w, "%8s  macOS and %d smaller groups\n", size(r.Rest.Bytes), r.Rest.Groups)
	for _, u := range r.NotMeasured {
		last := "no size yet"
		if u.LastAt != "" {
			last = size(u.Last) + " at " + u.LastAt
		}
		fmt.Fprintf(w, "Not measured: %s (%s): %s, %s\n", u.Name, madeBy(u.By, u.Maker), words[u.Why], last)
	}
}
