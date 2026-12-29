package storage

import (
	"os"
	"testing"
	"time"
)

// watch tells if anybody listed one of the folders since it was last asked. The disk notes it when the last time is older than the last change.
func watch(t *testing.T, tops ...string) (opened func() bool) {
	readQuietly(false) // a test of a clean-up turned it on
	all, old := below(t, tops), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	opened = func() (is bool) {
		for _, path := range all {
			fi, err := os.Lstat(path)
			must(t, err)
			s, _ := statOf(fi)
			is = is || s.read != old.Unix()
			must(t, os.Chtimes(path, old, old.AddDate(0, 1, 0)))
		}
		return is
	}
	opened()
	return opened
}
