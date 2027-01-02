package bluetooth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/bluez"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

const (
	soundShare = "com.webos.app.btspeakerapp"
	oled       = "38:8C:50:0A:0B:0C" // over Bluetooth
)

// tvDesk is a desk with an LG TV called living, which takes a Bluetooth connection while it shows Sound
// Share, as its manual has it.
type tvDesk struct {
	*desk
	tv *lg.Sim
}

// newTVDesk has the TV show app, and be called so over Bluetooth ("" for the name that it has on the network).
func newTVDesk(t *testing.T, app, name string) *tvDesk {
	t.Helper()
	t.Parallel()
	tv, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, Opens: lg.RealOpens})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	if name == "" {
		name = lg.DefaultName
	}
	takes := func() bool { return tv.State().App == soundShare && tv.State().Power == "Active" }
	d := desktop(t, bluez.Options{Devices: []bluez.Device{{Address: oled, Name: name, Class: bluez.TV, Open: takes}}})
	d.ConfigTOML(living(tv))
	if r := d.Rimokon("vol"); r.Code != 0 { // the first command pairs
		t.Fatalf("pairing with the TV: exit %d, %q", r.Code, r.Err)
	}
	d.set(tv, object{"clear": true, "app": app})
	return &tvDesk{d, tv}
}

// living are the settings for a TV, with more lines for it.
func living(tv *lg.Sim, more ...string) string {
	return fmt.Sprintf("default = 'living'\n[tv.living]\nkind = 'lg'\nhost = %s\n%s", contract.TOMLString(tv.Host()), strings.Join(more, "\n"))
}

func (d *desk) set(tv *lg.Sim, changes object) {
	d.t.Helper()
	if err := tv.Set(changes); err != nil {
		d.t.Fatal(err)
	}
}

// shows is what the TV has on its screen.
func (d *tvDesk) shows(app string) {
	d.t.Helper()
	if now := d.tv.State().App; now != app {
		d.t.Errorf("the TV shows %s, want %s", now, app)
	}
}

// An LG is opened for it, found by its own name, and shows at the end what it showed before: an app, or an
// input.
func TestAnLG(t *testing.T) {
	for _, before := range []string{"netflix", "com.webos.app.hdmi2"} {
		t.Run(before, func(t *testing.T) {
			d := newTVDesk(t, before, "")
			d.plays(over()...)
			d.shows(soundShare)
			if now := d.sound.State().Default; !strings.Contains(now, "38_8C_50_0A_0B_0C") {
				t.Errorf("the sound goes to %s", now)
			}
			d.cast("status").Want(0, "playing  live  on living over Bluetooth\n▶  1. This computer's sound\n", "")
			if st := d.state(); st["tv"] != "living" {
				t.Errorf("the remotes get %v", st)
			}
			// A panel that asks for everything at once hears too that there's nothing to pause
			var all struct{ Cast object }
			r := d.Rimokon("status", "--json")
			if err := json.Unmarshal([]byte(r.Out), &all); err != nil || all.Cast["tv"] != "living" || all.Cast["state"] != "playing" || all.Cast["stop_only"] != true {
				t.Errorf("status --json: %v, exit %d, %v", err, r.Code, all.Cast)
			}
			d.cast("stop").Want(0, "", "")
			d.shows(before)
			d.asItWas()
		})
	}
}

// One that showed Sound Share already goes on showing it: somebody opened it for a phone, say.
func TestAnLGThatShowsItAlready(t *testing.T) {
	d := newTVDesk(t, soundShare, "")
	d.plays(over()...)
	d.cast("stop").Want(0, "", "")
	d.shows(soundShare)
	d.asItWas()
}

// A TV whose name over Bluetooth is another one is found by that, and the message says how.
func TestAnLGByAnotherName(t *testing.T) {
	d := newTVDesk(t, "netflix", "Our TV")
	d.refuses(1, []string{`no Bluetooth device called "` + lg.DefaultName + `" answered`,
		"If living shows another name in Sound Share, give that one: rimokon -t living cast --audio desktop --bluetooth NAME"}, over()...)
	d.shows("netflix")
	for _, args := range [][]string{append([]string{"-t", "living"}, over("Our TV")...), append([]string{"living"}, over("Our TV")...)} {
		d.plays(args...)
		d.shows(soundShare)
		d.cast("stop").Want(0, "", "")
		d.shows("netflix")
	}
	// Without the TV's name it's any device, which the person sees to
	d.refuses(1, []string{`"Our TV" doesn't answer. Switch it on near this computer`}, over("Our TV")...)
	d.shows("netflix")
}

