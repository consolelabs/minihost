package storage

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// killed breaks a run off at one point between the move of ~/work/a and the first file that goes.
func (m *cleanMac) killed(l *Clean, point string) {
	m.t.Helper()
	write, lines := writeFile, 0
	writeFile = func(path string, b []byte) error {
		if lines++; lines == 4 && point == "before the line that it was checked" {
			panic("killed")
		}
		err := write(path, b)
		if lines == 3 && point == "right after the move" {
			must(m.t, errors.Join(os.MkdirAll(m.state("cleaning"), 0o700), os.Rename(m.Home+"/work/a", m.state("cleaning/"+l.ID+"-0"))))
			panic("killed")
		} else if lines == 4 && point == "after the line that it was checked" {
			panic("killed")
		}
		return err
	}
	m.then = func(asked int) {
		if asked == 2 && point == "at the last question to lsof" {
			panic("killed")
		}
	}
	defer func() {
		if recover() == nil {
			m.t.Error("it was not killed")
		}
		writeFile, m.then = write, nil
	}()
	m.clean(l, "work")
}

const waits = ".local/state/minihost/cleaning/"

func TestAKillBeforeTheRemovalIsPutBack(t *testing.T) {
	for _, point := range []string{"right after the move", "at the last question to lsof", "before the line that it was checked"} {
		m := newCleanMac(t)
		l := m.list(AtOnce)
		m.killed(l, point)
		m.there("!work/a", waits+l.ID+"-0/0")
		next := m.list(AtOnce)
		m.want(next, "cache ready", "work/a ready", "work/b ready")
		if m.there("work/a/0", "!"+waits+l.ID+"-0"); next.Back != 1 {
			t.Errorf("%s: it says %d", point, next.Back)
		}
		if next = m.list(AtOnce); next.Back != 0 {
			t.Error("it says it twice")
		}
		m.want(m.clean(next, "work"), "cache kept", "work/a removed", "work/b removed")
	}
	// From here on a file can be gone.
	m := newCleanMac(t)
	l := m.list(AtOnce)
	m.killed(l, "after the line that it was checked")
	next := m.list(AtOnce)
	if m.want(next, "cache ready", "left ready", "work/b ready"); next.Back != 0 {
		t.Error("nobody knows if all of it is there")
	}
	m.there("!work/a")
	m.want(m.clean(next, leftID), "cache kept", "left removed", "work/b kept")
}

// The list that put it back can end before anybody reads it. Then the next one says it.
func TestAListThatEndsEarlySaysItLater(t *testing.T) {
	m := newCleanMac(t)
	m.killed(m.list(AtOnce), "right after the move")
	m.then = func(int) { panic("killed") }
	func() {
		defer func() { _, m.then = recover(), nil }()
		_, _ = m.CleanList(m.ctx, AtOnce)
	}()
	m.there("work/a/0")
	if l := m.list(AtOnce); l.Back != 1 {
		t.Errorf("it says %d", l.Back)
	}
}

