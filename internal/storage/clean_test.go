package storage

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// cleanMac is a made-up home with a place `work` of copies and a place `cache` that is one whole. Its Trash is empty.
type cleanMac struct {
	*mac
	users []string // the folders that a program has open
	asked int      // how often lsof ran since the last list
	then  func(asked int)
	bad   *probe.CmdResult                  // what lsof says in place of its answer
	bin   func(path string) probe.CmdResult // what `trash` does, when it does not simply work
	ctx   context.Context
}

func newCleanMac(t *testing.T) *cleanMac {
	m := &cleanMac{ctx: context.Background(), mac: newMac(t,
		Place{Name: "work", Kind: Again, Paths: []string{"~/work"}, Copies: 1, Mine: true, Next: "The next run takes longer"},
		Place{Name: "cache", Kind: Again, Paths: []string{"~/cache"}, Next: "It downloads again what it needs"})}
	run := m.Run
	m.TrashProgram = m.Home + "/trash-tool"
	must(t, errors.Join(os.WriteFile(m.TrashProgram, nil, 0o755), os.Mkdir(m.Home+"/.Trash", 0o755)))
	m.Run = func(ctx context.Context, name string, args ...string) probe.CmdResult {
		if name == Trash {
			t.Fatal("the real Trash")
		} else if name == m.TrashProgram {
			if m.bin != nil {
				return m.bin(args[1])
			}
			must(t, os.Rename(args[1], m.Home+"/.Trash/"+filepath.Base(args[1])))
			return probe.CmdResult{}
		} else if !strings.Contains(strings.Join(args, " "), "/usr/sbin/lsof") {
			return run(ctx, name, args...)
		}
		m.asked++
		if m.then != nil {
			m.then(m.asked)
		}
		if m.bad != nil {
			return *m.bad
		}
		m.open = "p1\nn/\nn" + m.path() + ".lock\n"
		for _, path := range m.users {
			m.open += "n" + path + "\n"
		}
		return run(ctx, name, args...)
	}
	m.put("work/a/0", 2*mb)
	m.put("work/b/deep/0", 3*mb)
	m.put("cache/0", 4*mb)
	m.put("keep/0", mb)
	return m
}

// allOld says of everything in a folder, links too, that nobody touched it for a week.
func allOld(t *testing.T, path string) {
	t.Helper()
	if out, err := exec.Command("/usr/bin/find", path, "-exec", "touch", "-h", "-t", "202612130000", "{}", "+").CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
}

func (m *cleanMac) list(way string) *Clean {
	m.t.Helper()
	l, err := m.CleanList(m.ctx, way)
	must(m.t, err)
	m.asked = 0
	return l
}

func (m *cleanMac) clean(l *Clean, only ...string) *Clean {
	m.t.Helper()
	run, err := m.Clean(m.ctx, l.ID, l.Way, only, func(Folder) {})
	must(m.t, err)
	return run
}

func (m *cleanMac) want(l *Clean, states ...string) {
	m.t.Helper()
	got := []string{}
	for _, f := range l.Folders {
		name, _ := filepath.Rel(m.Home, f.Path)
		if f.Thing == leftID {
			name = leftID
		}
		got = append(got, name+" "+f.State)
	}
	if slices.Sort(got); !slices.Equal(got, states) {
		m.t.Errorf("got  %q\nwant %q", got, states)
	}
}

// there checks what is still in the home. A path with ! in front must be gone.
func (m *cleanMac) there(paths ...string) {
	m.t.Helper()
	for _, path := range paths {
		path, isGone := strings.CutPrefix(path, "!")
		if _, err := os.Lstat(filepath.Join(m.Home, path)); (err != nil) != isGone {
			m.t.Errorf("%s: gone is %v, want %v", path, err != nil, isGone)
		}
	}
}

