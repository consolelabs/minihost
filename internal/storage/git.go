package storage

import (
	"context"
	"os"
	"strings"
)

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

// unsaved says why a folder may have work that is saved nowhere else. Nobody asks git here, so each folder with git in it stays.
func (c *cleaner) unsaved(_ context.Context, p Place, o *own) string {
	if len(o.gits)+len(o.trees) > 0 {
		return Unsure
	} else if p.Mine && len(o.envs) > 0 {
		return HasEnv // no program makes them again
	}
	return ""
}
