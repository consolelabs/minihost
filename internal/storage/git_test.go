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
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

// Each case is one copy of a project. Only work that a remote has, as far as the copy itself knows, may go.
func TestWorkInGitStays(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil || gitProgram() == "" {
		t.Skip("no git here")
	}
	m := newCleanMac(t)
	must(t, errors.Join(os.RemoveAll(m.Home+"/work"), os.RemoveAll(m.Home+"/cache")))
	do := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command(git, append([]string{"-C", filepath.Join(m.Home, dir), "-c", "user.name=Noa", "-c", "user.email=noa@example.com", "-c", "protocol.file.allow=always"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %s", args, dir, out)
		}
	}
	write := func(path, text string) {
		t.Helper()
		path = filepath.Join(m.Home, path)
		must(t, errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)))
	}
	commit := func(dir string) { do(dir, "add", "."); do(dir, "commit", "-qm", "more") }
	do("", "init", "-q", "-b", "main", "source")
	write("source/file", "one")
	write("source/.gitignore", ".env*\nbuild/\n")
	commit("source")
	do("", "clone", "-q", "--bare", "source", "hub") // the remote of all copies, which says that it is on the internet
	do("", "clone", "-q", "--bare", "source", "elsewhere/peer")
	tool := m.Home + "/tool"
	must(t, os.WriteFile(tool, []byte("#!/bin/sh\necho ran >> "+m.Home+"/RAN\n"), 0o755))

	cases := map[string]struct {
		want string
		do   func(dir string)
	}{
		"pushed":  {Ready, func(string) {}},
		"ignored": {Ready, func(d string) { write(d+"/build/out", "x") }},
		"push-branch": {Ready, func(d string) {
			do(d, "switch", "-qc", "feat/x")
			do(d, "push", "-q", m.Home+"/hub", "feat/x")
			do(d, "fetch", "-q", m.Home+"/hub", "feat/x:refs/remotes/origin/feat/x")
		}},
		"changed":   {HasGit, func(d string) { write(d+"/file", "two") }},
		"staged":    {HasGit, func(d string) { write(d+"/file", "two"); do(d, "add", "."); write(d+"/file", "one") }},
		"untracked": {HasGit, func(d string) { write(d+"/new", "x") }},
		"removed":   {HasGit, func(d string) { must(t, os.Remove(m.Home+"/"+d+"/file")) }},
		"commit":    {HasGit, func(d string) { write(d+"/file", "two"); commit(d) }},
		"other-branch": {HasGit, func(d string) {
			do(d, "switch", "-qc", "x")
			write(d+"/file", "two")
			commit(d)
			do(d, "switch", "-q", "main")
		}},
		"tag": {HasGit, func(d string) {
			write(d+"/file", "two")
			commit(d)
			do(d, "tag", "t")
			do(d, "reset", "-q", "--hard", "HEAD~")
			do(d, "reflog", "expire", "--expire=now", "--all")
		}},
		"stash": {HasGit, func(d string) { write(d+"/file", "two"); do(d, "stash", "-q") }},
		"only-reflog": {HasGit, func(d string) {
			do(d, "switch", "-q", "--detach")
			write(d+"/file", "two")
			commit(d)
			do(d, "switch", "-q", "main")
		}},
		"no-remote":    {HasGit, func(d string) { do(d, "remote", "remove", "origin") }},
		"private-list": {HasGit, func(d string) { write(d+"/.git/info/exclude", "notes\n"); write(d+"/notes", "x") }},
		"ignored-deep": {Ready, func(d string) {
			write(d+"/a/b/.gitignore", "*\n")
			write(d+"/a/b/c/out", "x")
			must(t, os.MkdirAll(m.Home+"/"+d+"/a/empty", 0o755))
		}},
		"jj":              {Unsure, func(d string) { write(d+"/.jj/x", "x") }},
		"hg":              {Unsure, func(d string) { must(t, os.RemoveAll(m.Home+"/"+d+"/.git")); write(d+"/.hg/x", "x") }},
		"svn":             {Unsure, func(d string) { write(d+"/build/.svn/x", "x") }},
		"renamed-address": {Unsure, func(d string) { do(d, "config", "url."+m.Home+"/gone.insteadOf", "https://example.com/x.git") }},
		"own-program":     {Unsure, func(d string) { do(d, "remote", "set-url", "origin", "ext::"+tool+" "+m.Home+"/gone") }},
		"env":             {HasEnv, func(d string) { write(d+"/.env", "x") }},
		"env-local":       {HasEnv, func(d string) { write(d+"/build/app/.env.test", "x") }},
		"env-in-git": {Ready, func(d string) {
			write(d+"/.env.example", "x")
			do(d, "add", "-f", ".")
			do(d, "commit", "-qm", "x")
			do(d, "push", "-q", m.Home+"/hub", "main:env")
			do(d, "fetch", "-q", m.Home+"/hub", "env:refs/remotes/origin/env")
		}},
		"hidden-change":  {Unsure, func(d string) { do(d, "update-index", "--assume-unchanged", "file"); write(d+"/file", "two") }},
		"skipped-change": {Unsure, func(d string) { do(d, "update-index", "--skip-worktree", "file"); write(d+"/file", "two") }},
		"hides-new":      {HasGit, func(d string) { do(d, "config", "status.showUntrackedFiles", "no"); write(d+"/new", "x") }},
		"other-tree":     {HasGit, func(d string) { do(d, "config", "core.worktree", m.Home+"/source"); write(d+"/file", "two") }},
		"runs-filter": {Unsure, func(d string) {
			do(d, "config", "filter.x.clean", tool)
			write(d+"/.git/info/attributes", "* filter=x\n")
			write(d+"/file", "one")
		}},
		"runs-monitor": {Ready, func(d string) { do(d, "config", "core.fsmonitor", tool) }},
		"includes":     {Unsure, func(d string) { do(d, "config", "include.path", "/nowhere") }},
		"broken":       {Unsure, func(d string) { write(d+"/.git/HEAD", "nonsense") }},
		"no-head":      {Unsure, func(d string) { must(t, os.Remove(m.Home+"/"+d+"/.git/HEAD")) }},
		"nested":       {HasGit, func(d string) { do(d, "init", "-q", "build/in"); write(d+"/build/in/x", "x") }},
		"empty-repo": {Ready, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d))
			do("", "init", "-q", d)
			write(d+"/.git/pad", "xx")
		}},
		"bare": {HasGit, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d))
			do("", "clone", "-q", "--mirror", "source", d)
			do(d, "remote", "set-url", "origin", "https://example.com/x.git")
		}},
		"has-tree": {HasGit, func(d string) { do(d, "worktree", "add", "-q", "--detach", m.Home+"/elsewhere/tree") }},
		"tree": {Ready, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d))
			do("elsewhere/main", "worktree", "add", "-q", "--detach", m.Home+"/"+d)
		}},
		"tree-changed": {HasGit, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d))
			do("elsewhere/main", "worktree", "add", "-q", "--detach", m.Home+"/"+d)
			write(d+"/file", "two")
		}},
		"tree-commit": {HasGit, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d))
			do("elsewhere/main", "worktree", "add", "-q", "--detach", m.Home+"/"+d)
			write(d+"/file", "two")
			commit(d)
		}},
		"tree-left": {HasGit, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d))
			do("elsewhere/main", "worktree", "add", "-q", "--detach", m.Home+"/"+d)
			write(d+"/file", "two")
			commit(d)
			do(d, "checkout", "-q", "HEAD~")
		}},
		"tree-lost": {Unsure, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d+"/.git"))
			write(d+"/.git", "gitdir: "+m.Home+"/gone")
		}},
		"tree-guarded": {Unsure, func(d string) {
			must(t, os.RemoveAll(m.Home+"/"+d))
			do("", "clone", "-q", "hub", "Documents/main")
			do("Documents/main", "worktree", "add", "-q", "--detach", m.Home+"/"+d)
		}},
		// The remote is a folder on this Mac.
		"folder":          {Ready, func(d string) { do(d, "remote", "set-url", "origin", m.Home+"/elsewhere/peer") }},
		"folder-relative": {Ready, func(d string) { do(d, "remote", "set-url", "origin", "../../elsewhere/peer") }},
		"folder-gone":     {HasGit, func(d string) { do(d, "remote", "set-url", "origin", "file://"+m.Home+"/elsewhere/gone") }},
		"folder-behind": {HasGit, func(d string) {
			do(d, "remote", "set-url", "origin", m.Home+"/elsewhere/peer")
			write(d+"/file", "two")
			commit(d)
			do(d, "update-ref", "refs/remotes/origin/main", "HEAD")
		}},
		"folder-offered": {HasGit, func(d string) { do(d, "remote", "set-url", "origin", m.Home+"/work/pushed") }},
	}
	do("", "clone", "-q", "hub", "elsewhere/main")
	do("elsewhere/main", "remote", "set-url", "origin", "https://example.com/x.git")
	for name := range cases {
		do("", "clone", "-q", "hub", "work/"+name)
		do("work/"+name, "remote", "set-url", "origin", "https://example.com/x.git")
	}
	for name, c := range cases {
		c.do("work/" + name)
	}
	allOld(t, m.Home+"/work")
	m.Limit *= 5 // this Mac can be busy
	run := m.Run
	m.Run = func(ctx context.Context, name string, args ...string) probe.CmdResult {
		if slices.Contains(args, gitProgram()) && !(slices.Contains(args, "GIT_NO_LAZY_FETCH=1") && slices.Contains(args, "GIT_ALLOW_PROTOCOL=none")) {
			t.Errorf("this git can go to the network: %q", args)
		}
		return run(ctx, name, args...)
	}
	l := m.list(AtOnce)
	if len(l.Folders) != len(cases) {
		t.Errorf("%d folders, want %d", len(l.Folders), len(cases))
	}
	for _, f := range l.Folders {
		if name := filepath.Base(f.Path); f.State != cases[name].want {
			t.Errorf("%s: %s, want %s", name, f.State, cases[name].want)
		}
	}
	if b, err := os.ReadFile(m.Home + "/RAN"); err == nil {
		t.Errorf("a program that a repo names ran: %s", strings.TrimSpace(string(b)))
	}
	if t.Failed() {
		return
	}
	// To look counts as no use, so what the list said can be done.
	for _, f := range m.clean(l).Folders {
		if want := cases[filepath.Base(f.Path)].want; want == Ready && f.State != Removed && runtime.GOOS == "darwin" { // Linux says that the look was a use
			t.Errorf("%s: %s", f.Path, f.State)
		} else if want != Ready {
			m.there(strings.TrimPrefix(f.Path, m.Home+"/"))
		}
	}
}

