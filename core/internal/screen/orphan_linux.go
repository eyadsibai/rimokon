package screen

import "syscall"

// endWithParent has the kernel end the program when this one dies. Linux sends the signal as the
// thread that started the program ends; Go's end only when a goroutine locked to one returns,
// which none does here.
func endWithParent(a *syscall.SysProcAttr) { a.Pdeathsig = syscall.SIGTERM }
