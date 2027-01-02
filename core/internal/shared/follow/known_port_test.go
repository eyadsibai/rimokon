package follow

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// without has l's den be of a kind that has no port of its own, as a DLNA TV: it's there once it has said its id.
func (l *lan) without(t *testing.T, name string) *Known {
	k := l.known(t, name)
	says := k.ID
	k.Kind, k.Port = "dlna", 0
	k.ID = func(ctx context.Context, host string) (string, bool) {
		id, said := says(ctx, host)
		_, there := l.devices[host]
		return id, said && there
	}
	return k
}

// It's asked its id once by each command, where another has its port tried first.
func TestKnownWithoutAPort(t *testing.T) {
	for name, tc := range map[string]struct {
		now    map[string]at
		status bool
		host   string
		err    error
		asked  []string
	}{
		"there":                          {now: map[string]at{was: {itsMAC, its}}, host: was, asked: []string{was}},
		"there, by another network card": {now: map[string]at{was: {otherMAC, its}}, host: was, asked: []string{was}},
		"off":                            {host: was, asked: []string{was}},
		"off, for status":                {status: true, host: was, asked: []string{was}},
		"another there":                  {now: map[string]at{was: {otherMAC, others}}, err: ErrAnother, asked: []string{was}},
		"another there, for status":      {now: map[string]at{was: {otherMAC, others}}, status: true, err: ErrAnother, asked: []string{was}},
		"something else there":           {now: map[string]at{was: {otherMAC, "silent"}}, host: was, asked: []string{was}},
		"moved":                          {now: map[string]at{is: {itsMAC, its}}, host: is, asked: []string{was, is}},
		"moved, another there":           {now: map[string]at{was: {otherMAC, others}, is: {itsMAC, its}}, host: is, asked: []string{was, is}},
		"found among others": {now: map[string]at{"192.0.2.13": {otherMAC, others}, "192.0.2.14": {"", its}, is: {itsMAC, its}},
			host: is, asked: []string{was, "192.0.2.14", is}},
	} {
		t.Run(name, func(t *testing.T) {
			sandbox(t)
			l := &lan{devices: map[string]at{was: {itsMAC, its}}}
			if h, err := l.without(t, "den").Where(t.Context(), true); h != was || err != nil || len(l.asked) != 1 {
				t.Fatalf("the first time: %q, %v, asked %q", h, err, l.asked)
			}
			if MACOf("dlna", "den", was) != itsMAC {
				t.Fatal("it isn't known")
			}
			l.devices, l.asked = tc.now, nil
			h, err := l.without(t, "den").Where(t.Context(), !tc.status)
			if !errors.Is(err, tc.err) || err == nil && h != tc.host || !slices.Equal(l.asked, tc.asked) {
				t.Errorf("%q, %v, asked %q", h, err, l.asked)
			}
		})
	}
}

// What it said to one command isn't what it says to the next.
func TestKnownWithoutAPortAsksAnew(t *testing.T) {
	sandbox(t)
	l := &lan{devices: map[string]at{was: {itsMAC, its}}}
	k := l.without(t, "den")
	for range 2 {
		k.asked = time.Time{}
		if h, err := k.Where(t.Context(), true); h != was || err != nil {
			t.Fatalf("%q, %v", h, err)
		}
	}
	l.devices[was] = at{itsMAC, others}
	if same, told := k.Is(t.Context(), was); same || !told {
		t.Errorf("after another took its place: the same %v, told %v", same, told)
	}
}

// One that says nothing in a second counts as off. But what the neighbour table has there, when that isn't known to be
// the device, is waited for: it may only be slow, and would get the command.
func TestKnownWithoutAPortWaitsForASlowOne(t *testing.T) {
	old := sayWait
	t.Cleanup(func() { sayWait = old })
	sayWait = time.Millisecond
	for name, tc := range map[string]struct {
		there  at
		fresh  bool // it isn't known yet
		waits  bool
		err    error
		looked int
	}{
		"another":                         {there: at{otherMAC, others}, waits: true, err: ErrAnother, looked: 1},
		"it, by another network card":     {there: at{otherMAC, its}, waits: true},
		"it, by its own":                  {there: at{itsMAC, its}, looked: 1},
		"nothing in the table":            {there: at{"", others}, looked: 1},
		"not known yet":                   {there: at{itsMAC, its}, fresh: true, waits: true},
		"not known, nothing in the table": {there: at{"", its}, fresh: true},
	} {
		t.Run(name, func(t *testing.T) {
			sandbox(t)
			l := &lan{devices: map[string]at{was: {itsMAC, its}}}
			if !tc.fresh {
				l.without(t, "den").Where(t.Context(), true)
			}
			l.devices[was] = tc.there
			k := l.without(t, "den")
			slow := make(chan struct{})
			macOf = func(host string) string { // asked once the second is over
				if tc.waits {
					select {
					case <-slow:
					default:
						close(slow)
					}
				}
				return l.devices[host].mac
			}
			k.ID = func(ctx context.Context, host string) (string, bool) {
				select {
				case <-slow:
					return l.devices[host].id, true
				case <-ctx.Done():
					return "", false
				case <-time.After(slowWait / 2):
					t.Error("it's still waited for")
					return "", false
				}
			}
			if h, err := k.Where(t.Context(), true); !errors.Is(err, tc.err) || err == nil && h != was || l.looked != tc.looked {
				t.Errorf("%q, %v, looked %d times", h, err, l.looked)
			}
			if learnt := MACOf("dlna", "den", was) != ""; learnt != (!tc.fresh || tc.waits) {
				t.Errorf("known: %v", learnt)
			}
		})
	}
}
