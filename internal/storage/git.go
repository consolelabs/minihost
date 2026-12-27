package storage

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A measured folder is not trusted: its git settings can name programs, and its git data can lie in a guarded folder. So this package first
// reads the files of git itself and knows two shapes, a clone and a work tree. Git starts only for those, and all else is a doubt.

func isGit(e fs.DirEntry) bool { return strings.EqualFold(e.Name(), ".git") }

// maxRepos is more than a copy of a project has. Beyond it nobody asked each one, so nobody is sure.
const maxRepos = 20

// repo is one that git may be asked about.
type repo struct {
	dir, git string
	isTree   bool // its branches and its stash stay in the clone that it belongs to
}

// kind says what a part is. Work that lies nowhere else makes it the only copy, and so does a doubt.
func (w *walker) kind(ctx context.Context, p Place, part Part) string {
	if !p.Work || len(part.repos) == 0 && p.Mine && !part.isDoubt { // of a folder without git the owner said what it is
		return p.Kind
	}
	if p.Kind == Only || part.isDoubt || len(part.repos) == 0 || len(part.repos) > maxRepos || part.isLoose || w.env.Git == "" {
		return Only
	}
	for _, dir := range part.inner { // git can look into these on its way
		if !w.isPlain(ctx, dir+"/.git") || isThere(dir+"/.git/commondir") {
			return Only
		}
	}
	repos := []repo{}
	for _, dir := range part.repos {
		r, ok := w.known(ctx, dir)
		if !ok {
			return Only
		}
		repos = append(repos, r)
	}
	for _, r := range repos {
		if !w.env.isSaved(ctx, r, slices.DeleteFunc(slices.Clone(part.envs), func(env string) bool { return !strings.HasPrefix(env, r.dir+"/") })) {
			return Only
		}
	}
	return p.Kind
}

// known reads files only. ok is true for a clone with all its data in its own .git, and for a work tree of such a clone.
func (w *walker) known(ctx context.Context, dir string) (r repo, ok bool) {
	at := dir + "/.git"
	fi, err := os.Lstat(at)
	if err != nil {
		return r, false
	}
	r, clone := repo{dir, at, !fi.IsDir()}, at
	if r.isTree {
		line, isOne := oneLine(at)
		r.git, ok = strings.CutPrefix(line, "gitdir: ")
		clone = filepath.Dir(filepath.Dir(r.git))
		if !isOne || !ok || r.git != clone+"/worktrees/"+filepath.Base(r.git) || filepath.Base(clone) != ".git" || !w.isNear(r.git) {
			return r, false
		}
	}
	if !w.isPlain(ctx, clone) || isThere(clone+"/commondir") || isThere(clone+"/objects/info/alternates") || isThere(r.git+"/modules") {
		return r, false
	}
	if r.isTree {
		back, _ := oneLine(r.git + "/gitdir")
		up, _ := oneLine(r.git + "/commondir")
		if back != at || up != "../.." || !isHarmless(r.git+"/config.worktree", true) {
			return r, false
		}
	} else if isThere(clone + "/worktrees") { // other work trees need this clone
		return r, false
	}
	return r, isHarmless(clone+"/config", false) && isHarmless(clone+"/config.worktree", true)
}

// isNear says that git data named by a file lies in the home folder, on the measured disk, behind no link and outside the guarded folders.
func (w *walker) isNear(path string) bool {
	// A Mac reads these letters as s, k, ss, ff, fi, fl and st, so a guarded folder could hide behind them.
	if path != filepath.Clean(path) || !strings.HasPrefix(path, w.env.Home+"/") || strings.ContainsAny(path, "\u017f\u212a\u00df\u1e9e\ufb00\ufb01\ufb02\ufb03\ufb04\ufb05\ufb06") {
		return false
	}
	_, why, ok := w.env.look(path, w.dev, false)
	return ok && why == ""
}

