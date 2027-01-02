package roku

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// slowRoku is a Roku that takes its time over one request, and what it was told to do.
type slowRoku struct {
	mu   sync.Mutex
	hold func(path string) // called before each answer
	did  []string
}

func (r *slowRoku) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	hold := r.hold
	if req.Method == http.MethodPost {
		r.did = append(r.did, strings.TrimPrefix(req.URL.Path, "/"))
	}
	r.mu.Unlock()
	if hold != nil {
		hold(req.URL.Path)
	}
	switch req.URL.Path {
	case "/query/device-info":
		io.WriteString(w, identifiedTVInfo("aa:bb:cc:dd:ee:ff"))
	case "/query/media-player":
		io.WriteString(w, `<player error="false" state="play"/>`)
	}
}

func (r *slowRoku) holds(f func(path string)) { r.mu.Lock(); defer r.mu.Unlock(); r.hold = f }

func (r *slowRoku) got() []string { r.mu.Lock(); defer r.mu.Unlock(); return slices.Clone(r.did) }

// openSlow is a session with a slowRoku, and a remote's presses of its keys. said is how often the person was told.
func openSlow(t *testing.T) (r *slowRoku, d *Driver, s *session, presses *keypress.Presses, said func() int) {
	t.Helper()
	r = &slowRoku{}
	d = testDriver(t, r.ServeHTTP, nil)
	opened, err := d.Connect(t.Context(), device.PairNever)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { opened.Close() })
	var mu sync.Mutex
	n := 0
	presses = keypress.New(func(string) { mu.Lock(); defer mu.Unlock(); n++ })
	t.Cleanup(presses.End)
	return r, d, opened.(*session), presses, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

// Each thing that a remote's key can do is dropped while the Roku takes too long over a question before it, and never
// comes: not even once the Roku answers.
func TestKeyOfASlowRokuIsDropped(t *testing.T) {
	for _, c := range []struct {
		name, slow string
		do         func(context.Context, *session) error
	}{
		{"key", "/query/device-info", func(ctx context.Context, s *session) error { return s.Key(ctx, "up") }},
		{"louder", "/query/device-info", func(ctx context.Context, s *session) error {
			return s.SetVolume(ctx, device.VolumeChange{Step: 1})
		}},
		{"mute", "/query/device-info", func(ctx context.Context, s *session) error { return s.Mute(ctx, true) }},
		{"unmute", "/query/device-info", func(ctx context.Context, s *session) error { return s.Mute(ctx, false) }},
		{"pause", "/query/media-player", func(ctx context.Context, s *session) error { return s.Media(ctx, "pause") }},
		{"pause, and then who it is", "/query/device-info", func(ctx context.Context, s *session) error { return s.Media(ctx, "pause") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, _, s, presses, said := openSlow(t)
			answers, asked := make(chan struct{}), make(chan struct{}, 1)
			answer := sync.OnceFunc(func() { close(answers) })
			t.Cleanup(answer) // also when the test fails: the Roku ends once it has answered
			r.holds(func(path string) {
				if path == c.slow {
					asked <- struct{}{}
					<-answers
				}
			})
			p := presses.At("key", time.Now())
			done := make(chan error, 1)
			go func() { done <- c.do(p.In(t.Context()), s); p.Done() }()
			select {
			case <-asked:
			case err := <-done:
				t.Fatalf("it ended with %v before the question", err)
			}
			for end := time.Now().Add(10 * time.Second); said() == 0; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("nobody was told")
				}
			}
			r.holds(nil)
			answer()
			if err := <-done; !errors.Is(err, keypress.ErrLate) {
				t.Errorf("it ended with %v", err)
			}
			if err := s.Key(t.Context(), "home"); err != nil {
				t.Fatal(err)
			}
			if got := r.got(); !slices.Equal(got, []string{"keypress/Home"}) || said() != 1 {
				t.Errorf("the Roku did %q, and that was said %d times", got, said())
			}
		})
	}
}

