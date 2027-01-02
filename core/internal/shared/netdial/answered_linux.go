package netdial

import (
	"syscall"
	"time"
	"unsafe"
)

// tcpUserTimeout is TCP_USER_TIMEOUT (tcp(7)), in milliseconds. (Not in package syscall.)
const tcpUserTimeout = 0x12

func answeredWithin(fd int, d time.Duration) error {
	return syscall.SetsockoptInt(fd, syscall.IPPROTO_TCP, tcpUserTimeout, int(d.Milliseconds()))
}

// tcpEstablished is TCP_ESTABLISHED (netinet/tcp.h).
const tcpEstablished = 1

// hungUp asks TCP_INFO (tcp(7)), whose first byte is the connection's state.
func hungUp(fd int) (bool, error) {
	info, err := syscall.GetsockoptInt(fd, syscall.IPPROTO_TCP, syscall.TCP_INFO)
	return byte(info) != tcpEstablished, err
}

// unanswered asks SIOCOUTQ (tcp(7)).
func unanswered(fd int) (int, error) {
	var n int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TIOCOUTQ, uintptr(unsafe.Pointer(&n))); e != 0 {
		return 0, e
	}
	return int(n), nil
}