func TestCleanDoesWhatTheListSaid(t *testing.T) {
	m := newCleanMac(t)
	m.measure()
	l := m.list(AtOnce)
	m.want(l, "cache ready", "work/a ready", "work/b ready")
	m.there("work/a/0", "work/b/deep/0", "cache/0")
	near(t, "the size in the list", l.Folders[0].Bytes+l.Folders[1].Bytes+l.Folders[2].Bytes, 9*mb)
	m.put("work/new/0", mb) // it came after the list
	told := []string{}
	run, err := m.Clean(m.ctx, l.ID, AtOnce, []string{"work"}, func(f Folder) { told = append(told, f.State) })
	must(t, err)
	m.want(run, "cache kept", "work/a removed", "work/b removed")
	m.there("!work/a", "!work/b", "work", "work/new/0", "cache/0", "keep/0")
	if slices.ContainsFunc(run.Folders, func(f Folder) bool { return f.Late }) || !slices.Equal(told, []string{Removed, Removed}) || !run.Ended || run.IsPartly() {
		t.Errorf("told %q, %+v", told, run)
	}
	if _, err := m.Clean(m.ctx, l.ID, AtOnce, nil, nil); !errors.Is(err, ErrRefused) {
		t.Errorf("the id works twice: %v", err)
	}
	if g := m.report().group("work/again"); g.Bytes != 0 { // the card knows it before the next measurement
		t.Errorf("still counted: %+v", g)
	}
	if k, _ := m.load(); k.Days[0].Groups["work/again"] > mb/10 {
		t.Errorf("the day still has %d", k.Days[0].Groups["work/again"])
	}
	if fi, err := os.Stat(m.state("clean.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the record is not private: %v %v", fi, err)
	}
}

func TestAListWorksOnceAndNotForLong(t *testing.T) {
	m := newCleanMac(t)
	refused := func(what, id, way string, only ...string) {
		t.Helper()
		if _, err := m.Clean(m.ctx, id, way, only, nil); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v", what, err)
		}
		m.there("work/a/0", "work/b/deep/0", "cache/0")
	}
	refused("no list", "x", AtOnce)
	refused("no list and no id", "", AtOnce)
	old := m.list(AtOnce)
	l := m.list(AtOnce)
	refused("an older list", old.ID, AtOnce)
	refused("the other way", l.ID, ToTrash)
	refused("a thing that is not on it", l.ID, AtOnce, "work", "other")
	m.now = m.now.Add(listLife + time.Second)
	refused("too old", l.ID, AtOnce)
	m.now = m.now.Add(-2 * time.Hour)
	refused("from the future", l.ID, AtOnce)
	trash := m.list(ToTrash)
	refused("a list for the Trash", trash.ID, AtOnce)
	free, _, _ := m.lock()
	if _, err := m.Clean(m.ctx, trash.ID, ToTrash, nil, nil); err != ErrBusy {
		t.Errorf("two at a time: %v", err)
	}
	free()
}

func TestTheTrash(t *testing.T) {
	m := newCleanMac(t)
	run := m.clean(m.list(ToTrash))
	m.want(run, "cache trashed", "work/a trashed", "work/b trashed")
	m.there(".Trash/a/0", ".Trash/b/deep/0", ".Trash/cache/0", "!work/a")
	m.put("work/c/0", mb)
	m.bin = func(string) probe.CmdResult { return probe.CmdResult{ExitCode: 1} }
	run = m.clean(m.list(ToTrash))
	m.want(run, "work/c refused")
	if m.there("work/c/0"); !run.IsPartly() {
		t.Error("it is partly done")
	}
	// The record says where the folder is, however the program ended.
	for to, bad := range map[string]probe.CmdResult{"/.Trash/c": {ExitCode: 1}, "/.Trash/slow": {ExitCode: 2, Err: context.DeadlineExceeded}, "/elsewhere": {ExitCode: 0}} {
		m.put("work/c/0", mb)
		m.bin = func(path string) probe.CmdResult {
			must(t, os.Rename(path, m.Home+to))
			m.put("work/c/new", mb)
			return bad
		}
		want := map[bool]string{true: "work/c trashed", false: "work/c changed"}[strings.HasPrefix(to, "/.Trash")]
		m.want(m.clean(m.list(ToTrash)), want)
		must(t, os.RemoveAll(m.Home+"/work/c"))
	}
	m.put("work/c/0", mb)
	must(t, os.Remove(m.TrashProgram))
	if _, err := m.CleanList(m.ctx, ToTrash); !errors.Is(err, ErrRefused) {
		t.Errorf("no program for the Trash: %v", err)
	}
}

