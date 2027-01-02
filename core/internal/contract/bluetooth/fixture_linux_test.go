// Package bluetooth is the contract of rimokon cast --audio desktop --bluetooth: this computer's sound to a
// Bluetooth speaker, or to an LG TV with Sound Share, and everything as it was afterwards.
//
// The real program runs with a system bus of the test's own, and on it stand-ins for Linux's Bluetooth
// service and for logind (sim/bluez, sim/logind). Its pactl asks a stand-in for the sound server
// (sim/soundserver), and the TV is the LG simulator. Nothing reaches this computer's Bluetooth or sound.
//
// What a speaker is, and how a command ends for it, is in speaker_linux_test.go; a TV in tv_linux_test.go; what
// else the cast service does meanwhile in service_linux_test.go.
package bluetooth

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
	"github.com/eyadsibai/rimokon/core/internal/sim/bluez"
	"github.com/eyadsibai/rimokon/core/internal/sim/logind"
	"github.com/eyadsibai/rimokon/core/internal/sim/soundserver"
)

func TestMain(m *testing.M) {
	contract.Main(m, contract.Programs{"pactl": soundserver.Pactl, "systemd-inhibit": logind.Inhibit, "ffprobe": ffprobe})
}

var strict = os.Getenv("RIMOKON_CONTRACT_STRICT") != ""

const (
	jbl    = "5C:FB:7C:11:22:33"
	other  = "5C:FB:7C:44:55:66"
	onJBL  = "bluez_output.5C_FB_7C_11_22_33.1"
	record = "state/cast/bluetooth.json" // what has to be put back
	prefix = "rimokon: "                 // how an error begins
)

// object is a JSON object, as a remote reads the cast's state.
type object = map[string]any

// desk is a computer with Bluetooth and sound, and what's around it.
type desk struct {
	*contract.Home
	t     *testing.T
	blue  *bluez.Sim
	sound *soundserver.Server
	sleep *logind.Sim
}

// speaker is one that's new to this computer, and in pairing mode.
func speaker(change ...func(*bluez.Device)) bluez.Device {
	d := bluez.Device{Address: jbl, Name: "JBL Go 3", Class: bluez.Speaker}
	for _, c := range change {
		c(&d)
	}
	return d
}

func paired(d *bluez.Device) { d.Kept, d.Paired = true, true }

// newDesk is a computer whose Bluetooth has these devices around it. Nothing waits longer than a twentieth of
// what a person would (patient).
func newDesk(t *testing.T, devices ...bluez.Device) *desk {
	t.Helper()
	return newDeskWith(t, bluez.Options{Devices: devices})
}

func newDeskWith(t *testing.T, opts bluez.Options) *desk {
	t.Helper()
	t.Parallel()
	return desktop(t, opts)
}

func desktop(t *testing.T, opts bluez.Options) *desk {
	t.Helper()
	contract.Need(t, dbustest.Daemon() != "", "no dbus-daemon, for a system bus of the test's own")
	h := contract.New(t).With("RIMOKON_DLNA_PORT="+strconv.Itoa(contract.FreePort(t)), "RIMOKON_CAST_HWENC=off", "RIMOKON_TEST_BLUETOOTH_PACE=0.05")
	d := &desk{Home: h, t: t}
	for _, program := range []string{"pactl", "systemd-inhibit", "ffprobe"} {
		h.Install(program)
	}
	bus := dbustest.Start(t, h.Path("run/bus"), strict)
	var err error
	if d.sound, err = soundserver.Start(h.Path("run")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.sound.Close)
	opts.Sound = d.sound
	if d.blue, err = bluez.Start(bus.Address, opts); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.blue.Close)
	if d.sleep, err = logind.Start(bus.Address); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.sleep.Close)
	t.Cleanup(func() { h.Rimokon("cast", "quit") })
	return d
}

// patient has the program wait as long as half of what it does for a person, where the test ends the wait.
func (d *desk) patient() *desk {
	d.Home = d.With("RIMOKON_TEST_BLUETOOTH_PACE=0.5")
	return d
}

func (d *desk) cast(args ...string) *contract.Result {
	return d.Rimokon(append([]string{"cast"}, args...)...)
}

// over is the command, for a device's name or the TV that it means.
func over(name ...string) []string {
	return append([]string{"cast", "--audio", "desktop", "--bluetooth"}, name...)
}

