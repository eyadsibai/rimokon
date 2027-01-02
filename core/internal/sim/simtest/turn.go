//go:build linux || darwin

package simtest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

// OneAddress is whether there's only 127.0.0.1 for a TV's fixed ports: elsewhere than on Linux, and
// there with RIMOKON_TEST_ONE_LOOPBACK=1, which tries it (as contract.OneLoopback). A simulator has to
// be told then: by itself it takes an address of its own on Linux.
func OneAddress() bool {
	return runtime.GOOS != "linux" || os.Getenv("RIMOKON_TEST_ONE_LOOPBACK") == "1"
}

// Turn lets a test that starts simulators run beside others. On Linux each simulator has an
// address of its own. With OneAddress such tests take turns: this one's, other packages' and
// the contract suites' (contract.Loopback, which has the same lock).
func Turn(t *testing.T) {
	if !OneAddress() {
		t.Parallel()
	}
	Alone(t)
}

// Alone is Turn for a test that can't run beside this package's others.
func Alone(t *testing.T) {
	t.Helper()
	if !OneAddress() {
		return
	}
	lock := turns(t)
	var err error = syscall.EINTR
	for err == syscall.EINTR { // a signal to this process ends the wait
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// turns is the file on which they take turns, open until t ends.
func turns(t *testing.T) *os.File {
	t.Helper()
	lock, err := os.OpenFile(filepath.Join(os.TempDir(), fmt.Sprintf("rimokon-contract-%d.lock", os.Getuid())), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() })
	return lock
}
