package fleet

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/use"
)

const (
	useLimit    = 1500 * time.Millisecond // the sample and its summary, after all other facts
	askLimit    = time.Second             // of it for the commands
	useMaxBytes = 64 << 10                // of the summary, as it is printed
	usePrograms = 40                      // of each range
	useNameMax  = 64                      // letters
	useMonth    = 30                      // days, as Reports has it
	// A sample drops a step over 20 minutes. The Mini asks about every 5, so without this room the next one could come too late to count.
	useRoom      = time.Minute
	usePace      = 5 * time.Minute
	useOnBattery = 15 * time.Minute

	useOff     = "Measuring is off there"
	useNotYet  = "Not measured there yet"
	useLate    = "The sample did not end in time"
	useNothing = "No two samples are close enough to compare yet"
	useUnknown = "The measured use could not be understood"
	useExtra   = "it told its measured use, which its access does not give. Dropped"
)

// Use is what the programs of a node used. The owner said yes to processor and network on 26 December 2026, view only.
// Memory, GPU time and disks are not in it. Off, or a value, or why there is none. With a value and a why, the value is from before.
type Use struct {
	Off   bool        `json:"off,omitempty"`
	AsOf  string      `json:"as_of,omitempty"` // only the Mini writes it, from its own clock
	Why   string      `json:"why,omitempty"`
	Value *UseSummary `json:"value,omitempty"`
}

// UseSummary has the ranges of Reports. Days are the local days of the node, the oldest first.
type UseSummary struct {
	Hour  UseRange `json:"hour"`
	Day   UseRange `json:"day"`
	Week  UseRange `json:"week"`  // 7 local days with today
	Month UseRange `json:"month"` // 30 local days with today
	Days  []UseDay `json:"days"`
}

// UseTotals are the sums of the whole Mac. A missing one was not measured.
type UseTotals struct {
	CPU *UseCount `json:"cpu_ms,omitempty"`
	In  *UseCount `json:"network_in,omitempty"`  // bytes
	Out *UseCount `json:"network_out,omitempty"` // bytes
}

type UseCount struct {
	Used     int64   `json:"used"`
	Measured float64 `json:"measured_percent"` // of the whole range
}

type UseRange struct {
	UseTotals
	Programs []UseProgram `json:"programs"` // the ones that used the most of any of the three
}

type UseProgram struct {
	Name string `json:"name"`
	CPU  int64  `json:"cpu_ms"`
	In   int64  `json:"network_in"`
	Out  int64  `json:"network_out"`
}

type UseDay struct {
	Day string `json:"day"`
	UseTotals
}

func stateDir(home string) string    { return filepath.Join(home, ".local", "state", "minihost") }
func measureFile(home string) string { return filepath.Join(stateDir(home), "measure-use") }

// measuredUse takes a sample when one is due and sums the store up. Without the marker file of the owner it does nothing.
// It gives an answer at the limit, also when a command or the disk hangs. What it stored by then is safe, see internal/things/use.
func measuredUse(ctx context.Context, r probe.CmdRunner, home string, now time.Time) *Use {
	marker := measureFile(home)
	fi, err := os.Lstat(marker)
	if home == "" || err != nil || !fi.Mode().IsRegular() {
		return &Use{Off: true, Why: useOff}
	}
	ctx, cancel := context.WithTimeout(ctx, useLimit)
	defer cancel()
	got := make(chan *Use, 1)
	go func() {
		// Local time: the days and hours of the store are those of the person.
		env := things.Env{Run: onlyUse(r), File: r.ReadFile, Now: now.Local, Home: home}
		dir := filepath.Join(stateDir(home), "use")
		ask, stop := context.WithTimeout(ctx, askLimit)
		why := ""
		if due(ask, env, now.Sub(fi.ModTime())) {
			why = sample(ask, env, dir, marker)
		}
		stop()
		got <- summary(env, dir, home, why)
	}()
	select {
	case u := <-got:
		return u
	case <-ctx.Done():
		return &Use{Why: useLate}
	}
}

