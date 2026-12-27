package probe

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// startOf is when a process began, in microseconds since 1970, and 0 when it is not there. It asks the system itself, as `ps` does, so no
// program starts for it. The answer is a kinfo_proc of <sys/sysctl.h>, and its first two numbers are p_starttime.
func startOf(pid int) int64 {
	const ctlKern, kernProc, kernProcPID = 1, 14, 1
	ask := [4]int32{ctlKern, kernProc, kernProcPID, int32(pid)}
	var answer [1024]byte // a kinfo_proc has 648
	size := uintptr(len(answer))
	_, _, errno := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&ask[0])), uintptr(len(ask)), uintptr(unsafe.Pointer(&answer[0])), uintptr(unsafe.Pointer(&size)), 0, 0)
	if errno != 0 || size < 648 { // no such process is an answer of 0 bytes
		return 0
	}
	return int64(binary.LittleEndian.Uint64(answer[:8]))*1e6 + int64(binary.LittleEndian.Uint32(answer[8:12]))
}