// Nothing is written over, and no link is followed. The folder waits, and the row says where.
func TestAPlaceThatIsNotFree(t *testing.T) {
	for what, do := range map[string]func(m *cleanMac){
		"taken":             func(m *cleanMac) { m.put("work/a/new", mb) },
		"an empty folder":   func(m *cleanMac) { must(t, os.Mkdir(m.Home+"/work/a", 0o755)) },
		"a file":            func(m *cleanMac) { m.put("work/a", mb) },
		"a link to nowhere": func(m *cleanMac) { must(t, os.Symlink(m.Home+"/nowhere", m.Home+"/work/a")) },
		"locked":            func(m *cleanMac) { must(t, os.Chmod(m.Home+"/work", 0o500)) },
		"parent gone":       func(m *cleanMac) { must(t, os.RemoveAll(m.Home+"/work")) },
		"parent is a link": func(m *cleanMac) {
			must(t, errors.Join(os.Rename(m.Home+"/work", m.Home+"/other"), os.Symlink(m.Home+"/other", m.Home+"/work")))
		},
		"parent is guarded": func(m *cleanMac) {
			must(t, errors.Join(os.Rename(m.Home+"/work", m.Home+"/Documents"), os.Symlink(m.Home+"/Documents", m.Home+"/work")))
		},
		"parent is no folder": func(m *cleanMac) { must(t, os.RemoveAll(m.Home+"/work")); m.put("work", mb) },
	} {
		m := newCleanMac(t)
		if what == "locked" && os.Getuid() == 0 {
			continue
		}
		l := m.list(AtOnce)
		m.killed(l, "right after the move")
		do(m)
		next := m.list(AtOnce)
		must(t, os.Chmod(m.Home, 0o755))
		_ = os.Chmod(m.Home+"/work", 0o755)
		var left *Folder
		for i, f := range next.Folders {
			if f.Thing == leftID {
				left = &next.Folders[i]
			}
		}
		if next.Back != 0 || left == nil || left.State != Apart || left.From != m.Home+"/work/a" || left.Bytes < 2*mb {
			t.Errorf("%s: %d, %+v", what, next.Back, left)
		}
		if m.there(waits + l.ID + "-0/0"); what == "taken" {
			m.there("work/a/new", "!work/a/0")
		} else if _, err := os.Readlink(m.Home + "/work/a"); what == "a link to nowhere" && err != nil {
			t.Error("the link is gone")
		}
		m.there("!other/a", "!Documents/a")
		if _, err := m.Clean(m.ctx, next.ID, AtOnce, []string{leftID}, func(Folder) {}); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: it can go: %v", what, err)
		}
		// When the place is free again, it goes back.
		_ = os.Remove(m.Home + "/work/a")
		if what == "a file" || what == "locked" || what == "an empty folder" {
			if next = m.list(AtOnce); next.Back != 1 {
				t.Errorf("%s: later it says %d", what, next.Back)
			}
			m.there("work/a/0")
		}
	}
}

// The lock is for one. A list during a run, or during another list, moves nothing.
func TestTwoAtOnce(t *testing.T) {
	m := newCleanMac(t)
	l := m.list(AtOnce)
	m.then = func(asked int) {
		if asked == 2 { // the folder is in `cleaning`, and nothing of it is removed
			if _, err := m.CleanList(m.ctx, AtOnce); !errors.Is(err, ErrBusy) {
				t.Errorf("a list in a run: %v", err)
			}
			m.there("!work/a", waits+l.ID+"-0/0")
		}
	}
	m.want(m.clean(l, "work"), "cache kept", "work/a removed", "work/b removed")

	m = newCleanMac(t)
	l = m.list(AtOnce)
	m.killed(l, "right after the move")
	free, err := m.hold()
	must(t, err)
	if _, err := m.CleanList(m.ctx, AtOnce); !errors.Is(err, ErrBusy) {
		t.Errorf("a list in a list: %v", err)
	}
	m.there("!work/a", waits+l.ID+"-0/0")
	free()
	m.want(m.list(AtOnce), "cache ready", "work/a ready", "work/b ready")
}

// Git may not be asked below the state folder, so a copy with git could never be checked there.
func TestACopyWithGitGoesBack(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil || gitProgram() == "" {
		t.Skip("no git here")
	}
	m := newCleanMac(t)
	m.put("work/a/0", 100) // git reads a large file in a way that counts as a use
	for _, args := range [][]string{{"init", "-q", "-b", "main", "work/a"}, {"-C", "work/a", "add", "."}, {"-C", "work/a", "-c", "user.name=Noa", "-c", "user.email=noa@example.com", "-c", "maintenance.auto=false", "commit", "-qm", "one"},
		{"-C", "work/a", "remote", "add", "origin", "https://example.com/hub"}, {"-C", "work/a", "update-ref", "refs/remotes/origin/main", "HEAD"}} {
		cmd := exec.Command(git, args...)
		if cmd.Dir = m.Home; cmd.Run() != nil {
			t.Fatal(args)
		}
	}
	allOld(t, m.Home+"/work")
	l := m.list(AtOnce)
	m.want(l, "cache ready", "work/a ready", "work/b ready")
	allOld(t, m.Home+"/work") // on Linux the look of git counts as a use
	m.killed(l, "right after the move")
	m.there("!work/a", waits+l.ID+"-0/.git/HEAD")
	allOld(t, m.state("cleaning/"+l.ID+"-0"))
	free, _, c, err := m.begin()
	must(t, err)
	free()
	if c.mayRead(filepath.Join(m.Home, waits, l.ID+"-0/.git"), 0) {
		t.Error("git may look into the state folder")
	}
	m.want(m.list(AtOnce), "cache ready", "work/a ready", "work/b ready")
	m.there("work/a/.git/HEAD")
}
