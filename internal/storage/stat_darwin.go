package storage

import (
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// more has when a file was last read, if it lies only in iCloud, which is a flag that macOS gives a folder there, and to open it would load it,
// and if a flag keeps everybody from changing or removing it.
func more(st *syscall.Stat_t) (read int64, isAway, isFixed bool) {
	const immutable, appendOnly, restricted, noUnlink = 0x20002, 0x40004, 0x80000, 0x100000
	return st.Atimespec.Sec, st.Flags&0x40000000 != 0, st.Flags&(immutable|appendOnly|restricted|noUnlink) != 0
}

// placeOf tells where an open folder is now. Empty: nobody knows.
func placeOf(f *os.File) string {
	b := make([]byte, 1024)
	if _, _, err := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETPATH, uintptr(unsafe.Pointer(&b[0]))); err != 0 {
		return ""
	}
	path, _, _ := strings.Cut(string(b), "\x00")
	return path
}

// readQuietly keeps the time of the last read as it is for all that this process and git read from now on. Else the check before a clean-up
// would itself count as use.
func readQuietly(isOn bool) {
	policy := struct{ scope, kind, value int32 }{0, 2, 0} // this process, IOPOL_TYPE_VFS_ATIME_UPDATES, as usual
	if isOn {
		policy.value = 1 // IOPOL_ATIME_UPDATES_OFF
	}
	_, _, _ = syscall.Syscall(syscall.SYS_IOPOLICYSYS, 2, uintptr(unsafe.Pointer(&policy)), 0)
}

// moveInto gives a folder a new name in the open folder `around`, in one step. It fails when anything has that name.
func moveInto(around *os.File, name, from string) error {
	const renameatx, here, exclusive = 488, -2, 0x4 // AT_FDCWD and RENAME_EXCL
	a, err := syscall.BytePtrFromString(from)
	if err != nil {
		return err
	}
	b, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	cwd := here
	if _, _, no := syscall.Syscall6(renameatx, uintptr(cwd), uintptr(unsafe.Pointer(a)), around.Fd(), uintptr(unsafe.Pointer(b)), exclusive, 0); no != 0 {
		return no
	}
	return nil
}
