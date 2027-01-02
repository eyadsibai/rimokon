package textfmt

import (
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"syscall"
)

// OSError includes the error number and message for system errors and failed lookups.
// A deadline says "timed out". When ok is false, show the original error.
func OSError(err error) (text string, ok bool) {
	// A failed lookup or an errno can report a timeout too. Name the specific error first.
	var dns *net.DNSError
	if errors.As(err, &dns) {
		if runtime.GOOS == "darwin" {
			return "[Errno 8] nodename nor servname provided, or not known", true
		}
		if dns.IsNotFound {
			return "[Errno -2] Name or service not known", true
		}
		return "[Errno -3] Temporary failure in name resolution", true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return fmt.Sprintf("[Errno %d] %s", int(errno), Strerror(errno)), true
	}
	// Only a missed deadline gets the generic timeout message.
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, os.ErrDeadlineExceeded) {
		return "timed out", true
	}
	return "", false
}

// Strerror restores the capital at the start of a system error because Go lowercases it.
func Strerror(errno syscall.Errno) string {
	s := errno.Error()
	if s == "" || strings.HasPrefix(s, "errno ") {
		return "Unknown error " + fmt.Sprint(int(errno))
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