func TestNothingOutsideIsTouched(t *testing.T) {
	m := newCleanMac(t)
	must(t, errors.Join(os.Symlink(m.Home+"/keep", m.Home+"/work/a/out"), os.Symlink(m.Home+"/keep/0", m.Home+"/work/a/file"), os.Symlink(m.Home+"/keep", m.Home+"/work/link")))
	allOld(t, m.Home+"/work")
	l := m.list(AtOnce)
	m.want(l, "cache ready", "work/a ready", "work/b ready")
	must(t, errors.Join(os.Rename(m.Home+"/work/b", m.Home+"/b"), os.Symlink(m.Home+"/keep", m.Home+"/work/b"))) // a link in place of the folder
	m.want(m.clean(l), "cache removed", "work/a removed", "work/b changed")
	m.there("!work/a", "keep/0", "b/deep/0", "work/b", "work/link")

	// The folder around it is a link now.
	m = newCleanMac(t)
	l = m.list(AtOnce)
	m.put("other/a/0", mb)
	must(t, errors.Join(os.Rename(m.Home+"/work", m.Home+"/old"), os.Symlink(m.Home+"/other", m.Home+"/work")))
	m.want(m.clean(l, "work"), "cache kept", "work/a changed", "work/b changed")
	m.there("other/a/0", "old/a/0", "old/b/deep/0")
	must(t, errors.Join(os.Remove(m.Home+"/work"), os.Rename(m.Home+"/old", m.Home+"/work")))
	l = m.list(AtOnce)
	m.then = func(asked int) {
		if asked == 2 { // it becomes one while the first folder goes, and leads to the same folder
			must(t, errors.Join(os.Rename(m.Home+"/work", m.Home+"/old"), os.Symlink(m.Home+"/old", m.Home+"/work")))
		}
	}
	m.want(m.clean(l, "work"), "cache kept", "work/a removed", "work/b changed")
	m.there("old/b/deep/0")
}

func TestAFolderThatWasSwapped(t *testing.T) {
	swap := func(m *cleanMac) {
		must(t, os.Rename(m.Home+"/work/a", m.Home+"/moved"))
		m.put("work/a/other", mb)
	}
	m := newCleanMac(t)
	l := m.list(AtOnce)
	swap(m)
	m.want(m.clean(l, "work"), "cache kept", "work/a changed", "work/b removed")
	m.there("work/a/other", "moved/0")
	// After the last check, in the moment before the move.
	m = newCleanMac(t)
	l = m.list(AtOnce)
	m.then = func(asked int) {
		if asked == 1 {
			swap(m)
		}
	}
	m.want(m.clean(l, "work"), "cache kept", "work/a changed", "work/b removed")
	m.there("work/a/other", "moved/0")
	m = newCleanMac(t)
	l = m.list(ToTrash)
	m.then = func(int) {
		if m.asked == 1 {
			swap(m)
		}
	}
	m.want(m.clean(l, "work"), "cache kept", "work/a changed", "work/b trashed")
	m.there("work/a/other", "moved/0")
}

