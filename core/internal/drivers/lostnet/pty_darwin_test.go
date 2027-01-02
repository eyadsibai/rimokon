package lostnet

import (
	"bytes"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

func pty(t *testing.T) (master, tty *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	must(t, err)
	var name [128]byte
	for _, req := range []uintptr{syscall.TIOCPTYGRANT, syscall.TIOCPTYUNLK, syscall.TIOCPTYGNAME} {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), req, uintptr(unsafe.Pointer(&name[0]))); e != 0 {
			t.Fatal(e)
		}
	}
	path, _, _ := bytes.Cut(name[:], []byte{0})
	tty, err = os.OpenFile(string(path), os.O_RDWR|syscall.O_NOCTTY, 0)
	must(t, err)
	t.Cleanup(func() { master.Close(); tty.Close() })
	return master, tty
}
