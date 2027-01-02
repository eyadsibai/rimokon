package bluetooth

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/bluez"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	sonossim "github.com/eyadsibai/rimokon/core/internal/sim/sonos"
	"github.com/eyadsibai/rimokon/core/internal/sim/soundserver"
)

const kitchen = "bluez_output.5C_FB_7C_44_55_66.1"

func second(d *bluez.Device) { d.Address, d.Name = other, "Kitchen" }

// kill ends the cast service as a crash does, or the kernel when the memory is full.
func (d *desk) kill() {
	d.t.Helper()
	c, err := net.Dial("unix", d.Path("run/cast/control.sock"))
	if err != nil {
		d.t.Fatal(err)
	}
	defer c.Close()
	raw, err := c.(*net.UnixConn).SyscallConn()
	if err != nil {
		d.t.Fatal(err)
	}
	var who *syscall.Ucred
	if e := raw.Control(func(fd uintptr) { who, err = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED) }); e != nil || err != nil {
		d.t.Fatal(e, err)
	}
	if err := syscall.Kill(int(who.Pid), syscall.SIGKILL); err != nil {
		d.t.Fatal(err)
	}
	d.Until("the service to be gone", func() bool { return syscall.Kill(int(who.Pid), 0) != nil })
}

// A service that was killed can't put anything back. The status says so, and both stop and the next service
// do it.
func TestAKilledService(t *testing.T) {
	for _, c := range []struct {
		name string
		does func(d *desk)
	}{
		{"stop", func(d *desk) { d.cast("stop").Want(0, "", "") }},
		{"the next service", func(d *desk) {
			d.cast("clear").Want(0, "", "")
			d.Until("the sound to be here again", func() bool { return d.sound.State().Default == soundserver.Speakers && len(d.blue.Linked()) == 0 })
			d.cast("stop").Want(0, "", "")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDesk(t, speaker(paired))
			d.plays(over("JBL Go 3")...)
			d.kill()
			if now := d.sound.State().Default; now != onJBL {
				t.Fatalf("the sound goes to %s", now)
			}
			d.cast("status").Want(0, "nothing queued\n", prefix+"this computer's sound may still go to JBL Go 3, as Rimokon was ended before it could put it back. To put it back: rimokon cast stop\n")
			c.does(d)
			d.asItWas()
		})
	}
}

// The next service may not be able to either: the sound server is being restarted, say. Then that's said too, and the
// next stop does it, and doesn't only say how it went before.
func TestAKilledServicesSoundStaysAway(t *testing.T) {
	d := newDesk(t, speaker(paired, func(s *bluez.Device) { s.Connected = true }))
	d.sound.Run("set-default-sink", soundserver.Speakers)
	d.plays(over("JBL Go 3")...)
	d.kill()
	d.sound.Refuse("set-default-sink", true)
	d.cast("clear").Want(0, "", "")
	d.Until("the log to say that it couldn't", func() bool {
		log, _ := os.ReadFile(d.Path("state/rimokon/rimokon.log"))
		return strings.Contains(string(log), "couldn't put this computer's sound back")
	})
	d.cast("status").Want(0, "nothing queued\n", prefix+"this computer's sound may still go to JBL Go 3, as Rimokon was ended before it could put it back. To put it back: rimokon cast stop\n")
	d.cast("stop").Want(1, "", prefix+"this computer's sound may still go to \"JBL Go 3\": the sound server didn't take the output from before (pactl). Try again with: rimokon cast stop\n")
	d.sound.Refuse("set-default-sink", false)
	d.cast("stop").Want(0, "", "")
	if now := d.sound.State().Default; now != soundserver.Speakers {
		t.Errorf("the sound goes to %s", now)
	}
	d.cast("status").Want(0, "nothing queued\n", "")
	d.noNames()
}

