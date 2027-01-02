package mpris

import (
	"context"
	"net"
	"os"
	"path/filepath"

	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

// watched is a bridge that watches a TV: what the TV says is in a file, and each time it's asked
// is a line in another. The test says when a wait is over, and is told how long each is.
type watched struct {
	*bridge
	t            *testing.T
	caller       *dbus.Conn
	says, asks   string
	hold         string // while this file is there, the TV doesn't say what it was asked
	does         string // the script that other commands run
	waits        chan time.Duration
	over         chan time.Time
	volumes      chan float64 // each volume the player says, in order
	conf, folder string
}

const onAt = "power: on\napp: com.netflix.ninja\ntv: Sony\nvolume: "

func watch(t *testing.T, says string) *watched {
	t.Helper()
	b, caller := onABus(t)
	dir, err := os.MkdirTemp("", "look") // short: a socket's path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	w := &watched{bridge: b, t: t, caller: caller, says: filepath.Join(dir, "says"), asks: filepath.Join(dir, "asks"), conf: "/home/me/config.toml",
		hold: filepath.Join(dir, "hold"), does: filepath.Join(dir, "does"),
		waits: make(chan time.Duration, 16), over: make(chan time.Time), volumes: make(chan float64, 16), folder: filepath.Join(dir, "cast")}
	w.set(says)
	rimokon := filepath.Join(dir, "rimokon")
	script := "#!/bin/sh\n[ \"$*\" = 'tv status' ] || exec sh '" + w.does + "' \"$@\"\n" +
		"said=$(cat '" + w.says + "')\necho asked >>'" + w.asks + "'\nwhile [ -e '" + w.hold + "' ]; do sleep 0.02; done\n" +
		"echo \"$said\"\ncase $said in 'power: off'*) exit 1 ;; esac\n"
	if err := os.WriteFile(rimokon, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(w.folder, 0o700); err != nil {
		t.Fatal(err)
	}
	b.o.Rimokon, b.o.Remote = rimokon, true
	caller.Handle(func(m *dbus.Message) {
		if m.Type != dbus.TypeSignal || m.Member != "PropertiesChanged" {
			return
		}
		if changed, ok := m.Body[1].(map[any]any); ok {
			if v, ok := changed["Volume"].(dbus.Variant); ok {
				w.volumes <- v.Value.(float64)
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := caller.AddMatch(ctx, "type='signal',member='PropertiesChanged'"); err != nil {
		t.Fatal(err)
	}
	wasAfter, wasSettle := tvAfter, settleWait
	tvAfter = func(d time.Duration) <-chan time.Time { w.waits <- d; return w.over }
	settleWait = 0
	b.wake, b.heard = make(chan struct{}, 1), make(chan Look, 8)
	news, err := listen(w.folder, w.conf, b.heard, b.pressedElsewhere)
	if err != nil {
		t.Fatal(err)
	}
	b.work.Add(1)
	go b.watchTV()
	t.Cleanup(func() {
		news.Close()
		b.stop()
		b.work.Wait()
		tvAfter, settleWait = wasAfter, wasSettle
	})
	return w
}

func (w *watched) set(says string) {
	w.t.Helper()
	if err := os.WriteFile(w.says, []byte(says), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *watched) asked() int {
	b, _ := os.ReadFile(w.asks)
	return strings.Count(string(b), "\n")
}

func next[T comparable](t *testing.T, what string, from <-chan T, want T) {
	t.Helper()
	select {
	case got := <-from:
		if got != want {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%s: nothing came, want %v", what, want)
	}
}

// What a status learns of the TV is on the player at once. The player doesn't ask for itself before the bar's next
// look is overdue. A key still has the TV asked.
func TestWatchTV_WhatOthersLearnt(t *testing.T) {
	const bar = 30 * time.Second // between two looks of the bar's
	w := watch(t, onAt+"10\n")
	next(t, "the first wait", w.waits, bar)
	next(t, "the TV's volume", w.volumes, 0.1)
	now := time.Now()
	Tell(Look{Config: w.conf, Started: now, Text: onAt + "40\n"})
	next(t, "the volume it was told", w.volumes, 0.4)
	next(t, "the wait from then", w.waits, bar+15*time.Second)
	// Another person's settings, one from before what it knows, and what isn't a look
	Tell(Look{Config: "/other/config.toml", Started: now.Add(time.Second), Text: onAt + "50\n"})
	Tell(Look{Config: w.conf, Started: now.Add(-time.Second), Text: onAt + "60\n"})
	Tell(Look{Config: w.conf, Started: now.Add(time.Second), Text: strings.Repeat("x", lookMax)})
	Tell(Look{Config: w.conf, Started: now.Add(time.Second), Text: onAt + "41\n"})
	next(t, "the next volume it was told", w.volumes, 0.41)
	next(t, "the wait from then", w.waits, bar+15*time.Second)
	if n := w.asked(); n != 1 {
		t.Fatalf("it asked the TV %d times, not once", n)
	}
	w.set(onAt + "42\n")
	w.poke()
	next(t, "the TV's volume after a key", w.volumes, 0.42)
	next(t, "the wait from then", w.waits, bar)
	w.set(onAt + "43\n")
	w.over <- time.Now()
	next(t, "the TV's volume after the wait", w.volumes, 0.43)
	if n := w.asked(); n != 3 {
		t.Errorf("it asked the TV %d times, not 3", n)
	}
}

// While a cast plays, the player shows the caster's word alone, so the TV isn't asked. Once it's over, it is.
func TestWatchTV_NotWhileACastPlays(t *testing.T) {
	w := watch(t, onAt+"10\n")
	next(t, "the first wait", w.waits, 30*time.Second)
	next(t, "the TV's volume", w.volumes, 0.1)
	w.casts(castState{"state": "playing", "title": "Film"})
	next(t, "the volume of a cast, which has none", w.volumes, 1)
	w.over <- time.Now()
	Tell(Look{Config: w.conf, Started: time.Now(), Text: onAt + "20\n"})
	next(t, "the wait after the bar's look", w.waits, 45*time.Second)
	w.set(onAt + "30\n")
	w.casts(castState{"state": "idle"})
	next(t, "the volume the bar has seen", w.volumes, 0.2)
	next(t, "the volume once the cast is over", w.volumes, 0.3)
	if n := w.asked(); n != 2 {
		t.Errorf("it asked the TV %d times, not twice", n)
	}
}

// Somebody who sets the volume sees what became of it, however long that takes.
func TestWatchTV_AfterANewVolume(t *testing.T) {
	w := watch(t, onAt+"10\n")
	next(t, "the first wait", w.waits, 30*time.Second)
	next(t, "the TV's volume", w.volumes, 0.1)
	if err := os.WriteFile(w.does, []byte("sleep 0.3\nsed \"s/^volume:.*/volume: $2/\" '"+w.says+"' >'"+w.says+".new'\nmv '"+w.says+".new' '"+w.says+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w.conn.Handle(w.handle)
	if _, err := w.caller.Call(ctx, w.conn.Name(), objectPath, propsIface, "Set", "ssv", playerIface, "Volume", dbus.Variant{Sig: "d", Value: 0.4}); err != nil {
		t.Fatal(err)
	}
	next(t, "the new volume", w.volumes, 0.4)
	next(t, "the wait from then", w.waits, 30*time.Second)
	if n := w.asked(); n != 2 {
		t.Errorf("it asked the TV %d times, not twice", n)
	}
}

// What a key does while the TV is being asked isn't in its answer, so the TV is asked once more.
func TestWatchTV_AKeyWhileItAsks(t *testing.T) {
	w := watch(t, onAt+"10\n")
	next(t, "the first wait", w.waits, 30*time.Second)
	next(t, "the TV's volume", w.volumes, 0.1)
	if err := os.WriteFile(w.hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.poke()
	for end := time.Now().Add(20 * time.Second); w.asked() < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it doesn't ask after a key")
		}
	}
	w.set(onAt + "20\n")
	w.poke()
	if err := os.Remove(w.hold); err != nil {
		t.Fatal(err)
	}
	next(t, "what the second key did", w.volumes, 0.2)
}

// A cast's player has the TV's name, which a TV that was off hasn't said yet.
func TestWatchTV_ACastOnATVThatWasOff(t *testing.T) {
	w := watch(t, "power: off\n")
	next(t, "the first wait", w.waits, 15*time.Second)
	next(t, "the volume while there's no player", w.volumes, 1)
	w.casts(castState{"state": "playing", "title": "Film"})
	w.set(onAt + "10\n")
	w.over <- time.Now()
	next(t, "the wait once it has said its name", w.waits, 30*time.Second)
	w.mu.Lock()
	artist := w.view.artist
	w.mu.Unlock()
	if artist != "Sony" {
		t.Errorf("the cast's player is %q", artist)
	}
	w.over <- time.Now()
	Tell(Look{Config: w.conf, Started: time.Now(), Text: onAt + "20\n"})
	next(t, "the wait after the bar's look", w.waits, 45*time.Second)
	if n := w.asked(); n != 2 {
		t.Errorf("it asked the TV %d times, not twice", n)
	}
}

// While the TV is off the waits get longer by the player's own looks alone, and one that says it's
// on ends that.
func TestWatchTV_OthersFindItOffAndOn(t *testing.T) {
	const off = "power: off\n"
	w := watch(t, off)
	next(t, "the first wait", w.waits, 15*time.Second)
	next(t, "the volume while there's no player", w.volumes, 1)
	at := time.Now()
	for range 2 {
		at = at.Add(time.Second)
		Tell(Look{Config: w.conf, Started: at, Code: 1, Text: off})
		next(t, "the same wait, from then", w.waits, 15*time.Second)
	}
	Tell(Look{Config: w.conf, Started: at.Add(time.Second), Text: onAt + "12\n"})
	next(t, "the volume of a TV that's on again", w.volumes, 0.12)
	next(t, "the wait while it's on", w.waits, 45*time.Second)
	Tell(Look{Config: w.conf, Started: at.Add(2 * time.Second), Code: 1, Text: off})
	next(t, "the wait once it's off", w.waits, 15*time.Second)
	if n := w.asked(); n != 1 {
		t.Errorf("it asked the TV %d times, not once", n)
	}
}

// A status tells nobody when no player runs, and one that was killed leaves its socket.
func TestTell_NobodyThere(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	Tell(Look{Text: "power: on"})
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("it left %v", left)
	}
	folder := filepath.Join(dir, "cast")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		heard, pressed := make(chan Look, 1), make(chan Pressed, 2)
		c, err := listen(folder, "a", heard, func(key Pressed) { pressed <- key })
		if err != nil {
			t.Fatal(err)
		}
		Tell(Look{Config: "another's", Pressed: &Pressed{TV: "den"}})
		Tell(Look{Config: "a", Pressed: &Pressed{TV: "hall", Default: true}})
		Tell(Look{Config: "a", Text: "power: on"})
		if l := <-heard; l.Text != "power: on" {
			t.Errorf("it heard %+v", l)
		}
		if key := <-pressed; key != (Pressed{"hall", true}) || len(pressed) != 0 {
			t.Errorf("it heard of a key for %+v, and of %d more", key, len(pressed))
		}
		c.Close() // and the socket stays, as after a kill
	}
	Tell(Look{Config: "a"})
}

// A player that hangs, or whose folder is too long a path for a socket, costs a status next to nothing.
func TestTell_APlayerThatDoesntRead(t *testing.T) {
	dir, err := os.MkdirTemp("", "look")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	folder := filepath.Join(dir, "cast")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	c, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: newsSocket(folder), Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	look := Look{Config: "a", Text: strings.Repeat("x", 30<<10)}
	slow := 0
	for began := time.Now(); slow < 3; {
		one := time.Now()
		Tell(look)
		if took := time.Since(one); took > 2*time.Second {
			t.Fatalf("it waited %v for it", took)
		} else if took > 40*time.Millisecond {
			slow++ // it's full
		}
		if time.Since(began) > 20*time.Second {
			t.Fatal("it never filled up: this tests nothing")
		}
	}
	long := filepath.Join(dir, strings.Repeat("l", 120))
	if err := os.MkdirAll(filepath.Join(long, "cast"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", long)
	if c, err := listen(filepath.Join(long, "cast"), "a", nil, nil); err == nil {
		c.Close()
		t.Error("a path that long is taken: this tests nothing")
	}
	Tell(look)
}
