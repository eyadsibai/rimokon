package microphone

import "syscall"

// endWithParent has the recorder go when Rimokon is killed: nothing else may leave the microphone on.
func endWithParent(a *syscall.SysProcAttr) { a.Pdeathsig = syscall.SIGKILL }
