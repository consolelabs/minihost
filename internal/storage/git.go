package storage

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// gitProgram is a git itself. /usr/bin/git of macOS opens a window when the tools are not installed.
func gitProgram() string {
	if runtime.GOOS != "darwin" {
		return "/usr/bin/git"
	}
	for _, path := range []string{"/Library/Developer/CommandLineTools/usr/bin/git", "/Applications/Xcode.app/Contents/Developer/usr/bin/git", "/opt/homebrew/bin/git", "/usr/local/bin/git"} {
		if fi, err := os.Stat(path); err == nil && fi.Mode()&0o111 != 0 {
			return path
		}
	}
	return ""
}

// git asks one repo. It starts no program that the repo names, reads no settings but those of the repo, writes nothing and never goes to the network.
func (c *cleaner) git(ctx context.Context, dir, tree string, args ...string) (string, bool) {
	all := []string{"HOME=/var/empty", "XDG_CONFIG_HOME=/var/empty", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0", "GIT_ALLOW_PROTOCOL=none", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", c.program, "--no-pager", "--git-dir=" + dir}
	for _, off := range []string{"core.fsmonitor=false", "core.untrackedCache=false", "core.ignoreStat=false", "core.checkStat=default", "core.fileMode=true",
		"core.hooksPath=/dev/null", "core.excludesFile=/dev/null", "core.attributesFile=/dev/null"} {
		all = append(all, "-c", off)
	}
	if tree != "" {
		all = append(all, "-C", tree, "--work-tree="+tree)
	}
	res := c.Run(ctx, "/usr/bin/env", append(all, args...)...)
	return res.Stdout, res.Err == nil && res.ExitCode == 0
}

// own is what a clean-up wants to know of a folder besides its size.
type own struct {
	gits, trees, envs []string // the folders of git itself, those with a .git in them, and the files with secrets
	isOther           bool     // it has work in another program than git
	wrote, changed    int64    // when a file in it was last written, and when anything in it was changed
}

func (o *own) folder(at string, list []os.DirEntry) {
	parts, hasObjects := 0, false
	for _, e := range list {
		name := strings.ToLower(e.Name())
		if name == ".git" {
			o.trees = append(o.trees, at)
		} else if name == "head" || name == "objects" || name == "refs" { // each of them can be a link
			parts, hasObjects = parts+1, hasObjects || name == "objects"
		} else if name == ".hg" || name == ".jj" || name == ".svn" {
			o.isOther = true
		} else if !e.IsDir() && (name == ".env" || strings.HasPrefix(name, ".env.")) {
			o.envs = append(o.envs, at+"/"+e.Name())
		}
	}
	if hasObjects && parts > 1 { // one of the others can be gone, and the work is still there
		o.gits = append(o.gits, at)
	}
}

// takes is false for something that this user cannot remove, or must not.
func (o *own) takes(fi os.FileInfo, s stat, home id) bool {
	if o.changed = max(o.changed, fi.ModTime().Unix()); fi.Mode().IsRegular() {
		o.wrote = max(o.wrote, fi.ModTime().Unix())
	}
	return int(s.uid) == os.Getuid() && !s.isFixed && s.id != home
}

// unsaved says why the work in a folder is not saved anywhere else, or that nobody can say it. An empty answer: all of it is.
func (c *cleaner) unsaved(ctx context.Context, p Place, o *own) string {
	if len(o.gits)+len(o.trees) > 0 && c.program == "" {
		return Unsure
	}
	for _, dir := range o.gits {
		if why := c.saved(ctx, p, dir, filepath.Dir(dir), "--all", "--reflog"); why != "" {
			return why
		} else if list, err := os.ReadDir(dir + "/worktrees"); err == nil && len(list) > 0 {
			return HasGit // a copy elsewhere hangs on it
		}
	}
	tracked := map[string]bool{}
	for _, tree := range o.trees {
		dir := tree + "/.git"
		if !slices.Contains(o.gits, dir) {
			b, err := os.ReadFile(dir) // of a work tree or a submodule: it names the folder
			to, isOne := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
			if fi, e := os.Lstat(dir); err != nil || !isOne || e != nil || !fi.Mode().IsRegular() {
				return Unsure
			}
			if dir = filepath.Clean(to); !filepath.IsAbs(dir) {
				dir = filepath.Join(tree, dir)
			}
			if !slices.Contains(o.gits, dir) { // the repo is elsewhere and stays, so only what stands here counts
				if why := c.saved(ctx, p, dir, tree, heads(dir)...); why != "" {
					return why
				}
			}
		}
		// H is a file that git looks at. With another letter it says nothing about the changes in it.
		out, ok := c.git(ctx, dir, tree, "ls-files", "-v", "-z")
		for _, l := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
			name, isPlain := strings.CutPrefix(l, "H ")
			ok = ok && (isPlain || l == "")
			tracked[tree+"/"+name] = true
		}
		if !ok {
			return Unsure
		} else if out, ok = c.git(ctx, dir, tree, "status", "--porcelain", "--untracked-files=no", "--ignore-submodules=dirty"); !ok {
			return Unsure
		} else if out != "" {
			return HasGit
		}
		// Only what .gitignore names can be made again. A list that is private to this copy, .git/info/exclude, hides notes.
		if out, ok = c.git(ctx, dir, tree, "ls-files", "--others", "--directory", "--no-empty-directory", "--exclude-per-directory=.gitignore"); !ok {
			return Unsure
		} else if out != "" {
			return HasGit
		}
	}
	for _, path := range o.envs { // git ignores them, and no program makes them again
		if !tracked[path] && (p.Mine || len(o.trees) > 0) {
			return HasEnv
		}
	}
	return ""
}

