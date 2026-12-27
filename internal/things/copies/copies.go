// Package copies reads two parts of a home: the backup copies (Time Machine and
// restic) and the updates that wait (Homebrew and macOS). It only looks.
package copies

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

// The three places a copy can stand.
const (
	Itself = "itself" // in or on the machine
	Home   = "home"   // on another machine at home
	Far    = "far"    // away from home

	day          = 24 * time.Hour
	maxAge       = day      // KINDS.md: copies and updates
	testedAge    = 90 * day // KINDS.md: opened as a test
	defaultLimit = 2 * day  // a daily backup may miss one day
	gapTM        = "Time Machine"
	gapJobs      = "Other backup jobs"
	broken       = "The answer was cut or broken"
	slow         = "It did not answer in time"
	notHere      = "The program is not on this Mac"
	maxOutput    = 4 << 20  // bytes of one command
	maxFile      = 64 << 20 // bytes of one log or test file
)

// Copy is one restic backup that the caller knows about. Its log is read, never
// the backup itself, so no key is needed.
type Copy struct {
	Machine string        // ID of the machine thing that is saved, empty for this Mac
	Place   string        // Itself, Home or Far
	Name    string        // empty for "restic"
	Log     string        // log of the backup job, or the output of `restic backup --json`
	Test    string        // file with one line for each test: a date and PASS or FAIL
	Limit   time.Duration // older than this needs a look, 0 for two days
}

// Reader fulfils things.Reader. Env.Run is called from more than one goroutine.
type Reader struct {
	This    string        // ID of the machine thing of this Mac, empty for "machine:this"
	Copies  []Copy        // restic backups
	TMLimit time.Duration // limit for Time Machine, 0 for two days
	Brew    string        // empty for /opt/homebrew/bin/brew
	Prefix  string        // folder of Homebrew, empty for /opt/homebrew
	Kept    string        // file for the last answer of Homebrew, empty keeps none
	Cache   string        // folder where Homebrew keeps its lists

	NoSettings bool
}

var _ things.Reader = Reader{}

// Name of the reader.
func (Reader) Name() string { return "copies" }

func (r Reader) this() string { return cmp.Or(r.This, "machine:this") }

// found is what one source gives.
type found struct {
	copies []oneCopy
	things []things.Thing
	gaps   []things.Gap
}

func (f *found) gap(what, why, right string) {
	f.gaps = append(f.gaps, things.Gap{What: what, Why: why, Right: right})
}

// Read asks all sources at the same time, so a slow one costs only itself.
func (r Reader) Read(ctx context.Context, env things.Env) (things.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	l := look{ctx: ctx, env: env, now: env.Now()}
	jobs := []func() found{
		func() found { return r.timeMachine(l) },
		func() found { return r.brew(l) },
		func() found { return r.macOS(l) },
	}
	for _, c := range r.Copies {
		jobs = append(jobs, func() found { return r.restic(l, c) })
	}
	parts := make([]found, len(jobs))
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Go(func() {
			parts[i] = job()
		})
	}
	wg.Wait()
	res := things.Result{Reader: r.Name(), At: l.now}
	var copies []oneCopy
	for _, p := range parts {
		copies = append(copies, p.copies...)
		res.Things = append(res.Things, p.things...)
		res.Gaps = append(res.Gaps, p.gaps...)
	}
	res.Things = append(res.Things, copyThings(copies, l.now)...)
	if len(r.Copies) == 0 {
		why := "None is named in the settings. Add [[things.restic]] to minihost.toml"
		if r.NoSettings {
			why = "Mini Host knows only Time Machine here"
		}
		res.Gaps = append(res.Gaps, things.Gap{What: gapJobs, Why: why})
	}
	if !r.NoSettings || hasContainers(l) {
		res.Gaps = append(res.Gaps, things.Gap{What: "New versions of container images", Why: "Only the registry on the internet knows them, and this reader does not ask it"})
	}
	res.Gaps = append(res.Gaps, things.Gap{What: "Copies that other machines make by themselves", Why: "Only a backup job of this Mac writes its log here"})
	res.Sort()
	return res, nil
}

// hasContainers looks for the folder that each program for containers makes in the home of its user.
func hasContainers(l look) bool {
	for _, dir := range []string{".docker", ".orbstack", ".colima", ".config/containers", "Library/Application Support/com.apple.container"} {
		if _, err := os.Stat(l.env.Home + "/" + dir); err == nil {
			return true
		}
	}
	return false
}

// look is what every source needs: the time that is left, the Mac, and now.
type look struct {
	ctx context.Context
	env things.Env
	now time.Time
}

