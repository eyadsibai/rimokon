package simkit

import (
	"errors"
	"syscall"
)

// Deafen has the system drop all that comes for c, a TCP connection, as a network that's gone does:
// no acknowledgement goes back either. A deaf listener's callers keep dialing.
// (testguard.OwnNetwork is where that's allowed.)
func Deafen(c any) error {
	return onSocket(c, func(fd int) error {
		return syscall.AttachLsf(fd, []syscall.SockFilter{{Code: syscall.BPF_RET | syscall.BPF_K}})
	})
}

// Hear is the network's return: what's sent again now arrives.
func Hear(c any) error {
	err := onSocket(c, syscall.DetachLsf)
	if errors.Is(err, syscall.ENOENT) { // it wasn't deaf
		return nil
	}
	return err
}

func onSocket(c any, f func(fd int) error) error {
	s, ok := c.(syscall.Conn)
	if !ok {
		return errors.New("not a socket")
	}
	raw, err := s.SyscallConn()
	if err != nil {
		return err
	}
	var ferr error
	if err := raw.Control(func(fd uintptr) { ferr = f(int(fd)) }); err != nil {
		return err
	}
	return ferr
}
