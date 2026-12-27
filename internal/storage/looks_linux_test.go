package storage

import (
	"io/fs"
	"path/filepath"
	"syscall"
	"testing"
)

// The kernel tells of each file and folder that anybody opens below Documents.
func TestNothingInAGuardedFolderIsOpened(t *testing.T) {
	m, _ := newRepo(t)
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK)
	must(t, err)
	defer syscall.Close(fd)
	must(t, filepath.WalkDir(m.Home+"/Documents", func(path string, e fs.DirEntry, err error) error {
		if err == nil && e.IsDir() {
			_, err = syscall.InotifyAddWatch(fd, path, syscall.IN_OPEN)
		}
		return err
	}))
	opened := func() bool {
		n, _ := syscall.Read(fd, make([]byte, 1<<16))
		return n > 0
	}
	for opened() { // what the walk above did itself
	}
	r := m.measure()
	if r.group("work/again").Copies != 1 || len(r.NotMeasured) != 1 || opened() {
		t.Errorf("something below Documents was opened: %+v", r)
	}
	m.FullAccess, m.now = true, m.now.AddDate(0, 0, 1)
	if m.measure(); !opened() {
		t.Error("this test sees nothing")
	}
}