// limited returns when f is done or its time is over, even when f never ends: a
// file on a network disk that is gone cannot be stopped, only left behind.
func limited[T any](ctx context.Context, d time.Duration, f func(context.Context) T) (v T, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	done := make(chan T, 1)
	go func() { done <- f(ctx) }()
	select {
	case v = <-done:
		return v, true
	case <-ctx.Done():
		return v, false
	}
}

// run returns why it failed in our own words. What a tool prints to stderr can
// hold names and addresses, so it is never passed on.
func (l look) run(d time.Duration, name string, args ...string) (res probe.CmdResult, why string) {
	res, ok := limited(l.ctx, d, func(ctx context.Context) probe.CmdResult { return l.env.Run(ctx, name, args...) })
	switch {
	case !ok || errors.Is(res.Err, context.DeadlineExceeded) || errors.Is(res.Err, context.Canceled):
		return res, slow
	case errors.Is(res.Err, exec.ErrNotFound) || errors.Is(res.Err, fs.ErrNotExist):
		return res, notHere
	case res.Err != nil:
		return res, "The program could not be started"
	case res.ExitCode != 0:
		return res, fmt.Sprintf("It ended with error %d", res.ExitCode)
	case len(res.Stdout)+len(res.Stderr) > maxOutput:
		return probe.CmdResult{}, "The answer is too big"
	}
	return res, ""
}

func (l look) file(path string) (text, why, right string) {
	type answer struct {
		b   []byte
		err error
	}
	a, ok := limited(l.ctx, 5*time.Second, func(context.Context) (a answer) {
		a.b, a.err = l.env.File(path)
		return a
	})
	switch {
	case !ok:
		return "", slow, ""
	case errors.Is(a.err, fs.ErrNotExist):
		return "", "The file is not there", ""
	case errors.Is(a.err, fs.ErrPermission):
		return "", "This user may not read the file", "Read that file"
	case a.err != nil:
		return "", "The file could not be read", ""
	case len(a.b) > maxFile:
		return "", "The file is too big", ""
	}
	return string(a.b), "", ""
}

func (l look) fact(name string, value any, sure things.Sure, source string) things.Fact {
	return things.Fact{Name: name, Value: things.Val(value), Sure: sure, Source: source, At: l.now, MaxAge: maxAge}
}

var userDir = regexp.MustCompile(`^/(Users|home)/[^/]+`)

// short cuts the name of the person out of a path.
func short(path, home string) string {
	if home != "" && strings.HasPrefix(path, home+"/") {
		path = "~" + path[len(home):]
	}
	return clean(userDir.ReplaceAllString(path, "~"))
}

// clean takes out what a view cannot show honestly: control bytes and marks that
// nobody sees or that turn the text around. A long text is cut and says so.
func clean(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.C, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "?")))
	if r := []rune(s); len(r) > 80 {
		return string(r[:80]) + "..."
	}
	return s
}

// brew lists what Homebrew would update. The caller sets HOMEBREW_NO_AUTO_UPDATE=1,
// or brew updates itself first.
func (r Reader) brew(l look) (f found) {
	const what, source = "Updates of Homebrew", "brew outdated --json=v2"
	key := ""
	if r.Kept != "" {
		// Before the command: a change while it runs makes its answer old.
		key, _ = limited(l.ctx, 5*time.Second, func(context.Context) string { return brewKey(cmp.Or(r.Prefix, brewPrefix), r.Cache) })
	}
	out, at := loadBrew(r.Kept, key, l.now)
	list, ok := parseBrew(out)
	if ok {
		l.now = at // each fact has the time at which Homebrew said it
	} else { // nothing is kept, or nobody can read it
		res, why := l.run(35*time.Second, cmp.Or(r.Brew, brewPrefix+"/bin/brew"), "outdated", "--json=v2")
		if r.NoSettings && why == notHere {
			return f // nothing is missing
		}
		if why != "" {
			f.gap(what, why, "")
			return f
		}
		if list, ok = parseBrew(res.Stdout); !ok {
			f.gap(what, broken, "")
			return f
		}
		if r.Kept != "" {
			saveBrew(r.Kept, keptBrew{key, l.now, res.Stdout})
		}
	}
	f.gap("How old the list of Homebrew is", "It is as old as the last brew update, and that time is not read", "")
	pinned, bad, seen := 0, 0, map[string]bool{}
	for kind, entries := range map[string][]json.RawMessage{"brew": list.Formulae, "cask": list.Casks} {
		for _, raw := range entries {
			var e struct {
				Name      string   `json:"name"`
				Installed []string `json:"installed_versions"`
				Current   string   `json:"current_version"`
				Pinned    bool     `json:"pinned"`
			}
			err := json.Unmarshal(raw, &e)
			e.Name, e.Current = clean(e.Name), clean(e.Current)
			id := "update:" + kind + ":" + e.Name
			switch {
			case err != nil || e.Name == "" || e.Current == "" || seen[id]:
				bad++
			case e.Pinned:
				pinned++
			default:
				seen[id] = true
				from := ""
				if n := len(e.Installed); n > 0 {
					from = clean(e.Installed[n-1])
				}
				f.things = append(f.things, r.update(l, id, e.Name, from, e.Current, group(from, e.Current), source))
			}
		}
	}
	if pinned > 0 {
		f.gap(fmt.Sprintf("Pinned in Homebrew: %d", pinned), "You keep them at their version, so they are left out", "")
	}
	if bad > 0 {
		f.gap(fmt.Sprintf("Homebrew entries that could not be read: %d", bad), "The name or the version is missing", "")
	}
	return f
}

