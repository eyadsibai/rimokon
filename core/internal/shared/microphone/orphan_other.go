//go:build !linux

package microphone

import "syscall"

// endWithParent is for Linux (orphan_linux.go), which has the recorders.
func endWithParent(*syscall.SysProcAttr) {}
