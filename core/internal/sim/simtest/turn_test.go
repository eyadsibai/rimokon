//go:build linux || darwin

package simtest

import (
	"errors"
	"syscall"
	"testing"
)

// A test has the one address to itself until it ends.
func TestAlone(t *testing.T) {
	t.Setenv("RIMOKON_TEST_ONE_LOOPBACK", "1")
	t.Run("one test", func(t *testing.T) {
		Alone(t)
		if err := syscall.Flock(int(turns(t).Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
			t.Errorf("another test has it at the same time: %v", err)
		}
	})
	Alone(t) // this would wait forever if that one still had it
}
