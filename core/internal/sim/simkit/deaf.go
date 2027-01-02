//go:build linux || darwin

package simkit

import (
	"errors"
	"net"
)

// Deafen deafens every connection there is, and another can still be made. Cut cuts the TV off: none can. Hear ends both.
func (g *Gate) Deafen() error { return g.each(Deafen, false) }
func (g *Gate) Cut() error    { return g.each(Deafen, true) }
func (g *Gate) Hear() error   { return g.each(Hear, true) }

func (g *Gate) each(f func(any) error, listeners bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var errs []error
	on := func(c any) {
		if err := f(c); !errors.Is(err, net.ErrClosed) { // (one that ends just now)
			errs = append(errs, err)
		}
	}
	if listeners {
		for _, l := range g.ls {
			on(l)
		}
	}
	for c := range g.conns {
		on(c.Conn)
	}
	return errors.Join(errs...)
}
