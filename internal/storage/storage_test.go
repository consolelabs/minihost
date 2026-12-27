package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

const mb = 1_000_000

// mac is a made-up home. Its disk has 100 MB, so 1 MB is enough for a row.
type mac struct {
	Env
	t    *testing.T
	now  time.Time
	free int64
	open string // what lsof prints
}

func newMac(t *testing.T, places ...Place) *mac {
	home, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	m := &mac{t: t, now: time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local), free: 40 * mb, open: "p1\nn/\n"}
	for i := range places {
		places[i].ID, places[i].By = places[i].Name, "you"
	}
	m.Env = Env{
		Home: home, Disk: home, Limit: time.Minute, Places: places, Now: func() time.Time { return m.now },
		Space: func() (int64, int64, error) { return 100 * mb, m.free, nil },
		Run: func(ctx context.Context, name string, args ...string) probe.CmdResult {
			if strings.Contains(name+strings.Join(args, " "), "/usr/sbin/lsof") {
				return probe.CmdResult{Stdout: m.open, ExitCode: 1}
			}
			return (&probe.OSRunner{}).Run(ctx, name, args...)
		},
	}
	return m
}

func must(t *testing.T, err error) {
	if t.Helper(); err != nil {
		t.Fatal(err)
	}
}

// put writes a file that was last used a week before the first day.
func (m *mac) put(path string, bytes int) string {
	m.t.Helper()
	path = filepath.Join(m.Home, path)
	must(m.t, errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, make([]byte, bytes), 0o644)))
	m.age(path)
	return path
}

func (m *mac) age(path string) {
	old := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	for ; strings.HasPrefix(path, m.Home); path = filepath.Dir(path) {
		must(m.t, os.Chtimes(path, old, old))
	}
}

func (m *mac) measure() *Report {
	m.t.Helper()
	must(m.t, m.Measure(context.Background()))
	return m.report()
}

func (m *mac) report() *Report {
	m.t.Helper()
	r, err := m.Report(context.Background())
	must(m.t, err)
	return r
}

func (r *Report) group(id string) Group {
	for _, g := range r.Groups {
		if g.ID == id {
			return g
		}
	}
	return Group{}
}

// near allows for the folders themselves and for whole blocks.
func near(t *testing.T, what string, got, want int64) {
	t.Helper()
	if d := got - want; d < -mb/10 || d > mb/10 {
		t.Errorf("%s: got %d, want about %d", what, got, want)
	}
}

func TestNestedPlacesAndLinksCountOnce(t *testing.T) {
	m := newMac(t, Place{Name: "outer", Kind: Again, Paths: []string{"~/a"}}, Place{Name: "inner", Kind: Costly, Paths: []string{"~/a/b/c"}},
		Place{Name: "same", Kind: Only, Paths: []string{"~/a"}}, Place{Name: "linked", Kind: Only, Paths: []string{"~/link"}}, Place{Name: "behind", Kind: Only, Paths: []string{"~/link/b"}},
		Place{Name: "told", Kind: Again, Paths: []string{"~/link"}, Mine: true})
	first := m.put("a/one", 3*mb)
	m.put("a/b/c/two", 5*mb)
	big := m.put("elsewhere/big", 9*mb)
	must(t, errors.Join(os.Link(first, m.Home+"/a/b/again"), os.Symlink(filepath.Dir(big), m.Home+"/a/away"), os.Symlink(m.Home+"/a", m.Home+"/link")))
	r := m.measure()
	near(t, "outer", r.group("outer/again").Bytes, 3*mb)
	near(t, "inner", r.group("inner/costly").Bytes, 5*mb)
	near(t, "rest", r.Rest.Bytes, 52*mb)
	if len(r.Groups) != 2 || len(r.NotMeasured) != 1 || r.NotMeasured[0].Name != "told" || r.NotMeasured[0].Why != IsLink {
		t.Errorf("groups %+v, not measured %+v", r.Groups, r.NotMeasured)
	}
}