// onlyUse lets the sampler start what the owner said yes to. GPU, load and disks are never asked.
func onlyUse(r probe.CmdRunner) func(context.Context, string, ...string) probe.CmdResult {
	return func(ctx context.Context, name string, args ...string) probe.CmdResult {
		if name == "/usr/bin/nettop" || name == "/usr/bin/pmset" || name == "/usr/bin/env" && slices.Contains(args, "/bin/ps") {
			res := r.Run(ctx, name, args...)
			if name == "/usr/bin/env" {
				res.Stdout = psTitleRe.ReplaceAllStringFunc(res.Stdout, hideFolder)
			}
			return res
		}
		return probe.CmdResult{ExitCode: 1}
	}
}

var (
	psTitleRe = regexp.MustCompile(`(?m)^ *\d+ +\S+ +\w+ +\d+ +[\d:]{8} +\d{4} +[\d:.-]+ +\S.*$`)
	psHeadRe  = regexp.MustCompile(`^ *(?:\S+ +){7}`)
	inAppRe   = regexp.MustCompile(`^/(?:.*/)?[^/]+\.(?:app|appex|xpc)/Contents/MacOS/`) // the sampler takes the name of the app
	toolDirs  = []string{"/bin", "/sbin", "/usr/bin", "/usr/sbin", "/usr/libexec", "/usr/local/bin", "/opt/homebrew/bin"}
)

// hideFolder takes the name from a line of ps when its first word can be a part of a folder, as in "/Users/noa/Client Acme/tool".
// The sampler keeps the first word. Nobody can tell that folder from a program with a path behind it, so then the program has no name.
func hideFolder(line string) string {
	head := psHeadRe.FindString(line)
	title := strings.TrimLeftFunc(strings.ReplaceAll(line[len(head):], "/Application Support/", "/"), unicode.IsSpace)
	first, rest := title, ""
	if i := strings.IndexFunc(title, unicode.IsSpace); i >= 0 { // each kind of space, as strings.Fields of the sampler
		first, rest = title[:i], title[i:]
	}
	if !strings.Contains(first, "/") || !strings.Contains(rest, "/") || inAppRe.MatchString(title) || slices.Contains(toolDirs, path.Dir(first)) {
		return line
	}
	return head + "/"
}

// due says if a sample may start so long after the last one. Power that nobody could read counts as battery.
func due(ctx context.Context, env things.Env, since time.Duration) bool {
	switch {
	case since < 0 || since >= useOnBattery-useRoom: // below 0: the clock went back
		return true
	case since < usePace-useRoom:
		return false
	}
	res := env.Run(ctx, "/usr/bin/pmset", "-g", "batt")
	return res.Err == nil && res.ExitCode == 0 && strings.Contains(res.Stdout, "Now drawing from 'AC Power'")
}

// sample stores one and gives why it did not. The time of the marker is the last try. Chtimes never makes a file, so an "off" of the owner at this moment stays.
func sample(ctx context.Context, env things.Env, dir, marker string) string {
	if os.Chtimes(marker, env.Now(), env.Now()) != nil {
		return "The time of the sample could not be kept"
	}
	_, today := os.Stat(filepath.Join(dir, use.FileOf(env.Now())))
	_, err := use.Sample(ctx, env, dir)
	if errors.Is(err, use.ErrNothing) {
		err = nil // the first look, or no command answered: the summary says how much was measured
	}
	if err == nil && errors.Is(today, fs.ErrNotExist) {
		err = use.Fold(env, dir)
	}
	if err != nil {
		return "The sample could not be stored"
	}
	return ""
}