// Before this computer sleeps its sound is here again: nobody hears it from a speaker that was forgotten when
// it wakes.
func TestSleep(t *testing.T) {
	d := newDesk(t, speaker(paired))
	d.plays(over("JBL Go 3")...)
	d.Until("the sleep to wait for Rimokon", func() bool { return len(d.sleep.Locks()) == 1 })
	err := d.sleep.Sleep(func() {
		if now := d.sound.State().Default; now != soundserver.Speakers || len(d.blue.Linked()) > 0 {
			t.Errorf("asleep the sound goes to %s, connected: %q", now, d.blue.Linked())
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	d.cast("status").Want(0, "stopped  (This computer went to sleep, and its sound goes where it went before)\n▶  1. This computer's sound\n", "")
	d.asItWas()
}

// The service ends as it should: everything is back before it's gone.
func TestQuit(t *testing.T) {
	d := newDesk(t, speaker(paired))
	d.plays(over("JBL Go 3")...)
	d.cast("quit").Want(0, "", "")
	d.asItWas()
	d.Until("the sleep not to wait any more", func() bool { return len(d.sleep.Locks()) == 0 }) // the program that holds it ends a moment later
}

// Another device takes over from the one before, and the sound goes back to where it was before both.
func TestAnotherDevice(t *testing.T) {
	d := newDesk(t, speaker(paired), speaker(paired, second))
	d.plays(over("JBL Go 3")...)
	d.plays(over("JBL Go 3")...) // again: nothing changes
	d.plays(over("Kitchen")...)
	if s := d.sound.State(); s.Default != kitchen || s.Streams[soundserver.Player] != kitchen || len(s.Paused) > 0 {
		t.Errorf("the sound goes to %s, the player to %s, paused: %q", s.Default, s.Streams[soundserver.Player], s.Paused)
	}
	if on := d.blue.Linked(); len(on) != 1 || on[0] != other {
		t.Errorf("connected: %q", on)
	}
	d.quiet(60)
	d.cast("stop").Want(0, "", "")
	if s := d.sound.State(); s.Default != soundserver.Speakers || len(d.blue.Linked()) > 0 {
		t.Errorf("the sound goes to %s, connected: %q", s.Default, d.blue.Linked())
	}
	want := "ConnectProfile " + jbl + ", Disconnect " + jbl + ", ConnectProfile " + other + ", Disconnect " + other
	if got := strings.Join(d.blue.Log(), ", "); got != want {
		t.Errorf("Bluetooth was asked %s, want %s", got, want)
	}
}

// Of two commands at once the later one has it, and the other says so.
func TestTwoCommandsAtOnce(t *testing.T) {
	d := newDesk(t, speaker(func(s *bluez.Device) { s.PairWaits = make(chan struct{}) }), speaker(paired, second)).patient()
	first := d.Start(over("JBL Go 3")...)
	d.Until("the first to pair", func() bool { return strings.Contains(first.Out(), "Pairing with JBL Go 3") })
	d.plays(over("Kitchen")...)
	if r := first.Wait(); r.Code != 1 || r.Err != prefix+"it was ended meanwhile, or something else was cast\n" {
		t.Errorf("the first: exit %d, %q", r.Code, r.Err)
	}
	if now := d.sound.State().Default; now != kitchen {
		t.Errorf("the sound goes to %s", now)
	}
	// The first one's Ctrl-C comes too late for it, and doesn't end the other's
	d.cast("status").WantMatch(0, `playing  live  on Kitchen over Bluetooth\n(?s).*`, "")
}

// It takes the place of what's cast, and that takes its place again. Pausing and jumping are for the player that
// plays here.
func TestWithAQueue(t *testing.T) {
	d := newDesk(t, speaker(paired))
	tv, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Name: "Den"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	d.ConfigTOML(fmt.Sprintf("default = 'den'\n[tv.den]\nkind = 'dlna'\nhost = %s\n", contract.TOMLString(tv.Host())))
	d.File("song.mp3", "music", 0o600)
	song := func(st object) bool { return st["state"] == "playing" && st["title"] == "song.mp3" }

	d.cast(d.Path("song.mp3")).Want(0, "", "")
	d.until("the song to play on the TV", song)
	d.plays(over("JBL Go 3")...)
	d.Until("the TV to stop", func() bool { return tv.State().State == "STOPPED" })
	const cant = prefix + "this computer's sound over Bluetooth can only be stopped: rimokon cast stop. To pause it, pause what plays here\n"
	for _, args := range [][]string{{"pause"}, {"toggle"}, {"seek", "10"}, {"next"}, {"remove", "1"}} {
		d.cast(args...).Want(1, "", cant)
	}
	if now := d.sound.State().Default; now != onJBL {
		t.Errorf("the sound goes to %s", now)
	}

	d.cast(d.Path("song.mp3")).Want(0, "", "")
	d.until("the song to play again", song)
	d.asItWas()

	// Ended, the queue from before is there for resume
	d.plays(over("JBL Go 3")...)
	d.cast("stop").Want(0, "", "")
	d.cast("resume").Want(0, "", "")
	d.until("the song to go on", song)
	d.asItWas()
}

// The speakers that a song was on play with whom they did before, as soon as the sound goes to Bluetooth (#139).
func TestAfterSpeakers(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	d := newDesk(t, speaker(paired))
	var rooms []*sonossim.Sim
	var settings string
	port := sonossim.FreePort
	for _, name := range []string{"Bath", "Den"} {
		var taken []int
		if port != sonossim.FreePort {
			taken = append(taken, port)
		}
		room, err := sonossim.Start(sonossim.Options{Host: contract.Loopback(t, taken...), Port: port, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { room.Close() })
		port = room.Port()
		rooms = append(rooms, room)
		settings += fmt.Sprintf("[speaker.%s]\nkind = 'sonos'\nhost = %s\n", strings.ToLower(name), contract.TOMLString(room.Host()))
	}
	house := sonossim.House(rooms...)
	d.Home = d.With(fmt.Sprintf("RIMOKON_SONOS_PORT=%d", port))
	d.ConfigTOML(settings)
	d.File("song.mp3", "music", 0o600)

	d.cast("--speakers", "den,bath", "--yes", d.Path("song.mp3")).Want(0, "", "")
	d.until("the song to play in both rooms", func(st object) bool { return st["state"] == "playing" })
	if got := house.Groups(); got != "Den+Bath" {
		t.Errorf("the rooms play as %s", got)
	}
	d.plays(over("JBL Go 3")...)
	d.Until("each room to be on its own again", func() bool { return house.Groups() == "Bath, Den" })
	stays := func() {
		t.Helper()
		if now := d.sound.State().Default; now != onJBL {
			t.Errorf("the sound goes to %s", now)
		}
	}
	stays()
	d.cast("vol", "20").Want(1, "", "rimokon: the sound goes over Bluetooth now: this computer's volume keys turn it up and down\n")

	// Both rooms' next song ends that. It's asked about first, and until somebody has said yes the sound goes on
	d.cast("add", "--speakers", "den,bath", d.Path("song.mp3")).Want(3, "", "rimokon: den and bath play together until this is over. To go on, add --yes\n")
	stays()
	d.cast("add", "--speakers", "den,bath", "--yes", d.Path("song.mp3")).Want(0, "", "")
	d.until("the song to play in both rooms again", func(st object) bool { return st["state"] == "playing" && st["speakers"] != nil })
	d.asItWas()

	// A room that doesn't go back to its group does so with the next stop, also when that ends this sound
	bath := func(hangsUpAt object) {
		t.Helper()
		if err := rooms[0].Set(object{"garbled": hangsUpAt}); err != nil {
			t.Fatal(err)
		}
	}
	bath(object{"BecomeCoordinatorOfStandaloneGroup": "hangup"})
	if stop := d.cast("stop"); stop.Code != 0 || !strings.Contains(stop.Out, "to try now, run: rimokon cast stop") {
		t.Errorf("exit %d: %q %s", stop.Code, stop.Out, stop.Err)
	}
	d.plays(over("JBL Go 3")...)
	bath(object{})
	if got := house.Groups(); got != "Den+Bath" {
		t.Errorf("the rooms play as %s", got)
	}
	d.cast("stop").Want(0, "", "")
	d.Until("each room to be on its own again", func() bool { return house.Groups() == "Bath, Den" })
	d.asItWas()
}

// What it would do is said without doing it. A name never gets into a plan, which people show to others.
func TestPlan(t *testing.T) {
	d := newDesk(t, speaker(paired))
	plan := func(code int, args ...string) (p struct {
		Targets []struct{ Role, Name, Mode, Capability string }
		Error   string
	}) {
		t.Helper()
		r := d.Rimokon(args...)
		if err := json.Unmarshal([]byte(r.Out), &p); err != nil || r.Code != code || strings.Contains(r.Out, "JBL") {
			t.Fatalf("%q: exit %d, %q, %q", args, r.Code, r.Out, r.Err)
		}
		return p
	}
	how := func(name ...string) []string {
		return append([]string{"cast", "--plan", "--json", "--audio", "desktop", "--bluetooth"}, name...)
	}
	if p := plan(0, how("JBL Go 3")...); len(p.Targets) != 1 || p.Targets[0].Role != "bluetooth" || p.Targets[0].Mode != "bluetooth" {
		t.Errorf("a speaker: %+v", p)
	}
	plan(1, how()...) // no TV is set up
	d.ConfigTOML("default = 'living'\n[tv.living]\nkind = 'lg'\nhost = '127.0.0.1'\n[tv.den]\nkind = 'dlna'\nhost = '127.0.0.1'\n")
	if p := plan(0, how()...); len(p.Targets) != 1 || p.Targets[0].Name != "living" || p.Targets[0].Mode != "bluetooth" {
		t.Errorf("an LG: %+v", p)
	}
	if p := plan(0, how("JBL Go 3")...); len(p.Targets) != 1 || p.Targets[0].Role != "bluetooth" {
		t.Errorf("a speaker, with a TV in the settings: %+v", p)
	}
	if p := plan(0, append([]string{"-t", "living"}, how("JBL Go 3")...)...); len(p.Targets) != 1 || p.Targets[0].Name != "living" {
		t.Errorf("an LG by the name that's given: %+v", p)
	}
	if p := plan(2, append([]string{"-t", "den"}, how()...)...); len(p.Targets) != 1 || p.Targets[0].Capability != "unsupported" || p.Error == "" {
		t.Errorf("another kind: %+v", p)
	}
	plan(2, how("JBL", "Go", "3")...)
	d.asItWas()
	if log := d.blue.Log(); len(log) > 0 {
		t.Errorf("Bluetooth was asked %q", log)
	}
}

// The doctor says whether it can work here, and what's missing. Few people need it, so that's no fault.
func TestDoctor(t *testing.T) {
	d := newDesk(t, speaker(paired))
	says := func(line string) {
		t.Helper()
		if r := d.Rimokon("doctor"); !strings.Contains(r.Out, "\nbluetooth:\n  "+line+"\n") {
			t.Errorf("the doctor says %q, without %q", r.Out, line)
		}
	}
	says("✓ this computer's sound: can go to a speaker, or to a TV that takes it")
	d.blue.Power(false)
	says("- this computer's sound: Bluetooth is off on this computer  → turn it on, then try again")
	d.asItWas()
}
