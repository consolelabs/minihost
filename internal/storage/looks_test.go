package storage

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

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