func summary(env things.Env, dir, home, why string) *Use {
	now := env.Now()
	y, m, d := now.Date()
	day := func(back int) time.Time { return time.Date(y, m, d-back, 0, 0, 0, 0, now.Location()) }
	reps, err := use.Ranges(env, dir, now, now.Add(-time.Hour), now.Add(-24*time.Hour), day(6), day(useMonth-1))
	if err != nil {
		return &Use{Why: "The measured use could not be read"}
	}
	s, person := &UseSummary{Days: daysOf(reps[3])}, personIn(home)
	for i, to := range []*UseRange{&s.Hour, &s.Day, &s.Week, &s.Month} {
		*to = rangeOf(reps[i], person)
	}
	if len(s.Days) == 0 {
		return &Use{Why: cmp.Or(why, useNothing)}
	}
	s.shrink()
	return &Use{Why: why, Value: s}
}

func (t *UseTotals) set(key string, c *UseCount) {
	switch key {
	case use.CPU:
		t.CPU = c
	case use.In:
		t.In = c
	case use.Out:
		t.Out = c
	}
}

func rangeOf(rep use.Report, person *regexp.Regexp) UseRange {
	out, by := UseRange{Programs: []UseProgram{}}, map[string]*UseProgram{}
	var ranks [3][]string
	for i, key := range []string{use.CPU, use.In, use.Out} {
		t, ok := rep.Use[key]
		if !ok {
			continue
		}
		out.set(key, &UseCount{t.Sum, min(100, t.Percent)})
		for _, p := range t.Programs {
			name := programName(p.Name, person)
			if by[name] == nil {
				by[name] = &UseProgram{Name: name}
			}
			*[]*int64{&by[name].CPU, &by[name].In, &by[name].Out}[i] += p.Used
			ranks[i] = append(ranks[i], name)
		}
	}
	// The first of each counter, then the second of each, so a program that only loads data is there too.
	taken := map[string]bool{}
	for at := 0; at < len(by); at++ {
		for _, rank := range ranks {
			if at < len(rank) && len(taken) < usePrograms {
				taken[rank[at]] = true
			}
		}
	}
	for name := range maps.Keys(taken) {
		out.Programs = append(out.Programs, *by[name])
	}
	slices.SortFunc(out.Programs, func(a, b UseProgram) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.In, a.In), cmp.Compare(b.Out, a.Out), cmp.Compare(a.Name, b.Name))
	})
	return out
}

func daysOf(rep use.Report) []UseDay {
	by := map[string]*UseDay{}
	for _, key := range []string{use.CPU, use.In, use.Out} {
		for _, d := range rep.Use[key].Days {
			name := d.From.Format(time.DateOnly)
			if by[name] == nil {
				by[name] = &UseDay{Day: name}
			}
			long := d.From.AddDate(0, 0, 1).Unix() - d.From.Unix() // 23 hours when the clock goes forward
			by[name].set(key, &UseCount{d.Used, min(100, float64(d.Measured*1000/long)/10)})
		}
	}
	out := []UseDay{}
	for _, name := range slices.Sorted(maps.Keys(by)) {
		out = append(out, *by[name])
	}
	return out
}

// personIn finds the account name of the person as a word of its own.
func personIn(home string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(filepath.Base(home)) + `($|[^\pL\pN])`)
}

var (
	ipv4Re = regexp.MustCompile(`\d{1,3}(\.\d{1,3}){3}`)
	// Two colons are enough. It takes too much before it takes too little: "a::b" is an address too.
	ipv6Re = regexp.MustCompile(`(?i)[0-9a-f]*(?::[0-9a-f]*){2,}(?:\.\d{1,3}){0,3}(?:%[\pL\pN._-]+)?`)
)

// programName leaves a program its name and nothing of a path, an address or the person. The sampler cuts arguments and paths already.
// Both Macs call it: the Air for what leaves it, the Mini because an answer can come from anything. There person is nil.
func programName(s string, person *regexp.Regexp) string {
	s = strings.Map(func(c rune) rune {
		if unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return c
	}, strings.ToValidUTF8(s, "?"))
	if _, err := netip.ParseAddr(s); err == nil {
		return "address"
	}
	s = hidePerson(s, person) // first, because an address can take the last letters of a name: "noa::1"
	s = ipv4Re.ReplaceAllString(ipv6Re.ReplaceAllString(strings.TrimSpace(s), "address"), "address")
	if strings.Contains(s, "/") {
		s = path.Base(s)
	}
	s = hidePerson(s, person)
	if c := []rune(s); len(c) > useNameMax {
		s = string(c[:useNameMax])
	}
	return cmp.Or(strings.Trim(s, " /"), "unnamed program")
}