func TestOnlyWhatIsOfThisUserAndDisk(t *testing.T) {
	m := newCleanMac(t)
	fi, err := os.Lstat(m.Home + "/work/a")
	must(t, err)
	s, _ := statOf(fi)
	other, fixed := s, s
	other.uid, fixed.isFixed = s.uid+1, true
	if o := (&own{}); !o.takes(fi, s, m.self) || o.takes(fi, other, m.self) || o.takes(fi, fixed, m.self) || o.takes(fi, s, s.id) {
		t.Error("another owner, a fixed file or the home folder")
	}
	c, err := m.cleaner(record{})
	must(t, err)
	f := Folder{Path: m.Home + "/work/a", Dev: s.dev, Ino: s.ino}
	c.dev++
	if why, _ := c.inside(m.ctx, m.Places[0], &f, f.Path); why != Unsure {
		t.Errorf("another disk: %q", why)
	}
	if root, err := os.OpenRoot(f.Path); err != nil || wipe(root, id{s.dev + 1, s.ino}) == nil {
		t.Error("it went to another disk")
	}
	m.there("work/a/0")
}

// A real disk in the folder, once before the list and once after it.
func TestADiskInTheFolder(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS lets a user mount a disk")
	}
	m := newCleanMac(t)
	image, at := t.TempDir()+"/disk.dmg", m.Home+"/work/b/deep/disk"
	if out, err := exec.Command("/usr/bin/hdiutil", "create", "-size", "2m", "-fs", "HFS+", "-volname", "mhtest", image).CombinedOutput(); err != nil {
		t.Skipf("no disk image here: %s", out)
	}
	must(t, os.Mkdir(at, 0o755))
	m.age(at)
	mount := func() {
		if out, err := exec.Command("/usr/bin/hdiutil", "attach", "-nobrowse", "-mountpoint", at, image).CombinedOutput(); err != nil {
			t.Fatalf("attach: %s", out)
		}
		must(t, os.WriteFile(at+"/precious", []byte("x"), 0o600))
	}
	eject := func() { _ = exec.Command("/usr/bin/hdiutil", "detach", "-force", at).Run() }
	defer eject()
	mount()
	m.want(m.list(AtOnce), "cache ready", "work/a ready", "work/b unsure")
	eject()
	l := m.list(AtOnce)
	m.want(l, "cache ready", "work/a ready", "work/b ready")
	mount()
	m.want(m.clean(l, "work"), "cache kept", "work/a removed", "work/b unsure")
	m.there("work/b/deep/disk/precious", "work/b/deep/0")
}

// No way to write HOME or a place makes the home, a folder around it, a guarded folder or the folder of Mini Host itself a target.
func TestTheHomeIsNeverATarget(t *testing.T) {
	m := newCleanMac(t)
	top, home := m.Home, m.Home+"/noa"
	m.Home = home
	for _, path := range []string{"Documents/x/0", "Library/Messages/0", "Library/Application Support/Chat/0", ".claude/projects/x/0", ".ollama/models/0", ".local/state/minihost/0", "code/0", "Pictures/A.photoslibrary/0", "stuff/B.photoslibrary/0", "Library/Caches/com.apple.x/0", "big/0"} {
		m.put(path, mb)
	}
	must(t, errors.Join(os.Symlink(home, top+"/link"), os.Symlink(home+"/Documents", home+"/docs"), os.Mkdir(home+"/.lmstudio", 0o755), os.Symlink(home+"/big", home+"/.lmstudio/models")))
	offered := false
	for _, way := range []string{home, home + "/", top + "/x/../noa", top + "/link"} {
		env, err := New(way, m.Run)
		must(t, err)
		m.Home, m.FullAccess = env.Home, true // it may look everywhere, and that must not help
		for _, below := range []string{"", "/", "/..", "/code", "/Documents", "/Documents/x", "/docs/x", "/Library", "/Library/Messages", "/Library/Application Support", "/Library/Application Support/Chat", "/.claude",
			"/.claude/projects", "/.claude/projects/x", "/.ollama", "/.ollama/models", "/.local", "/.local/state", "/.local/state/minihost", "/Pictures/A.photoslibrary", "/stuff", "/stuff/B.photoslibrary", "/Library/Caches/com.apple.x", "/big"} {
			for _, base := range []string{home, top + "/link", "~"} {
				m.Places = append([]Place{{ID: "x", Name: "x", Kind: Again, Paths: []string{base + below}, Mine: true, Next: "n"}}, known()...)
				for _, f := range m.list(AtOnce).Folders {
					if f.State == Ready && filepath.Base(f.Path) == "code" {
						offered = true
					} else if f.State == Ready || strings.HasSuffix(f.Path, "/minihost") {
						t.Errorf("HOME %s, place %s%s, %s is offered", way, base, below, f.Path)
					}
				}
			}
		}
	}
	if !offered {
		t.Error("this test sees nothing")
	}
}