// isPlain says that all in a folder of git can be read and is a file or a folder of its own, so git goes nowhere else from there.
func (w *walker) isPlain(ctx context.Context, dir string) bool {
	return filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err = cmp.Or(err, ctx.Err()); err != nil {
			return err
		}
		if path == dir+"/hooks" && e.IsDir() { // git is told to use none
			return fs.SkipDir
		}
		fi, err := os.Lstat(path)
		if err != nil {
			return err
		} else if s, ok := statOf(fi); !ok || w.skips(path, s) || !fi.IsDir() && (path == dir || !fi.Mode().IsRegular()) {
			return errors.New("a doubt")
		}
		return nil
	}) == nil
}

// isThere is true too when nobody can say it.
func isThere(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// small reads a file that is not a link and not large.
func small(path string) (string, bool) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return "", false
	}
	b, err := os.ReadFile(path)
	return string(b), err == nil
}

func oneLine(path string) (line string, ok bool) {
	s, ok := small(path)
	s = strings.TrimSuffix(s, "\n")
	return s, ok && !strings.ContainsAny(s, "\n\r\x00")
}

var (
	section  = regexp.MustCompile(`^\[(core|user|remote|branch)( "[^"\\]+")?\]$`)
	setting  = regexp.MustCompile(`^([A-Za-z]+)\s*=[^"\\\r\x00]*$`)
	harmless = regexp.MustCompile(`^(core\.(repositoryformatversion|filemode|bare|logallrefupdates|ignorecase|precomposeunicode)|remote\.(url|fetch)|branch\.(remote|merge)|user\.(name|email))$`)
)

// isHarmless says that each line of the git settings of a folder is a known one that starts nothing and hides nothing.
func isHarmless(path string, mayMiss bool) bool {
	all, ok := small(path)
	ok = ok || mayMiss && !isThere(path)
	in := ""
	for _, line := range strings.Split(all, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if m := section.FindStringSubmatch(line); m != nil {
			in = m[1]
		} else if m := setting.FindStringSubmatch(line); m == nil || !harmless.MatchString(in+"."+strings.ToLower(m[1])) {
			return false
		}
	}
	return ok
}

// tracked is a file that git looks at: H is not skip-worktree and not assume-unchanged, and a submodule has another mode.
var tracked = regexp.MustCompile(`^H (100644|100755|120000) `)

// isSaved says that git has nothing here that is not on another machine too. Of what git ignores only envs count: such a file is nowhere else.
func (e Env) isSaved(ctx context.Context, r repo, envs []string) bool {
	git := func(args ...string) ([]string, int) {
		// It writes nothing, connects to nothing and starts no program. Named by both folders it never climbs up.
		res := e.Run(ctx, "/usr/bin/env", append([]string{"HOME=" + e.Home, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none", "GIT_TERMINAL_PROMPT=0",
			e.Git, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.trustctime=true", "-c", "core.checkStat=default",
			"-C", r.dir, "--git-dir=" + r.git, "--work-tree=" + r.dir}, args...)...)
		return strings.FieldsFunc(res.Stdout, func(c rune) bool { return c == 0 || c == '\n' }), cmp.Or(res.ExitCode, map[bool]int{true: 2}[res.Err != nil])
	}
	if files, code := git("ls-files", "-s", "-v", "-z"); code != 0 || slices.ContainsFunc(files, func(f string) bool { return !tracked.MatchString(f) }) {
		return false
	}
	// A file with a filter is a doubt, whoever named the program: status would start it, and what git keeps is not what lies here.
	if files, code := git("ls-files", "-z", "--", ":(exclude,top,attr:!filter)"); code != 0 || len(files) > 0 {
		return false
	}
	if files, code := git("status", "--porcelain", "-z", "--untracked-files=all"); code != 0 || slices.ContainsFunc(files, func(f string) bool { return !strings.HasPrefix(f, "?? ") || path.Base(f[3:]) != ".DS_Store" }) {
		return false
	}
	if len(envs) > 0 {
		if _, code := git(append([]string{"check-ignore", "-q", "--"}, envs...)...); code != 1 { // 1: it ignores none of them
			return false
		}
	}
	tips := []string{"HEAD"}
	if !r.isTree {
		tips = append(tips, "--all")
	}
	out, code := git(append(append([]string{"rev-list", "--max-count=1"}, tips...), "--not", "--remotes")...)
	return code == 0 && len(out) == 0
}
