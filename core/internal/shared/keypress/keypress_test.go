package keypress

import (
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) {
	os.Unsetenv("RIMOKON_TEST_KEY_WAIT")
	testguard.Main(m)
}

// told is what the person was told of the presses.
type told struct {
	mu   sync.Mutex
	said []string
}

func (s *told) say(what string) { s.mu.Lock(); defer s.mu.Unlock(); s.said = append(s.said, what) }

func (s *told) all() string { s.mu.Lock(); defer s.mu.Unlock(); return strings.Join(s.said, " ") }

func (s *told) wait(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); s.all() != want; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("said %q, want %q", s.all(), want)
		}
	}
}

var bg = context.Background()

func ago(d time.Duration) time.Time { return time.Now().Add(-d) }

// A press goes out while it's fresh; an old one never does. What has no press is never late.
func TestGo(t *testing.T) {
	var s told
	p := New(s.say)
	fresh := p.At("key", time.Now())
	if err := Go(fresh.In(bg)); err != nil || fresh.Late() {
		t.Error("a fresh key: ", err)
	}
	old := p.At("click", ago(Wait))
	if err := Go(old.In(bg)); !errors.Is(err, ErrLate) || !old.Late() {
		t.Error("an old one: ", err)
	}
	s.wait(t, "click")
	var none *Press
	if err := Go(none.In(bg)); err != nil || none.Late() {
		t.Error("no press: ", err)
	}
	none.Done()
}

// A press whose first key the TV has done goes on, though that took long: its next key has a second from then, and what
// comes after it three from when it was pressed.
func TestUnderway(t *testing.T) {
	p := New(func(string) {})
	for _, c := range []struct {
		age, since time.Duration // of the press, and since the TV did its first key
		late       bool
	}{{OpenWait, 0, false}, {OpenWait - Wait/2, Wait, false}, {OpenWait, Wait, true}} {
		k := p.At("key", time.Now())
		ctx := k.In(bg)
		if err := Go(ctx); err != nil {
			t.Fatalf("%+v: its first key: %v", c, err)
		}
		Underway(ctx)
		p.mu.Lock()
		k.made, k.underway = ago(c.age), ago(c.since)
		p.mu.Unlock()
		if err := Go(ctx); (err != nil) != c.late {
			t.Errorf("%+v: %v", c, err)
		}
		k.Done()
	}
	Underway(bg) // (a single command's key is never late)
}

// What follows a press goes even when the press itself would be too late by now.
func TestFollows(t *testing.T) {
	p := New(func(string) {})
	old := p.At("key", ago(Wait))
	ctx, cancel := Until(Follows(old.In(bg)))
	defer cancel()
	if err := Go(ctx); err != nil || ctx.Err() != nil || IsPress(ctx) || !IsRemote(ctx) {
		t.Error("what follows a press: ", err, ctx.Err())
	}
	if err := Go(old.In(bg)); !errors.Is(err, ErrLate) {
		t.Error("the press: ", err)
	}
}

// A program that has a key and hangs is stopped once the key's time is over, and the key is dropped as one that's
// late is. It's stopped as soon as the remote is closed, and then has what's left of that time.
func TestGive(t *testing.T) {
	var s told
	p := New(s.say)
	done := func(context.Context) error { return nil }
	hangs := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	refuses := errors.New("refused")
	never := func(context.Context) { t.Error("stopped, and it didn't hang") }

	if err := Give(bg, func(ctx context.Context) error {
		if _, limited := ctx.Deadline(); limited {
			t.Error("a single command's key has a limit")
		}
		return refuses
	}, never); err != refuses {
		t.Error("a single command's: ", err)
	}
	if err := Give(p.At("key", time.Now()).In(bg), done, never); err != nil {
		t.Error("a key that's done: ", err)
	}
	if err := Give(p.At("key", time.Now()).In(bg), func(context.Context) error { return refuses }, never); err != refuses {
		t.Error("a key that's refused: ", err)
	}
	if err := Give(p.At("old", ago(Wait)).In(bg), func(context.Context) error { t.Error("given, and it's late"); return nil }, never); err != ErrLate {
		t.Error("a late one: ", err)
	}
	s.wait(t, "old")

	p = New(s.say)
	p.wait = 100 * time.Millisecond
	stuck, stopped := p.At("stuck", time.Now().Add(time.Minute)), 0 // not late before it's given, on a slow computer
	err := Give(stuck.In(bg), hangs, func(ctx context.Context) {
		stopped++
		if ctx.Err() == nil {
			t.Error("it has still time to do it")
		}
	})
	if err != ErrLate || !stuck.Late() || stopped != 1 {
		t.Errorf("a key it hangs at: %v, late %v, stopped %d times", err, stuck.Late(), stopped)
	}
	if err := Go(p.At("behind", ago(Wait)).In(bg)); err != ErrLate { // which isn't said again
		t.Error("the one behind it: ", err)
	}
	s.wait(t, "old stuck")

	p = New(s.say)
	p.wait = time.Hour
	ctx, cancel := context.WithCancelCause(bg)
	err = Give(p.At("closed", time.Now()).In(ctx), func(ctx context.Context) error { cancel(refuses); return hangs(ctx) }, func(ctx context.Context) {
		stopped++
		if end, limited := ctx.Deadline(); !limited || ctx.Err() != nil || time.Until(end) > time.Hour {
			t.Errorf("it has until %v to end (%v)", end, ctx.Err())
		}
	})
	if err != refuses || stopped != 2 || s.all() != "old stuck" {
		t.Errorf("the remote is closed: %v, stopped %d times, said %q", err, stopped, s.all())
	}
}