// plays has the sound go to a device, and waits until it does.
func (d *desk) plays(args ...string) {
	d.t.Helper()
	if r := d.Rimokon(args...); r.Code != 0 || r.Err != "" || !strings.Contains(r.Out, "This computer's sound plays on ") {
		d.t.Fatalf("%q: exit %d, %q, %q", args, r.Code, r.Out, r.Err)
	}
}

// refuses has the command fail with these words, in one line, and this computer as it was.
func (d *desk) refuses(code int, words []string, args ...string) {
	d.t.Helper()
	r := d.Rimokon(args...)
	if r.Code != code || strings.Count(r.Err, "\n") != 1 {
		d.t.Errorf("%q: exit %d, %q, %q", args, r.Code, r.Out, r.Err)
	}
	for _, w := range words {
		if !strings.Contains(r.Err, w) {
			d.t.Errorf("%q says %q, without %q", args, r.Err, w)
		}
	}
	d.noNames()
	d.asItWas()
}

// noNames is that the log, which goes into bug reports, names no Bluetooth device: some are a neighbour's.
func (d *desk) noNames() {
	d.t.Helper()
	log, err := os.ReadFile(d.Path("state/rimokon/rimokon.log"))
	if err != nil || !strings.Contains(string(log), "cast: exit ") {
		d.t.Errorf("no line in the log about the command: %v\n%s", err, log)
	}
	for _, line := range strings.Split(string(log), "\n") {
		for _, name := range []string{"JBL", "Soundbar", "Our TV", "webOS", jbl, other} {
			if strings.Contains(line, name) {
				d.t.Errorf("the log has %q: %s", name, line)
			}
		}
	}
}

// asItWas is that this computer's sound goes where it went, nothing plays louder than before, nothing is
// connected that wasn't, and nothing is left to put back.
func (d *desk) asItWas() {
	d.t.Helper()
	s := d.sound.State()
	if s.Default != soundserver.Speakers || s.Streams[soundserver.Player] != soundserver.Speakers || len(s.Paused) > 0 {
		d.t.Errorf("the sound goes to %s, the player to %s, paused: %q", s.Default, s.Streams[soundserver.Player], s.Paused)
	}
	d.quiet(60)
	if on := d.blue.Linked(); len(on) > 0 {
		d.t.Errorf("still connected: %q", on)
	}
	if _, err := os.Stat(d.Path(record)); err == nil {
		d.t.Error("a note of what's to be put back is left")
	}
	if d.blue.Searching() || d.blue.Agents() > 0 {
		d.t.Errorf("it searches: %v, and answers for %d pairings", d.blue.Searching(), d.blue.Agents())
	}
	d.onlyItsOwn()
}

// quiet is that nothing has played louder than this anywhere.
func (d *desk) quiet(most int) {
	d.t.Helper()
	for name, loud := range d.sound.State().Loudest {
		if loud > most {
			d.t.Errorf("%s played at %d %%", name, loud)
		}
	}
}

// onlyItsOwn is that BlueZ was asked nothing about a device that the person didn't name, and nothing that
// takes a pairing away, answers for other programs, or connects more of a device than its sound.
func (d *desk) onlyItsOwn() {
	d.t.Helper()
	for _, asked := range d.blue.Log() {
		method, address, _ := strings.Cut(asked, " ")
		if address == other || slices.Contains([]string{"RemoveDevice", "RequestDefaultAgent", "Connect"}, method) {
			d.t.Errorf("Bluetooth was asked to %s", asked)
		}
	}
}

// state is what cast status --json says.
func (d *desk) state() object {
	d.t.Helper()
	r := d.cast("status", "--json")
	var st object
	if err := json.Unmarshal([]byte(r.Out), &st); err != nil || r.Code != 0 || r.Err != "" {
		d.t.Fatalf("cast status --json: %v, exit %d, %q", err, r.Code, r.Err)
	}
	return st
}

// until waits for a state of the cast.
func (d *desk) until(what string, is func(st object) bool) (st object) {
	d.t.Helper()
	d.Within(30*time.Second, what, func() bool { st = d.state(); return is(st) })
	return st
}

// ffprobe says of every file that it's an MP3 that lasts three minutes.
func ffprobe([]string) int {
	os.Stdout.WriteString(`{"format": {"format_name": "mp3", "duration": "180"}, "streams": [{"codec_type": "audio", "codec_name": "mp3", "channels": 2}]}`)
	return 0
}
