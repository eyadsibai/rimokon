package simkit

import (
	"fmt"
	"syscall"
	"time"
)

// Stop stops a process, or a whole group when pid is negative, and waits until it has stopped. SIGSTOP alone only asks for it:
// on a busy computer a process goes on for some milliseconds, and takes what comes to it meanwhile. SIGCONT lets it go on.
func Stop(pid int) error {
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		return err
	}
	for end := time.Now().Add(20 * time.Second); !stopped(pid); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			return fmt.Errorf("process %d goes on after SIGSTOP", pid)
		}
	}
	return nil
}
