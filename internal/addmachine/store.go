package addmachine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/consolelabs/minihost/internal/config"
)

// saved is one machine of the list with its last answer, one file each. A time is RFC 3339, or empty for never.
type saved struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	address
	Kind   string  `json:"kind"`
	State  string  `json:"state"`
	Reason string  `json:"reason,omitempty"`
	ReadAt string  `json:"read_at,omitempty"`
	AsOf   string  `json:"as_of,omitempty"`
	Answer *Answer `json:"answer,omitempty"`
}

// load gives a machine of the list, or nil. A file that cannot be used counts as none.
func (e *Env) load(id string) *saved {
	if !config.ValidFleetID(id) {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(e.dir(), id+".json"))
	var m saved
	if err != nil || json.Unmarshal(b, &m) != nil || m.SchemaVersion != schemaVersion || m.ID != id || Script(m.Kind) == "" {
		return nil
	}
	if a, err := parseTarget(m.address.String()); err != nil || a != m.address { // it goes to ssh, so it is read as strictly as a typed one
		return nil
	}
	return &m
}

// all gives the machines of the list, by id. errs names the files that cannot be used.
func (e *Env) all() (list []*saved, errs []string) {
	files, err := os.ReadDir(e.dir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, []string{"the list of machines cannot be read"}
	}
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok {
			continue
		}
		if m := e.load(id); m != nil {
			list = append(list, m)
		} else {
			errs = append(errs, "the file "+f.Name()+" in ~/.local/state/minihost/added cannot be used")
		}
	}
	return list, errs
}

// at finds the machine of the list with this host and port.
func (e *Env) at(a address) *saved {
	list, _ := e.all()
	i := slices.IndexFunc(list, func(m *saved) bool { return strings.EqualFold(m.Host, a.Host) && m.Port == a.Port })
	if i < 0 {
		return nil
	}
	return list[i]
}

// locked runs change while no other Mini Host changes the list. It is short: nobody connects in it.
func (e *Env) locked(change func() error) error {
	if err := os.MkdirAll(e.dir(), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(e.dir(), ".lock"), os.O_CREATE|os.O_RDWR|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return change()
}

// save writes the machine in one step.
func (e *Env) save(m *saved) error {
	m.SchemaVersion = schemaVersion
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(e.dir(), "."+m.ID+"-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(e.dir(), m.ID+".json"))
}

// saveAnswer keeps what a read found, but only for a machine that is still in the list: it can be forgotten while it is read.
func (e *Env) saveAnswer(m *saved) error {
	if e.load(m.ID) == nil {
		return nil
	}
	return e.locked(func() error {
		now := e.load(m.ID)
		if now == nil || now.address != m.address {
			return nil
		}
		m.Name = now.Name
		return e.save(m)
	})
}

// hasKey says if our half of the key is there, as a plain file.
func (e *Env) hasKey(id string) bool {
	st, err := os.Lstat(e.keyPath(id))
	return err == nil && st.Mode().IsRegular()
}

// deleteKey removes both halves of our key from this Mac.
func (e *Env) deleteKey(id string) error {
	return remove(e.keyPath(id), e.keyPath(id)+".pub")
}

func remove(paths ...string) (err error) {
	for _, p := range paths {
		if e := os.Remove(p); !errors.Is(e, fs.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}
	return err
}