func TestAProgramOpensItLater(t *testing.T) {
	m := newCleanMac(t)
	m.users = []string{m.Home + "/work/b/deep"}
	m.want(m.list(AtOnce), "cache ready", "work/a ready", "work/b open")
	m.users = nil
	l := m.list(AtOnce)
	m.users = []string{m.Home + "/work/a"} // a shell that only stands in it
	m.want(m.clean(l, "work"), "cache kept", "work/a open", "work/b removed")
	m.there("work/a/0")

	// Between the move and the removal it goes back.
	held := func() string {
		all, _ := filepath.Glob(m.state("cleaning/*"))
		return strings.Join(all, " ")
	}
	m.users = nil
	l = m.list(AtOnce)
	m.then = func(asked int) {
		if asked == 2 {
			m.there("!work/a")
			m.users = []string{held() + "/0"}
		}
	}
	m.want(m.clean(l, "work"), "cache kept", "work/a open")
	m.there("work/a/0")
	if held() != "" {
		t.Errorf("still there: %s", held())
	}

	// And it stays where it is when its place is taken.
	m.users = nil
	l = m.list(AtOnce)
	m.then = func(asked int) {
		if asked == 2 {
			m.users = []string{held()}
			m.put("work/a/new", mb)
		}
	}
	run := m.clean(l, "work")
	if m.want(run, "cache kept", "work/a left"); !run.IsPartly() || !run.Folders[0].Late {
		t.Error("it is partly done")
	}
	m.there("work/a/new")
	m.then = nil
	m.want(m.list(AtOnce), "cache ready", "left open", "work/a ready")
	m.users = nil
	m.want(m.clean(m.list(AtOnce), leftID), "cache kept", "left removed", "work/a kept")
	m.there("work/a/new")
}

// lsof writes some letters in its own way. These are the answers of macOS 27.
func TestAnOpenFolderWithAStrangeName(t *testing.T) {
	names := map[string]string{`a\b`: `a\\b`, `c\xe1`: `c\\xe1`, "d\te": `d\te`, "f\ng": `f\ng`, "h\x01": `h^A`, "i\x7f": `i\x7f`, "j^A": `j^A`, "k\u00e9": `k\xc3\xa9`, "l\u00e9": "l\u00e9"}
	m := newCleanMac(t)
	must(t, errors.Join(os.RemoveAll(m.Home+"/work"), os.RemoveAll(m.Home+"/cache")))
	for name, written := range names {
		m.put("work/"+name+"/0", mb)
		m.users = append(m.users, m.Home+"/work/"+written+"/0")
	}
	for _, f := range m.list(AtOnce).Folders {
		if f.State != IsInUse {
			t.Errorf("%q: %s", filepath.Base(f.Path), f.State)
		}
	}
}

func TestSomethingWritesInItDuringTheMove(t *testing.T) {
	m := newCleanMac(t)
	l := m.list(AtOnce)
	m.then = func(asked int) {
		if asked == 1 {
			must(t, errors.Join(os.WriteFile(m.Home+"/work/a/late", nil, 0o600), os.Chtimes(m.Home+"/work/a/late", m.now, m.now)))
		}
	}
	m.want(m.clean(l, "work"), "cache kept", "work/a used", "work/b removed")
	m.there("work/a/0", "work/a/late")
}