var titleLine = regexp.MustCompile(`^\s+Title: (.+?), Version: ([^,]+),(.*)`)

// macOS lists what the last look of macOS itself found. It starts no new look.
func (r Reader) macOS(l look) (f found) {
	const what, source = "Updates of macOS", "softwareupdate -l --no-scan"
	res, why := l.run(20*time.Second, "/usr/sbin/softwareupdate", "-l", "--no-scan")
	if why != "" {
		f.gap(what, why, "")
		return f
	}
	label, labels, version, seen := "", 0, "", map[string]bool{}
	if strings.Contains(res.Stdout, "Title: macOS") {
		v, why := l.run(5*time.Second, "/usr/bin/sw_vers", "-productVersion")
		if version = clean(v.Stdout); why != "" || version == "" {
			version = ""
			f.gap("Version of macOS now", cmp.Or(why, broken), "")
		}
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		if s, ok := strings.CutPrefix(line, "* Label: "); ok {
			label = clean(s)
			labels++
			continue
		}
		m := titleLine.FindStringSubmatch(line)
		if m == nil || label == "" || seen[label] {
			continue
		}
		seen[label] = true
		to, from, risk := clean(m[2]), "", "read_first"
		name := cmp.Or(strings.TrimSpace(strings.TrimSuffix(clean(m[1]), to)), label)
		if strings.HasPrefix(name, "macOS") {
			from, risk = version, "restart"
		}
		if strings.Contains(m[3], "Action: restart") {
			risk = "restart"
		}
		f.things = append(f.things, r.update(l, "update:macos:"+label, name, from, to, risk, source))
	}
	if n := labels - len(seen); n > 0 {
		f.gap(fmt.Sprintf("macOS updates that could not be read: %d", n), broken, "")
	} else if labels == 0 && !strings.Contains(res.Stdout+res.Stderr, "No new software available") {
		f.gap(what, broken, "")
		return f
	}
	f.gap("How old the list of macOS updates is", "It is as old as the last look of macOS itself, and that time is not read", "")
	return f
}

func (r Reader) update(l look, id, name, from, to, risk, source string) things.Thing {
	t := things.Thing{ID: id, Kind: "update", Name: name, On: r.this(), Facts: []things.Fact{
		l.fact("to", to, things.Read, source), l.fact("group", risk, things.Guess, "the version number")}}
	if from != "" {
		t.Facts = append(t.Facts, l.fact("from", from, things.Read, source))
	}
	return t
}

var (
	revision = regexp.MustCompile(`(_\d+|,.*)$`)
	plain    = regexp.MustCompile(`^\d+[a-z]?(\.\d+[a-z]?)*$`)
)

// group guesses the risk: only the last part went up is safe. What went down or
// cannot be compared is read first.
func group(from, to string) string {
	a, b := revision.ReplaceAllString(from, ""), revision.ReplaceAllString(to, "")
	if a == b {
		// A cask has a build after the comma. One number is a revision, 5.6 is a version.
		if x, y := from[len(a):], to[len(b):]; strings.HasPrefix(x, ",") && strings.Contains(x+y, ".") {
			return group(x[1:], strings.TrimPrefix(y, ","))
		}
		return "safe"
	}
	if !plain.MatchString(a) || !plain.MatchString(b) {
		return "read_first"
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	i := 0 // the first part that changed
	for i < len(x) && i < len(y) && x[i] == y[i] {
		i++
	}
	if i > 0 && i == max(len(x), len(y))-1 && (i == len(x) || i < len(y) && lower(x[i], y[i])) {
		return "safe"
	}
	return "read_first"
}

// lower compares two parts like 9 and 10, or 5a and 5b.
func lower(a, b string) bool {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	x, y := strings.TrimRight(a, letters), strings.TrimRight(b, letters)
	return len(x) < len(y) || len(x) == len(y) && a < b
}