// hidePerson looks twice, because the sign between two names belongs to the first match: "noa-noa".
func hidePerson(s string, person *regexp.Regexp) string {
	for range 2 {
		if person != nil {
			s = person.ReplaceAllString(s, "${1}user${2}")
		}
	}
	return s
}

// shrink takes the last programs of the longest lists away until the summary fits. The sums of the Mac stay.
func (s *UseSummary) shrink() {
	const most = useMaxBytes - 1<<10 // room for the rest of the part
	lists := []*[]UseProgram{&s.Hour.Programs, &s.Day.Programs, &s.Week.Programs, &s.Month.Programs}
	for size := printed(s); size > most; size = printed(s) {
		all := 0
		for _, l := range lists {
			all += len(*l)
		}
		if all == 0 {
			return
		}
		for range min(all, max(1, (size-most)*all/size)) {
			long := slices.MaxFunc(lists, func(a, b *[]UseProgram) int { return cmp.Compare(len(*a), len(*b)) })
			*long = (*long)[:len(*long)-1]
		}
	}
}

// printed is the size of a part of the answer as `node status --json` prints it.
func printed(v any) int {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("    ", "  ")
	_ = enc.Encode(v)
	return b.Len()
}

// readUse checks what another Mac says of its use. Nil: it says nothing, so its CLI is older.
func readUse(raw json.RawMessage) *Use {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var u Use
	if len(raw) > useMaxBytes || json.Unmarshal(raw, &u) != nil || !u.Value.honest() {
		return &Use{Why: useUnknown}
	}
	if u.AsOf, u.Why = "", oneLine(u.Why); u.Off {
		return &Use{Off: true, Why: useOff}
	} else if u.Value == nil && u.Why == "" {
		u.Why = useUnknown
	}
	return &u
}

// honest refuses numbers that cannot be, and cuts names.
func (s *UseSummary) honest() bool {
	if s == nil {
		return true
	}
	good := func(t UseTotals) bool {
		for _, c := range []*UseCount{t.CPU, t.In, t.Out} {
			if c != nil && (c.Used < 0 || c.Measured < 0 || c.Measured > 100) {
				return false
			}
		}
		return true
	}
	for _, r := range []*UseRange{&s.Hour, &s.Day, &s.Week, &s.Month} {
		if !good(r.UseTotals) || len(r.Programs) > usePrograms {
			return false
		}
		for i, p := range r.Programs {
			if p.CPU < 0 || p.In < 0 || p.Out < 0 {
				return false
			}
			r.Programs[i].Name = programName(p.Name, nil)
		}
	}
	return len(s.Days) <= useMonth+1 && !slices.ContainsFunc(s.Days, func(d UseDay) bool {
		_, err := time.Parse(time.DateOnly, d.Day)
		return err != nil || !good(d.UseTotals)
	})
}

// keepUse gives what the node file holds after a good read: the new summary, or the last good one with its own time and why there is no newer one.
// When the owner turned the measuring off, the numbers go too.
func keepUse(old *Answer, got *Use, now time.Time) *Use {
	if got == nil {
		got = &Use{Why: useNotYet}
	}
	if got.Value != nil {
		got.AsOf = stamp(now)
	} else if !got.Off && old != nil && old.Use != nil {
		got.AsOf, got.Value = old.Use.AsOf, old.Use.Value
	}
	return got
}

func (u *Use) line() string {
	switch {
	case u == nil:
		return ""
	case u.Value == nil:
		return "  use: " + u.Why
	}
	return "  use as of " + u.AsOf
}
