//go:build go1.25

package caster

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// A message lasts as long as it was to, whatever the TV says or doesn't, unless the TV surely has it no more.
func TestHowLongAMessageStays(t *testing.T) {
	const lasts = 9500 * time.Millisecond
	slow := func(ctx context.Context) (bool, error) { <-ctx.Done(); return false, errScreenUncertain }
	for name, c := range map[string]struct {
		owns  func(ctx context.Context) (bool, error)
		stops time.Duration // when somebody ends it here, 0 for never
		want  time.Duration
		says  string
		err   error
	}{
		"on all the time":    {owns: func(context.Context) (bool, error) { return true, nil }, want: lasts},
		"no answer":          {owns: func(context.Context) (bool, error) { return false, errScreenUncertain }, want: lasts},
		"no answer for long": {owns: slow, want: lasts},
		"replaced": {owns: func(context.Context) (bool, error) { return false, nil }, want: 2 * time.Second,
			says: "Another video or app has taken the message's place on the TV.\n"},
		"ended at the TV": {owns: func(context.Context) (bool, error) { return false, errScreenFinished }, want: 2 * time.Second,
			says: "The message was ended at the TV.\n"},
		"ended here":                  {owns: func(context.Context) (bool, error) { return true, nil }, stops: 5 * time.Second, want: 5 * time.Second, err: context.Canceled},
		"ended here before an answer": {owns: slow, stops: 5 * time.Second, want: 5 * time.Second, err: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if c.stops > 0 {
					time.AfterFunc(c.stops, cancel)
				}
				var out bytes.Buffer
				began := time.Now()
				err := messageStays(ctx, screenCheckReceiver{owns: c.owns}, lasts, &out)
				if took := time.Since(began); took != c.want || !errors.Is(err, c.err) || out.String() != c.says {
					t.Errorf("after %s: %v, %q; not after %s: %v, %q", took, err, out.String(), c.want, c.err, c.says)
				}
			})
		})
	}
}