func TestADayAndAWeek(t *testing.T) {
	m := newMac(t, Place{Name: "x", Kind: Again, Paths: []string{"~/x"}})
	m.put("x/0", 2*mb)
	r := m.measure()
	if len(r.Before) != 0 || r.group("x/again").Change != nil || r.Rest.Change != nil {
		t.Errorf("the first day has nothing to compare with: %+v", r)
	}
	if want := time.Date(2026, 12, 21, 2, 0, 0, 0, time.Local).UTC().Format(time.RFC3339); r.NextAt != want {
		t.Errorf("next at %s, want %s", r.NextAt, want)
	}
	for i := 1; i <= 9; i++ {
		m.now, m.free = m.now.AddDate(0, 0, 1), m.free-mb
		m.put("x/"+string(rune('0'+i)), mb)
		r = m.measure()
	}
	if want := []Before{{1, 32 * mb}, {7, 38 * mb}}; !slices.Equal(r.Before, want) {
		t.Errorf("before: %+v, want %+v", r.Before, want)
	}
	near(t, "change", *r.group("x/again").Change, mb)
	near(t, "change of the rest", *r.Rest.Change, 0)
	if k, _ := m.load(); len(k.Days) != keepDays {
		t.Errorf("%d days are kept", len(k.Days))
	}
	m.now = m.now.AddDate(0, 0, 3)
	if r = m.report(); r.Before[0].Days != 3 || r.NextAt > r.CheckedAt {
		t.Errorf("after 3 days off: %+v", r)
	}
}

