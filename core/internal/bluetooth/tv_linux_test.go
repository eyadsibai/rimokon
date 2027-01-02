package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/bluez"
)

const bluetoothScreen = "its Bluetooth screen"

// tv is one that takes sound while it shows its screen for that.
type tv struct {
	t      *testing.T
	mu     sync.Mutex
	shows  string
	name   string
	opens  error
	off    int // how often it says that it's off, once it's told to turn on (-1: always)
	deaf   bool
	told   int           // how often it was
	first  string        // what it shows when it has just turned on ("": what it always shows)
	leaves chan struct{} // it leaves the screen when this closes (nil: at once)
	left   time.Time
}

func (v *tv) Label() string  { return "living-room" }
func (v *tv) Screen() string { return "Sound Share" }
func (v *tv) on(screen string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.shows == screen
}
func (v *tv) On(context.Context) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.off == 0
}
func (v *tv) TurnOn(context.Context) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.told++
	return !v.deaf
}
func (v *tv) Showing(context.Context) (string, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.off != 0 {
		v.off--
		return "", false, fmt.Errorf("living-room is off (%w)", ErrTVOff)
	}
	if first := v.first; first != "" {
		v.first = ""
		return first, false, nil
	}
	if v.shows == bluetoothScreen {
		return "", true, nil
	}
	return v.shows, false, nil
}
func (v *tv) Open(context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.opens == nil {
		v.shows = bluetoothScreen
	}
	return v.opens
}
func (v *tv) Name(context.Context) (string, error) {
	if v.name == "" {
		return "", errors.New("it doesn't answer")
	}
	return v.name, nil
}
func (v *tv) Leave(ctx context.Context, was string) error {
	if v.leaves != nil {
		select {
		case <-v.leaves:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.shows, v.left = was, time.Now()
	return nil
}

// A TV shows its Bluetooth screen, is found by its own name, and goes back to what it showed.
func TestATV(t *testing.T) {
	living := &tv{t: t, shows: "netflix", name: "[LG] webOS TV OLED55C1PVA"}
	w := newWorld(t, bluez.Options{Devices: []bluez.Device{
		{Address: speaker, Name: "[LG] webOS TV OLED55C1PVA", Class: bluez.TV, Open: func() bool { return living.on(bluetoothScreen) }},
		{Address: "4A:00:00:00:00:03", Name: "[LG] webOS TV OLED55C1PVA"}, // what it says over Low Energy all the time
	}})
	r := w.start(Plan{TV: living})
	contains(t, w.step(Opening).Message, "opening Sound Share on living-room")
	contains(t, w.step(Looking).Message, "looking for [LG] webOS TV OLED55C1PVA")
	if s := w.step(Playing); s.Device != "[LG] webOS TV OLED55C1PVA" || s.Volume != 60 || s.Message != "" {
		t.Errorf("it plays: %+v", s)
	}
	r.End()
	if why := w.ends(r); why != "" {
		t.Error(why)
	}
	w.asItWas()
	if !living.on("netflix") || w.blue.Device(speaker).Linked {
		t.Errorf("the TV shows %s, connected: %v", living.shows, w.blue.Device(speaker).Linked)
	}
}

// One that's off is told to turn on until it says that it's on, and goes back to what it showed once it had started.
func TestATVThatsOff(t *testing.T) {
	devices := func(living *tv) bluez.Options {
		return bluez.Options{Devices: []bluez.Device{{Address: speaker, Name: "TV", Class: bluez.TV, Open: func() bool { return living.on(bluetoothScreen) }}}}
	}
	t.Run("turns on", func(t *testing.T) {
		living := &tv{t: t, shows: "netflix", first: "its logo", name: "TV", off: 3}
		w := newWorld(t, devices(living))
		r := w.start(Plan{TV: living})
		contains(t, w.step(Opening).Message, "turning living-room on")
		contains(t, w.step(Opening).Message, "opening Sound Share on living-room")
		w.step(Playing)
		if living.told != 4 {
			t.Errorf("it was told %d times to turn on", living.told)
		}
		r.End()
		w.ends(r)
		w.asItWas()
		if !living.on("netflix") {
			t.Errorf("the TV shows %s", living.shows)
		}
	})
	t.Run("stays off", func(t *testing.T) {
		living := &tv{t: t, shows: "netflix", name: "TV", off: -1}
		w := newWorld(t, devices(living))
		w.pace.wake = short
		contains(t, w.ends(w.start(Plan{TV: living})), "living-room is off")
		if living.told < 2 {
			t.Errorf("it was told %d times to turn on", living.told)
		}
		w.asItWas()
	})
	t.Run("can't be told", func(t *testing.T) {
		living := &tv{t: t, shows: "netflix", name: "TV", off: -1, deaf: true}
		w := newWorld(t, devices(living))
		contains(t, w.ends(w.start(Plan{TV: living})), "living-room is off")
		if living.told != 1 {
			t.Errorf("it was told %d times to turn on", living.told)
		}
		w.asItWas()
	})
	t.Run("ended meanwhile", func(t *testing.T) {
		living := &tv{t: t, shows: "netflix", name: "TV", off: -1}
		w := newWorld(t, devices(living))
		r := w.start(Plan{TV: living})
		w.step(Opening)
		r.End()
		if why := w.ends(r); why != "" || !living.on("netflix") {
			t.Errorf("it ended: %q; the TV shows %s", why, living.shows)
		}
		w.asItWas()
	})
}

func TestATVThatCant(t *testing.T) {
	t.Run("isn't found", func(t *testing.T) {
		living := &tv{t: t, shows: "netflix", name: "[LG] webOS TV"}
		w := newWorld(t, bluez.Options{})
		w.pace.search = short
		contains(t, w.ends(w.start(Plan{TV: living})), `no Bluetooth device called "[LG] webOS TV" answered`, "If living-room shows another name in Sound Share",
			"rimokon -t living-room cast --audio desktop --bluetooth NAME")
		if !living.on("netflix") {
			t.Errorf("the TV shows %s", living.shows)
		}
		contains(t, w.ends(w.start(Plan{TV: living, Name: "Mine"})), `no Bluetooth device called "Mine" answered`, "Compare the name")
		w.asItWas()
	})
	t.Run("doesn't say its name", func(t *testing.T) {
		living := &tv{t: t, shows: "netflix"}
		w := newWorld(t, bluez.Options{})
		contains(t, w.ends(w.start(Plan{TV: living})), "living-room didn't say what it's called over Bluetooth", "Sound Share")
		if !living.on("netflix") {
			t.Errorf("the TV shows %s", living.shows)
		}
		w.asItWas()
	})
	t.Run("doesn't open it", func(t *testing.T) {
		living := &tv{t: t, shows: "netflix", opens: errors.New("living-room has no Sound Share")}
		w := newWorld(t, bluez.Options{})
		contains(t, w.ends(w.start(Plan{TV: living})), "living-room has no Sound Share")
		w.asItWas()
	})
}

// What a TV says it's called comes over the network, and goes to a terminal.
func TestATVsNameWithTerminalCodes(t *testing.T) {
	living := &tv{t: t, shows: "netflix", name: "\x1b]0;mine\x07[LG]\nTV"}
	w := newWorld(t, bluez.Options{})
	w.pace.search = short
	r := w.start(Plan{TV: living})
	if s := w.step(Looking); s.Message != "looking for ]0;mine[LG] TV over Bluetooth" {
		t.Errorf("%q", s.Message)
	}
	contains(t, w.ends(r), `called "]0;mine[LG] TV" answered`)
}

// What the person opened themselves stays open.
func TestATVThatShowsItAlready(t *testing.T) {
	living := &tv{t: t, shows: bluetoothScreen, name: "TV"}
	w := newWorld(t, bluez.Options{Devices: []bluez.Device{{Address: speaker, Name: "TV", Class: bluez.TV}}})
	r := w.plays(Plan{TV: living})
	r.End()
	w.ends(r)
	w.asItWas()
	if !living.on(bluetoothScreen) {
		t.Errorf("the TV shows %q", living.shows)
	}
}

// The name that the person gives is looked for on the TV that they mean, whatever the TV says.
func TestATVByAnotherName(t *testing.T) {
	living := &tv{t: t, shows: "netflix", name: "[LG] webOS TV"}
	w := newWorld(t, bluez.Options{Devices: []bluez.Device{{Address: speaker, Name: "Our TV", Class: bluez.TV}}})
	w.plays(Plan{TV: living, Name: "Our TV"})
	if !strings.Contains(w.sound.State().Default, "5C_FB") || !living.on(bluetoothScreen) {
		t.Errorf("the sound goes to %s, the TV shows %s", w.sound.State().Default, living.shows)
	}
}

// Sleep ends it, and the sound is back without waiting for the TV.
func TestSleep(t *testing.T) {
	living := &tv{t: t, shows: "netflix", name: "TV", leaves: make(chan struct{})}
	w := newWorld(t, bluez.Options{Devices: []bluez.Device{{Address: speaker, Name: "TV", Class: bluez.TV}}})
	r := w.plays(Plan{TV: living})
	w.sleeps()
	w.step(Ending)
	w.await("the sound to be back", func() bool { return !strings.HasPrefix(w.sound.State().Default, "bluez") })
	close(living.leaves)
	if s := w.step(Ended); s.Err != ErrSlept {
		t.Errorf("it says %v", s.Err)
	}
	<-r.Done()
	w.asItWas()
	if !living.on("netflix") {
		t.Errorf("the TV shows %s", living.shows)
	}
}