// A key that the Roku has isn't said to be dropped, however long the Roku's answer takes. What follows it goes after
// its time too: unmuting is a step up and one down, and a key that's held is let go.
func TestKeyThatWentIsntLate(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(context.Context, *Driver, *session) error
		want []string
	}{
		{"key", func(ctx context.Context, _ *Driver, s *session) error { return s.Key(ctx, "up") }, []string{"keypress/Up"}},
		{"unmute", func(ctx context.Context, _ *Driver, s *session) error { return s.Mute(ctx, false) },
			[]string{"keypress/VolumeUp", "keypress/VolumeDown"}},
		{"hold", func(ctx context.Context, d *Driver, _ *session) error { return d.HoldKey(ctx, "up", time.Millisecond) },
			[]string{"keydown/Up", "keyup/Up"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, d, s, presses, said := openSlow(t)
			made := time.Now()
			r.holds(func(path string) {
				if path == "/"+c.want[0] {
					time.Sleep(time.Until(made.Add(keypress.Wait + 200*time.Millisecond)))
				}
			})
			p := presses.At("key", made)
			defer p.Done()
			if err := c.do(p.In(t.Context()), d, s); err != nil {
				t.Error(err)
			}
			if got := r.got(); !slices.Equal(got, c.want) || said() != 0 || p.Late() {
				t.Errorf("the Roku did %q, and that it's late was said %d times", got, said())
			}
		})
	}
}

// A key that's held is let go, however slow the Roku has become by then: one that stays down goes on and on. It isn't
// asked first who it is, which one that hangs would never say.
func TestHeldKeyOfASlowRokuIsLetGo(t *testing.T) {
	for _, c := range holdEnds {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, d, _, _, _ := openSlow(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ends := make(chan struct{})
			t.Cleanup(func() { close(ends) })
			var down atomic.Bool
			r.holds(func(path string) {
				switch {
				case path == "/keydown/Up":
					down.Store(true)
					if c.stop {
						cancel()
					}
				case down.Load() && path == "/query/device-info":
					<-ends
				case path == "/keyup/Up":
					time.Sleep(1200 * time.Millisecond)
				}
			})
			if err := d.HoldKey(ctx, "up", c.hold); err != nil && !(c.stop && errors.Is(err, context.Canceled)) {
				t.Error(err)
			}
			if got := r.got(); !slices.Equal(got, []string{"keydown/Up", "keyup/Up"}) {
				t.Errorf("the Roku did %q", got)
			}
		})
	}
}

// holdEnds are the ways that a key which is held ends.
var holdEnds = []struct {
	name string
	hold time.Duration
	stop bool // with Ctrl-C
}{{"after its time", time.Millisecond, false}, {"Ctrl-C", 30 * time.Second, true}}

// A Roku that didn't say that it let go of the key may go on with it. The person is told what to do then, also after
// Ctrl-C.
func TestHeldKeyThatMayStayDownIsSaid(t *testing.T) {
	for _, c := range holdEnds {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, d, _, _, _ := openSlow(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r.holds(func(path string) {
				switch path {
				case "/keydown/Up":
					if c.stop {
						cancel()
					}
				case "/keyup/Up":
					panic(http.ErrAbortHandler) // it hangs up without an answer
				}
			})
			if err := d.HoldKey(ctx, "up", c.hold); !errors.Is(err, device.ErrStillHeld) {
				t.Errorf("it ended with %v", err)
			}
		})
	}
}

// A key that was dropped before the Roku had it isn't let go either.
func TestHoldThatIsLateDoesNothing(t *testing.T) {
	r, d, _, presses, _ := openSlow(t)
	p := presses.At("key", time.Now().Add(-keypress.Wait))
	defer p.Done()
	if err := d.HoldKey(p.In(t.Context()), "up", time.Millisecond); !errors.Is(err, keypress.ErrLate) {
		t.Errorf("it ended with %v", err)
	}
	if got := r.got(); len(got) != 0 {
		t.Errorf("the Roku did %q", got)
	}
}
