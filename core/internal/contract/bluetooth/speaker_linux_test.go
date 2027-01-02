package bluetooth

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/bluez"
	"github.com/eyadsibai/rimokon/core/internal/sim/soundserver"
)

// What a person asks for goes back to where it was, in two minutes: a speaker in pairing mode is found, paired
// and connected, each step is said, and this computer's sound goes there, what plays already too. At the end
// it's here again. Only the pairing stays, which saves that step the next time.
func TestASpeaker(t *testing.T) {
	allowed := make(chan struct{})
	d := newDesk(t, speaker(func(s *bluez.Device) {
		s.FoundAfter, s.PairWaits, s.ConnectAfter = 200*time.Millisecond, allowed, 200*time.Millisecond
	}), bluez.Device{Address: other, Name: "JBL Go 4", Class: bluez.Speaker, Kept: true, Paired: true}).patient()
	p := d.Start(over("JBL Go 3")...)
	const looking, pairing = "Looking for JBL Go 3 over Bluetooth. Put it into pairing mode now, if it isn't\n", "Pairing with JBL Go 3. If it asks, allow this computer there\n"
	d.Until("the command to say that it pairs", func() bool { return strings.HasSuffix(p.Out(), pairing) })
	if st := d.state(); st["state"] != "preparing" || fmt.Sprintln(st["message"]) != pairing {
		t.Errorf("while it pairs the remotes get %v", st)
	}
	d.cast("status").Want(0, "preparing  on JBL Go 3 over Bluetooth  ("+strings.TrimSpace(pairing)+")\n▶  1. This computer's sound\n", "")
	close(allowed)
	p.Wait().Want(0, looking+pairing+"Connecting to JBL Go 3\nThis computer's sound plays on JBL Go 3 over Bluetooth, with the volume at 60 %\n", "")

	s := d.sound.State()
	if s.Default != onJBL || s.Streams[soundserver.Player] != onJBL || len(s.Paused) > 0 {
		t.Errorf("the sound goes to %s, the player to %s, paused: %q", s.Default, s.Streams[soundserver.Player], s.Paused)
	}
	d.cast("status").Want(0, "playing  live  on JBL Go 3 over Bluetooth\n▶  1. This computer's sound\n", "")
	st := d.state()
	to, _ := st["bluetooth"].(object)
	got := fmt.Sprint(st["state"], st["mode"], st["via"], st["title"], st["kind"], st["live"], st["stop_only"], st["message"], st["tv"], to["name"], to["step"], to["volume"])
	if want := fmt.Sprint("playing", "bluetooth", "bluetooth", "This computer's sound", "desktop", true, true, "", nil, "JBL Go 3", "playing", 60.0); got != want {
		t.Errorf("the remotes get %s, want %s", got, want)
	}

	d.cast("stop").Want(0, "", "")
	d.asItWas()
	if !d.blue.Device(jbl).Paired {
		t.Error("the pairing is gone")
	}
	d.cast("status").Want(0, "nothing queued\n", "")
	for _, log := range []string{"state/cast/daemon.log", "state/rimokon/rimokon.log"} { // who's near isn't anybody's business
		if b, _ := os.ReadFile(d.Path(log)); strings.Contains(string(b), "JBL") || strings.Contains(string(b), jbl) {
			t.Errorf("%s names the speaker:\n%s", log, b)
		}
	}
}

// The next time it's paired already, and plays without a search. A name is taken as it's shown, in small
// letters too, and so is the address.
func TestTheNextTime(t *testing.T) {
	d := newDesk(t, speaker(paired), bluez.Device{Address: other, Name: "JBL Go 4", Class: bluez.Speaker, Kept: true, Paired: true})
	for _, name := range []string{"JBL Go 3", "jbl go 3", jbl} {
		d.plays(over(name)...)
		if now := d.sound.State().Default; now != onJBL {
			t.Errorf("%s: the sound goes to %s", name, now)
		}
		d.cast("stop").Want(0, "", "")
		d.asItWas()
	}
	for _, asked := range d.blue.Log() {
		if strings.HasPrefix(asked, "StartDiscovery") || strings.HasPrefix(asked, "Pair") {
			t.Errorf("it's paired, and Bluetooth was asked to %s", asked)
		}
	}
}

