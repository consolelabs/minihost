package storage

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

// The two ways to remove. Trash is a program of macOS 15 and later.
const (
	AtOnce  = "remove"
	ToTrash = "trash"
	Trash   = "/usr/bin/trash"
)

// What became of a folder. Ready is the only one that can go.
const (
	Ready    = "ready"
	IsInUse  = "open"   // a program has it open
	WasUsed  = "used"   // lately
	HasGit   = "git"    // work that is saved nowhere else
	HasEnv   = "env"    // a file with secrets that git ignores
	Unsure   = "unsure" // not all of it could be checked
	Kept     = "kept"   // the person did not choose it
	Moving   = "moving" // it is under way
	Removed  = "removed"
	InTrash  = "trashed"
	HasMoved = "changed" // it is not the folder of the list any more
	Refused  = "refused" // macOS said no, and nothing in it changed
	Left     = "left"    // a part of it is still in the folder `cleaning`
	Stopped  = "stopped"
	Apart    = "apart" // whole in the folder `cleaning`, and it could not go back to its place
)

const (
	keepRuns = 20
	aside    = 1 << 20 // so many bytes wait for a record on a full disk
	listLife = 15 * time.Minute
	leftID   = "left" // the thing with what a run did not end
)

// Thing is one line of the list.
type Thing struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	By     string `json:"by"`
	Maker  string `json:"maker,omitempty"`
	Copies bool   `json:"copies"` // each folder is a copy
	Next   string `json:"next"`   // what happens the next time it is needed
}

// Folder is one folder of a thing. It goes as a whole or not at all.
type Folder struct {
	Thing   string `json:"thing"`
	Path    string `json:"path"`
	Dev     uint64 `json:"dev"`
	Ino     uint64 `json:"ino"`
	Bytes   int64  `json:"bytes"`
	Used    int64  `json:"used"` // when something in it was last written or read, unix seconds
	State   string `json:"state"`
	Held    string `json:"held,omitempty"`    // its name in the folder `cleaning`
	At      int64  `json:"at,omitempty"`      // when it was moved there
	Checked bool   `json:"checked,omitempty"` // it passed the look after the move too, so its removal began
	Late    bool   `json:"late,omitempty"`    // it was ready in the list and stays
	From    string `json:"from,omitempty"`    // its old place, when it waits in `cleaning` and nothing of it was removed
}

