package route

import (
	"context"
	"time"
)

// farther is how much longer something may take over a remote route than at home: time for a packet that got lost
// to be sent again, which the system does after a second and then after two more, or for an idle tunnel to open.
const farther = 3 * time.Second

// Wait is how long to wait for host when d is enough at home: for a connection to it, or for its answer.
func Wait(host string, d time.Duration) time.Duration {
	if d > 0 && Remote(host) {
		return d + farther
	}
	return d
}

// WithTimeout is context.WithTimeout for something that's asked of host, with Wait's limit.
func WithTimeout(ctx context.Context, host string, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, Wait(host, d))
}
