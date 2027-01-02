package netdial

import (
	"syscall"
	"time"
)

// tcpRxtConnDropTime is TCP_RXT_CONNDROPTIME (netinet/tcp.h; not in tcp(4), nor in package syscall),
// in whole seconds. They count from the first time something is sent again (tcp_timer.c).
const tcpRxtConnDropTime = 0x80

func answeredWithin(fd int, d time.Duration) error {
	secs := (d + time.Second - 1) / time.Second // up: 0 would be no limit
	return syscall.SetsockoptInt(fd, syscall.IPPROTO_TCP, tcpRxtConnDropTime, int(secs))
}

const (
	tcpConnectionInfo = 0x106 // TCP_CONNECTION_INFO (netinet/tcp.h; not in package syscall)
	tcpsEstablished   = 4     // TCPS_ESTABLISHED (netinet/tcp_fsm.h)
)

// hungUp asks for the connection's state, which is the first byte of struct tcp_connection_info.
func hungUp(fd int) (bool, error) {
	info, err := syscall.GetsockoptInt(fd, syscall.IPPROTO_TCP, tcpConnectionInfo)
	return byte(info) != tcpsEstablished, err
}

// soNWrite is SO_NWRITE (sys/socket.h; not in package syscall): the bytes in the send buffer, where
// they stay until they're acknowledged.
const soNWrite = 0x1024

func unanswered(fd int) (int, error) {
	return syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, soNWrite)
}
