package storage

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

func (m *mac) do(args ...string) {
	m.t.Helper()
	cmd := exec.Command(m.Git, append([]string{"-c", "user.name=Noa", "-c", "user.email=noa@example.com", "-c", "init.defaultBranch=main", "-c", "protocol.file.allow=always"}, args...)...)
	cmd.Dir = m.Home
	if out, err := cmd.CombinedOutput(); err != nil {
		m.t.Fatalf("git %v: %s", args, out)
	}
}

// commit saves all in a repo, here and on the other machine.
func (m *mac) commit(repo string) {
	m.t.Helper()
	m.do("-C", repo, "add", ".")
	m.do("-C", repo, "commit", "-qm", "more")
	m.do("-C", repo, "push", "-q", "origin", "HEAD")
}

// add writes words at the end of a file.
func (m *mac) add(path, words string) {
	m.t.Helper()
	path = filepath.Join(m.Home, path)
	old, _ := os.ReadFile(path)
	must(m.t, errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, append(old, words...), 0o755)))
}

// newWork is a home with one saved copy: the clone work/x/repo, or work/x/tree, a work tree of a clone. asked counts the starts of git.
func newWork(t *testing.T, clone string) (m *mac, asked *int) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git here")
	}
	m, asked = newMac(t, Place{Name: "work", Kind: Again, Paths: []string{"~/work"}, Copies: 1, Work: true}), new(int)
	t.Setenv("HOME", m.Home)
	run := m.Run
	m.Git, m.Run = git, func(ctx context.Context, name string, args ...string) probe.CmdResult {
		if strings.Contains(strings.Join(args, " "), git+" ") {
			*asked++
		}
		return run(ctx, name, args...)
	}
	m.do("init", "-q", "--bare", "far.git")
	m.do("clone", "-q", "far.git", "first")
	m.add("first/file", strings.Repeat("words ", 400_000))
	m.commit("first")
	if clone == "" {
		m.do("clone", "-q", "far.git", "work/x/repo")
	} else {
		must(t, os.MkdirAll(filepath.Dir(m.Home+"/"+clone), 0o755))
		m.do("clone", "-q", "far.git", clone)
		m.do("-C", clone, "worktree", "add", "-q", "--detach", m.Home+"/work/x/tree", "HEAD")
	}
	return m, asked
}

const repo1, git1 = "work/x/repo/", "work/x/repo/.git/"

