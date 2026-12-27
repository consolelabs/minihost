package home

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/things/found"
)

// fileStore keeps what was seen on the network. The names in it are private, so only
// this user can read it.
type fileStore string

func (p fileStore) Load() (seen map[string]found.Seen, err error) {
	b, err := os.ReadFile(string(p))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return seen, json.Unmarshal(b, &seen)
}

// maxSeen is far more than a home has. Each guest and each device with a new address adds a line, and no line ever left.
const maxSeen = 3000

// Save swaps the whole file, so a crash leaves the old one or the new one. Most reads find nothing new, and then it stays as it is.
func (p fileStore) Save(seen map[string]found.Seen) error {
	b, err := json.Marshal(p.newest(seen))
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(string(p)); err == nil && bytes.Equal(old, b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(string(p)), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(string(p)), "found-*.new") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when all went well
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), string(p))
}

// newest leaves out the machines that were not seen for longest when there are too many. The router stays, and so does each one that the
// person named or said something about, and the time when Mini Host began to look.
func (p fileStore) newest(seen map[string]found.Seen) map[string]found.Seen {
	over := len(seen) - maxSeen
	if over <= 0 {
		return seen
	}
	told, err := p.told()
	if err != nil {
		return seen // nobody can tell now which ones have a name
	}
	// A machine has several keys, and goes with all of them.
	type machine struct {
		keys []string
		last time.Time
	}
	all := map[string]*machine{}
	for k, v := range seen {
		id := v.ID
		if id == found.StartKey {
			id = k // a mark for one key, and no machine
		}
		if all[id] == nil {
			all[id] = &machine{}
		}
		m := all[id]
		m.keys = append(m.keys, k)
		for _, at := range []time.Time{v.First, v.Last} {
			if at.After(m.last) {
				m.last = at
			}
		}
	}
	delete(all, found.StartKey)
	delete(all, seen[found.GateKey].ID)
	maps.DeleteFunc(all, func(id string, m *machine) bool {
		return told[id] || told[strings.ToLower(id)] || slices.ContainsFunc(m.keys, func(k string) bool { return told["machine:"+k] })
	})
	seen = maps.Clone(seen)
	for _, id := range slices.SortedFunc(maps.Keys(all), func(a, b string) int {
		return cmp.Or(all[a].last.Compare(all[b].last), cmp.Compare(a, b))
	}) {
		if over <= 0 {
			break
		}
		for _, k := range all[id].keys {
			delete(seen, k)
			over--
		}
	}
	return seen
}

// told gives the IDs in told.json of the app: what the person named, or said that it is theirs or what it is.
func (p fileStore) told() (map[string]bool, error) {
	ids := map[string]bool{}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(string(p))), "minihost-app", "told.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return ids, nil
	} else if err != nil {
		return nil, err
	}
	var file struct {
		Content struct {
			Things map[string]struct{ IsMine *bool }
			Named  map[string]json.RawMessage
		}
	}
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, err
	}
	for id, word := range file.Content.Things {
		ids[id] = word.IsMine == nil || *word.IsMine
	}
	for address := range file.Content.Named {
		ids["machine:"+strings.ToLower(address)] = true
	}
	return ids, nil
}
