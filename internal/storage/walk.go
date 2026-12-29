package storage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/consolelabs/minihost/internal/probe"
)

// id is what a folder is, whatever its path says.
type id struct{ dev, ino uint64 }

type stat struct {
	id
	links       uint64
	bytes, read int64 // on the disk, and when it was last read
	uid         uint32
	isAway      bool // it lies only in iCloud
	isFixed     bool // macOS lets nobody change it
}

func statOf(fi fs.FileInfo) (s stat, ok bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if ok {
		s = stat{id: id{uint64(st.Dev), st.Ino}, links: uint64(st.Nlink), bytes: st.Blocks * 512, uid: st.Uid}
		s.read, s.isAway, s.isFixed = more(st)
	}
	return s, ok
}

// Why a place was not measured.
const (
	NoTime   = "time"
	NoAccess = "no_access" // Full Disk Access helps
	IsClosed = "closed"    // it does not
	IsLink   = "link"
	NoAnswer = "error"
)

// Part is a place, or one copy in it.
type Part struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Bytes int64  `json:"bytes"`
	Used  int64  `json:"used"`            // when something in it was last written or read, unix seconds
	Holds bool   `json:"holds,omitempty"` // another place lies in it, or something that was not seen
}

func (e Env) why(err error) string {
	if !errors.Is(err, fs.ErrPermission) {
		return NoAnswer
	} else if e.FullAccess || errors.Is(err, syscall.EACCES) {
		return IsClosed
	}
	return NoAccess
}

type root struct {
	path string
	id   uint64
}

// found is a place that is on this Mac. Why is set when it cannot be measured.
type found struct {
	Place
	roots []root
	why   string
}

// pass is the one door: no folder is opened before it said yes, and it knows only what Lstat says. It gives the path to go on with, because
// the rules for names need the home folder as e.Home.
func (e Env) pass(path string, is id) (string, bool) {
	if is == e.self {
		return e.Home, true
	}
	return path, e.FullAccess || !e.closed[is] && !isGuarded(path, e.Home)
}