func TestADoubtIsTheOnlyCopy(t *testing.T) {
	move := func(m *mac, from, to string) {
		must(m.t, errors.Join(os.MkdirAll(filepath.Dir(m.Home+to), 0o755), os.Rename(m.Home+from, m.Home+to), os.Symlink(m.Home+to, m.Home+from)))
	}
	for name, one := range map[string]struct {
		asks  bool   // git may start, and gives the doubt
		clone string // of the work tree
		do    func(m *mac)
	}{
		"files next to the repo":    {do: func(m *mac) { m.add("work/x/my-notes/chapter.txt", "x") }},
		"env next to the repo":      {do: func(m *mac) { m.add("work/x/.env", "x") }},
		"a repo in the repo":        {do: func(m *mac) { m.do("clone", "-q", "far.git", repo1+"in") }},
		"an include":                {do: func(m *mac) { m.add(git1+"config", "[include]\n\tpath = ~/other\n") }},
		"fsmonitor":                 {do: func(m *mac) { m.add(git1+"config", "[core] fsmonitor = true\n") }},
		"a line that goes on":       {do: func(m *mac) { m.add(git1+"config", "[user]\n\tname = a\\\n") }},
		"core.worktree":             {do: func(m *mac) { m.add(git1+"config", "[core]\n\tworktree = "+m.Home+"/Documents\n") }},
		"alternates":                {do: func(m *mac) { m.add(git1+"objects/info/alternates", m.Home+"/Documents/objects\n") }},
		"commondir":                 {do: func(m *mac) { m.add(git1+"commondir", m.Home+"/Documents/p/.git\n") }},
		"objects behind a link":     {do: func(m *mac) { move(m, "/"+git1+"objects", "/Documents/objects") }},
		".git is a link":            {do: func(m *mac) { move(m, "/work/x/repo/.git", "/moved") }},
		"a clone with trees":        {do: func(m *mac) { m.do("-C", repo1, "worktree", "add", "-q", "--detach", "../../../tree") }},
		"config.worktree":           {clone: "main", do: func(m *mac) { m.add("main/.git/worktrees/tree/config.worktree", "[core]\n\tsshCommand = x\n") }},
		"a tree that moved":         {clone: "main", do: func(m *mac) { must(m.t, os.Rename(m.Home+"/work/x", m.Home+"/work/y")) }},
		"a tree of a guarded clone": {clone: "Documents/main", do: func(m *mac) {}},
		"skip-worktree":             {asks: true, do: func(m *mac) { m.do("-C", repo1, "update-index", "--skip-worktree", "file"); m.add(repo1+"file", "x") }},
		"assume-unchanged": {asks: true, do: func(m *mac) {
			m.do("-C", repo1, "update-index", "--assume-unchanged", "file")
			m.add(repo1+"file", "x")
		}},
		"no untracked files": {asks: true, do: func(m *mac) { m.add(".gitconfig", "[status]\n\tshowUntrackedFiles = no\n"); m.add(repo1+"new", "x") }},
		"another branch": {asks: true, do: func(m *mac) {
			m.do("-C", repo1, "checkout", "-qb", "other")
			m.do("-C", repo1, "commit", "-q", "--allow-empty", "-m", "two")
			m.do("-C", repo1, "checkout", "-q", "main")
		}},
		"a submodule with a stash": {do: func(m *mac) {
			m.do("-C", repo1, "submodule", "add", "-q", m.Home+"/far.git", "sub")
			m.commit(repo1)
			m.add(repo1+"sub/file", "x")
			m.do("-C", repo1+"sub", "stash", "-q")
		}},
		"an empty submodule": {asks: true, do: func(m *mac) {
			m.do("-C", repo1, "submodule", "add", "-q", m.Home+"/far.git", "sub")
			m.commit(repo1)
			must(m.t, os.RemoveAll(m.Home+"/work/x"))
			m.do("clone", "-q", "far.git", "work/x/repo")
		}},
		"no HEAD, in a home of dotfiles": {asks: true, do: func(m *mac) {
			m.do("init", "-q", ".")
			m.add(".git/info/exclude", "*\n")
			m.do("commit", "-q", "--allow-empty", "-m", "dot")
			m.do("update-ref", "refs/remotes/origin/main", "HEAD")
			must(m.t, os.Remove(m.Home+"/"+git1+"HEAD"))
		}},
		"a closed folder": {do: func(m *mac) {
			if os.Getuid() == 0 {
				m.t.Skip("root may read all")
			}
			m.add(git1+"info/exclude", "closed\n")
			m.add(repo1+"closed/new", "x")
			must(m.t, os.Chmod(m.Home+"/"+repo1+"closed", 0))
			m.t.Cleanup(func() { _ = os.Chmod(m.Home+"/"+repo1+"closed", 0o755) })
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m, asked := newWork(t, one.clone)
			one.do(m)
			if r := m.measure(); r.group("work/only").Copies != 1 || r.group("work/again").Copies != 0 {
				t.Errorf("want the only copy: %+v", r.Groups)
			}
			if (*asked > 0) != one.asks {
				t.Errorf("git ran %d times", *asked)
			}
		})
	}
}

func TestTheTwoGoodShapes(t *testing.T) {
	for _, one := range [][3]string{{"", repo1, git1}, {"main", "work/x/tree/", "main/.git/"}} {
		m, _ := newWork(t, one[0])
		m.add("work/x/.DS_Store", "x")
		m.add(one[1]+".DS_Store", "x")
		m.add(one[2]+"info/exclude", ".build\n")
		m.do("clone", "-q", "--shared", "far.git", one[1]+".build/package") // as Swift does it
		if r := m.measure(); r.group("work/again").Copies != 1 {
			t.Errorf("%s: %+v", one[1], r.Groups)
		}
	}
}

// The file has a new time and the same size, so git would read it through the filter.
func TestNoFilterRuns(t *testing.T) {
	for _, settings := range []string{".gitconfig", git1 + "config"} {
		for _, kind := range []string{"clean", "process"} {
			m, _ := newWork(t, "")
			m.add("tool", "#!/bin/sh\necho ran >> "+m.Home+"/RAN\ncat\n")
			m.add(settings, "[filter \"x\"]\n\t"+kind+" = "+m.Home+"/tool\n")
			m.add(git1+"info/attributes", "* filter=x\n")
			m.age(m.Home + "/" + repo1 + "file")
			r := m.measure()
			if _, err := os.Stat(m.Home + "/RAN"); err == nil || r.group("work/only").Copies != 1 {
				t.Errorf("%s in %s: ran is %v, %+v", kind, settings, err == nil, r.Groups)
			}
		}
	}
}
