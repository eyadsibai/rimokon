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

// What it said to one command isn't what it says to the next, and it has a second to say it.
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
	k.ID = func(ctx context.Context, _ string) (string, bool) {
		if end, ok := ctx.Deadline(); !ok || time.Until(end) > sayWait {
			t.Errorf("it's waited for until %v", end)
		}
		return "", false
	}
	k.asked = time.Time{}
	if h, err := k.Where(t.Context(), false); h != was || err != nil {
		t.Errorf("%q, %v", h, err)
	}
}