// Where it can't work that's said at once, in one sentence with what to do. Nothing is touched then, and what
// was being cast goes on.
func TestThisComputerCant(t *testing.T) {
	for _, c := range []struct {
		name string
		opts bluez.Options
		how  func(d *desk)
		says string
	}{
		{"no service", bluez.Options{}, func(d *desk) { d.blue.Close() }, "this computer's Bluetooth service (BlueZ) isn't running; start it with: sudo systemctl start bluetooth"},
		{"no adapter", bluez.Options{NoAdapter: true}, nil, "this computer has no Bluetooth adapter"},
		{"off", bluez.Options{Off: true}, nil, "Bluetooth is off on this computer; turn it on, then try again"},
		{"blocked", bluez.Options{Blocked: true}, nil, "Bluetooth is blocked on this computer; allow it with: rfkill unblock bluetooth"},
		{"no sound server", bluez.Options{}, func(d *desk) { d.sound.Close() }, "no sound server answers (pactl); this needs PipeWire or PulseAudio, and the pactl program"},
		{"no pactl", bluez.Options{}, func(d *desk) { os.Remove(d.Path("bin/pactl")) }, "no sound server answers (pactl); this needs PipeWire or PulseAudio, and the pactl program"},
		{"the sound server has no Bluetooth", bluez.Options{NoSound: true}, nil, "this computer's sound server takes no part in Bluetooth; with PipeWire it needs WirePlumber and PipeWire's Bluetooth plugin, with PulseAudio its Bluetooth module"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.opts.Devices = []bluez.Device{speaker(paired)}
			d := newDeskWith(t, c.opts)
			if c.how != nil {
				c.how(d)
			}
			d.Rimokon(over("JBL Go 3")...).Want(1, "", prefix+c.says+"\n")
			d.asItWas()
			if log := d.blue.Log(); len(log) > 0 {
				t.Errorf("Bluetooth was asked %q", log)
			}
		})
	}
}

// What a device does wrong is said too, with what to do about it. Then everything is as it was.
func TestTheSpeakerDoesnt(t *testing.T) {
	never := make(chan struct{})
	for _, c := range []struct {
		name string
		is   func(s *bluez.Device)
		says []string
	}{
		{"answer", func(s *bluez.Device) { s.Open = func() bool { return false } }, []string{`no Bluetooth device called "JBL Go 3" answered`, "put it into pairing mode"}},
		{"want to pair", func(s *bluez.Device) { s.PairError = "AuthenticationRejected" }, []string{`"JBL Go 3" refused this computer`, "allow it there"}},
		{"get allowed", func(s *bluez.Device) { s.PairWaits = never }, []string{`nobody allowed this computer on "JBL Go 3" in time`}},
		{"connect", func(s *bluez.Device) { paired(s); s.ConnectError = "br-connection-refused" }, []string{`"JBL Go 3" refused the connection`, "disconnect it there"}},
		{"answer any more", func(s *bluez.Device) { paired(s); s.ConnectError = "br-connection-page-timeout" }, []string{`"JBL Go 3" doesn't answer`, "Switch it on"}},
		{"connect in time", func(s *bluez.Device) { paired(s); s.ConnectAfter = time.Hour }, []string{`"JBL Go 3" doesn't answer`}},
		{"get an output", func(s *bluez.Device) { paired(s); s.NoOutput = true }, []string{`"JBL Go 3" is connected, but this computer's sound server has no output for it`}},
		{"play sound", func(s *bluez.Device) { paired(s); s.Class, s.UUIDs = bluez.Phone, []string{bluez.AudioSource} }, []string{`"JBL Go 3" doesn't play sound over Bluetooth`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDesk(t, speaker(c.is))
			d.refuses(1, append(c.says, prefix), over("JBL Go 3")...)
			if st := d.state(); st["state"] != "error" || !strings.Contains(fmt.Sprint(st["message"]), c.says[0]) {
				t.Errorf("the remotes get %v", st)
			}
		})
	}
}

// A name may have anything in it. It's shown on one line, and a terminal doesn't get the codes in it, nor does a remote.
func TestANameWithTerminalCodes(t *testing.T) {
	d := newDesk(t)
	const shown = "No]0;mine such speaker"
	const why = "no Bluetooth device called \"" + shown + "\" answered. Switch it on near this computer, put it into pairing mode, and try again"
	d.Rimokon(over("No\x1b]0;mine\x07\nsuch \u202espeaker")...).Want(1, "Looking for "+shown+" over Bluetooth. Put it into pairing mode now, if it isn't\n", prefix+why+"\n")
	d.cast("status").Want(0, "error  ("+why+")\n▶  1. This computer's sound\n", "")
	if to, _ := d.state()["bluetooth"].(object); to["name"] != shown {
		t.Errorf("the remotes get %q", to["name"])
	}
}

