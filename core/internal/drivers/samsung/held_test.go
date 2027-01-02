package samsung

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// A key that's held down comes more often than the TV takes keys: what lags is left out, and nothing else.
func TestAHeldKeyDoesntGoOn(t *testing.T) {
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "60")
	for _, c := range []struct {
		name          string
		every, before time.Duration // between the presses, and the first before the connection
		keys          []device.Key
		all           bool
	}{
		{"held", 30 * time.Millisecond, 0, slices.Repeat([]device.Key{"RIGHT"}, 20), false},
		{"pressed no quicker than the TV takes them", keyGap, 0, slices.Repeat([]device.Key{"RIGHT"}, 4), true},
		{"different keys", 30 * time.Millisecond, 0, []device.Key{"RIGHT", "UP", "RIGHT", "UP"}, true},
		{"while it connected", 30 * time.Millisecond, time.Hour, slices.Repeat([]device.Key{"RIGHT"}, 4), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tv := newFakeTV(t)
			s := &session{d: tv.driver(), mode: device.PairIfNeeded}
			defer s.Close()
			p := keypress.New(func(what string) { t.Errorf("it was said of %s", what) })
			if err := s.Key(p.In(t.Context()), "HOME"); err != nil {
				t.Fatal(err)
			}
			// the connection has been open for a while, and each key waited for a second at least
			s.opened = time.Now().Add(-time.Hour)
			first := time.Now().Add(-time.Duration(len(c.keys))*c.every - time.Second)
			if c.before > 0 {
				s.opened = time.Now()
			}
			sent := 0
			for i, k := range c.keys {
				press := p.At("key", first.Add(time.Duration(i)*c.every))
				switch err := s.Key(press.In(t.Context()), k); {
				case err == nil:
					sent++
				case !errors.Is(err, keypress.ErrLate):
					t.Fatal(err)
				}
				press.Done()
			}
			// 20 in 600 ms: every seventh is 200 ms after the last that went
			if want := len(c.keys); c.all && sent != want || !c.all && sent != 3 {
				t.Errorf("%d of %d keys went", sent, want)
			}
		})
	}
}

// The TV hung up, and the connection's reader knows it a moment before anybody else does: a key pressed just then goes
// over a new connection. It was written to the old one before, and nobody was told that it was lost.
func TestAKeyAsTheTVHangsUp(t *testing.T) {
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "60")
	tv := newFakeTV(t)
	s := &session{d: tv.driver(), mode: device.PairIfNeeded}
	defer s.Close()
	p := keypress.New(func(what string) { t.Errorf("it was said of %s", what) })
	var first *channel
	for _, k := range []device.Key{"HOME", "UP"} {
		press := p.At(string(k), time.Now())
		if err := s.Key(press.In(t.Context()), k); err != nil {
			t.Fatal(err)
		}
		press.Done()
		if s.ch == first {
			t.Errorf("%s went over the connection that had ended", k)
		}
		first = s.ch
		first.link.End()
	}
	s.Close()
	tv.mu.Lock()
	defer tv.mu.Unlock()
	if !slices.Equal(tv.keys, []string{"KEY_HOME", "KEY_UP"}) {
		t.Errorf("the TV got %q", tv.keys)
	}
}
