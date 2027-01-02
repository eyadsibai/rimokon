package caster

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/bluetooth"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// What a person may write after cast, the device's name in it, and what's a mistake (exit 2). Nothing is
// taken for a file or sent: a mistake in the order of the words must not cast this computer's sound elsewhere.
func TestBluetoothName(t *testing.T) {
	for _, c := range []struct {
		args    []string
		name    string
		mistake string
	}{
		{args: []string{"--audio", "desktop", "--bluetooth"}},
		{args: []string{"--bluetooth", "--audio", "desktop"}},
		{args: []string{"--audio", "--bluetooth", "desktop"}},
		{args: []string{"play", "--audio", "desktop", "--bluetooth"}},
		{args: []string{"--audio", "desktop", "--bluetooth", "JBL Go 3"}, name: "JBL Go 3"},
		{args: []string{"--audio", "desktop", "--bluetooth=JBL Go 3"}, name: "JBL Go 3"},
		{args: []string{"--bluetooth", "JBL Go 3", "--audio", "desktop"}, name: "JBL Go 3"},
		{args: []string{"--audio", "desktop", "--bluetooth", " Kitchen "}, name: "Kitchen"},
		{args: []string{"--audio", "desktop", "--bluetooth=--loud--"}, name: "--loud--"},

		{args: []string{"--audio", "desktop", "--bluetooth", "JBL", "Go", "3"}, mistake: `put one with spaces in quotes: --bluetooth "JBL Go 3"`},
		{args: []string{"--audio", "desktop", "--bluetooth="}, mistake: "the name after --bluetooth is empty"},
		{args: []string{"--audio", "desktop", "--bluetooth", " "}, mistake: "the name after --bluetooth is empty"},
		{args: []string{"--bluetooth"}, mistake: "--bluetooth sends this computer's sound, and nothing else"},
		{args: []string{"--bluetooth", "film.mp4"}, mistake: "--bluetooth sends this computer's sound, and nothing else"},
		{args: []string{"--audio", "film.mp4", "--bluetooth"}, mistake: "--bluetooth sends this computer's sound, and nothing else"},
		{args: []string{"add", "--audio", "desktop", "--bluetooth"}, mistake: "can't wait in the queue"},
		{args: []string{"--audio", "desktop", "--bluetooth", "--all"}, mistake: "--bluetooth is for one TV or speaker"},
		{args: []string{"--audio", "desktop", "--bluetooth", "--to", "a,b"}, mistake: "--bluetooth is for one TV or speaker"},
		{args: []string{"--audio", "desktop", "--bluetooth", "--speakers", "kitchen"}, mistake: "--bluetooth is for one TV or speaker"},
		{args: []string{"--audio", "desktop", "--all-speakers", "--bluetooth"}, mistake: "--bluetooth is for one TV or speaker"},
		{args: []string{"--audio", "desktop", "--transcode", "--bluetooth"}, mistake: "--transcode doesn't go with --bluetooth"},
	} {
		name, err := BluetoothName(c.args)
		if c.mistake == "" {
			if err != nil || name != c.name || !OverBluetooth(c.args) {
				t.Errorf("%q: %q, %v; want %q", c.args, name, err, c.name)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.mistake) || exitcode.Of(err) != 2 {
			t.Errorf("%q: %v, want a mistake with %q", c.args, err, c.mistake)
		}
	}
}

// The state that cast status --json and the remotes get, and what the service itself does by it.
func TestBluetoothStatus(t *testing.T) {
	speaker := bluetoothTarget{name: "jbl go 3"}
	for _, c := range []struct {
		to           bluetoothTarget
		now          bluetooth.State
		state, step  string
		name, says   string
		printed      string
		stillGoingOn bool
	}{
		{speaker, bluetooth.State{Step: bluetooth.Looking, Device: "jbl go 3", Message: "looking for jbl go 3"}, "preparing", "looking",
			"jbl go 3", "Looking for jbl go 3", "preparing  on jbl go 3 over Bluetooth  (Looking for jbl go 3)", true},
		{speaker, bluetooth.State{Step: bluetooth.Playing, Device: "JBL Go 3", Volume: 40}, "playing", "playing",
			"JBL Go 3", "", "playing  live  on JBL Go 3 over Bluetooth", true},
		{speaker, bluetooth.State{Step: bluetooth.Ending, Device: "JBL Go 3", Message: "putting it back"}, "preparing", "ending",
			"JBL Go 3", "Putting it back", "preparing  on JBL Go 3 over Bluetooth  (Putting it back)", true},
		{speaker, bluetooth.State{Step: bluetooth.Ended, Device: "JBL Go 3", Message: "JBL Go 3 refused", Err: errors.New("JBL Go 3 refused")}, "error", "ended",
			"JBL Go 3", "JBL Go 3 refused", "error  (JBL Go 3 refused)", false},
		{speaker, bluetooth.State{Step: bluetooth.Ended, Device: "JBL Go 3", Message: "it slept", Err: bluetooth.ErrSlept}, "stopped", "ended",
			"JBL Go 3", "It slept", "stopped  (It slept)", false},
		{speaker, bluetooth.State{Step: bluetooth.Ended, Device: "JBL Go 3"}, "stopped", "ended", "JBL Go 3", "", "stopped", false},
		{speaker, bluetooth.State{Step: bluetooth.Ended, Message: "it goes there already", Err: &bluetooth.Already{Name: "JBL Go 3"}}, "stopped", "already",
			"", "It goes there already", "stopped  (It goes there already)", false},
		{bluetoothTarget{tv: "living"}, bluetooth.State{Step: bluetooth.Opening, Message: "opening Sound Share on living"}, "preparing", "opening",
			"living", "Opening Sound Share on living", "preparing  on living over Bluetooth  (Opening Sound Share on living)", true},
	} {
		st := (&bluetoothCast{to: c.to, id: "one", now: c.now}).status()
		field := bluetoothField(st.State)
		if got := st.doing(); got != c.state || text(field.Get("step")) != c.step || text(field.Get("name")) != c.name || text(st.State.Get("message")) != c.says || text(field.Get("id")) != "one" {
			t.Errorf("%+v: %s", c.now, jsonv.Dumps(st.State, true))
		}
		if active(st.doing()) != c.stillGoingOn || controllable(&st) {
			t.Errorf("%s: going on %v, controllable %v", c.state, active(st.doing()), controllable(&st))
		}
		if field.Has("volume") != (c.state == "playing") || c.state == "playing" && number(field.Get("volume")) != 40 {
			t.Errorf("%s: the volume is %v", c.state, field.Get("volume"))
		}
		if got := text(st.State.Get("tv")); got != c.to.tv || st.TV != c.to.tv || st.Host != "" {
			t.Errorf("%s: the TV is %q, %q at %q", c.state, got, st.TV, st.Host)
		}
		var out bytes.Buffer
		asSent, err := jsonv.LoadText([]byte(jsonv.Dumps(st.State, true)))
		if err != nil {
			t.Fatal(err)
		}
		(&command{stdout: &out}).printStatus(jsonv.AsObject(asSent))
		if want := c.printed + "\n▶  1. This computer's sound\n"; out.String() != want {
			t.Errorf("printed:\n%swant:\n%s", out.String(), want)
		}
	}
}

// A message covers the TV's screen for sound over Bluetooth, and that ends the sound: it's for another TV only.
func TestMessageWithSoundOverBluetooth(t *testing.T) {
	k := newTable(t)
	s := Service{player: k.queuePlayer}
	asks := func(tv string) error {
		o := jsonv.NewObject().Set("name", tv).Set("host", k.settings[tv].host).Set("cast", true).Set("over", true).
			Set("by", int(time.Now().Add(time.Minute).UnixMilli())).Set("token", "test")
		return s.do(messageCheck, nil, o)
	}
	k.blue.on = &bluetoothCast{to: bluetoothTarget{tv: "tv1"}, id: "one", now: bluetooth.State{Step: bluetooth.Playing}}
	if err := asks("tv1"); err == nil || !strings.Contains(err.Error(), "End it first: rimokon cast stop") {
		t.Errorf("its TV: %v", err)
	}
	if err := asks("tv2"); err != nil {
		t.Errorf("another TV: %v", err)
	}
	k.blue.on.now.Step = bluetooth.Ended
	if err := asks("tv1"); err != nil {
		t.Errorf("once it has ended: %v", err)
	}
	k.blue.on = nil
}

// It starts no louder than what makes the sound may be: the TV, and the speaker linked to it. For a device that
// isn't in the settings the lowest limit counts.
func TestBluetoothLimit(t *testing.T) {
	always := func(output string, most int) string {
		return fmt.Sprintf("[volume_limits.%s]\nquiet_hours = [{from = '00:00', to = '12:00', max = %d}, {from = '12:00', to = '00:00', max = %[2]d}]\n", output, most)
	}
	roomRoutes(t, "[tv.den]\nkind = 'lg'\nhost = '127.0.0.1'\nspeaker = 'bar'\n[tv.hall]\nkind = 'lg'\nhost = '127.0.0.2'\nspeaker = 'bar'\n"+
		"[tv.study]\nkind = 'lg'\nhost = '127.0.0.3'\n[tv.attic]\nkind = 'lg'\nhost = '127.0.0.4'\n[speaker.bar]\nkind = 'heos'\nhost = '127.0.0.5'\n"+
		"[volume_limits]\ntimezone = 'UTC'\n"+always("tv.den", 40)+always("tv.hall", 15)+always("tv.study", 30)+always("speaker.bar", 20))
	for tv, want := range map[string]int{"den": 20, "hall": 15, "study": 30, "attic": -1, "": 15} {
		got, limited := bluetoothLimit(tv)()
		if !limited {
			got = -1
		}
		if got != want {
			t.Errorf("on %q it may start at %d, want %d", tv, got, want)
		}
	}
}

// It's live, and no video that another TV could go on with.
func TestSoundOverBluetoothIsntMoved(t *testing.T) {
	k := newTable(t)
	k.blue.on = &bluetoothCast{to: bluetoothTarget{tv: "tv1"}, id: "one", now: bluetooth.State{Step: bluetooth.Playing}}
	defer func() { k.blue.on = nil }()
	if err := k.movePlayback(t.Context(), "tv1", "tv2"); err == nil || err.Error() != "a live stream can't be moved: stop it, and cast it to the other TV" {
		t.Errorf("%v", err)
	}
}

// What a TV answers, in words for a person. A TV that may only have to start yet is asked again for a while.
func TestWhatABluetoothTVSays(t *testing.T) {
	living := &bluetoothTV{line: config.NewDict()}
	living.line.Set("name", "living")
	for _, c := range []struct {
		err   error
		says  string
		again bool
	}{
		{device.Errorf(device.ErrOff, "the TV is off"), "living is off, or can't be reached. Turn it on, then try again", true},
		{device.Errorf(device.ErrUnreachable, "lost the connection to the TV"), "living is off, or can't be reached. Turn it on, then try again", true},
		{device.Errorf(device.ErrNoAnswer, "the TV didn't answer"), "living: the TV didn't answer", true},
		{device.ErrPairPromptTimeout, "living isn't paired with Rimokon. Pair it first: rimokon -t living pair", false},
		{device.Errorf(device.ErrRefused, "401 insufficient permissions"), "living: 401 insufficient permissions", false},
	} {
		if err := living.why(c.err); err.Error() != c.says || errors.Is(err, bluetooth.ErrTVOff) != c.again {
			t.Errorf("%v: %v; asked again: %v", c.err, err, !c.again)
		}
	}
	if err := living.why(nil); err != nil {
		t.Error(err)
	}
}

// A route that takes too long to end still has the controls. Starting a film now would leave it
// playing behind the Bluetooth status, where even cast stop wouldn't stop it.
func TestAPlayWaitsForTheSoundToComeBack(t *testing.T) {
	k := newTable(t)
	k.do("play", nil, k.film("song.mp3"))
	k.settle()
	k.do("stop", nil)
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path="+k.dir+"/absent")
	release := make(chan struct{})
	defer close(release)
	b := &bluetoothCast{now: bluetooth.State{Step: bluetooth.Ending}}
	b.route = bluetooth.Start(bluetooth.Plan{}, nil, k.blue.file, func(bluetooth.State) { <-release })
	k.blue.on = b
	k.pace.command = time.Millisecond
	if err := k.Do("play", []any{k.film("film.mp4")}, nil); !errors.Is(err, stillPuttingBack) {
		t.Errorf("play returned %v while the sound was still being put back", err)
	}
	if k.state != "stopped" || len(k.items) != 1 || k.current().Title != "song.mp3" {
		t.Errorf("the queue behind Bluetooth changed: %s, %v", k.state, k.items)
	}
}
