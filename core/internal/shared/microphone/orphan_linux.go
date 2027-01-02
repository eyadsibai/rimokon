package microphone

import "syscall"

// endsWithParent has the recorder go when Rimokon is killed: nothing else may leave the microphone on.
var endsWithParent = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