func TestWithoutLsofNothingGoes(t *testing.T) {
	for what, bad := range map[string]probe.CmdResult{"missing": {ExitCode: 2, Err: os.ErrNotExist}, "slow": {ExitCode: 2, Err: context.DeadlineExceeded}, "empty": {ExitCode: 1}, "in part": {Stdout: "p1\nn/\nn/dev/null\n"}, "killed": {ExitCode: -1}} {
		m := newCleanMac(t)
		if what == "killed" { // it named the lock already
			bad.Stdout = "p1\nn" + m.path() + ".lock\n"
		}
		l := m.list(AtOnce)
		m.bad = &bad
		m.want(m.clean(l), "cache unsure", "work/a unsure", "work/b unsure")
		m.want(m.list(AtOnce), "cache unsure", "work/a unsure", "work/b unsure")
		m.bad = nil
		l = m.list(AtOnce)
		m.then = func(asked int) { // it fails between the move and the removal
			if asked == 2 {
				m.bad = &bad
			}
		}
		m.want(m.clean(l), "cache unsure", "work/a unsure", "work/b unsure")
		if m.there("work/a/0", "work/b/deep/0", "cache/0"); t.Failed() {
			t.Fatal(what)
		}
	}
}

func TestStopEndsAfterTheFolder(t *testing.T) {
	m := newCleanMac(t)
	l := m.list(AtOnce)
	ctx, stop := context.WithCancel(m.ctx)
	defer stop()
	m.ctx = ctx
	m.then = func(asked int) {
		if asked == 2 { // the first folder is moved and not removed
			stop()
		}
	}
	run := m.clean(l)
	m.want(run, "cache stopped", "work/a removed", "work/b stopped")
	if m.there("work/b/deep/0", "cache/0"); !run.IsPartly() || !run.Ended || run.Folders[1].Bytes != l.Folders[1].Bytes {
		t.Errorf("%+v", run)
	}
}

// A stop also ends lsof. That is no reason of the folder.
func TestStopDuringTheLook(t *testing.T) {
	m := newCleanMac(t)
	l := m.list(AtOnce)
	ctx, stop := context.WithCancel(m.ctx)
	defer stop()
	m.ctx = ctx
	m.then = func(asked int) {
		if asked == 1 {
			stop()
			m.bad = &probe.CmdResult{ExitCode: 2, Err: context.Canceled}
		}
	}
	m.want(m.clean(l), "cache stopped", "work/a stopped", "work/b stopped")
}

func TestAKillInTheMiddle(t *testing.T) {
	m := newCleanMac(t)
	l := m.list(AtOnce)
	m.then = func(asked int) {
		if asked == 2 {
			panic("killed")
		}
	}
	func() {
		defer func() { _ = recover() }()
		m.clean(l, "work")
	}()
	m.then = nil
	r, err := m.record()
	must(t, err)
	if m.want(&r.Runs[0], "cache kept", "work/a moving", "work/b ready"); r.Runs[0].Ended {
		t.Error("it did not end")
	}
	l = m.list(AtOnce)
	m.want(l, "cache ready", "left ready", "work/b ready")
	m.want(m.clean(l, leftID), "cache kept", "left removed", "work/b kept")
	// What the record does not know stays.
	must(t, errors.Join(os.MkdirAll(m.state("cleaning/strange"), 0o700), os.WriteFile(m.state("cleaning/strange/0"), make([]byte, mb), 0o600)))
	m.want(m.list(AtOnce), "cache ready", "left unsure", "work/b ready")
}

