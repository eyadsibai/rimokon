package simkit

import (
	"errors"
	"net"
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
func Hear(c any) error { return onSocket(c, syscall.DetachLsf) }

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

// Deafen deafens every connection there is, and who would take another. Hear ends that.
func (g *Gate) Deafen() error { return g.each(Deafen) }
func (g *Gate) Hear() error   { return g.each(Hear) }

func (g *Gate) each(f func(any) error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var errs []error
	on := func(c any) {
		if err := f(c); !errors.Is(err, net.ErrClosed) { // (one that ends just now)
			errs = append(errs, err)
		}
	}
	for _, l := range g.ls {
		on(l)
	}
	for c := range g.conns {
		on(c.Conn)
	}
	return errors.Join(errs...)
}
