package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Nobody asks git here, so a folder stays when it has git or another program for versions in it, or something that looks like it.
func TestAFolderWithGitStays(t *testing.T) {
	m := newCleanMac(t)
	must(t, os.RemoveAll(m.Home+"/work"))
	cases := map[string]string{ // the files of a copy, with a > for a link
		"clone":        ".git/HEAD .git/objects/x .git/refs/x file",
		"work-tree":    ".git file",
		"large-letter": ".GIT/config",
		"linked":       ".git>../keep file",
		"deep":         "a/b/.git/HEAD a/file",
		"bare":         "HEAD objects/x refs/x",
		"old-bare":     "HEAD>refs/x objects/x refs/x",
		"links":        "HEAD objects>../../keep refs>../../keep",
		"no-head":      "x/objects/x x/refs/x",
		"no-refs":      "HEAD objects/x",
		"hg":           ".hg/x",
		"jj":           "a/.jj/x",
		"svn":          "a/b/.svn/x",
		"env":          "a/.env",
		"env-more":     ".env.test",
		"nothing":      "head-file objects.txt refs.md .gitignore .github/x",
	}
	for name, files := range cases {
		for _, file := range strings.Fields(files) {
			if file, to, isLink := strings.Cut(file, ">"); isLink {
				must(t, errors.Join(os.MkdirAll(m.Home+"/work/"+name, 0o755), os.Symlink(to, m.Home+"/work/"+name+"/"+file)))
			} else {
				m.put("work/"+name+"/"+file, 5000)
			}
		}
	}
	allOld(t, m.Home+"/work")
	l := m.list(AtOnce)
	if len(l.Folders) != len(cases)+1 {
		t.Errorf("%d folders, want %d and the cache", len(l.Folders), len(cases))
	}
	for _, f := range l.Folders {
		name, want := filepath.Base(f.Path), Unsure
		if strings.HasPrefix(name, "env") {
			want = HasEnv
		} else if name == "nothing" || name == "cache" {
			want = Ready
		}
		if f.State != want {
			t.Errorf("%s: %s, want %s", name, f.State, want)
		}
	}
}
