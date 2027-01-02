// Package connect opens connections to TVs: a staggered second attempt when the first
// hangs, a retry only when one could help, and the difference between a TV that refused
// and one that didn't answer.
package connect

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
)

// TimeoutError means the device did not answer in time.
type TimeoutError struct{ Msg string }

func (e TimeoutError) Error() string { return e.Msg }

// RetryWorthIt allows another try after a timeout, reset or dropped handshake.
// A refused connection, missing route or unknown host ends the attempt.
func RetryWorthIt(err error) bool {
	var te TimeoutError
	if errors.As(err, &te) || errors.Is(err, context.DeadlineExceeded) || ws.IsTimeout(err) {
		return true
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return false
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			return errno == syscall.ECONNRESET || errno == syscall.ECONNABORTED || errno == syscall.ETIMEDOUT
		}
		return false
	}
	return true
}

// Refused says whether err is the other end refusing the connection (nothing listens on
// the port: a TV that is off, or another device), rather than not answering at all.
func Refused(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == syscall.ECONNREFUSED
}

// Info says how a staggered connect went: how many attempts ran, which one won (from 1),
// and how long it took.
type Info struct {
	Attempts, Won int
	Secs          float64
}

// Conn is what Staggered opens: anything that can be dropped at once.
type Conn interface{ Abort() }

// Staggered opens a connection with open(ctx), racing a second attempt when the first
// hasn't answered after stagger, without giving up on the first: a TV that now and then
// drops a handshake costs stagger instead of a full timeout. The first to open wins; the
// other is cancelled, or dropped if it opened too. A refused connection fails at once;
// with nothing open after deadline, a TimeoutError. Cancelling parent stops both attempts.
func Staggered[C Conn](parent context.Context, open func(ctx context.Context) (C, error), stagger, deadline time.Duration) (C, Info, error) {
	var zero C
	if err := parent.Err(); err != nil {
		return zero, Info{}, err
	}
	start := time.Now()
	ctx, cancel := context.WithDeadline(parent, start.Add(deadline))
	type result struct {
		i    int
		conn C
		err  error
	}
	results := make(chan result, 2)
	cancels := []context.CancelFunc{}
	doneCount := 0
	launch := func() {
		c, cn := context.WithCancel(ctx)
		cancels = append(cancels, cn)
		i := len(cancels)
		go func() {
			conn, err := open(c)
			results <- result{i, conn, err}
		}()
	}
	finish := func(winner int) {
		for i, cn := range cancels {
			if i+1 != winner {
				cn()
			}
		}
		pending := len(cancels) - doneCount
		go func() { // drop a loser that opened as well; never wait on it
			for ; pending > 0; pending-- {
				if r := <-results; r.err == nil {
					r.conn.Abort()
				}
			}
			cancel()
		}()
	}
	timedOut := func() error {
		if err := parent.Err(); err != nil {
			return err
		}
		return TimeoutError{fmt.Sprintf("no answer in %s s", pyG(deadline.Seconds()))}
	}
	launch()
	timer := time.NewTimer(stagger)
	defer timer.Stop()
	var lastErr error
	for {
		select {
		case r := <-results:
			doneCount++
			if parent.Err() != nil {
				if r.err == nil {
					r.conn.Abort()
				}
				finish(-1)
				return zero, Info{}, parent.Err()
			}
			if r.err == nil {
				finish(r.i)
				return r.conn, Info{len(cancels), r.i, time.Since(start).Seconds()}, nil
			}
			if !RetryWorthIt(r.err) {
				finish(-1)
				return zero, Info{}, r.err
			}
			lastErr = r.err
			if len(cancels) < 2 {
				launch()
				continue
			}
			if doneCount == len(cancels) {
				finish(-1)
				if ctx.Err() != nil {
					return zero, Info{}, timedOut()
				}
				return zero, Info{}, lastErr
			}
		case <-timer.C:
			if len(cancels) < 2 {
				launch()
			}
		case <-ctx.Done():
			finish(-1)
			return zero, Info{}, timedOut()
		}
	}
}

// pyG is format(f, "g").
func pyG(f float64) string { return strconv.FormatFloat(f, 'g', 6, 64) }

// Describe names the address and port that failed, with the system's error number.
func Describe(err error, host string, port int) string {
	var te TimeoutError
	if errors.As(err, &te) {
		return te.Msg
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			return fmt.Sprintf("[Errno %d] Connect call failed (%s, %d)", int(errno), py.Repr(host), port)
		}
	}
	if s, ok := py.OSError(err); ok {
		return s
	}
	var hs ws.HandshakeError
	if errors.As(err, &hs) {
		return hs.Error()
	}
	if s := err.Error(); s != "" {
		return s
	}
	return "Exception"
}
