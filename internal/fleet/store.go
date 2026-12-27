package fleet

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

const schemaVersion = 1

// Answer is what a good read of a node gave.
type Answer struct {
	CLIVersion  string              `json:"cli_version,omitempty"`
	Load        *Load               `json:"load,omitempty"`
	Disks       []Disk              `json:"disks,omitempty"`
	Groups      []probe.SystemGroup `json:"groups,omitempty"`
	UnknownJobs int                 `json:"unknown_jobs,omitempty"`
	Runner      *Runner             `json:"runner,omitempty"`
	ClockOff    int                 `json:"clock_off_s,omitempty"` // how far the clock of the node is ahead of this Mac
	Use         *Use                `json:"use,omitempty"`
	Allowed
}

// nodeFile is what the last run knew about a node. A time is RFC 3339, or empty for never.
type nodeFile struct {
	SchemaVersion int     `json:"schema_version"`
	ID            string  `json:"id"`
	State         State   `json:"state"`
	Reason        string  `json:"reason,omitempty"`
	ReadAt        string  `json:"read_at,omitempty"`
	AsOf          string  `json:"as_of,omitempty"`
	Alive         *bool   `json:"alive,omitempty"` // isolated hosts only
	Answer        *Answer `json:"answer,omitempty"`
	extraUse      bool    // the file had a use that the access of today does not give
}

// store is the folder with one file per node.
type store struct{ dir string }

func (s store) path(id string) (string, error) {
	if !config.ValidFleetID(id) {
		return "", fmt.Errorf("node id %q cannot be a file name", id)
	}
	return filepath.Join(s.dir, id+".json"), nil
}

// load returns what the last run knew. A missing or broken file, or an unknown schema, reason or time, gives an unread node.
func (s store) load(n Node) nodeFile {
	fresh := nodeFile{ID: n.ID, State: Unread}
	if n.Access == AccessLiveness {
		fresh.State = Isolated
	}
	path, err := s.path(n.ID)
	if err != nil || n.Access == AccessNone {
		return fresh
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return fresh
	}
	var f nodeFile
	if json.Unmarshal(b, &f) != nil || f.SchemaVersion != schemaVersion || f.ID != n.ID ||
		!reasons[f.Reason] || !isStamp(f.ReadAt) || !isStamp(f.AsOf) || !validRunner(f.Answer) ||
		(f.Answer != nil && f.Answer.UnknownJobs < 0) {
		return fresh
	}
	if n.Access == AccessLiveness {
		// Of an isolated host only its last word, the reason and the times count, never rows from before the rule.
		if f.State == Isolated {
			fresh.Reason, fresh.ReadAt, fresh.AsOf, fresh.Alive = f.Reason, f.ReadAt, f.AsOf, f.Alive
		}
		return fresh
	}
	if resume(f.State) == Unread {
		return fresh
	}
	f.Alive = nil
	if f.Answer != nil && f.Answer.Use != nil && (!Allow(n.Access, SeeUse) || !isStamp(f.Answer.Use.AsOf) || !f.Answer.Use.Value.honest()) {
		f.Answer.Use, f.extraUse = nil, !Allow(n.Access, SeeUse)
	}
	return f
}

// isStamp says whether a saved time is empty or has the form that save writes.
func isStamp(s string) bool {
	_, err := time.Parse(time.RFC3339, s)
	return s == "" || err == nil
}

func validRunner(a *Answer) bool {
	if a == nil || a.Runner == nil {
		return true
	}
	r := a.Runner
	return isStamp(r.LastContact) &&
		(knownRunnerStates[r.State] || r.State == "unknown") &&
		(knownDiskStates[r.Disk] || r.Disk == "unknown") &&
		(r.RunningJobs == nil || *r.RunningJobs >= 0)
}

// save replaces the file of a node in one step. No log path is kept: it names folders and people.
func (s store) save(f nodeFile) error {
	path, err := s.path(f.ID)
	if err != nil {
		return err
	}
	f.SchemaVersion = schemaVersion
	if f.Answer != nil {
		a := *f.Answer
		a.Groups = withoutLogs(a.Groups)
		f.Answer = &a
	}
	b, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("encoding node file: %w", err)
	}
	tmp, err := s.writeTemp(f.ID, b)
	if err != nil {
		return fmt.Errorf("writing node file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replacing node file: %w", err)
	}
	return nil
}

// writeTemp puts the bytes on disk under a random name next to the node files. os.CreateTemp gives mode 0600.
func (s store) writeTemp(id string, b []byte) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(s.dir, "."+id+".tmp-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// prune removes the files of nodes that left the config. It touches no other file.
func (s store) prune(nodes []Node) error {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("listing node files: %w", err)
	}
	keep := map[string]bool{}
	for _, n := range nodes {
		keep[n.ID] = true
	}
	var errs []error
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && !keep[id] && config.ValidFleetID(id) {
			errs = append(errs, os.Remove(filepath.Join(s.dir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

func withoutLogs(groups []probe.SystemGroup) []probe.SystemGroup {
	out := make([]probe.SystemGroup, len(groups))
	for i, g := range groups {
		out[i] = g
		out[i].Rows = make([]probe.JobRow, len(g.Rows))
		for j, r := range g.Rows {
			r.LogPath = ""
			out[i].Rows[j] = r
		}
	}
	return out
}
