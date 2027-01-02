package web

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		then func(*Rimokon)
		want string // what the page is told after that
		more []string
	}{
		{"it goes on", func(*Rimokon) {}, "held", nil},
		{"the finger leaves", func(b *Rimokon) { press(t, b.release, object{"id": "one"}) }, "not held", []string{"release_UP"}},
		{"another finger leaves", func(b *Rimokon) { press(t, b.release, object{"id": "two"}) }, "held", nil},
		{"a tap", func(b *Rimokon) { press(t, b.key, object{"key": "left"}) }, "not held", []string{"key_LEFT"}},
		{"text", func(b *Rimokon) { press(t, b.typeText, object{"text": "hi"}) }, "not held", []string{"text_hi"}},
		{"another hold", func(b *Rimokon) { held(t, b.hold, object{"key": "down", "id": "two"}) }, "not held", []string{"hold_DOWN"}},
		{"play, which isn't for the pipe", func(b *Rimokon) { press(t, b.media, object{"cmd": "play"}) }, "not held", []string{"release_UP"}},
		{"the volume", func(b *Rimokon) { press(t, b.volume, object{"step": "up"}) }, "held", nil},
		{"another TV", (*Rimokon).forgetTV, "not held", nil}, // the pipe lets go as it's closed
		{"the end", (*Rimokon).Close, "not held", nil},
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

// A pipe that ends by itself holds nothing any more, and the page is told that.
func TestAHoldWhosePipeEnds(t *testing.T) {
	quietFor(t, time.Minute)
	_, b := lgTV(t)
	lines := beginning(t, b, holdsUp, `"hold UP") sent; exit 1;;`)
	if got := held(t, b.hold, object{"key": "up", "id": "one"}); got != "held" {
		t.Fatalf("the page is told %q", got)
	}
	for end := time.Now().Add(10 * time.Second); held(t, b.stillHeld, object{"id": "one"}) == "held"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the page is told that it's still held")
		}
	}
	press(t, b.release, object{"id": "one"})
	until(t, lines, "hold_UP")
}

// Home, Back, Menu and OK may bring another app to the screen, held or not: what the TV said before they went, or
// were let go, isn't shown any more.
func TestAKeyThatChangesTheScreen(t *testing.T) {
	quietFor(t, time.Minute)
	_, b := lgTV(t)
	beginning(t, b, holdsUp, "")
	for key, changes := range map[string]bool{"ok": true, "up": false} {
		for _, do := range []struct {
			what string
			do   func()
		}{
			{"tapped", func() { press(t, b.key, object{"key": key}) }},
			{"held", func() { held(t, b.hold, object{"key": key, "id": "one" + key}) }},
			{"let go", func() { press(t, b.release, object{"id": "one" + key}) }},
		} {
			b.mu.Lock()
			before := b.request
			b.mu.Unlock()
			do.do()
			b.mu.Lock()
			if got := b.request != before; got != changes {
				t.Errorf("%s %s: the status is asked for anew: %v, want %v", key, do.what, got, changes)
			}
			b.mu.Unlock()
		}
	}
}

// A key that can't be held, or not on this TV, is pressed once, in its turn.
func TestWhatCantBeHeld(t *testing.T) {
	for _, c := range []struct {
		name, first, does, key, want string
		lines                        []string
	}{
		{"a key that this TV can't hold", holdsUp, "", "left", "not held", []string{"key_LEFT"}},
		{"a TV that holds none", `echo '{"ready": true}'`, "", "up", "not held", []string{"key_UP"}},
		{"a TV that holds none, and has no such key", `echo '{"ready": true}'`, `"key UP") not ', "why": "no"';;`, "up", "no", []string{"key_UP"}},
		{"a pipe that says nothing first", "", "", "up", silent, nil},
		{"a pipe that ends", "exit 1", "", "up", silent, nil},
		{"a TV that doesn't answer", holdsUp, `"hold UP") not;;`, "up", silent, []string{"hold_UP"}},
		{"a TV that says why", holdsUp, `"hold UP") not ', "why": "no"';;`, "up", "no", []string{"hold_UP"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, b := lgTV(t)
			t.Setenv("RIMOKON_TEST_KEY_WAIT", "1")
			lines := beginning(t, b, c.first, c.does)
			if got := held(t, b.hold, object{"key": c.key, "id": "one"}); got != c.want {
				t.Errorf("the page is told %q, want %q", got, c.want)
			}
			if got := held(t, b.stillHeld, object{"id": "one"}); got != "not held" {
				t.Errorf("then it's told %q", got)
			}
			press(t, b.release, object{"id": "one"})
			if got := lines(); !slices.Equal(got, c.lines) {
				t.Errorf("the pipe got %q, want %q", got, c.lines)
			}
		})
	}
	f, b := newFake(t) // nobody has said yet which TV it is, and so whether it has a pipe
	if got := held(t, b.hold, object{"key": "up", "id": "one"}); got != "not held" || !slices.Equal(f.ran, []string{"rimokon tv key UP"}) {
		t.Errorf("without a pipe the page is told %q, and %q ran", got, f.ran)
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

// The finger leaves before the TV has the key: it's tapped, or let go as soon as it's pressed.
func TestAFingerThatLeavesEarly(t *testing.T) {
	quietFor(t, time.Minute)
	const waits = `while ! [ -e "${0%/*}/go" ]; do sleep 0.02; done; sent;;`
	for _, c := range []struct {
		busy, told string // the line that the pipe takes long with
		want       []string
	}{
		{"key LEFT", "not held", []string{"key_LEFT", "key_UP"}},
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
func (b *Rimokon) lastInTurn() chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.keys == nil {
		return nil
	}
	b.keys.mu.Lock()
	defer b.keys.mu.Unlock()
	return b.keys.last
}

// The pipe of a TV that listens has VOICE among the keys that can be held, which turns this computer's microphone on.
// A phone has no key for that, whatever it sends.
func TestAPhoneCantTurnTheMicrophoneOn(t *testing.T) {
	quietFor(t, time.Minute)
	_, b := lgTV(t)
	lines := beginning(t, b, strings.Replace(holdsUp, `"UP"`, `"UP", "VOICE"`, 1), "")
	for _, key := range []string{"voice", "VOICE", "microphone"} {
		if a, err := b.hold(object{"key": key, "id": "one"}); err == nil {
			t.Errorf("hold %s: %+v", key, a)
		}
		if a, err := b.key(object{"key": key}); err == nil {
			t.Errorf("key %s: %+v", key, a)
		}
	}
	press(t, b.typeText, object{"text": "hold VOICE"})
	until(t, lines, "text_hold_VOICE")
}