// The router may give the TV another address meanwhile, which another command finds and saves. The TV is found there at
// the end, and shows again what it showed.
func TestAnLGThatGotAnotherAddress(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	d := newTVDesk(t, "netflix", "")
	before := contract.Loopback(t, lg.Ports...)
	moves := leadsTo(t, before, d.tv.Host())
	now := living(d.tv)
	d.ConfigTOML(strings.Replace(now, d.tv.Host(), before, 1))
	d.plays(append([]string{"-t", "living"}, over(lg.DefaultName)...)...)
	d.shows(soundShare)
	moves()
	d.ConfigTOML(now)
	d.cast("stop").Want(0, "", "")
	d.shows("netflix")
	d.asItWas()
}

// leadsTo has the TV at to answer at another address too, until end is called.
func leadsTo(t *testing.T, at, to string) (end func()) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	for _, port := range []string{"3000", "3001"} {
		l, err := net.Listen("tcp", net.JoinHostPort(at, port))
		if err != nil {
			t.Fatal(err)
		}
		context.AfterFunc(ctx, func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				tv, err := net.Dial("tcp", net.JoinHostPort(to, port))
				if err != nil {
					c.Close()
					continue
				}
				context.AfterFunc(ctx, func() { c.Close(); tv.Close() })
				go func() { io.Copy(tv, c); tv.Close() }()
				go func() { io.Copy(c, tv); c.Close() }()
			}
		}()
	}
	return stop
}

// A TV that's off is turned on for it. In standby it may answer all the while, and is on only some seconds later.
func TestAnLGThatsOff(t *testing.T) {
	for _, power := range []string{"Active Standby", "off"} {
		t.Run(power, func(t *testing.T) {
			d := newTVDesk(t, "netflix", "")
			d.patient()
			d.Home = d.With("RIMOKON_TEST_NO_WOL=1") // the packet is made, and the TV turns on here
			d.ConfigTOML(living(d.tv, "mac = '"+lg.DefaultMAC+"'"))
			d.set(d.tv, object{"power": power})
			p := d.Start(over()...)
			d.Until("the TV to be told to turn on", func() bool {
				woken, _ := filepath.Glob(d.Path("state/*/lg-wake-*"))
				return len(woken) > 0 || p.Ended()
			})
			if now := d.tv.State().Power; now != power {
				t.Errorf("the TV is %s", now)
			}
			if power != "off" {
				asked := d.tv.State().Registrations
				d.Until("the TV to say a few times that it's in standby", func() bool { return d.tv.State().Registrations > asked+5 || p.Ended() })
			}
			d.set(d.tv, object{"power": "on"})
			if r := p.Wait(); r.Code != 0 || r.Err != "" || !strings.Contains(r.Out, "This computer's sound plays on living over Bluetooth") ||
				!strings.HasPrefix(r.Out, "Turning living on\nOpening Sound Share on living\n") {
				t.Fatalf("exit %d, %q, %q", r.Code, r.Out, r.Err)
			}
			d.shows(soundShare)
			d.cast("stop").Want(0, "", "")
			d.shows("netflix")
			d.asItWas()
		})
	}
}

// One with its picture off gets that back first: its Sound Share screen has the name to compare, and may ask to allow
// this computer.
func TestAnLGWithItsPictureOff(t *testing.T) {
	d := newTVDesk(t, "netflix", "")
	d.Home = d.With("RIMOKON_TEST_NO_WOL=1")
	d.ConfigTOML(living(d.tv, "mac = '"+lg.DefaultMAC+"'"))
	d.set(d.tv, object{"power": "Screen Off"})
	r := d.Rimokon(over()...)
	if r.Code != 0 || r.Err != "" || !strings.Contains(r.Out, "This computer's sound plays on living over Bluetooth") ||
		!strings.HasPrefix(r.Out, "Turning living on\nOpening Sound Share on living\n") {
		t.Fatalf("exit %d, %q, %q", r.Code, r.Out, r.Err)
	}
	if now := d.tv.State().Power; now != "Active" {
		t.Errorf("the TV is %s", now)
	}
	d.shows(soundShare)
	d.cast("stop").Want(0, "", "")
	d.shows("netflix")
	d.asItWas()
}

// One whose Turn on via Wi-Fi is off, say, stays in standby, and answers all the while.
func TestAnLGThatStaysOff(t *testing.T) {
	d := newTVDesk(t, "netflix", "")
	d.Home = d.With("RIMOKON_TEST_NO_WOL=1")
	d.ConfigTOML(living(d.tv, "mac = '"+lg.DefaultMAC+"'"))
	d.set(d.tv, object{"power": "Active Standby"})
	d.refuses(1, []string{prefix + "living is off, or can't be reached. Turn it on, then try again"}, over()...)
	d.shows("netflix")
}