// Each repo here has the only copy of a commit, and something that looks like a remote with it.
func TestWhatOnlyLooksSavedStays(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil || gitProgram() == "" {
		t.Skip("no git here")
	}
	for name, steps := range map[string][]string{
		"mirror of a folder that is gone": {"clone -q --mirror source cache/x"},
		"bare with a link as HEAD":        {"clone -q --bare source cache/x", "-C cache/x remote remove origin"},
		"mirror without an address":       {"clone -q --bare source cache/x", "-C cache/x remote remove origin", "-C cache/x config remote.x.fetch +refs/*:refs/*"},
		"mirror with a folder beside it":  {"clone -q --bare source cache/x", "-C cache/x remote set-url origin https://example.com/x.git", "-C cache/x config remote.origin.fetch +refs/*:refs/*", "-C cache/x remote add peer HOME/gone"},
		"bare without its HEAD":           {"clone -q --bare source cache/x", "-C cache/x remote remove origin"},
		"mirror of a part":                {"clone -q --bare source cache/x", "-C cache/x remote set-url origin https://example.com/x.git", "-C cache/x config remote.origin.mirror true", "-C cache/x config remote.origin.fetch +refs/heads/a:refs/heads/a"},
		"mirror that is only pushed to":   {"clone -q source cache/x", "-C cache/x remote remove origin", "-C cache/x remote add --mirror=push up https://example.com/x.git"},
		"remote that borrows from it":     {"clone -q source work/x", "clone -q --shared --bare work/x peer", "-C work/x remote set-url origin HOME/peer"},
		"copies that name each other":     {"clone -q source work/x", "clone -q work/x work/y", "-C work/y remote set-url origin HOME/work/x", "-C work/x remote set-url origin HOME/work/y"},
	} {
		m := newCleanMac(t)
		m.Limit *= 5
		top := m.Home
		m.Home = top + "/Noe\u0301"
		must(t, os.Mkdir(m.Home, 0o755))
		for _, step := range append([]string{"init -q -b main source", "-C source commit -q --allow-empty -m one"}, steps...) {
			args := append([]string{"-C", m.Home, "-c", "user.name=Noa", "-c", "user.email=noa@example.com"}, strings.Fields(strings.ReplaceAll(step, "HOME", m.Home))...)
			if out, err := exec.Command(git, args...).CombinedOutput(); err != nil {
				t.Fatalf("%s: %s", step, out)
			}
		}
		must(t, os.RemoveAll(m.Home+"/source"))
		if name == "bare without its HEAD" {
			must(t, os.Remove(m.Home+"/cache/x/HEAD"))
		} else if strings.Contains(name, "link as HEAD") {
			must(t, errors.Join(os.Remove(m.Home+"/cache/x/HEAD"), os.Symlink("refs/heads/main", m.Home+"/cache/x/HEAD")))
		}
		allOld(t, m.Home)
		must(t, os.Symlink(m.Home, top+"/link"))
		for _, home := range []string{m.Home, top + "/link", top + "/No\u00e9"} { // git wrote the first one
			if _, err := os.Stat(home); err != nil {
				continue // this disk knows only one way to write an accent
			}
			m.Home = home
			l := m.list(AtOnce)
			if len(l.Folders) == 0 {
				t.Errorf("%s: this test sees nothing", name)
			}
			for _, f := range l.Folders {
				if f.State == Ready {
					t.Errorf("HOME %s, %s: %s is ready", filepath.Base(home), name, filepath.Base(f.Path))
				}
			}
		}
	}
}
