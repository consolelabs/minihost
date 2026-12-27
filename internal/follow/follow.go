// Package follow keeps who works on a failed job: one small file for each job, which the menu of Mini Host reads.
package follow

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/consolelabs/minihost/internal/agent"
)

const (
	Working = "working"
	Waits   = "waits"

	maxBy, maxCause, maxLine = 60, 80, 120
	mostSteps, mostSays      = 6, 5
	maxFile                  = 64 << 10
	// An older note is about another failure, so its words are not kept.
	keepFor = 24 * time.Hour
)

// Note is what one file holds.
type Note struct {
	SchemaVersion int      `json:"schema_version"`
	Job           string   `json:"job"`
	State         string   `json:"state"`
	By            string   `json:"by"`
	Cause         string   `json:"cause,omitempty"`
	Todo          string   `json:"todo,omitempty"`
	Steps         []string `json:"steps,omitempty"`
	Since         string   `json:"since"`
	At            string   `json:"at"`
	Says          []Say    `json:"says"`
}

// Say is one thing that happened.
type Say struct {
	At   string `json:"at"`
	Text string `json:"text"`
}

// Entry is what a caller gives for one write.
type Entry struct {
	Job, State, By, Cause, Todo, Says string
	Steps                             []string
}

func dir(home string) string {
	return filepath.Join(home, ".local", "state", "minihost-app", "follow")
}

// Path is the file of a job. The label is hashed, so any label makes a plain file name.
func Path(home, job string) string {
	sum := sha256.Sum256([]byte(job))
	return filepath.Join(dir(home), fmt.Sprintf("%x.json", sum[:8]))
}

func checkJob(job string) error {
	if job == "" || len(job) > 200 || strings.HasPrefix(job, "-") || !utf8.ValidString(job) ||
		strings.ContainsFunc(job, func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }) {
		return errors.New("the job must be a label of at most 200 bytes, without control characters, that does not start with -")
	}
	return nil
}

// text makes one plain line of at most limit characters. A secret is refused before the cut, which could hide it from the check.
func text(name, s string, limit int) (string, error) {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		} else if unicode.In(r, unicode.Cc, unicode.Cf) { // Cf has the marks that turn a text around
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if agent.LooksSecret(s) {
		return "", fmt.Errorf("%s looks like it holds a password or a key, so nothing was written. Say it without the value", name)
	}
	if r := []rune(s); len(r) > limit {
		s = strings.TrimSpace(string(r[:limit]))
	}
	return s, nil
}

// clean applies the text rules to each value of an entry.
func clean(e Entry) (Entry, error) {
	var errs []error
	one := func(name, s string, limit int) string {
		out, err := text(name, s, limit)
		errs = append(errs, err)
		return out
	}
	e.By, e.Cause = one("--by", e.By, maxBy), one("--cause", e.Cause, maxCause)
	e.Todo, e.Says = one("--todo", e.Todo, maxLine), one("--says", e.Says, maxLine)
	var steps []string
	for _, s := range e.Steps {
		if s = one("--step", s, maxLine); s != "" {
			steps = append(steps, s)
		}
	}
	e.Steps = steps
	if err := errors.Join(errs...); err != nil {
		return e, err
	}
	switch {
	case e.State != Working && e.State != Waits:
		return e, errors.New("the state is working, waits or clear")
	case e.By == "":
		return e, errors.New("--by says who writes this, and is required")
	case e.State == Waits && e.Todo == "":
		return e, errors.New("waits requires --todo, what the person has to do")
	case e.State == Working && (e.Todo != "" || len(e.Steps) > 0):
		return e, errors.New("--todo and --step are only for waits")
	case len(e.Steps) > mostSteps:
		return e, fmt.Errorf("at most %d --step", mostSteps)
	}
	return e, checkJob(e.Job)
}

// load reads one file. It is false for a file that cannot be used: the next write replaces it.
func load(path string) (n Note, ok bool) {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() > maxFile {
		return n, false
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &n) != nil || n.SchemaVersion != 1 {
		return Note{}, false
	}
	return n, true
}

// noLink refuses a folder that is a link, so nothing is written or removed at another place.
func noLink(home string) error {
	st, err := os.Lstat(dir(home))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	} else if !st.IsDir() {
		return fmt.Errorf("%s is a link or no folder, so nothing is changed there", dir(home))
	}
	return nil
}

// Write puts the entry into the file of its job and gives back what stands there now.
func Write(home string, e Entry, now time.Time) (Note, error) {
	e, err := clean(e)
	if err != nil {
		return Note{}, err
	}
	at := now.UTC().Format(time.RFC3339)
	n := Note{SchemaVersion: 1, Job: e.Job, State: e.State, By: e.By, Cause: e.Cause, Todo: e.Todo, Steps: e.Steps, Since: at, At: at, Says: []Say{}}
	if err := noLink(home); err != nil {
		return n, err
	}
	path := Path(home, e.Job)
	if old, ok := load(path); ok && old.Job == e.Job && isRecent(old.At, now) {
		if old.State == n.State && old.By == n.By && old.Since != "" {
			n.Since = old.Since
		}
		if n.Cause == "" {
			n.Cause = old.Cause
		}
		n.Says = append(n.Says, old.Says...)
	}
	if e.Says != "" {
		n.Says = append(n.Says, Say{at, e.Says})
	}
	n.Says = n.Says[max(0, len(n.Says)-mostSays):]
	return n, save(path, n)
}

func isRecent(at string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, at)
	return err == nil && now.Sub(t) < keepFor
}

// save writes next to the file and renames, so the app never reads half of it.
func save(path string, n Note) (err error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(n); err != nil {
		return err
	}
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(folder, ".follow-*.tmp") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(b.Bytes())
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// Clear removes the file of a job. It says false when there was none.
func Clear(home, job string) (bool, error) {
	if err := errors.Join(checkJob(job), noLink(home)); err != nil {
		return false, err
	}
	err := os.Remove(Path(home, job))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// List gives all that is written, by job. A file that cannot be used is left out.
func List(home string) ([]Note, error) {
	files, err := os.ReadDir(dir(home))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := []Note{}
	for _, f := range files {
		path := filepath.Join(dir(home), f.Name())
		if n, ok := load(path); ok && path == Path(home, n.Job) {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b Note) int { return strings.Compare(a.Job, b.Job) })
	return out, nil
}
