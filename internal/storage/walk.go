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

type stat struct {
	dev, ino, links uint64
	bytes, read     int64 // on the disk, and when it was last read
	isAway          bool  // it lies only in iCloud
}

func statOf(fi fs.FileInfo) (s stat, ok bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if ok {
		s = stat{dev: uint64(st.Dev), ino: st.Ino, links: uint64(st.Nlink), bytes: st.Blocks * 512}
		s.read, s.isAway = more(st)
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

func (e Env) denied(err error) string {
	if e.FullAccess || errors.Is(err, syscall.EACCES) {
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

// look finds the folder without a step through a link. ok is false when there is none on this disk.
func (e Env) look(path string, dev uint64, isMine bool) (r root, why string, ok bool) {
	path = filepath.Clean(probe.ExpandPath(path, e.Home))
	if !e.FullAccess && isGuarded(path, e.Home) {
		if isGuarded(filepath.Dir(path), e.Home) {
			return root{path: path}, NoAccess, isMine // else the folder around it says it already
		}
		// The names in the folder above say if it is there, and nothing in it is touched.
		names, _ := os.ReadDir(filepath.Dir(path))
		for _, n := range names {
			if strings.EqualFold(n.Name(), filepath.Base(path)) {
				return root{path: path}, NoAccess, true
			}
		}
		return r, "", false
	}
	at := "/"
	if strings.HasPrefix(path, e.Home+"/") {
		at = e.Home // a link above the home folder is not of this person
	}
	home, _ := os.Stat(e.Home)
	var fi fs.FileInfo
	for _, name := range strings.Split(strings.Trim(strings.TrimPrefix(path, at), "/"), "/") {
		at = filepath.Join(at, name)
		if !e.FullAccess && isGuarded(at, e.Home) { // the settings wrote the home folder in another way
			return root{path: path}, NoAccess, true
		}
		var err error
		if fi, err = os.Lstat(at); errors.Is(err, fs.ErrPermission) {
			return root{path: path}, e.denied(err), true
		} else if err != nil {
			return r, "", false
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return root{path: path}, IsLink, true
		}
		if at = onDisk(at, fi); home != nil && os.SameFile(home, fi) {
			at = e.Home // the guarded folders are known by this name
		}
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
				if p.Logs {
					all[i].Kind = Only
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
	// A place in the logs of an agent is a log too.
	for i, f := range all {
		for _, o := range all {
			if o.Logs && len(f.roots) > 0 && slices.ContainsFunc(o.roots, func(r root) bool { return isIn(f.roots[0].path, r.path) }) {
				all[i].Kind = Only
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
}

func (w *walker) skips(path string, s stat) bool {
	return s.dev != w.dev || s.isAway || w.others[s.ino] || !w.env.FullAccess && isGuarded(path, w.env.Home)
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
		for _, e := range list {
			fi, err := e.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue // gone since
			} else if err != nil {
				p.Holds = true
				continue
			}
			s, ok := statOf(fi)
			path := at + "/" + e.Name()
			if !ok || w.skips(path, s) {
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
			if fi.Mode().IsRegular() {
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
		path := dir + "/" + e.Name()
		fi, err := e.Info()
		if err != nil || !fi.IsDir() {
			continue
		}
		if s, ok := statOf(fi); !ok || w.skips(path, s) {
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