// After the last look the removal began, so a kill in the middle of it leaves young folders, and they can still go.
func TestAKillDuringTheRemoval(t *testing.T) {
	for _, isLate := range []bool{false, true} { // a program that still had a way in writes a file
		m := newCleanMac(t)
		m.put("work/a/1", mb)
		l := m.list(AtOnce)
		held := m.state("cleaning/" + l.ID + "-0")
		write, lines := writeFile, 0
		writeFile = func(path string, b []byte) error {
			err := write(path, b)
			if lines++; lines == 4 { // it says that the folder was checked after the move
				must(t, os.Remove(held+"/0"))
				if isLate {
					must(t, os.WriteFile(held+"/late", nil, 0o600))
				}
				panic("killed")
			}
			return err
		}
		func() {
			defer func() { _, writeFile = recover(), write }()
			m.clean(l, "work")
		}()
		if l = m.list(AtOnce); isLate {
			m.want(l, "cache ready", "left unsure", "work/b ready")
		} else {
			m.want(m.clean(l, leftID), "cache kept", "left removed", "work/b kept")
		}
	}
}

// What came into the folder after the last check stays, also when a kill follows on the move.
func TestAKillKeepsWhatCameLate(t *testing.T) {
	for _, how := range []string{"written", "swapped", "moved in", "work in git"} {
		m := newCleanMac(t)
		l := m.list(AtOnce)
		m.then = func(asked int) {
			if asked != 1 {
				return
			}
			switch how {
			case "swapped":
				must(t, os.Rename(m.Home+"/work/a", m.Home+"/moved"))
				m.put("work/a/notes", mb)
			case "moved in": // an old file, so only the folder around it is young
				must(t, os.Rename(m.put("notes", mb), m.Home+"/work/a/notes"))
			case "work in git": // nothing in it is young
				m.put("work/a/notes", mb)
				m.put("work/a/.git/HEAD", 1)
			default:
				at := m.now.Add(-2 * time.Second)
				must(t, errors.Join(os.WriteFile(m.Home+"/work/a/notes", nil, 0o600), os.Chtimes(m.Home+"/work/a/notes", at, at)))
			}
		}
		write, lines := writeFile, 0
		writeFile = func(path string, b []byte) error {
			err := write(path, b)
			if lines++; lines == 3 { // the line before the move stands
				must(t, errors.Join(os.Mkdir(m.state("cleaning"), 0o700), os.Rename(m.Home+"/work/a", m.state("cleaning/"+l.ID+"-0"))))
				panic("killed")
			}
			return err
		}
		func() {
			defer func() { _, writeFile = recover(), write }()
			m.clean(l, "work")
		}()
		m.then = nil
		m.want(m.list(AtOnce), "cache ready", "left unsure", "work/b ready")
		m.there(".local/state/minihost/cleaning/" + l.ID + "-0/notes")
	}
}

func TestNoRecordNoRemoval(t *testing.T) {
	m := newCleanMac(t)
	write := writeFile
	defer func() { writeFile = write }()
	l := m.list(AtOnce)
	writeFile = func(path string, b []byte) error {
		if isThere(m.state("clean.aside")) || path == m.state("clean.aside") {
			return syscall.ENOSPC
		}
		return write(path, b)
	}
	m.want(m.clean(l, "work"), "cache kept", "work/a removed", "work/b removed") // the bytes that were put aside make room

	for allowed, way := range []string{AtOnce, AtOnce, AtOnce, AtOnce, ToTrash, ToTrash} { // the disk is full at the first, second, third and fourth line of the record
		allowed %= 4
		writeFile = write
		m.put("work/a/0", mb)
		m.put("work/b/0", mb)
		l = m.list(way)
		left := allowed
		writeFile = func(path string, b []byte) error {
			if left--; left < 0 {
				return syscall.ENOSPC
			}
			return write(path, b)
		}
		run, err := m.Clean(m.ctx, l.ID, way, []string{"work"}, func(Folder) {})
		if !errors.Is(err, ErrRefused) || (run == nil) != (allowed == 0) || m.asked > max(1, allowed-1) {
			t.Errorf("line %d: %v, %+v", allowed, err, run)
		}
		m.there("work/a/0", "work/b/0")
	}
}

