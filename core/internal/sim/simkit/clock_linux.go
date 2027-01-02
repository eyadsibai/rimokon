package simkit

import (
	"syscall"
	"unsafe"
)

// Monotonic reads the system monotonic clock in seconds. Tests can compare
// timestamps from different processes on this machine.
func Monotonic() float64 {
	var ts syscall.Timespec
	syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1 /* CLOCK_MONOTONIC */, uintptr(unsafe.Pointer(&ts)), 0)
	return float64(ts.Nano()) / 1e9
}
