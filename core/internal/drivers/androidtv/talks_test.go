package androidtv

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// A press that comes late records nothing: by then the person may say something that isn't for the TV.
func TestALateKeyRecordsNothing(t *testing.T) {
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "1")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "arecord"), nil, 0o700); err != nil { // (for a Mac. It's never run)
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	_, d := aListener(t)
	s := open(t, d)
	defer s.Close()
	p := keypress.New(func(string) {})
	defer p.End()
	begun := 0
	input := &pipeInput{p: &pipe{s: s}, arrows: androidshell.NewArrows(), talks: talks{run: func(*talk) { begun++ }}}
	late := p.At("hold", time.Now().Add(-time.Minute))
	defer late.Done()
	if err := input.do(late.In(bg), "hold", voiceHold); !errors.Is(err, keypress.ErrLate) || begun != 0 {
		t.Errorf("a late press: %v, and it began %d times", err, begun)
	}
	if err := input.do(bg, "hold", voiceHold); err != nil || begun != 1 {
		t.Errorf("one in time: %v, and it began %d times", err, begun)
	}
}

// A remote that closes leaves the TV time for the last words. A TV that's gone needs none.
func TestTalksCloseAtOnceWithoutTheTV(t *testing.T) {
	gone := device.Errorf(device.ErrUnreachable, "the connection to the TV closed")
	for _, c := range []struct {
		why    error
		atOnce bool
	}{{nil, false}, {device.Errorf(device.ErrRefused, "the TV refused"), false}, {gone, true}} {
		stopped := make(chan bool, 1)
		key := &talk{done: make(chan struct{})}
		on := talks{stop: func() { stopped <- true }, now: key}
		on.close(c.why)
		select {
		case <-key.done:
		default:
			t.Errorf("closed with %v, its key is still down", c.why)
		}
		if atOnce := len(stopped) == 1; atOnce != c.atOnce {
			t.Errorf("closed with %v, talking stopped at once: %t, want %t", c.why, atOnce, c.atOnce)
		}
	}
}

// What went wrong with talking is said as the terminal's remote ends. That the TV is gone is its own error already.
func TestTheEndSaysOnceThatTheTVIsGone(t *testing.T) {
	gone := device.Errorf(device.ErrUnreachable, "the connection to the TV closed")
	for _, c := range []struct {
		why  error
		want string
	}{{nil, "the connection to the TV closed\n"}, {gone, ""}} {
		news := make(chan talkNews, 1)
		news <- talkNews{of: &talk{}, err: gone}
		var out text
		v := voiceKey{out: &out, talks: talks{stop: func() {}, news: news, on: 1}}
		v.end(bg, c.why)
		if got := out.String(); got != c.want {
			t.Errorf("ended with %v, it says %q, want %q", c.why, got, c.want)
		}
	}
}
