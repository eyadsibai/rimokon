//go:build !linux

package screen

import "syscall"

// endWithParent is Linux's (orphan_linux.go), where the wireless screen is.
func endWithParent(*syscall.SysProcAttr) {}
