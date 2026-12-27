package storage

import "syscall"

// more has when a file was last read, and if it lies only in iCloud: macOS gives a folder there a flag, and to open it would load it.
func more(st *syscall.Stat_t) (read int64, isAway bool) {
	return st.Atimespec.Sec, st.Flags&0x40000000 != 0
}