// The person is told as soon as a press is too late, though nothing asks about it; not of one that
// went, or was done with some other way.
func TestSaidAtOnce(t *testing.T) {
	var s told
	p := New(s.say)
	p.wait = 200 * time.Millisecond
	gone, refused := p.At("gone", time.Now()), p.At("refused", time.Now())
	if err := Go(gone.In(bg)); err != nil {
		t.Skip("this computer is too slow just now")
	}
	refused.Done()
	stuck := p.At("stuck", time.Now())
	s.wait(t, "stuck")
	if err := Go(stuck.In(bg)); !errors.Is(err, ErrLate) {
		t.Error("said to be dropped, and it goes out: ", err)
	}
	if gone.Late() || refused.Late() {
		t.Error("late, though it was handled")
	}
}

// It's said once for a burst: again once a key went through, or after a while.
func TestSaidOnceForABurst(t *testing.T) {
	var s told
	p := New(s.say)
	drop := func(what string, made time.Time) { Go(p.At(what, made).In(bg)) }
	for range 5 {
		drop("a", ago(Wait))
	}
	s.wait(t, "a")
	drop("b", ago(Wait)) // pressed before it was said, too
	Go(p.At("c", time.Now()).In(bg))
	drop("d", ago(Wait)) // one went, but this is still from before
	p.mu.Lock()
	p.said = ago(2 * Wait)
	p.mu.Unlock()
	drop("e", ago(Wait)) // from after it, and one went between
	s.wait(t, "a e")
	p.mu.Lock()
	p.said = ago(2 * Wait)
	p.mu.Unlock()
	drop("f", ago(Wait)) // none did, and it's still on screen
	p.mu.Lock()
	p.said = ago(again)
	p.mu.Unlock()
	drop("g", ago(Wait))
	s.wait(t, "a e g")
	p.End()
	p.mu.Lock()
	p.said = time.Time{}
	p.mu.Unlock()
	drop("h", ago(Wait))
	if s.all() != "a e g" {
		t.Errorf("said %q", s.all())
	}
}

// A press made before its connection was open may be older, but not by much; one made after it may not.
func TestOpening(t *testing.T) {
	p := New(func(string) {})
	opened := Opening(p.In(bg))
	during, tooOld := p.At("key", ago(OpenWait-Wait)), p.At("key", ago(OpenWait))
	if err := Go(tooOld.In(bg)); !errors.Is(err, ErrLate) {
		t.Error("older than an opening may take: ", err)
	}
	opened()
	if err := Go(during.In(bg)); err != nil {
		t.Error("pressed before it was open: ", err)
	}
	p.mu.Lock()
	p.opened = ago(2 * Wait)
	p.mu.Unlock()
	if err := Go(p.At("key", ago(Wait)).In(bg)); !errors.Is(err, ErrLate) {
		t.Error("pressed since: ", err)
	}
	Opening(bg)() // no remote: nothing to note
}

// A TV that hung on a key is connected to again. The presses that were waiting behind that key get no longer for it:
// it's the TV that doesn't answer, and they would all land seconds late. One made since then waits for the connection.
func TestOpenedAgainAfterAHang(t *testing.T) {
	p := New(func(string) {})
	var behind *Press
	if err := Give(p.At("first", time.Now()).In(bg), func(ctx context.Context) error {
		time.Sleep(Wait / 2)
		behind = p.At("second", time.Now())
		<-ctx.Done()
		return ctx.Err()
	}, func(context.Context) {}); !errors.Is(err, ErrLate) {
		t.Fatal("the one that the TV hung on: ", err)
	}
	opened, since := Opening(p.In(bg)), p.At("third", time.Now())
	select {
	case <-behind.gone:
	case <-time.After(OpenWait - Wait):
		t.Error("the press behind the one that hung waits on, for the connection that is opened again")
	}
	opened()
	if err := Go(behind.In(bg)); !errors.Is(err, ErrLate) {
		t.Error("pressed before the TV hung: ", err)
	}
	if err := Go(since.In(bg)); err != nil {
		t.Error("pressed since: ", err)
	}
}