// A new Bluetooth output often comes at full volume. It starts no louder than this computer was, nor than the
// lowest limit in the settings, and is muted if this computer was. Turned down it stays so.
func TestHowLoud(t *testing.T) {
	const night = "[volume_limits]\ntimezone = 'UTC'\n[volume_limits.speaker.kitchen]\n" +
		"quiet_hours = [{from = '00:00', to = '12:00', max = 25}, {from = '12:00', to = '00:00', max = 25}]\n" +
		"[speaker.kitchen]\nkind = 'heos'\nhost = '127.0.0.1'\n"
	for _, c := range []struct {
		name, settings string
		comes, want    int
	}{
		{"as loud as this computer", "", 100, 60},
		{"never turned up", "", 30, 30},
		{"no louder than the limit", night, 100, 25},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDesk(t, speaker(paired, func(s *bluez.Device) { s.Volume = c.comes }))
			d.ConfigTOML(c.settings)
			d.plays(over("JBL Go 3")...)
			if o, _ := d.sound.Output(onJBL); o.Volume != c.want || d.sound.State().Loudest[onJBL] > c.want {
				t.Errorf("it's at %d %%, and was at %d %%; want %d %%", o.Volume, d.sound.State().Loudest[onJBL], c.want)
			}
			if to, _ := d.state()["bluetooth"].(object); to["volume"] != float64(c.want) {
				t.Errorf("the remotes get %v", to)
			}
			d.cast("stop").Want(0, "", "")
			d.asItWas()
		})
	}
	t.Run("muted", func(t *testing.T) {
		d := newDesk(t, speaker(paired))
		d.sound.Run("set-sink-mute", soundserver.Speakers, "1")
		d.Rimokon(over("JBL Go 3")...).WantMatch(0, `(?s).*This computer's sound plays on JBL Go 3 over Bluetooth, with the volume at 60 %\nIt's muted on this computer\n`, "")
		if o, _ := d.sound.Output(onJBL); !o.Muted {
			t.Error("it plays there, and this computer was muted")
		}
		d.cast("stop").Want(0, "", "")
		d.asItWas()
	})
}

// A speaker that's lost for a moment goes on. One that stays away ends it: the sound is here again, and both
// the status and a remote say why.
func TestGoesAway(t *testing.T) {
	d := newDesk(t, speaker(paired))
	d.plays(over("JBL Go 3")...)
	d.blue.Leave(jbl)
	d.until("the loss to be said", func(st object) bool {
		return strings.HasPrefix(fmt.Sprint(st["message"]), "Lost the connection to JBL Go 3")
	})
	d.blue.Return(jbl)
	d.blue.Reconnect(jbl)
	d.until("it to play again", func(st object) bool { return st["state"] == "playing" })
	if now := d.sound.State().Default; now != onJBL {
		t.Errorf("the sound goes to %s", now)
	}

	d.blue.Leave(jbl)
	d.until("the end", func(st object) bool { return st["state"] == "error" })
	d.cast("status").Want(0, "error  (the Bluetooth connection to \"JBL Go 3\" ended. This computer's sound doesn't go there any more)\n▶  1. This computer's sound\n", "")
	s := d.sound.State()
	if s.Default != soundserver.Speakers || s.Streams[soundserver.Player] != soundserver.Speakers {
		t.Errorf("the sound goes to %s, the player to %s", s.Default, s.Streams[soundserver.Player])
	}
	d.quiet(60)
	// Back again, it's tried again with the button that plays
	d.blue.Return(jbl)
	d.cast("toggle").Want(0, "", "")
	d.until("it to play again", func(st object) bool { return st["state"] == "playing" })
	d.cast("stop").Want(0, "", "")
	d.cast("status").Want(0, "nothing queued\n", "")
}

