//go:build !linux

package microphone

import "syscall"

// endsWithParent is for Linux (orphan_linux.go), which has the recorders.
var endsWithParent *syscall.SysProcAttr