func TestTheSettingsChangeAfterTheList(t *testing.T) {
	m := newCleanMac(t)
	m.measure()
	l := m.list(AtOnce)
	m.Places[0].Kind = Only
	m.Places = m.Places[:1]
	m.want(m.clean(l), "cache changed", "work/a changed", "work/b changed")
	m.there("work/a/0", "work/b/deep/0", "cache/0")
	m.Places[0].Kind, m.Places[0].Next = Again, ""
	m.want(m.list(AtOnce), "work/a unsure", "work/b unsure")
	m.Places[0].Next = "n"
	m.Places = append(m.Places, Place{ID: "in", Name: "in", Kind: Only, Paths: []string{"~/work/b/deep", "~/work/a/soon"}}) // one is not there yet
	m.want(m.list(AtOnce), "work/a unsure", "work/b unsure")
}

func TestHowLongNobodyUsedIt(t *testing.T) {
	m := newCleanMac(t)
	at := m.now.Add(-25 * time.Hour)
	must(t, os.Chtimes(m.Home+"/work/a/0", at, at))
	must(t, os.Chtimes(m.Home+"/work/b/deep/0", at.Add(2*time.Hour), at.AddDate(0, 0, -9))) // only read
	m.want(m.list(AtOnce), "cache ready", "work/a ready", "work/b used")
	m.Places[0].By = "bot"
	m.want(m.list(AtOnce), "cache ready", "work/a used", "work/b used")
	m.now = m.now.AddDate(0, 0, 7)
	m.want(m.list(AtOnce), "cache ready", "work/a ready", "work/b ready")
}

func TestMacOSDoesNotAllowIt(t *testing.T) {
	m := newCleanMac(t)
	must(t, os.Chmod(m.Home+"/work/b/deep", 0o555)) // of this user, so it can go
	must(t, os.Chmod(m.Home+"/work", 0o555))
	m.want(m.clean(m.list(AtOnce), "work"), "cache kept", "work/a refused", "work/b refused")
	m.there("work/a/0", "work/b/deep/0")
	must(t, os.Chmod(m.Home+"/work", 0o755))
	m.want(m.clean(m.list(AtOnce), "work"), "cache kept", "work/a removed", "work/b removed")
}

func TestTheCardKnowsWhatCanGo(t *testing.T) {
	m := newCleanMac(t)
	m.users = []string{m.Home + "/work/b"}
	r := m.measure().Clean
	if near(t, "bytes", r.Bytes, 6*mb); len(r.Things) != 2 || r.Things[0].Name != "cache" || r.Things[0].Copies != 0 || r.Things[1].Copies != 1 || !slices.Equal(r.Things[1].Paths, []string{m.Home + "/work/a"}) {
		t.Errorf("%+v", r)
	}
	m.put("work/a/.env", 1) // the list finds it, and then the card knows it too
	m.want(m.list(AtOnce), "cache ready", "work/a env", "work/b open")
	near(t, "after the list", m.report().Clean.Bytes, 4*mb)
	if r.IsChecked || !m.report().Clean.IsChecked {
		t.Error("it is checked after a list, and not before")
	}
	m.now = m.now.AddDate(0, 0, 2)
	if near(t, "two days later", m.report().Clean.Bytes, 6*mb); m.report().Clean.IsChecked {
		t.Error("a list of two days ago says nothing of now")
	}
}

func TestWhatIsOfferedOnAnyMac(t *testing.T) {
	names := []string{}
	for _, p := range Places(config.BuiltIn("mac")) {
		if p.Next == "" {
			continue
		} else if p.Kind != Again {
			t.Errorf("%s is %s", p.Name, p.Kind)
		}
		names = append(names, p.Name+", "+p.Maker)
	}
	want := []string{"Build files, Xcode", "Phone system files, Xcode", "Downloads of Homebrew, Homebrew", "Swift packages, Xcode and CocoaPods", "JavaScript packages, npm", "JavaScript packages, Yarn and Bun", "Build files, Go", "Rust packages, Cargo"}
	if !slices.Equal(names, want) {
		t.Errorf("got  %q\nwant %q", names, want)
	}
}