// heads is where a work tree stands, and where it stood.
func heads(dir string) []string {
	old, _ := os.ReadFile(dir + "/logs/HEAD")
	all := []string{"HEAD"}
	for _, l := range strings.Split(string(old), "\n") {
		if f := strings.Fields(l); len(f) > 1 && strings.Trim(f[1], "0") != "" && !slices.Contains(all, f[1]) {
			all = append(all, f[1])
		}
	}
	return all
}

// saved says if a remote has all commits from these on. A commit counts when a branch of the remote had it at the last push or fetch.
func (c *cleaner) saved(ctx context.Context, p Place, dir, at string, from ...string) string {
	if !c.mayRead(dir, 0) {
		return Unsure
	}
	names, ok := c.git(ctx, dir, "", "config", "--no-includes", "--name-only", "--list", "-z")
	for _, name := range strings.Split(names, "\x00") {
		if name = strings.ToLower(name); !ok || strings.HasPrefix(name, "filter.") || strings.HasPrefix(name, "include") || strings.HasPrefix(name, "url.") {
			return Unsure // it names a program, a file that is not here, or another meaning of an address
		}
	}
	urls, _ := c.git(ctx, dir, "", "config", "--no-includes", "--get-regexp", "-z", `^remote\..*\.(url|fetch)$`)
	but, folders, far, fetches := []string{}, []string{}, map[string]bool{}, map[string]string{}
	for _, l := range strings.Split(urls, "\x00") {
		key, url, _ := strings.Cut(l, "\n")
		name := strings.TrimPrefix(key[:max(0, strings.LastIndex(key, "."))], "remote.")
		if strings.HasSuffix(key, ".fetch") {
			fetches[name] += url
			continue
		} else if strings.Contains(url, "::") {
			return Unsure // a program of its own brings the commits, from wherever it likes
		}
		url = strings.TrimPrefix(url, "file://")
		if first, _, _ := strings.Cut(url, "/"); key == "" || strings.Contains(first, ":") {
			far[name] = true
			continue
		} else if strings.ContainsAny(name, "*?[\\") {
			return Unsure
		} else if !filepath.IsAbs(url) {
			url = filepath.Join(at, url)
		}
		but, folders = append(but, "--exclude="+name+"/*"), append(folders, filepath.Clean(url))
	}
	for name := range far { // a mirror in the cache of a program has only what its remote has
		if fetches[name] == "+refs/*:refs/*" && len(folders) == 0 && !p.Mine {
			return ""
		}
	}
	out, ok := c.git(ctx, dir, "", slices.Concat([]string{"rev-list", "-n1"}, from, []string{"--not"}, but, []string{"--remotes"})...)
	if !ok {
		return Unsure
	} else if out == "" {
		return ""
	}
	// A remote that is a folder on this Mac must have the commits now, and must not be on the list itself: else two copies vouch for each other, and both go.
	tips, ok := c.git(ctx, dir, "", append([]string{"rev-list", "--no-walk"}, from...)...)
	all := strings.Fields(tips)
	for _, folder := range folders {
		if !ok || len(all) > 500 || c.isOffered(folder) {
			continue
		}
		for _, git := range []string{folder + "/.git", folder} {
			if !c.mayRead(git, 0) {
				continue
			}
			if out, ok := c.git(ctx, git, "", slices.Concat([]string{"rev-list", "-n1"}, all, []string{"--not", "--all"})...); ok && out == "" {
				return ""
			}
			break
		}
	}
	return HasGit
}

// isOffered compares the names as the disk has them, because HOME and a remote can write one folder in two ways.
func (c *cleaner) isOffered(folder string) bool {
	r, _, _ := c.look(folder, c.dev, true)
	return slices.ContainsFunc(c.offered, func(f string) bool { return isIn(r.path, f) })
}

// mayRead says that git gets to no guarded folder and to no other disk from here. A repo can lie in parts at other places.
func (c *cleaner) mayRead(dir string, depth int) bool {
	if _, why, ok := c.look(dir, c.dev, true); !ok || why != "" || depth > 5 {
		return false
	} else if fi, err := os.Lstat(dir + "/objects"); err == nil && !fi.IsDir() {
		return false
	}
	if b, err := os.ReadFile(dir + "/commondir"); err == nil {
		to := strings.TrimSpace(string(b))
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		return c.mayRead(to, depth+1)
	}
	b, _ := os.ReadFile(dir + "/objects/info/alternates")
	for _, to := range strings.Fields(string(b)) {
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, "objects", to)
		}
		if !c.mayRead(filepath.Dir(to), depth+1) || c.isOffered(to) { // what it borrows can go too
			return false
		}
	}
	return true
}