// So it is when the TV hung on what it was asked before the key could go: its volume, say.
func TestOpenedAgainAfterAQuestion(t *testing.T) {
	p := New(func(string) {})
	first, behind := p.At("first", ago(Wait/2)), p.At("second", ago(Wait/4))
	asking, answered := Until(first.In(bg))
	<-asking.Done()
	answered()
	opened := Opening(p.In(bg))
	defer opened()
	select {
	case <-behind.gone:
	case <-time.After(OpenWait - Wait):
		t.Error("the press behind the one that the TV hung on waits on, for the connection that is opened again")
	}
}

// A connection that took too long for one press says nothing about the TV: when it's tried again, the press after that
// one has as long for it as any.
func TestOpenedAgainAfterNoConnection(t *testing.T) {
	p := New(func(string) {})
	opened := Opening(p.In(bg))
	first, second := p.At("first", ago(OpenWait-100*time.Millisecond)), p.At("second", ago(OpenWait-Wait))
	<-first.gone
	opened()
	opened = Opening(p.In(bg))
	defer opened()
	if err := Go(second.In(bg)); err != nil {
		t.Error(err)
	}
}

// The commands come in order, while nobody takes them; what's typed has no press, so it's never late.
func TestLines(t *testing.T) {
	var s told
	p := New(s.say)
	p.wait = 100 * time.Millisecond
	r, w := io.Pipe()
	lines, stop := p.Lines(r)
	defer stop()
	in := []string{"key UP\n", "text key a\n", "click\n", "enter\n", "move 1 2\n", "del 2\n", "scroll 1\n", "wake\n", "seek 3\n", "key"}
	for _, l := range in {
		io.WriteString(w, l) // returns once it's read, though nobody took it
	}
	w.Close()
	time.Sleep(500 * time.Millisecond) // all of them are too old by now, and it has been said
	var got, late []string
	for l := range lines {
		got = append(got, l.Text)
		if l.Late() {
			late = append(late, l.Text)
		}
		l.Done()
	}
	if !reflect.DeepEqual(got, in) {
		t.Errorf("got %q", got)
	}
	if want := []string{"key UP\n", "click\n", "move 1 2\n", "scroll 1\n", "key"}; !reflect.DeepEqual(late, want) {
		t.Errorf("dropped %q, want %q", late, want)
	}
	if said := s.all(); said == "" || strings.Contains(said, " ") {
		t.Errorf("said %q, want one of them", said)
	}
}

// Once stopped, the rest of a file is whoever reads it next's.
func TestLinesStopped(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	lines, stop := New(func(string) {}).Lines(r)
	io.WriteString(w, "enter\n")
	<-lines
	stop()
	if _, ok := <-lines; ok { // closed once the reading has ended
		t.Error("a line nobody gave")
	}
	io.WriteString(w, "enter\n")
	b := make([]byte, 10)
	if n, _ := r.Read(b); string(b[:n]) != "enter\n" {
		t.Errorf("the next reader got %q", b[:n])
	}
}

// A press whose remote was cut off isn't handed over, however quick it was.
func TestAPressEndsWithItsContext(t *testing.T) {
	p := New(func(string) {})
	defer p.End()
	k := p.At("up", time.Now())
	defer k.Done()
	why := errors.New("the pass has ended")
	ctx, end := context.WithCancelCause(k.In(context.Background()))
	end(why)
	if err := Go(ctx); err != why {
		t.Errorf("Go: %v", err)
	}
	if err := Go(p.At("up", time.Now()).In(context.Background())); err != nil {
		t.Errorf("the next: %v", err)
	}
}

// A wait for a press that's too late already is over before it begins: what it would ask the TV isn't asked.
func TestUntilOfALatePress(t *testing.T) {
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "0")
	p := New(func(string) {})
	defer p.End()
	late := p.At("key UP", time.Now())
	defer late.Done()
	if err := Go(late.In(t.Context())); !errors.Is(err, ErrLate) {
		t.Fatalf("the press: %v", err)
	}
	for range 1000 {
		ctx, cancel := Until(late.In(t.Context()))
		err := context.Cause(ctx)
		cancel()
		if !errors.Is(err, ErrLate) {
			t.Fatalf("its wait: %v", err)
		}
	}
}
