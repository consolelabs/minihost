//go:build !darwin

package storage

import "syscall"

// Only the tests run here.
func more(st *syscall.Stat_t) (read int64, isAway, isFixed bool) {
	return int64(st.Atim.Sec), false, false
}

func readQuietly(bool) {}