// look goes to the folder name by name, and not through a link. ok is false when there is none on this disk.
func (e Env) look(path string, dev uint64, isMine bool) (r root, why string, ok bool) {
	path = filepath.Clean(probe.ExpandPath(path, e.Home))
	if !e.FullAccess && isLibrary(path) {
		return root{path: path}, NoAccess, isMine
	}
	at := "/"
	if strings.HasPrefix(path+"/", e.Home+"/") {
		at = e.Home // a link above the home folder is not of this person
	}
	fi, err := os.Stat(at)
	names := strings.FieldsFunc(strings.TrimPrefix(path, at), func(c rune) bool { return c == '/' })
	for i := 0; err == nil && i < len(names); i++ {
		at = filepath.Join(at, names[i])
		if fi, err = os.Lstat(at); err != nil {
			continue
		}
		s, _ := statOf(fi)
		if s.dev == dev { // the folder around it passed
			at = onDisk(at, fi)
		}
		if at, ok = e.pass(at, s.id); !ok {
			return root{path: path}, NoAccess, isMine || i == len(names)-1 // else the folder around it says it already
		} else if fi.Mode()&fs.ModeSymlink != 0 {
			return root{path: path}, IsLink, true
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return r, "", false
	} else if err != nil {
		return root{path: path}, e.why(err), true
	}
	s, isRead := statOf(fi)
	if !isRead || !fi.IsDir() || s.dev != dev {
		return r, "", false
	}
	return root{at, s.ino}, "", true
}

// onDisk gives the name as the disk has it. A letter with an accent can be written in two ways that are one folder on a Mac, and lsof
// tells the way of the disk.
func onDisk(path string, fi fs.FileInfo) string {
	if !strings.ContainsFunc(filepath.Base(path), func(c rune) bool { return c > unicode.MaxASCII }) {
		return path
	}
	names, _ := os.ReadDir(filepath.Dir(path))
	for _, n := range names {
		if other, err := n.Info(); err == nil && os.SameFile(fi, other) {
			return filepath.Join(filepath.Dir(path), n.Name())
		}
	}
	return path
}

// find gives the places of this Mac, each folder once.
func (e Env) find(dev uint64) (all []found) {
	owner := map[uint64]int{}
	for _, p := range e.Places {
		f, whys := found{Place: p}, []string{}
		for _, path := range p.Paths {
			r, why, ok := e.look(path, dev, p.Mine)
			if !ok || !p.Mine && why == IsLink {
				continue
			}
			if why != "" {
				whys = append(whys, why)
				continue
			}
			if i, taken := owner[r.id]; taken {
				if p.Logs || p.isFixed() && all[i].Mine && all[i].Kind == Again {
					all[i].Kind = p.Kind
				}
				continue
			}
			owner[r.id] = len(all)
			f.roots = append(f.roots, r)
		}
		if len(f.roots) == 0 && len(whys) > 0 {
			f.why = whys[0]
		}
		if len(f.roots) > 0 || f.why != "" {
			all = append(all, f)
		}
	}
	// A place in the logs of an agent is a log too, and the settings call nothing "again" in a place that is costly or the only copy.
	for i, f := range all {
		for _, o := range all {
			if (o.Logs || o.isFixed() && f.Mine && f.Kind == Again) && len(f.roots) > 0 && slices.ContainsFunc(o.roots, func(r root) bool { return isIn(f.roots[0].path, r.path) }) {
				all[i].Kind = o.Kind
			}
		}
	}
	return all
}

// walker adds up one place. It follows no link, stays on its disk, and leaves out folders that are places of their own.
type walker struct {
	env    Env
	dev    uint64
	others map[uint64]bool
	seen   map[uint64]bool // files with more than one name count once, also in two places
	own    *own            // set before a clean-up, which wants to know more
}

func (w *walker) enters(path string, s stat) (string, bool) {
	path, ok := w.env.pass(path, s.id)
	return path, ok && s.dev == w.dev && !s.isAway && !w.others[s.ino]
}

func (w *walker) add(ctx context.Context, dir string) (Part, error) {
	p, todo := Part{Path: dir}, []string{dir}
	if fi, err := os.Lstat(dir); err == nil {
		if s, ok := statOf(fi); ok {
			p.Bytes, p.Used = s.bytes, fi.ModTime().Unix()
		}
	}
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		list, err := os.ReadDir(at)
		if err != nil && at == dir {
			return p, err
		}
		p.Holds = p.Holds || err != nil // a folder that is closed: its size stays in all the rest
		inGit := strings.Contains(at+"/", "/.git/")
		if w.own != nil {
			w.own.folder(at, list)
			inGit = inGit || slices.ContainsFunc(w.own.gits, func(git string) bool { return strings.HasPrefix(at+"/", git+"/") })
		}
		for _, e := range list {
			fi, err := e.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue // gone since
			} else if err != nil {
				p.Holds = true
				continue
			}
			s, _ := statOf(fi)
			path, ok := w.enters(at+"/"+e.Name(), s)
			if !ok {
				p.Holds = true
				continue
			}
			if fi.IsDir() {
				todo = append(todo, path)
			} else if s.links > 1 {
				if w.seen[s.ino] {
					continue
				}
				w.seen[s.ino] = true
			}
			p.Bytes += s.bytes
			p.Used = max(p.Used, fi.ModTime().Unix())
			if w.own != nil && !w.own.takes(fi, s, w.env.self) {
				p.Holds = true
			}
			if fi.Mode().IsRegular() && !inGit { // to look for unsaved work reads the files of git, and that is no use
				p.Used = max(p.Used, s.read)
			}
		}
	}
	return p, nil
}

// parts are the copies so many levels down, or the whole folder. Loose files between the copies stay in all the rest.
func (w *walker) parts(ctx context.Context, dir string, levels int) ([]Part, error) {
	if levels == 0 {
		p, err := w.add(ctx, dir)
		return []Part{p}, err
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	all := []Part{}
	for _, e := range list {
		fi, err := e.Info()
		if err != nil || !fi.IsDir() {
			continue
		}
		s, _ := statOf(fi)
		path, ok := w.enters(dir+"/"+e.Name(), s)
		if !ok {
			continue
		}
		ps, err := w.parts(ctx, path, levels-1)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil { // a closed copy stays in all the rest
			all = append(all, ps...)
		}
	}
	return all, nil
}
