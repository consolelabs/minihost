package storage

import (
	"syscall"
	"testing"
)

// watch tells if anybody opened something in one of the folders since it was last asked. The kernel says it.
func watch(t *testing.T, tops ...string) (opened func() bool) {
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK)
	must(t, err)
	t.Cleanup(func() { syscall.Close(fd) })
	for _, path := range below(t, tops) {
		_, err := syscall.InotifyAddWatch(fd, path, syscall.IN_OPEN)
		must(t, err)
	}
	return func() (is bool) {
		for {
			if n, _ := syscall.Read(fd, make([]byte, 1<<16)); n <= 0 {
				return is
			}
			is = true
		}
	}
}
