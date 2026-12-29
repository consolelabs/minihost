//go:build !darwin

package storage

import (
	"fmt"
	"os"
	"syscall"
)

// Only the tests run here.
func more(st *syscall.Stat_t) (read int64, isAway, isFixed bool) {
	return int64(st.Atim.Sec), false, false
}

func readQuietly(bool) {}

func placeOf(f *os.File) string {
	path, _ := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
	return path
}

func moveInto(around *os.File, name, from string) error {
	to := fmt.Sprintf("/proc/self/fd/%d/%s", around.Fd(), name)
	if isThere(to) {
		return os.ErrExist
	}
	return os.Rename(from, to)
}