func TestOnceADayAndGoesOnAfterAStop(t *testing.T) {
	m := newMac(t, Place{Name: "x", Kind: Again, Paths: []string{"~/x"}}, Place{Name: "y", Kind: Again, Paths: []string{"~/y"}})
	m.put("x/0", 2*mb)
	m.put("y/0", 3*mb)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := m.Measure(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	r := m.report()
	if r.Done != 0 || r.Of != 2 || r.NextAt != r.CheckedAt || r.IsRunning || len(r.Groups)+len(r.NotMeasured) != 0 {
		t.Errorf("a stopped one goes on at once, and nothing is 0: %+v", r)
	}
	m.measure()
	m.put("x/1", 2*mb)
	near(t, "the second one of a day reads nothing", m.measure().group("x/again").Bytes, 2*mb)
	free, _, _ := m.lock()
	if err := m.Measure(context.Background()); !errors.Is(err, ErrBusy) || !m.report().IsRunning {
		t.Errorf("two at a time: %v", err)
	}
	time.AfterFunc(100*time.Millisecond, free)
	m.measure() // a report that only looked does not stop it
}

func TestNotMeasuredKeepsTheLastSize(t *testing.T) {
	m := newMac(t, Place{Name: "slow", Kind: Only, Paths: []string{"~/slow"}}, Place{Name: "closed", Kind: Only, Paths: []string{"~/closed"}}, Place{Name: "new", Kind: Only, Paths: []string{"~/new"}})
	m.put("slow/0", 4*mb)
	m.put("closed/0", 3*mb)
	m.measure()
	m.put("new/0", mb)
	m.now, m.Limit = m.now.AddDate(0, 0, 1), 0
	must(t, os.Chmod(m.Home+"/closed", 0))
	t.Cleanup(func() { _ = os.Chmod(m.Home+"/closed", 0o755) })
	r := m.measure()
	if len(r.Groups) != 0 || len(r.NotMeasured) != 3 || r.NotMeasured[0].Why != NoTime || r.NotMeasured[2].LastAt != "" {
		t.Fatalf("%+v", r)
	}
	near(t, "last size", r.NotMeasured[0].Last, 4*mb)
	near(t, "rest", r.Rest.Bytes, 53*mb)
	if m.now, m.Limit = m.now.AddDate(0, 0, 1), time.Minute; os.Getuid() == 0 {
		return // root may read all
	}
	if r = m.measure(); len(r.NotMeasured) != 1 || r.NotMeasured[0].Why != IsClosed || r.group("slow/only").Change != nil {
		t.Errorf("no access: %+v", r)
	}
	var out bytes.Buffer
	r.Print(&out)
	if !strings.Contains(out.String(), "closed (you): no access, 0 GB at 2026-12-20") || strings.Contains(out.String(), m.Home) {
		t.Errorf("text:\n%s", &out)
	}
}

func TestMoreTimeAtTheNextTry(t *testing.T) {
	m := newMac(t, Place{Name: "slow", Kind: Only, Paths: []string{"~/slow"}})
	m.put("slow/0", 2*mb)
	for _, want := range []int{60, 120, 240, 480, 480} {
		m.Limit = 1 // a nanosecond is never enough
		m.measure()
		m.Limit = time.Minute
		if r := m.report(); len(r.NotMeasured) != 1 || r.NotMeasured[0].Limit != want {
			t.Errorf("want a try of %d seconds: %+v", want, r.NotMeasured)
		}
		m.now = m.now.AddDate(0, 0, 1)
	}
	for _, one := range []struct {
		ranOut            bool
		took, times, next int
	}{{true, 120, 2, 4}, {false, 90, 2, 2}, {false, 60, 2, 1}, {false, 1, 8, 1}, {false, 300, 8, 8}} {
		r := result{Times: one.times, Next: one.times}
		if r.plan(one.ranOut, time.Duration(one.took)*time.Second, time.Minute); r.Next != one.next {
			t.Errorf("%+v: next is %d", one, r.Next)
		}
	}
}

// Without the right nothing in a guarded folder is touched. This folder could not be read, and that would show.
func TestGuardedPlaces(t *testing.T) {
	m := newMac(t, Place{Name: "docs", Kind: Only, Paths: []string{"~/Documents"}}, Place{Name: "photos", Kind: Only, Paths: []string{"~/Pictures/Photos Library.photoslibrary"}},
		Place{Name: "caches", Kind: Again, Paths: []string{"~/Library/Caches"}}, Place{Name: "mine", Kind: Again, Paths: []string{"~/Documents/x"}, Mine: true})
	m.put("Documents/x/0", 5*mb)
	m.put("Pictures/Photos Library.photoslibrary/0", 5*mb)
	m.put("Library/Caches/some/0", 2*mb)
	m.put("Library/Caches/com.apple.some/0", 4*mb)
	r := m.measure()
	near(t, "caches", r.group("caches/again").Bytes, 2*mb)
	if len(r.Groups) != 1 || len(r.NotMeasured) != 2 || r.NotMeasured[0].Why != NoAccess || r.NotMeasured[1].Name != "mine" {
		t.Errorf("%+v", r)
	}
	m.FullAccess, m.now = true, m.now.AddDate(0, 0, 1)
	if r = m.measure(); len(r.NotMeasured) != 0 {
		t.Errorf("%+v", r)
	}
	near(t, "caches", r.group("caches/again").Bytes, 6*mb)
	for path, want := range map[string]bool{"/Users/noa/Library/Mail": true, "/Users/noa/library/mail/V10": true, "/Users/noa/Library/Mailbox": false, "/Users/noa/Library": false, "/Users/noa/code": false,
		"/System/Volumes/Data/Users/noa/Documents": true, "/system/volumes/data/users/noa/library/mail": true, "/System/Volumes/Data/Users/noa/code": false, "/Users/noa/a.photoslibrary/b": true} {
		if isGuarded(path, "/Users/noa") != want {
			t.Errorf("%s: want %v", path, want)
		}
	}
}

func TestAPlaceThatHoldsAnotherOneIsNotShown(t *testing.T) {
	m := newMac(t, Place{Name: "caches", Kind: Again, Paths: []string{"~/cache", "~/more"}}, Place{Name: "models", Kind: Costly, Paths: []string{"~/cache/deep/models"}},
		Place{Name: "copies", Kind: Again, Paths: []string{"~/copies"}, Copies: 1}, Place{Name: "kept", Kind: Only, Paths: []string{"~/copies/b/kept"}})
	for _, path := range []string{"cache/0", "cache/deep/models/0", "more/0", "copies/a/0", "copies/b/0", "copies/b/kept/0"} {
		m.put(path, 2*mb)
	}
	r := m.measure()
	for id, want := range map[string]string{"caches/again": "more", "copies/again": "copies/a"} {
		g := r.group(id)
		if near(t, id, g.Unused, 2*mb); !slices.Equal(g.Paths, []string{m.Home + "/" + want}) {
			t.Errorf("%s: %q", id, g.Paths)
		}
		near(t, id, g.Bytes, 4*mb) // its size stays
	}
}

// The word of the owner is about the place, and not about what else lies in it.
func TestAPlaceOfTheSettingsWithSomethingElseInIt(t *testing.T) {
	mine := func(name, path string, copies int) Place {
		return Place{Name: name, Kind: Again, Paths: []string{path}, Copies: copies, Mine: true}
	}
	m := newMac(t, mine("logs in it", "~/a", 0), mine("costly in it", "~/b", 0), mine("a copy with logs", "~/c", 1), mine("guarded in it", "~/d", 0), mine("closed in it", "~/e", 0),
		mine("later", "~/f", 0), mine("free", "~/g", 0), mine("not entered", "~/h", 0), Place{Name: "logs", Kind: Only, Paths: []string{"~/a/x/logs", "~/c/one/logs"}, Logs: true}, Place{Name: "models", Kind: Costly, Paths: []string{"~/b/models"}})
	for _, path := range []string{"a/0", "a/x/logs/0", "b/0", "b/models/0", "c/one/0", "c/one/logs/0", "c/two/0", "d/0", "d/Photos.photoslibrary/0", "e/0", "e/closed/0", "f/0", "f/new/0", "g/0", "h/0", "h/listed/0"} {
		m.put(path, 2*mb)
	}
	for path, mode := range map[string]fs.FileMode{"/e/closed": 0, "/h/listed": 0o444} {
		must(t, os.Chmod(m.Home+path, mode))
		t.Cleanup(func() { _ = os.Chmod(m.Home+path, 0o755) })
	}
	must(t, m.Measure(context.Background()))
	m.Places = append(m.Places, Place{ID: "new", Name: "new", Kind: Costly, Paths: []string{"~/F/new/"}, Mine: true}) // named after the measurement
	k, err := m.load()
	must(t, err)
	got := map[string][]string{}
	for _, p := range m.Places[:8] {
		r := k.Places[p.ID]
		for i, part := range r.Parts {
			r.Parts[i].Holds = part.Holds || m.holdsPlace(part.Path)
		}
		for _, g := range p.groups(r, func(Part) bool { return false }) {
			for _, path := range g.Paths {
				got[p.Name] = append(got[p.Name], strings.TrimPrefix(path, m.Home+"/"))
			}
		}
	}
	want := map[string][]string{"a copy with logs": {"c/two"}, "free": {"g"}}
	if os.Getuid() == 0 {
		want["closed in it"], want["not entered"] = []string{"e"}, []string{"h"} // root may read all
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("shown in Finder: %v, want %v", got, want)
	}
}

func TestOneFolderTwiceInTheSettingsCountsOnce(t *testing.T) {
	m := newMac(t, Place{Name: "x", Kind: Again, Paths: []string{"~/x"}, Mine: true}, Place{Name: "x", Kind: Again, Paths: []string{"~/x"}, Mine: true})
	m.put("x/0", 5*mb)
	if r := m.measure(); len(r.Groups) != 1 {
		t.Errorf("%+v", r.Groups)
	}
}

func TestInUse(t *testing.T) {
	m := newMac(t, Place{Name: "copies", Kind: Again, Paths: []string{"~/c"}, Copies: 1}, Place{Name: "whole", Kind: Again, Paths: []string{"~/w"}})
	for _, name := range []string{"idle", "idle-2", "fresh", "old"} {
		m.put("c/"+name+"/0", mb)
	}
	m.put("w/0", mb)
	m.open = "p1\nfcwd\nn" + m.Home + "/C/idle\np2\nf3\nn" + m.Home + "/w/0\n" // an idle session only stands there, and lsof writes what it was told
	fresh := m.now.Add(-23 * time.Hour)
	must(t, os.Chtimes(m.Home+"/c/fresh/0", fresh, fresh))
	r := m.measure()
	g := r.group("copies/again")
	if want := []string{m.Home + "/c/idle-2", m.Home + "/c/old"}; g.Copies != 4 || g.InUse != 2 || !slices.Equal(slices.Sorted(slices.Values(g.Paths)), want) {
		t.Errorf("%+v", g)
	}
	near(t, "unused", g.Unused, 2*mb)
	if w := r.group("whole/again"); w.InUse != 1 || w.Copies != 0 || w.Unused != 0 || len(w.Paths) != 0 {
		t.Errorf("%+v", w)
	}
	m.open = ""
	r = m.report()
	if g, w := r.group("copies/again"), r.group("whole/again"); r.IsUseKnown || g.InUse != 4 || w.InUse != 1 || g.Unused+w.Unused != 0 || len(g.Paths)+len(w.Paths) != 0 {
		t.Errorf("lsof gave no answer, so nothing says that nobody uses it: %+v %+v", g, w)
	}
}

func TestAFolderWithAccentsIsInUse(t *testing.T) {
	m := newMac(t, Place{Name: "copies", Kind: Again, Paths: []string{"~/c"}, Copies: 1})
	m.put("c/dự-án/0", mb)
	for _, name := range []string{"dự-án", `d\xe1\xbb\xb1-\xc3\xa1n`} {
		m.open = "p1\nn" + m.Home + "/c/" + name + "\n"
		if g := m.measure().group("copies/again"); g.InUse != 1 || len(g.Paths) != 0 {
			t.Errorf("%s: %+v", name, g)
		}
	}
}

func TestTheSettingsWriteAnAccentInTheOtherWay(t *testing.T) {
	m := newMac(t, Place{Name: "x", Kind: Again, Paths: []string{"~/th\u01b0/m\u1ee5c"}, Mine: true})
	onDisk := "thu\u031b/mu\u0323c"
	m.put(onDisk+"/0", 2*mb)
	if _, err := os.Lstat(m.Home + "/th\u01b0"); err != nil {
		t.Skip("on this disk these are two folders")
	}
	m.open = "p1\nfcwd\nn" + m.Home + "/" + onDisk + "\n"
	if g := m.measure().group("x/again"); g.InUse != 1 || len(g.Paths) != 0 {
		t.Errorf("a shell stands in it: %+v", g)
	}
}

// macOS can write the home folder in another way than its disk, and the settings in both.
func TestAHomeFolderWithAnAccentKeepsItsGuard(t *testing.T) {
	m := newMac(t)
	disk, env := m.Home+"/Ngo\u0323c", m.Home+"/Ng\u1ecdc"
	must(t, os.Mkdir(disk, 0o755))
	if _, err := os.Lstat(env); err != nil {
		t.Skip("on this disk these are two folders")
	}
	for _, home := range []string{env, disk} {
		m.Home = home
		m.put("Documents/0", 8*mb)
		m.put("code/0", 2*mb)
		for path, want := range map[string]int64{"~/": 2 * mb, env: 2 * mb, disk: 2 * mb, disk + "/code": 2 * mb, env + "/code": 2 * mb, disk + "/Documents": 0, env + "/Documents": 0} {
			m.Places, m.now = []Place{{ID: "x", Name: "x", Kind: Again, Paths: []string{path}, Mine: true}}, m.now.AddDate(0, 0, 1)
			m.open = "p1\nfcwd\nn" + disk + "/code\n"
			r := m.measure()
			if g := r.group("x/again"); want > 0 && (g.InUse != 1 || len(g.Paths) != 0) {
				t.Errorf("%+q in %+q: a shell stands in it: %+v", path, home, g)
			}
			near(t, fmt.Sprintf("%+q in %+q", path, home), r.group("x/again").Bytes, want)
			if want == 0 && (len(r.NotMeasured) != 1 || r.NotMeasured[0].Why != NoAccess) {
				t.Errorf("%+q in %+q: %+v", path, home, r.NotMeasured)
			}
		}
	}
}

func TestAFileInTwoPlacesCountsOnce(t *testing.T) {
	m := newMac(t, Place{Name: "one", Kind: Again, Paths: []string{"~/one"}}, Place{Name: "two", Kind: Costly, Paths: []string{"~/two"}})
	m.put("two/own", 2*mb)
	must(t, os.Link(m.put("one/file", 5*mb), m.Home+"/two/file"))
	r := m.measure()
	near(t, "two", r.group("two/costly").Bytes, 2*mb)
	near(t, "rest", r.Rest.Bytes, 53*mb)
}

// inHome leaves out what lies in the real folders of the Mac that runs the test.
func inHome(cfg *config.Config) []Place {
	all := Places(cfg)
	for i := range all {
		all[i].Paths = slices.DeleteFunc(slices.Clone(all[i].Paths), func(path string) bool { return !strings.HasPrefix(path, "~/") })
	}
	return all
}

// Mini Host believes the owner of the Mac, but for logs of agents.
func TestTheKindOfAPlace(t *testing.T) {
	for _, one := range []struct{ path, says, want string }{
		{"~/.codex/worktrees/one", "", Only}, {"~/.codex/worktrees", Again, Again}, {"~/copies", Again, Again}, {"~/copies", Costly, Costly}, {"~/copies", "", Only},
		{"~/.claude/projects", Again, Only}, {"~/.claude/projects/x", Again, Only},
	} {
		m, cfg := newMac(t), config.BuiltIn("mac")
		cfg.Storage.Places = []config.StoragePlaceSpec{{Name: "Mine", Path: one.path, Kind: one.says}}
		m.Places = inHome(cfg)
		m.put(strings.TrimPrefix(one.path, "~/")+"/repo/new", 2*mb)
		m.put(strings.TrimPrefix(one.path, "~/")+"/repo/.git/HEAD", 1)
		if r := m.measure(); r.group("mine:"+one.path+"/"+one.want).Bytes < 2*mb {
			t.Errorf("%+v: %+v", one, r.Groups)
		}
		m.Places[0].Kind = Only // the owner says another word later
		if g := m.report().group("mine:" + one.path + "/only"); g.Bytes < 2*mb || len(g.Paths) != 0 {
			t.Errorf("%+v: it is the only copy now: %+v", one, g)
		}
	}
	m := newMac(t)
	m.Places = inHome(config.BuiltIn("mac"))
	for _, path := range []string{".codex/worktrees/a", ".cursor/worktrees/a/b", "conductor/workspaces/a/b", "orca/workspaces/a/b"} {
		m.put(path+"/file", 2*mb)
	}
	kept := m.measure()
	for _, name := range []string{"Codex", "Cursor", "Conductor", "Orca"} {
		if k, _ := m.load(); len(k.Places["Work folders@"+name].Parts) != 1 || k.Places["Work folders@"+name].Parts[0].Kind != Only {
			t.Errorf("%s: %+v", name, kept.Groups)
		}
	}
	if !isIn("/System/Volumes/Data/Users/noa/.claude/projects/x", "/Users/noa/.claude/projects") {
		t.Error("logs under the second name of the home folder are logs too")
	}
}

func TestTheRestIsNeverBelowZero(t *testing.T) {
	r := &Report{Total: 100 * gb, Free: 40 * gb}
	all := []Group{{ID: "1", Kind: Again, Bytes: 50 * gb}, {ID: "2", Kind: Again, Bytes: 20 * gb}, {ID: "3", Kind: Again, Bytes: 9 * gb}, {ID: "4", Kind: Again, Bytes: 8 * gb}, {ID: "5", Kind: Only, Bytes: gb / 2}}
	r.split(all, 0, nil)
	if r.Rest.Bytes != 0 || r.Rest.Groups != 2 || r.Rest.Under != 9*gb || len(r.Groups) != 3 {
		t.Errorf("%+v", r)
	}
}

func TestPlaces(t *testing.T) {
	cfg := config.BuiltIn("mac")
	cfg.Storage.Places = []config.StoragePlaceSpec{{Name: "Test copies of projects", Path: "~/copies", Kind: Again, Maker: "job: Site check", Copies: true}, {Name: "Scans", Path: "/srv/scans"}}
	all, seen := Places(cfg), map[string]bool{}
	if p := all[0]; p.By != "job" || p.Maker != "Site check" || p.Copies != 1 || all[1].Kind != Only || all[1].By != "you" {
		t.Errorf("%+v", all[:2])
	}
	for _, p := range all {
		if seen[p.ID] {
			t.Errorf("%s is there twice, so one would hide the other", p.ID)
		}
		if seen[p.ID] = true; p.Logs && p.Kind != Only {
			t.Errorf("%s: session logs are always the only copy", p.ID)
		}
		if strings.Contains(strings.Join(p.Paths, " "), "/Users/") {
			t.Errorf("%s names a person", p.ID)
		}
	}
}

func TestKeptFileIsPrivate(t *testing.T) {
	m := newMac(t)
	m.measure()
	for _, p := range []string{m.path(), m.path() + ".lock"} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != fs.FileMode(0o600) {
			t.Errorf("%v %v", fi, err)
		}
	}
	must(t, os.WriteFile(m.path(), []byte("{broken"), 0o600))
	if r := m.report(); r.Of != 0 || r.NextAt != r.CheckedAt {
		t.Errorf("a damaged file is as good as none: %+v", r)
	}
	must(t, os.WriteFile(m.path(), []byte(`{"schema_version":1,"days":[{"day":"2026-12-20"}],"places":{}}`), 0o600))
	m.Places = []Place{{ID: "x", Kind: Again, Paths: []string{"~/x"}}}
	m.put("x/0", 2*mb)
	near(t, "a day without groups", m.measure().group("x/again").Bytes, 2*mb)
}