// Clean is a list, and later what a run did with it.
type Clean struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"plan_id"`
	Way           string    `json:"way"`
	At            time.Time `json:"at"`
	Things        []Thing   `json:"things"`
	Folders       []Folder  `json:"folders"`
	Total         int64     `json:"total_bytes"`
	Before        int64     `json:"free_before"`
	After         int64     `json:"free_after"`
	Ended         bool      `json:"ended"`
	IsUseKnown    bool      `json:"is_use_known"`       // false: nobody could ask which folders are open, so all of them stay
	Back          int       `json:"put_back,omitempty"` // so many folders of a run that broke off are at their old place again
}

type record struct {
	Schema int     `json:"schema_version"`
	List   *Clean  `json:"list"`               // the last one, until it is used
	Runs   []Clean `json:"runs"`               // the newest first
	Back   int     `json:"put_back,omitempty"` // no list said it yet
}

// ErrRefused says that a run did not begin, so nothing changed.
var ErrRefused = errors.New("nothing was changed")

func refuse(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

func (e Env) state(name string) string { return filepath.Join(e.Home, ".local/state/minihost", name) }

// writeFile is one step, so a test can say that the disk is full.
var writeFile = func(path string, b []byte) error {
	f, err := os.OpenFile(path+".new", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(path+".new"))
	}
	return os.Rename(path+".new", path)
}

// record gives what is kept of the clean-ups. A damaged file is as good as none.
func (e Env) record() (r record, err error) {
	b, err := os.ReadFile(e.state("clean.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return r, refuse("the record cannot be read")
	}
	if json.Unmarshal(b, &r) != nil || r.Schema != schema {
		r = record{Schema: schema}
	}
	return r, nil
}

// keep writes the record. On a full disk the bytes that were put aside make room for it.
func (e Env) keep(r record) error {
	r.Runs = r.Runs[:min(len(r.Runs), keepRuns)]
	b, _ := json.Marshal(r) // plain values, this cannot fail
	err := writeFile(e.state("clean.json"), b)
	if err != nil && os.Remove(e.state("clean.aside")) == nil {
		err = writeFile(e.state("clean.json"), b)
	}
	if err != nil {
		return refuse("the record cannot be written")
	}
	return nil
}

func (e Env) putAside() {
	if _, err := os.Lstat(e.state("clean.aside")); err != nil {
		_ = writeFile(e.state("clean.aside"), make([]byte, aside))
	}
}

// cleaner knows what this Mac has now. It is made new for each command.
type cleaner struct {
	Env
	dev     uint64
	places  map[string]Place
	folders []Folder
	offered []string // the paths of the folders
	others  map[uint64]bool
	program string // git
}

// begin takes the lock, and reads the record and the places.
func (e Env) begin() (free func(), r record, c *cleaner, err error) {
	if free, err = e.hold(); err != nil {
		return nil, r, nil, err
	} else if r, err = e.record(); err == nil {
		c, err = e.cleaner(r)
	}
	if err != nil {
		free()
	}
	return free, r, c, err
}

func (e Env) cleaner(r record) (*cleaner, error) {
	readQuietly(true)
	for _, v := range os.Environ() {
		if name, _, _ := strings.Cut(v, "="); strings.HasPrefix(name, "GIT_") {
			os.Unsetenv(name) // a git of the caller would answer about its own repo
		}
	}
	e.FullAccess = false // what macOS guards is never cleaned, also when this program may look there
	fi, err := os.Stat(e.Disk)
	if err != nil {
		return nil, refuse("the inside disk cannot be read")
	} else if err := e.know(); err != nil {
		return nil, refuse(err.Error())
	}
	never := []string{e.state("")}
	for _, p := range known() {
		if p.isFixed() { // find knows them by name, and this by what they are, also behind a link
			never = append(never, p.Paths...)
		}
	}
	for _, path := range never {
		if fi, err := os.Stat(probe.ExpandPath(path, e.Home)); err == nil {
			s, _ := statOf(fi)
			e.closed[s.id] = true
		}
	}
	disk, _ := statOf(fi)
	c := &cleaner{Env: e, dev: disk.dev, places: map[string]Place{}, others: map[uint64]bool{}, program: gitProgram()}
	all := e.find(c.dev)
	for _, f := range all {
		for _, r := range f.roots {
			c.others[r.id] = true
		}
	}
	for _, f := range all {
		if f.Kind != Again {
			continue
		}
		c.places[f.ID] = f.Place
		for _, r := range f.roots {
			c.add(f.ID, r.path, f.Copies)
		}
	}
	c.places[leftID] = Place{ID: leftID, Name: "Left from last time", Kind: Again, By: "app", Mine: true, Next: "It was on its way out when the last run ended"}
	list, _ := os.ReadDir(e.state("cleaning"))
	for _, one := range list {
		c.add(leftID, filepath.Join(e.state("cleaning"), one.Name()), 0)
		f, hasBegun := &c.folders[len(c.folders)-1], false
		f.Held = one.Name()
		for _, run := range r.Runs {
			for _, was := range run.Folders {
				if was.Held != f.Held {
					continue
				}
				if hasBegun = hasBegun || was.Checked; was.Thing != leftID { // only one run gives this name
					f.From, f.Bytes = was.Path, was.Bytes
				}
				if was.At > f.At && was.Dev == f.Dev && was.Ino == f.Ino {
					f.At, f.Checked = was.At, was.Checked
				}
			}
		}
		if hasBegun { // a file of it can be gone, so it never goes back
			f.From = ""
		}
	}
	return c, nil
}

func (c *cleaner) add(thing, path string, levels int) {
	if levels == 0 {
		f := Folder{Thing: thing, Path: path}
		if fi, err := os.Lstat(path); err == nil {
			s, _ := statOf(fi)
			f.Dev, f.Ino = s.dev, s.ino
		}
		c.folders, c.offered = append(c.folders, f), append(c.offered, path)
		return
	}
	w := walker{env: c.Env, dev: c.dev, others: c.others}
	list, _ := os.ReadDir(path)
	for _, e := range list {
		if fi, err := e.Info(); err == nil && fi.IsDir() {
			s, _ := statOf(fi)
			if at, ok := w.enters(path+"/"+e.Name(), s); ok {
				c.add(thing, at, levels-1)
			}
		}
	}
}

// idle is how long nobody may have used it.
func (p Place) idle() int64 {
	if p.By == "bot" {
		return 7 * 24 * 3600
	}
	return 24 * 3600
}

// inside reads all of a folder. An empty answer: it is still the one of the list, all of it belongs to this user, and nobody used it lately.
func (c *cleaner) inside(ctx context.Context, p Place, f *Folder, at string) (string, *own) {
	fi, err := os.Lstat(at)
	if err != nil || !fi.IsDir() {
		return HasMoved, nil
	}
	s, _ := statOf(fi)
	if s.dev != f.Dev || s.ino != f.Ino {
		return HasMoved, nil
	}
	o := &own{}
	if s.dev != c.dev || c.closed[s.id] || !o.takes(fi, s, c.self) {
		return Unsure, nil
	}
	ctx, stop := context.WithTimeout(ctx, maxTimes*c.Limit)
	defer stop()
	w := &walker{env: c.Env, dev: c.dev, others: c.others, seen: map[uint64]bool{}, own: o}
	part, err := w.add(ctx, at)
	if err != nil { // the size of the list is better than half of one
		return Unsure, nil
	}
	if f.Bytes, f.Used = part.Bytes, part.Used; part.Holds || o.isOther {
		return Unsure, nil
	} else if p.ID == leftID {
		// Nothing in it was this young at the check before the move, so a program wrote it since. Our own removal changes only folders.
		if young := o.changed; f.At == 0 || !f.Checked && young >= f.At-p.idle() || o.wrote >= f.At-p.idle() {
			return Unsure, nil
		}
	} else if part.Used >= c.Now().Unix()-p.idle() {
		return WasUsed, nil
	}
	return "", o
}

// isSame says that no link leads there, and that it is the folder of the list.
func (c *cleaner) isSame(f *Folder) bool {
	r, why, ok := c.look(f.Path, c.dev, true)
	return f.Thing == leftID || ok && why == "" && r.id == f.Ino
}

// check says if a folder can go now. Each doubt is a no.
func (c *cleaner) check(ctx context.Context, f *Folder, asked func() ([]string, bool)) string {
	p := c.places[f.Thing]
	if p.Next == "" || p.ID != leftID && c.holdsPlace(f.Path) {
		return Unsure
	} else if !c.isSame(f) {
		return HasMoved
	}
	why, o := c.inside(ctx, p, f, f.Path)
	if f.From != "" {
		return Apart
	} else if why == "" && !f.Checked {
		git, stop := context.WithTimeout(ctx, c.Limit)
		why = c.unsaved(git, p, o)
		stop()
	}
	if why == "" || why == WasUsed { // open says more than used
		why = cmp.Or(isFree(asked, f.Path), why)
	}
	if ctx.Err() != nil { // a stop ends git and lsof too
		return Stopped
	}
	return cmp.Or(why, Ready)
}

// ask lists what is open now. The lock that this process holds must be on it, else nobody knows what is missing too.
func (c *cleaner) ask(ctx context.Context) ([]string, bool) {
	open, ok := c.openFolders(ctx)
	return open, ok && isOpen(open, c.path()+".lock")
}

// putBack ends what a run that broke off had begun: a folder that was moved, and of which nothing was removed, goes to its old place again.
func (c *cleaner) putBack() (count int) {
	for _, f := range c.folders {
		if f.From != "" && c.back(f.Path, f.From) {
			count++
		}
	}
	return count
}

// back moves a folder from `cleaning` to its old place. It writes over nothing and goes through no link: the folder around the place is
// opened first, and must be the one that the way there leads to.
func (c *cleaner) back(held, path string) bool {
	r, why, ok := c.look(filepath.Dir(path), c.dev, true)
	if !ok || why != "" {
		return false
	}
	around, err := os.Open(r.path)
	if err != nil {
		return false
	}
	defer around.Close()
	fi, err := around.Stat()
	if err != nil {
		return false
	}
	s, _ := statOf(fi)
	return s.id == id{c.dev, r.id} && moveInto(around, filepath.Base(path), held) == nil
}

// CleanList checks each folder that a program makes again and keeps the answer, so Clean can do what it says. It changes no folder, but it
// puts back what a run that broke off left whole.
func (e Env) CleanList(ctx context.Context, way string) (*Clean, error) {
	if _, err := os.Stat(e.trash()); way == ToTrash && err != nil {
		return nil, refuse("the Trash needs macOS 15")
	}
	free, r, c, err := e.begin()
	if err != nil {
		return nil, err
	}
	defer free()
	l := &Clean{SchemaVersion: schema, ID: rand.Text()[:12], Way: way, Things: []Thing{}, Folders: []Folder{}}
	if l.Total, l.Before, err = e.Space(); err != nil {
		return nil, refuse("the free space cannot be read")
	}
	if count := c.putBack(); count > 0 {
		if r.Back += count; e.keep(r) != nil {
			return nil, fmt.Errorf("the record cannot be written. Put back before that: %d", count)
		} else if c, err = e.cleaner(r); err != nil {
			return nil, err
		}
	}
	open, isKnown := c.ask(ctx)
	k, err := e.load()
	if err != nil {
		return nil, err
	}
	sizes := map[string]int64{}
	for _, one := range k.Places {
		for _, part := range one.Parts {
			sizes[part.Path] = part.Bytes
		}
	}
	for _, f := range c.folders {
		if size := sizes[f.Path]; size > 0 && isKnown && isOpen(open, f.Path) { // no need to read all of it
			f.Bytes, f.State = size, IsInUse
		} else if f.State = c.check(ctx, &f, func() ([]string, bool) { return open, isKnown }); f.Bytes == 0 {
			f.Bytes = size
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p := c.places[f.Thing]; f.Bytes > 0 {
			if !slices.ContainsFunc(l.Things, func(t Thing) bool { return t.ID == p.ID }) {
				l.Things = append(l.Things, Thing{p.ID, p.Name, p.By, p.Maker, p.Copies > 0, p.Next})
			}
			l.Folders = append(l.Folders, f)
		}
	}
	l.At = e.Now().UTC().Truncate(time.Second)
	r.List, l.IsUseKnown, l.Back, r.Back = l, isKnown, r.Back, 0
	e.putAside()
	if err := e.keep(r); err != nil {
		return nil, err
	}
	return l, nil
}

// CanGo is what the card says before anybody made a list.
type CanGo struct {
	Bytes  int64       `json:"bytes"`
	Things []CleanSoon `json:"things"`  // the largest first
	HasGit bool        `json:"has_git"` // the last list found work that is saved nowhere else, and it is not in Bytes
	// A list or a run looked into the folders in the last 24 hours. Before that nobody knows if one of them has unsaved work.
	IsChecked bool `json:"is_checked"`
}

// CleanSoon is a thing of which nobody uses a part.
type CleanSoon struct {
	Name   string   `json:"name"`
	By     string   `json:"by"`
	Maker  string   `json:"maker,omitempty"`
	Copies int      `json:"copies,omitempty"` // 0: one whole
	Bytes  int64    `json:"bytes"`
	Paths  []string `json:"paths"`
}

// stays are the folders that the last list or run could not take, for a reason that a report does not see.
func (e Env) stays() (all map[string]string, isChecked bool) {
	r, _ := e.record()
	last := r.List
	all = map[string]string{}
	if last == nil && len(r.Runs) > 0 {
		last = &r.Runs[0]
	}
	if last == nil || e.Now().Sub(last.At) > 24*time.Hour {
		return all, false
	}
	for _, f := range last.Folders {
		if slices.Contains([]string{HasGit, HasEnv, Refused, Left}, f.State) || f.State == Unsure && last.IsUseKnown {
			all[f.Path] = f.State
		}
	}
	return all, true
}

// takes adds what of a place can go.
func (c *CanGo) takes(p Place, r *result, stays map[string]string, inUse func(Part) bool) {
	s := CleanSoon{Name: p.Name, By: p.By, Maker: p.Maker}
	for _, part := range r.Parts {
		if why := stays[part.Path]; why != "" || p.Next == "" || p.Kind != Again || part.Kind != Again || part.Holds || inUse(part) {
			c.HasGit = c.HasGit || why == HasGit
			continue
		}
		s.Bytes, s.Paths = s.Bytes+part.Bytes, append(s.Paths, part.Path)
	}
	if s.Bytes == 0 {
		return
	} else if p.Copies > 0 {
		s.Copies = len(s.Paths)
	}
	c.Bytes, c.Things = c.Bytes+s.Bytes, append(c.Things, s)
	slices.SortStableFunc(c.Things, func(a, b CleanSoon) int { return cmp.Compare(b.Bytes, a.Bytes) })
}

func (e Env) trash() string { return cmp.Or(e.TrashProgram, Trash) }

// Clean does what a list said, one folder after the other, and tells each one when it is over. Without only it takes all that is ready.
// When ctx ends it goes on to the end of the folder it is at.
func (e Env) Clean(ctx context.Context, id, way string, only []string, tell func(Folder)) (*Clean, error) {
	free, r, c, err := e.begin()
	if err != nil {
		return nil, err
	}
	defer free()
	if r.List == nil || id == "" || r.List.ID != id {
		return nil, refuse("this list is not there any more, so make a new one")
	} else if r.List.Way != way {
		return nil, refuse("this list was made for the other way to remove, so make a new one")
	} else if age := e.Now().Sub(r.List.At); age < -time.Minute || age > listLife {
		return nil, refuse("this list is too old, so make a new one")
	}
	run := r.List
	for _, one := range only {
		if !slices.ContainsFunc(run.Folders, func(f Folder) bool { return f.Thing == one && f.State == Ready }) {
			return nil, refuse("the list has nothing ready with the name " + one)
		}
	}
	for i, f := range run.Folders {
		if f.State == Ready && len(only) > 0 && !slices.Contains(only, f.Thing) {
			run.Folders[i].State = Kept
		}
	}
	if run.Total, run.Before, err = e.Space(); err != nil {
		return nil, refuse("the free space cannot be read")
	}
	run.At, run.After = e.Now().UTC().Truncate(time.Second), run.Before
	r.List, r.Runs = nil, append([]Clean{*run}, r.Runs...) // the id works once
	if err := e.keep(r); err != nil {
		return nil, err
	}
	run = &r.Runs[0]
	for i := range run.Folders {
		f := &run.Folders[i]
		if f.State != Ready {
			continue
		}
		if err == nil {
			err = c.one(ctx, way, f, fmt.Sprintf("%s-%d", id, i), func() error { return e.keep(r) })
		} else {
			f.State = Stopped
		}
		if f.State == Removed || f.State == InTrash {
			e.forget(*f)
		} else {
			f.Late = true
		}
		tell(*f)
	}
	if _, run.After, _ = e.Space(); run.After == 0 {
		run.After = run.Before
	}
	run.Ended = true
	err = errors.Join(err, e.keep(r))
	e.putAside()
	return run, err
}

// one takes one folder of the list. An error says that there is no record any more, and then nothing else may go.
func (c *cleaner) one(ctx context.Context, way string, f *Folder, name string, keep func() error) error {
	f.State = Moving
	if err := keep(); err != nil {
		f.State = Stopped
		return err
	}
	if !slices.ContainsFunc(c.folders, func(o Folder) bool { return o.Thing == f.Thing && o.Path == f.Path }) { // the settings changed
		f.State = HasMoved
	} else if f.State = c.check(ctx, f, func() ([]string, bool) { return c.ask(ctx) }); f.State == Ready && way == ToTrash {
		f.State = c.toTrash(ctx, f)
	} else if f.State == Ready {
		at := f.At
		if f.Thing != leftID {
			f.Held, f.At = name, c.Now().Unix()
		}
		f.State = Moving
		if err := keep(); err != nil { // the line stands before the folder moves
			f.State, f.Held, f.At = Stopped, "", at
			return err
		}
		f.State = c.remove(context.WithoutCancel(ctx), f, keep)
	}
	return keep()
}

func (c *cleaner) toTrash(ctx context.Context, f *Folder) string {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer stop()
	if !c.isSame(f) { // lsof took a moment
		return HasMoved
	}
	dir, err := os.Open(f.Path) // it leads to the folder wherever it goes
	if err != nil {
		return Refused
	}
	defer dir.Close()
	res := c.Run(ctx, c.trash(), "-s", f.Path)
	// Where the folder is says more than how the program ended.
	if c.isSame(f) && isThere(f.Path) {
		return Refused
	} else if at := placeOf(dir); strings.Contains(at, "/.Trash") || at == "" && res.Err == nil && res.ExitCode == 0 {
		return InTrash
	}
	return HasMoved
}

// remove moves the folder in one step to where no program looks for it, checks it once more, and only then removes it. So no program sees half a folder.
func (c *cleaner) remove(ctx context.Context, f *Folder, keep func() error) string {
	dir, ask := c.state("cleaning"), func() ([]string, bool) { return c.ask(ctx) }
	held := filepath.Join(dir, f.Held)
	if f.Path != held {
		_ = os.Mkdir(dir, 0o700)
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || isThere(held) || os.Rename(f.Path, held) != nil {
			f.Held, f.At = "", 0
			return Refused
		}
	}
	why, _ := c.inside(ctx, c.places[f.Thing], f, held)
	if why == "" {
		why = isFree(ask, f.Path, held)
	}
	if wasChecked := f.Checked; why == "" {
		if f.Checked = true; keep() != nil {
			f.Checked, why = wasChecked, Stopped
		}
	}
	if why != "" && f.Path != held { // back to its place, when no program made a new one there
		if !c.back(held, f.Path) {
			return Left
		}
		f.Held, f.At = "", 0
	}
	if why != "" {
		return why
	}
	root, err := os.OpenRoot(held)
	if err != nil {
		return Left
	}
	defer root.Close()
	if wipe(root, id{f.Dev, f.Ino}) != nil || os.Remove(held) != nil {
		return Left
	}
	return Removed
}

// isFree gives no answer when nobody has one of the folders open.
func isFree(ask func() ([]string, bool), paths ...string) string {
	open, ok := ask()
	if !ok {
		return Unsure
	} else if slices.ContainsFunc(paths, func(path string) bool { return isOpen(open, path) }) {
		return IsInUse
	}
	return ""
}

// wipe empties a folder, name by name. It follows no link and goes to no other disk.
func wipe(at *os.Root, is id) error {
	fi, err := at.Stat(".")
	if err != nil {
		return err
	} else if s, _ := statOf(fi); s.id != is {
		return errors.New("another folder or another disk")
	} else if fi.Mode().Perm()&0o700 != 0o700 {
		if err := at.Chmod(".", 0o700); err != nil {
			return err
		}
	}
	dir, err := at.Open(".")
	if err != nil {
		return err
	}
	list, err := dir.ReadDir(-1)
	dir.Close()
	for _, e := range list {
		if err != nil {
			return err
		} else if fi, err = at.Lstat(e.Name()); err == nil && fi.IsDir() {
			var sub *os.Root
			if sub, err = at.OpenRoot(e.Name()); err == nil {
				s, _ := statOf(fi)
				err = wipe(sub, id{is.dev, s.ino})
				sub.Close()
			}
		}
		if err == nil {
			err = at.Remove(e.Name())
		}
	}
	return err
}

// forget takes a folder that is gone out of the kept sizes, so the card is right before the next measurement.
func (e Env) forget(f Folder) {
	k, err := e.load()
	if err != nil || k.Places[f.Thing] == nil {
		return
	}
	r := k.Places[f.Thing]
	r.Parts = slices.DeleteFunc(r.Parts, func(p Part) bool {
		if p.Path == f.Path && r.Tried == k.Round && len(k.Days) > 0 {
			k.Days[len(k.Days)-1].Groups[f.Thing+"/"+p.Kind] -= p.Bytes
		}
		return p.Path == f.Path
	})
	_ = e.save(k)
}

var reasons = map[string]string{IsInUse: "it is open now", WasUsed: "it was used lately", HasGit: "it has work in git that is saved nowhere else", HasEnv: "it has a .env file that nobody can make again",
	Unsure: "not all of it could be checked, so it counts as in use", Kept: "you kept it", Removed: "removed", InTrash: "in the Trash", HasMoved: "it changed after the list",
	Refused: "macOS did not allow it, nothing in it changed", Left: "a part of it is left, the next list shows it", Stopped: "it stays, the run was stopped",
	Apart: "it is whole in ~/.local/state/minihost/cleaning and could not go back to its place"}

// Print writes the list or the result for a person. It names no folder.
func (l *Clean) Print(w io.Writer) {
	how := map[string]string{AtOnce: "Remove at once: the space is free at once, and there is no undo.", ToTrash: "Move to the Trash: Finder can put it back, and the space comes when you empty the Trash."}
	fmt.Fprintln(w, how[l.Way])
	if l.Back > 0 {
		fmt.Fprintf(w, "Put back: %d %s from a run that broke off.\n", l.Back, map[bool]string{true: "folder", false: "folders"}[l.Back == 1])
	}
	for _, state := range []string{Ready, Removed, InTrash, Refused, Left, Stopped, IsInUse, WasUsed, HasGit, HasEnv, Unsure, Apart, HasMoved, Kept} {
		for _, t := range l.Things {
			sum, count := l.sum(state, t.ID)
			if count > 0 {
				fmt.Fprintf(w, "%8s  %s (%s), %d: %s\n", size(sum), t.Name, madeBy(t.By, t.Maker), count, strings.ToLower(cmp.Or(reasons[state], "ready, "+t.Next))+"  ["+t.ID+"]")
			}
		}
	}
	if l.Ended {
		fmt.Fprintf(w, "%s free of %s, before it was %s\n", size(l.After), size(l.Total), size(l.Before))
	} else if !slices.ContainsFunc(l.Folders, func(f Folder) bool { return f.State == Ready }) {
		fmt.Fprintln(w, "Nothing to clean right now.")
	} else {
		fmt.Fprintf(w, "Nothing is removed yet. For 15 minutes this does it: minihost storage clean --apply --plan-id %s%s\n", l.ID, map[string]string{ToTrash: " --to-trash"}[l.Way])
	}
}

func (l *Clean) sum(state, thing string) (bytes int64, count int) {
	for _, f := range l.Folders {
		if f.State == state && f.Thing == thing {
			bytes, count = bytes+f.Bytes, count+1
		}
	}
	return bytes, count
}

// IsPartly says that something of the list should be gone and is not.
func (l *Clean) IsPartly() bool {
	return slices.ContainsFunc(l.Folders, func(f Folder) bool { return f.State == Refused || f.State == Left || f.State == Stopped })
}
