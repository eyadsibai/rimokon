package web

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const holdsUp = `echo '{"ready": true, "keyboard": false, "hold_keys": ["UP", "DOWN", "ENTER"]}'`

// held is what the page is told of a hold: "held", "not held", or why it failed.
func held(t *testing.T, do func(object) (answer, error), body object) string {
	t.Helper()
	a, err := do(body)
	if err != nil {
		t.Fatal(err)
	}
	if !a.ok {
		return a.msg
	}
	return map[bool]string{true: "held", false: "not held"}[a.data.(object)["held"].(bool)]
}

// quietFor sets how long the page may say nothing, for this test.
func quietFor(t *testing.T, d time.Duration) {
	t.Helper()
	was := stillThere
	stillThere = d
	t.Cleanup(func() { stillThere = was })
}

// until waits for the pipe to have had these lines.
func until(t *testing.T, lines func() []string, want ...string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); len(lines()) < len(want) && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if got := lines(); !slices.Equal(got, want) {
		t.Fatalf("the pipe got %q, want %q", got, want)
	}
}

func TestAHold(t *testing.T) {
	quietFor(t, time.Minute)
	for _, c := range []struct {
		name string
		then func(*Beam)
		want string // what the page is told after that
		more []string
	}{
		{"it goes on", func(*Beam) {}, "held", nil},
		{"the finger leaves", func(b *Beam) { press(t, b.release, object{"id": "one"}) }, "not held", []string{"release_UP"}},
		{"another finger leaves", func(b *Beam) { press(t, b.release, object{"id": "two"}) }, "held", nil},
		{"a tap", func(b *Beam) { press(t, b.key, object{"key": "left"}) }, "not held", []string{"key_LEFT"}},
		{"text", func(b *Beam) { press(t, b.typeText, object{"text": "hi"}) }, "not held", []string{"text_hi"}},
		{"another hold", func(b *Beam) { held(t, b.hold, object{"key": "down", "id": "two"}) }, "not held", []string{"hold_DOWN"}},
		{"play, which isn't for the pipe", func(b *Beam) { press(t, b.media, object{"cmd": "play"}) }, "not held", []string{"release_UP"}},
		{"the volume", func(b *Beam) { press(t, b.volume, object{"step": "up"}) }, "held", nil},
		{"another TV", (*Beam).forgetTV, "not held", nil}, // the pipe lets go as it's closed
		{"the end", (*Beam).Close, "not held", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, b := lgTV(t)
			lines := beginning(t, b, holdsUp, "")
			if got := held(t, b.hold, object{"key": "up", "id": "one"}); got != "held" {
				t.Fatalf("the page is told %q", got)
			}
			c.then(b)
			if got := held(t, b.stillHeld, object{"id": "one"}); got != c.want {
				t.Errorf("then it's told %q, want %q", got, c.want)
			}
			until(t, lines, append([]string{"hold_UP"}, c.more...)...)
			press(t, b.release, object{"id": "one"})
			if c.want == "held" {
				c.more = []string{"release_UP"}
			}
			until(t, lines, append([]string{"hold_UP"}, c.more...)...)
		})
	}
}

// Without a word from the page for too long, the key is let go; each word starts that time again.
func TestAPhoneThatIsGone(t *testing.T) {
	quietFor(t, 700*time.Millisecond)
	_, b := lgTV(t)
	lines := beginning(t, b, holdsUp, "")
	held(t, b.hold, object{"key": "up", "id": "one"})
	for range 10 {
		time.Sleep(100 * time.Millisecond)
		if got := held(t, b.stillHeld, object{"id": "one"}); got != "held" {
			t.Fatalf("the page is told %q", got)
		}
	}
	until(t, lines, "hold_UP")
	until(t, lines, "hold_UP", "release_UP")
	if got := held(t, b.stillHeld, object{"id": "one"}); got != "not held" {
		t.Errorf("then it's told %q", got)
	}
}

// Nothing is pressed on a TV, or with a key, that can't be held: the page presses it its own way.
func TestWhatCantBeHeld(t *testing.T) {
	for _, c := range []struct{ name, first, does, key, want string }{
		{"a key that this TV can't hold", holdsUp, "", "left", "not held"},
		{"a TV that holds none", `echo '{"ready": true}'`, "", "up", "not held"},
		{"a pipe that says nothing first", "", "", "up", silent},
		{"a pipe that ends", "exit 1", "", "up", silent},
		{"a TV that doesn't answer", holdsUp, `"hold UP") not;;`, "up", silent},
		{"a TV that says why", holdsUp, `"hold UP") not ', "why": "no"';;`, "up", "no"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, b := lgTV(t)
			t.Setenv("BEAM_TEST_KEY_WAIT", "1")
			lines := beginning(t, b, c.first, c.does)
			if got := held(t, b.hold, object{"key": c.key, "id": "one"}); got != c.want {
				t.Errorf("the page is told %q, want %q", got, c.want)
			}
			if got := held(t, b.stillHeld, object{"id": "one"}); got != "not held" {
				t.Errorf("then it's told %q", got)
			}
			press(t, b.release, object{"id": "one"})
			if got := lines(); c.does == "" && len(got) > 0 || len(got) > 1 {
				t.Errorf("the pipe got %q", got)
			}
		})
	}
	_, b := newFake(t) // nobody has said yet which TV it is
	if got := held(t, b.hold, object{"key": "up", "id": "one"}); got != "not held" {
		t.Errorf("without a TV the page is told %q", got)
	}
	for _, bad := range []object{{"key": "volumeup", "id": "one"}, {"key": "up"}, {"key": "up", "id": "a b"}, {"key": "up", "id": 3}} {
		if _, err := b.hold(bad); err == nil {
			t.Errorf("%v is taken", bad)
		}
	}
	if _, err := b.release(object{}); err == nil {
		t.Error("a release of nothing is taken")
	}
}

// The finger leaves before the TV has the key: it isn't pressed any more, or let go as soon as it is.
func TestAFingerThatLeavesEarly(t *testing.T) {
	quietFor(t, time.Minute)
	const waits = `while ! [ -e "${0%/*}/go" ]; do sleep 0.02; done; sent;;`
	for _, c := range []struct {
		busy, told string // the line that the pipe takes long with
		want       []string
	}{
		{"key LEFT", "not held", []string{"key_LEFT"}},
		{"hold UP", "held", []string{"hold_UP", "release_UP"}},
	} {
		t.Run(c.busy, func(t *testing.T) {
			_, b := lgTV(t)
			lines := beginning(t, b, holdsUp, fmt.Sprintf("%q) %s", c.busy, waits))
			if c.busy == "key LEFT" {
				go b.key(object{"key": "left"})
				until(t, lines, "key_LEFT")
			}
			last, told := b.lastInTurn(), make(chan string, 1)
			go func() { told <- held(t, b.hold, object{"key": "up", "id": "one"}) }()
			for b.lastInTurn() == last { // it isn't in the queue yet
				time.Sleep(5 * time.Millisecond)
			}
			if c.busy == "hold UP" {
				until(t, lines, "hold_UP")
			}
			press(t, b.release, object{"id": "one"})
			if err := os.WriteFile(filepath.Join(filepath.Dir(b.Path()), "go"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if got := <-told; got != c.told {
				t.Errorf("the page is told %q, want %q", got, c.told)
			}
			until(t, lines, c.want...)
		})
	}
}

// lastInTurn is what came last into the keys' queue.
func (b *Beam) lastInTurn() chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.keys == nil {
		return nil
	}
	b.keys.mu.Lock()
	defer b.keys.mu.Unlock()
	return b.keys.last
}