// A TV that doesn't answer keeps the end waiting for a while. Who asks for the sound again meanwhile gets it, and not
// the end of the one before.
func TestAnLGAskedAgainAtTheEnd(t *testing.T) {
	d := newTVDesk(t, "netflix", "")
	d.plays(over()...)
	d.set(d.tv, object{"unanswered": []string{"ssap://com.webos.applicationManager/getForegroundAppInfo"}})
	d.blue.Leave(oled)
	d.until("the end to begin", func(st object) bool {
		to, _ := st["bluetooth"].(object)
		return to["step"] == "ending"
	})
	d.blue.Return(oled)
	again := d.Start(over()...)
	d.set(d.tv, object{"unanswered": []string{}})
	if r := again.Wait(); r.Code != 0 || !strings.Contains(r.Out, "This computer's sound plays on living over Bluetooth") {
		t.Errorf("asked again: exit %d, %q, %q", r.Code, r.Out, r.Err)
	}
	if now := d.sound.State().Default; !strings.Contains(now, "38_8C_50_0A_0B_0C") {
		t.Errorf("the sound goes to %s", now)
	}
}

// What the TV refuses is said, and this computer's sound stays here.
func TestTheTVDoesnt(t *testing.T) {
	for _, c := range []struct {
		name string
		how  object
		says []string
	}{
		{"open Sound Share", object{"errors": object{"ssap://system.launcher/launch": "401 insufficient permissions"}}, []string{prefix + "living: it didn't open Sound Share: 401 insufficient permissions"}},
		{"know this computer", object{"forget": true}, []string{prefix + "living isn't paired with Rimokon. Pair it first: rimokon -t living pair"}},
		{"turn on from standby", object{"power": "Active Standby"}, []string{prefix + "living is off, or can't be reached. Turn it on, then try again"}},
		{"turn on", object{"power": "off"}, []string{prefix + "living is off, or can't be reached. Turn it on, then try again"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newTVDesk(t, "netflix", "")
			d.set(d.tv, c.how)
			d.refuses(1, c.says, over()...)
			d.shows("netflix")
		})
	}
}

// After a crash the next service has the TV show again what it showed, too: also when the crash came before the sound
// went there.
func TestAnLGAfterACrash(t *testing.T) {
	for _, when := range []string{"while it plays", "while it pairs"} {
		t.Run(when, func(t *testing.T) {
			d := newTVDesk(t, "netflix", "")
			if when == "while it plays" {
				d.plays(over()...)
			} else {
				d.patient()
				d.blue.Change(oled, func(tv *bluez.Device) { tv.PairWaits = make(chan struct{}) })
				p := d.Start(over()...)
				d.Until("the command to say that it pairs", func() bool { return strings.Contains(p.Out(), "Pairing with") })
				defer p.Wait()
			}
			d.shows(soundShare)
			d.kill()
			d.cast("stop").Want(0, "", "")
			d.shows("netflix")
			d.asItWas()
		})
	}
}

// Bluetooth only reaches what's near. A TV that's away from home is neither turned on nor opened for it, and a plan
// says the same.
func TestAnLGAwayFromHome(t *testing.T) {
	d := newTVDesk(t, "netflix", "")
	d.Away()
	d.refuses(1, []string{"living is on a remote route, and Bluetooth only reaches what's near this computer", "give its Bluetooth name too"}, over()...)
	d.Rimokon("cast", "--plan", "--audio", "desktop", "--bluetooth").WantMatch(1, `(?s)cast\n  tv living \(lg\); .*; unsupported\n    skipped: this TV uses a remote route, and Bluetooth only reaches .*Plan incomplete\.\n`, "")
	d.shows("netflix")
	if log := d.blue.Log(); len(log) > 0 {
		t.Errorf("Bluetooth was asked %q", log)
	}
	d.asItWas()
}

// Only an LG has Sound Share. For another TV the person gives the name, and has the TV pair.
func TestAnotherKindOfTV(t *testing.T) {
	d := newDesk(t, speaker(paired))
	d.ConfigTOML("default = 'kitchen'\n[tv.kitchen]\nkind = 'dlna'\nhost = '127.0.0.1'\n")
	d.refuses(2, []string{"kitchen has no Sound Share, as an LG has. Put it into pairing mode, and give the name that Bluetooth shows for it"}, over()...)
	d.plays(over("JBL Go 3")...)
	d.cast("stop").Want(0, "", "")
	d.plays(append([]string{"-t", "kitchen"}, over("JBL Go 3")...)...)
	d.cast("stop").Want(0, "", "")
	d.asItWas()
}

// A message's picture would push Sound Share off the screen, and the sound with it.
func TestAMessageMeanwhile(t *testing.T) {
	d := newTVDesk(t, "netflix", "")
	d.Stub("ffmpeg", "exit 1")
	d.plays(over()...)
	r := d.Rimokon("message", "--", "Dinner")
	if r.Code != 1 || !strings.Contains(r.Err, "this computer's sound plays on that TV over Bluetooth, and a message would end it. End it first: rimokon cast stop") {
		t.Errorf("exit %d, %q", r.Code, r.Err)
	}
	d.shows(soundShare)
	d.cast("stop").Want(0, "", "")
	d.shows("netflix")
}