// What the person set up is theirs: a speaker that was connected stays connected, one that's this computer's
// output already is left alone, and an output that they choose meanwhile is kept.
func TestWhatThePersonDid(t *testing.T) {
	connected := func(s *bluez.Device) { paired(s); s.Connected = true }
	t.Run("connected it", func(t *testing.T) {
		d := newDesk(t, speaker(connected))
		d.sound.Run("set-default-sink", soundserver.Speakers)
		d.plays(over("JBL Go 3")...)
		d.cast("stop").Want(0, "", "")
		if s := d.sound.State(); s.Default != soundserver.Speakers || !d.blue.Device(jbl).Connected {
			t.Errorf("the sound goes to %s, connected: %v", s.Default, d.blue.Device(jbl).Connected)
		}
	})
	t.Run("chose it", func(t *testing.T) {
		d := newDesk(t, speaker(connected))
		d.sound.Run("set-default-sink", onJBL)
		d.Rimokon(over("JBL Go 3")...).Want(0, "This computer's sound goes to JBL Go 3 already. Rimokon didn't choose it, and leaves it as it is\n", "")
		d.cast("stop").Want(0, "", "")
		if s := d.sound.State(); s.Default != onJBL || !d.blue.Device(jbl).Connected || len(d.blue.Log()) > 0 {
			t.Errorf("the sound goes to %s, connected: %v, Bluetooth was asked %q", s.Default, d.blue.Device(jbl).Connected, d.blue.Log())
		}
	})
	t.Run("chose another", func(t *testing.T) {
		d := newDesk(t, speaker(paired))
		d.plays(over("JBL Go 3")...)
		d.sound.Plug(soundserver.Output{Name: "headset", Priority: 1, Volume: 50})
		d.sound.Run("set-default-sink", "headset")
		d.until("that to be said", func(st object) bool {
			return st["message"] == "Another sound output was chosen on this computer. JBL Go 3 stays connected until you end it"
		})
		// Asked again, it has the sound again, and gives it back to what the person chose
		d.plays(over("JBL Go 3")...)
		if s := d.sound.State(); s.Default != onJBL || s.Streams[soundserver.Player] != onJBL {
			t.Errorf("asked again, the sound goes to %s, the player to %s", s.Default, s.Streams[soundserver.Player])
		}
		d.quiet(60)
		d.cast("stop").Want(0, "", "")
		if s := d.sound.State(); s.Default != "headset" || d.blue.Device(jbl).Linked {
			t.Errorf("the sound goes to %s, connected: %v", s.Default, d.blue.Device(jbl).Linked)
		}
	})
}

// Ctrl-C ends what the command began, also in the middle.
func TestCtrlC(t *testing.T) {
	d := newDesk(t, speaker(func(s *bluez.Device) { s.PairWaits = make(chan struct{}) })).patient()
	p := d.Start(over("JBL Go 3")...)
	d.Until("the command to say that it pairs", func() bool { return strings.Contains(p.Out(), "Pairing with JBL Go 3") })
	p.CtrlC()
	r := p.Wait()
	if r.Code != -2 || !strings.HasSuffix(r.Err, "interrupted. This computer's sound goes where it went before\n") {
		t.Errorf("exit %d, %q", r.Code, r.Err)
	}
	d.asItWas()
	d.cast("status").Want(0, "nothing queued\n", "")
}

// A mistake in the words is said (exit 2), and does nothing: this computer's sound must not go to the TV over
// the network instead.
func TestMistakes(t *testing.T) {
	d := newDesk(t, speaker(paired))
	const use = "use: rimokon cast --audio desktop --bluetooth [NAME]"
	for _, c := range []struct {
		args []string
		says string
	}{
		{over("JBL", "Go", "3"), `put one with spaces in quotes: --bluetooth "JBL Go 3"`},
		{over("JBL Go 3", "--all"), "--bluetooth is for one TV or speaker; " + use},
		{over("JBL Go 3", "--speakers", "kitchen"), "--bluetooth is for one TV or speaker; " + use},
		{over("JBL Go 3", "--at", "1:00"), "--at doesn't go with --bluetooth; " + use},
		{[]string{"cast", "--audio", "desktop", "--at=90", "--bluetooth"}, "--at doesn't go with --bluetooth; " + use},
		{over(""), "the name after --bluetooth is empty"},
		{[]string{"cast", "film.mp4", "--bluetooth"}, "--bluetooth sends this computer's sound, and nothing else; " + use},
		{[]string{"cast", "--bluetooth", "JBL Go 3"}, "--bluetooth sends this computer's sound, and nothing else; " + use},
		{[]string{"cast", "add", "--audio", "desktop", "--bluetooth"}, "this computer's sound over Bluetooth can't wait in the queue; " + use},
	} {
		d.refuses(2, []string{c.says}, c.args...)
	}
	d.refuses(1, []string{"no TV is set up. Give the name that Bluetooth shows for the speaker or TV"}, over()...)
	if log := d.blue.Log(); len(log) > 0 {
		t.Errorf("Bluetooth was asked %q", log)
	}
}
