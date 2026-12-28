package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// newRepo is a home with work/tree, a work tree of the clone Documents/main. Each program that git could start there leaves the file RAN.
func newRepo(t *testing.T) (m *mac, started *[]string) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git here")
	}
	m, started = newMac(t, Place{Name: "work", Kind: Again, Paths: []string{"~/work"}, Copies: 1, Mine: true}, Place{Name: "docs", Kind: Only, Paths: []string{"~/Documents"}}), &[]string{}
	run := m.Run
	m.Run = func(ctx context.Context, name string, args ...string) probe.CmdResult {
		*started = append(*started, name+" "+strings.Join(args, " "))
		return run(ctx, name, args...)
	}
	do := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", m.Home, "-c", "user.name=Noa", "-c", "user.email=noa@example.com"}, args...)
		if out, err := exec.Command(git, args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	do("init", "-q", "Documents/main")
	m.put("Documents/main/file", 2*mb)
	do("-C", "Documents/main", "add", ".")
	do("-C", "Documents/main", "commit", "-qm", "one")
	do("-C", "Documents/main", "worktree", "add", "-q", "--detach", "../../work/tree")
	tool := m.Home + "/tool"
	must(t, os.WriteFile(tool, []byte("#!/bin/sh\necho ran >> "+m.Home+"/RAN\n"), 0o755))
	must(t, os.Symlink(tool, m.Home+"/Documents/main/.git/hooks/post-index-change"))
	do("-C", "Documents/main", "config", "filter.x.clean", tool)
	do("-C", "Documents/main", "config", "core.fsmonitor", tool)
	must(t, os.WriteFile(m.Home+"/Documents/main/.git/info/attributes", []byte("* filter=x\n"), 0o644))
	m.put("work/tree/file", 2*mb) // the same size and another time, so git would read it through the filter
	return m, started
}

// below lists the folders and all folders in them.
func below(t *testing.T, tops []string) (all []string) {
	for _, top := range tops {
		must(t, filepath.WalkDir(top, func(path string, e fs.DirEntry, err error) error {
			if err == nil && e.IsDir() {
				all = append(all, path)
			}
			return err
		}))
	}
	return all
}

// Each way to write the same home, as HOME and in the settings. A disk that knows only one way to write a name leaves the others out.
func TestNoWayToWriteAPathOpensAGuardedFolder(t *testing.T) {
	m := newMac(t)
	top := m.Home
	disk := top + "/Noa\u0301"
	m.Home = disk
	for _, path := range []string{"Documents/0", "Pictures/My.photoslibrary/0", "Library/Caches/com.apple.some/0"} {
		m.put(path, 8*mb)
	}
	m.put("code/0", 2*mb)
	m.put("../films/0", 8*mb)
	must(t, errors.Join(os.Symlink(top+"/films", disk+"/Movies"), os.Symlink(disk, top+"/link"), os.Symlink(disk+"/Pictures", disk+"/photos")))
	opened := watch(t, top+"/films", disk+"/Documents", disk+"/Pictures", disk+"/Library/Caches/com.apple.some")
	ways := map[string]string{"plain": disk, "slash": disk + "/", "two": top + "//Noa\u0301//", "dot": top + "/./Noa\u0301/.", "up": top + "/x/../Noa\u0301", "case": strings.ToUpper(top) + "/nOA\u0301",
		"accent": top + "/No\u00e1", "link": top + "/link", "data": "/System/Volumes/Data" + disk, "nofollow": "/.nofollow" + disk, "above": top}
	for name, way := range ways {
		if _, err := os.Stat(strings.Replace(way, "/x/..", "", 1)); err != nil {
			t.Logf("not on this disk: %s", name)
			delete(ways, name)
		}
	}
	m.open = "p1\nfcwd\nn" + disk + "/code\n"
	for homeWay, home := range ways {
		if homeWay == "above" || homeWay == "nofollow" {
			continue
		}
		env, err := New(home, m.Run)
		must(t, err)
		m.Home, m.Places, m.now = env.Home, inHome(config.BuiltIn("mac")), m.now.AddDate(0, 0, 1)
		if r := m.measure(); opened() || !slices.ContainsFunc(r.NotMeasured, func(u Unread) bool { return u.Name == "Documents" && u.Why == NoAccess }) {
			t.Errorf("HOME %s, no settings: %+v", homeWay, r.NotMeasured)
		}
		for way, path := range ways {
			for _, below := range []string{"", "/code", "/Documents", "/documentS", "/document\u017f", "/Documents/x", "/Pictures/My.photoslibrary", "/photos/My.photoslibrary", "/photos", "/Library/Caches/com.apple.some"} {
				if way == "above" && below != "" {
					continue
				}
				m.Places, m.now = []Place{{ID: "x", Name: "x", Kind: Again, Paths: []string{path + below}, Mine: true}}, m.now.AddDate(0, 0, 1)
				r := m.measure()
				what, g, isWhole := fmt.Sprintf("HOME %s, place %s%s", homeWay, way, below), r.group("x/again"), below == "" || below == "/code"
				if opened() {
					t.Errorf("%s: a guarded folder was opened", what)
				}
				if isWhole = isWhole && (way != "link" || homeWay == "link"); isWhole { // else a link is not followed
					near(t, what, g.Bytes, 2*mb)
				} else if g.Bytes != 0 {
					t.Errorf("%s: %+v", what, g)
				}
				if isWhole && homeWay != "data" && (g.InUse != 1 || len(g.Paths) != 0) {
					t.Errorf("%s: a shell stands in it: %+v", what, g)
				}
				if strings.HasSuffix(below, "library") && (len(r.NotMeasured) != 1 || r.NotMeasured[0].Why != NoAccess) {
					t.Errorf("%s: %+v", what, r.NotMeasured)
				}
			}
		}
	}
	m.FullAccess, m.now = true, m.now.AddDate(0, 0, 1)
	m.Places[0].Paths = []string{top}
	if m.measure(); !opened() {
		t.Error("this test sees nothing")
	}
	for _, home := range []string{"", ".", "Users/noa", "/", "//", "/x/..", "/.nofollow/Users/noa"} {
		if _, err := New(home, m.Run); err == nil {
			t.Errorf("%q is no home folder", home)
		}
	}
}

func TestTheOnlyProgramIsLsof(t *testing.T) {
	m, started := newRepo(t)
	if g := m.measure().group("work/again"); g.Copies != 1 {
		t.Errorf("the owner said again: %+v", g)
	}
	if len(*started) != 1 || !strings.HasPrefix((*started)[0], "/usr/bin/env LC_ALL=en_US.UTF-8 /usr/sbin/lsof ") {
		t.Errorf("started: %q", *started)
	}
	if _, err := os.Stat(m.Home + "/RAN"); err == nil {
		t.Error("a program that the folder names ran")
	}
}
