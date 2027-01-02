package bluetooth

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/sim/bluez"
	"github.com/eyadsibai/rimokon/core/internal/sim/soundserver"
)

func contains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%q isn't in %q", want, got)
		}
	}
}

// with is a speaker changed by these.
func with(changes ...func(*bluez.Device)) []bluez.Device {
	d := aSpeaker()
	for _, change := range changes {
		change(&d)
	}
	return []bluez.Device{d}
}

func paired(d *bluez.Device) { d.Paired = true }

var output1 = (&bluez.Device{Address: speaker}).Output()

// A speaker in pairing mode gets this computer's sound, no louder than it was, and at the end everything
// is as before.
func TestASpeaker(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with()})
	r := w.start(Plan{Name: "JBL Go 3"})
	if s := w.step(Looking); !strings.Contains(s.Message, "pairing mode") {
		t.Errorf("looking: %q", s.Message)
	}
	if s := w.step(Playing); s.Device != "JBL Go 3" || s.Volume != 60 || s.Message != "" {
		t.Errorf("it plays: %+v", s)
	}
	now := w.sound.State()
	if now.Default != output1 || now.Streams[soundserver.Player] != output1 {
		t.Errorf("the sound goes to %s, the player to %s", now.Default, now.Streams[soundserver.Player])
	}
	if now.Loudest[output1] != 60 {
		t.Errorf("it was at %d %% there", now.Loudest[output1])
	}
	if name, left := Left(w.file); !left || name != "JBL Go 3" {
		t.Errorf("noted for after a crash: %q, %v", name, left)
	}
	r.End()
	if why := w.ends(r); why != "" {
		t.Error(why)
	}
	w.asItWas()
	want := []string{"SetDiscoveryFilter", "StartDiscovery", "StopDiscovery", "Pair " + speaker, "ConnectProfile " + speaker, "Disconnect " + speaker}
	if got := w.blue.Log(); !slices.Equal(got, want) {
		t.Errorf("Bluetooth was asked %q", got)
	}
	if d := w.blue.Device(speaker); !d.Paired || d.Linked {
		t.Errorf("it's paired: %v, connected: %v", d.Paired, d.Linked)
	}
}

// What a person types is a device's name, as it's shown or nearly so, or its address. One that's paired is
// connected without a search, which would need it in pairing mode.
func TestNames(t *testing.T) {
	for _, name := range []string{"Kitchen", "JBL Go 3", "jbl go-3", speaker, strings.ToLower(speaker)} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, bluez.Options{Devices: with(paired, func(d *bluez.Device) { d.Alias = "Kitchen" })})
			if shown := w.plays(Plan{Name: name}).State().Device; shown != "Kitchen" {
				t.Errorf("it's called %q", shown)
			}
			if got := w.blue.Log(); !slices.Equal(got, []string{"ConnectProfile " + speaker}) {
				t.Errorf("Bluetooth was asked %q", got)
			}
		})
	}
}

// Whoever is near can give a device any name, also another's address. An address means the device that has it.
func TestANameThatIsAnAddress(t *testing.T) {
	const impostor = "5C:FB:7C:00:00:02"
	for how, known := range map[string]func(*bluez.Device){"paired": paired, "found by a search": func(*bluez.Device) {}} {
		for _, called := range []string{speaker, strings.ReplaceAll(speaker, ":", "-")} {
			t.Run(how+" "+called, func(t *testing.T) {
				fake := bluez.Device{Address: impostor, Name: called, Class: bluez.Speaker}
				known(&fake)
				w := newWorld(t, bluez.Options{Devices: append(with(func(d *bluez.Device) { d.FoundAfter = 200 * time.Millisecond }), fake)})
				w.plays(Plan{Name: called})
				if w.blue.Device(impostor).Linked || !w.blue.Device(speaker).Connected {
					t.Errorf("it took the wrong one; Bluetooth was asked %q", w.blue.Log())
				}
			})
		}
	}
	t.Run("the one that's meant isn't here", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: []bluez.Device{{Address: impostor, Name: speaker, Class: bluez.Speaker, Paired: true}}})
		w.pace.search = short
		contains(t, w.ends(w.start(Plan{Name: speaker})), "no Bluetooth device called")
		if w.blue.Device(impostor).Linked {
			t.Error("it connected the other one")
		}
		w.asItWas()
	})
}

// Without Bluetooth, or a sound server that takes part in it, nothing is touched and the reason is said.
func TestNoBluetoothHere(t *testing.T) {
	for name, x := range map[string]struct {
		opts bluez.Options
		want error
	}{
		"no adapter":    {bluez.Options{NoAdapter: true}, ErrNoAdapter},
		"off":           {bluez.Options{Off: true}, ErrOff},
		"blocked":       {bluez.Options{Blocked: true}, ErrBlocked},
		"without sound": {bluez.Options{NoSound: true}, ErrNoSound},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, x.opts)
			w.pace.sound = short
			if err := Check(context.Background()); err != x.want {
				t.Errorf("the check says %v", err)
			}
			r := w.start(Plan{Name: "JBL Go 3", TV: &tv{t: t}})
			if s := w.step(Ended); s.Err != x.want {
				t.Errorf("the route says %v", s.Err)
			}
			<-r.Done()
			if changes := w.sound.State().Changes; len(changes) > 0 || len(w.blue.Log()) > 0 {
				t.Errorf("it changed %q and %q", changes, w.blue.Log())
			}
		})
	}
	t.Run("no service", func(t *testing.T) {
		w := newWorld(t, bluez.Options{})
		if err := Check(context.Background()); err != nil {
			t.Errorf("with one the check says %v", err)
		}
		w.blue.Close()
		if err := Check(context.Background()); err != ErrNoService {
			t.Errorf("without BlueZ: %v", err)
		}
		w.bus.Stop()
		if err := Check(context.Background()); err != ErrNoService {
			t.Errorf("without a bus: %v", err)
		}
	})
}

// A search that ends without the device says so, and names what did answer: speakers, not phones, nor what
// was only heard over Low Energy.
func TestNotFound(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: []bluez.Device{
		{Address: "00:00:00:00:00:01", Name: "Someone's phone", Class: bluez.Phone},
		{Address: "00:00:00:00:00:02", Name: "Beacon"},
		{Address: "00:00:00:00:00:03", Name: "Soundbar", Class: bluez.Speaker},
		{Address: speaker, Name: "JBL Go 3", Class: bluez.Speaker, Kept: true, Open: func() bool { return false }},
	}})
	w.pace.search = short
	why := w.ends(w.start(Plan{Name: "JBL Go 3"}))
	contains(t, why, `no Bluetooth device called "JBL Go 3" answered`, "pairing mode", `These answered: "Soundbar"`)
	if strings.Contains(why, "phone") || strings.Contains(why, "Beacon") {
		t.Error(why)
	}
	w.asItWas()
	if log := strings.Join(w.blue.Log(), " "); strings.Contains(log, "Pair") || strings.Contains(log, "Connect") {
		t.Error(log)
	}
}

// Two with the same name can't be told apart: their addresses are said, and either is taken by it.
func TestTwins(t *testing.T) {
	other := "5C:FB:7C:00:00:02"
	w := newWorld(t, bluez.Options{Devices: append(with(), bluez.Device{Address: other, Name: "JBL Go 3", Class: bluez.Speaker, FoundAfter: 20 * time.Millisecond},
		bluez.Device{Address: "4A:00:00:00:00:03", Name: "JBL Go 3"})}) // the last one over Low Energy
	w.pace.twins = time.Second
	why := w.ends(w.start(Plan{Name: "JBL Go 3"}))
	contains(t, why, `2 Bluetooth devices are called "JBL Go 3"`, speaker+" or "+other)
	r := w.plays(Plan{Name: other})
	if w.blue.Device(speaker).Paired || !w.blue.Device(other).Connected {
		t.Error("it took the wrong one")
	}
	r.End()
	w.ends(r)
	w.asItWas()
	// Of two that are paired, the one that's connected is meant
	w.blue.Change(speaker, func(d *bluez.Device) { d.Paired, d.Linked = true, true })
	w.plays(Plan{Name: "JBL Go 3"})
	if w.blue.Device(other).Linked {
		t.Error("it connected the other one")
	}
}

// What's plainly no speaker is refused before anything is asked of it.
func TestAPhone(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: []bluez.Device{{Address: speaker, Name: "Phone", Class: bluez.Phone, UUIDs: []string{"0000110a-0000-1000-8000-00805f9b34fb"}}}})
	contains(t, w.ends(w.start(Plan{Name: "phone"})), `"Phone" doesn't play sound over Bluetooth`)
	if slices.Contains(w.blue.Log(), "Pair "+speaker) {
		t.Error("it paired with it")
	}
	// Paired already, it says itself what it offers
	w.blue.Change(speaker, func(d *bluez.Device) { d.Paired, d.Class = true, bluez.Speaker })
	contains(t, w.ends(w.start(Plan{Name: "phone"})), `"Phone" doesn't play sound over Bluetooth`)
	w.asItWas()
}

func TestPairing(t *testing.T) {
	for err, want := range map[string]string{
		"AuthenticationRejected":  "refused this computer",
		"AuthenticationFailed":    "couldn't pair",
		"AuthenticationTimeout":   `nobody allowed this computer on "JBL Go 3" in time`,
		"ConnectionAttemptFailed": "doesn't answer",
	} {
		t.Run(err, func(t *testing.T) {
			w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.PairError = err })})
			contains(t, w.ends(w.start(Plan{Name: "JBL Go 3"})), want)
			w.asItWas()
		})
	}
	t.Run("an old PIN", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.PIN = "0000" })})
		w.plays(Plan{Name: "JBL Go 3"})
	})
	t.Run("allowed late", func(t *testing.T) {
		allowed := make(chan struct{})
		w := newWorld(t, bluez.Options{Devices: append(with(func(d *bluez.Device) { d.PairWaits = allowed }),
			bluez.Device{Address: "00:00:00:00:00:09", Name: "Stranger", Class: bluez.Speaker})})
		w.start(Plan{Name: "JBL Go 3"})
		contains(t, w.step(Pairing).Message, "allow this computer there")
		w.await("an agent", func() bool { return w.blue.Agents() == 1 })
		// Somebody else's device asks in the meantime
		for _, err := range w.blue.Ask("00:00:00:00:00:09", "RequestAuthorization", "") {
			if !is(err, "Rejected") {
				t.Errorf("a stranger was answered %v", err)
			}
		}
		for _, err := range w.blue.Ask(speaker, "RequestAuthorization", "") {
			if err != nil {
				t.Errorf("the named one was answered %v", err)
			}
		}
		close(allowed)
		w.step(Playing)
		if w.blue.Agents() > 0 {
			t.Error("its agent is left, once it's paired")
		}
	})
	t.Run("nobody allows it", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.PairWaits = make(chan struct{}) })})
		w.pace.pair = short
		contains(t, w.ends(w.start(Plan{Name: "JBL Go 3"})), `nobody allowed this computer on "JBL Go 3" in time`)
		w.asItWas()
		if !slices.Contains(w.blue.Log(), "CancelPairing "+speaker) {
			t.Error("the pairing goes on")
		}
	})
	t.Run("ended meanwhile", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.PairWaits = make(chan struct{}) })})
		r := w.start(Plan{Name: "JBL Go 3"})
		w.await("a pairing", func() bool { return slices.Contains(w.blue.Log(), "Pair "+speaker) })
		r.End()
		if why := w.ends(r); why != "" {
			t.Error(why)
		}
		w.asItWas()
		if d := w.blue.Device(speaker); d.Paired || !slices.Contains(w.blue.Log(), "CancelPairing "+speaker) {
			t.Errorf("paired: %v; Bluetooth was asked %q", d.Paired, w.blue.Log())
		}
	})
}

// While it pairs, the device gets what its sound needs and no more: one that calls itself a speaker mustn't
// become this computer's keyboard.
func TestWhatADeviceMayUse(t *testing.T) {
	asks := []string{bluez.HID, bluez.AudioSink, bluez.HIDOverLE, bluez.AdvancedAudio, bluez.RemoteControl, "00001105-0000-1000-8000-00805f9b34fb"}
	w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.AsksFor = asks })})
	r := w.plays(Plan{Name: "JBL Go 3"})
	if got, want := w.blue.Device(speaker).Got, []string{bluez.AudioSink, bluez.AdvancedAudio, bluez.RemoteControl}; !slices.Equal(got, want) {
		t.Errorf("it got %q", got)
	}
	r.End()
	w.ends(r)
	w.asItWas()
}

// Each question of BlueZ's has its own answer, and one that isn't expected gets a no.
func TestWhatTheAgentAnswers(t *testing.T) {
	const stranger = "00:00:00:00:00:09"
	w := newWorld(t, bluez.Options{Devices: append(with(func(d *bluez.Device) { d.PairWaits = make(chan struct{}) }),
		bluez.Device{Address: stranger, Name: "Stranger", Class: bluez.Speaker})})
	w.start(Plan{Name: "JBL Go 3"})
	w.await("an agent", func() bool { return w.blue.Agents() == 1 })
	for _, q := range []struct {
		method string
		sig    dbus.Signature
		args   []any
		yes    bool
	}{
		{"RequestAuthorization", "", nil, true},
		{"RequestConfirmation", "u", []any{uint32(123456)}, true},
		{"RequestPinCode", "", nil, true}, // speakers from before 2007
		{"AuthorizeService", "s", []any{bluez.AudioSink}, true},
		{"AuthorizeService", "s", []any{bluez.HID}, false},
		{"AuthorizeService", "s", []any{bluez.HIDOverLE}, false},
		{"AuthorizeService", "", nil, false},
		{"RequestPasskey", "", nil, false}, // and these are for keyboards
		{"DisplayPasskey", "uq", []any{uint32(123456), uint16(0)}, false},
		{"DisplayPinCode", "s", []any{"123456"}, false},
		{"SomethingNew", "", nil, false},
	} {
		for _, err := range w.blue.Ask(speaker, q.method, q.sig, q.args...) {
			if (err == nil) != q.yes || err != nil && !is(err, "Rejected") {
				t.Errorf("%s %v: the named one was answered %v", q.method, q.args, err)
			}
		}
		for _, err := range w.blue.Ask(stranger, q.method, q.sig, q.args...) {
			if !is(err, "Rejected") {
				t.Errorf("%s %v: a stranger was answered %v", q.method, q.args, err)
			}
		}
	}
}

// Any program on this computer can ask the agent while it's there. Only BlueZ gets an answer, also about the device
// that's named.
func TestTheAgentAnswersOnlyBlueZ(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.PairWaits = make(chan struct{}) })})
	w.start(Plan{Name: "JBL Go 3"})
	w.await("an agent", func() bool { return w.blue.Agents() == 1 })
	another, err := dbus.System()
	if err != nil {
		t.Fatal(err)
	}
	defer another.Close()
	named := dbus.ObjectPath("/org/bluez/hci0/dev_" + strings.ReplaceAll(speaker, ":", "_"))
	for agent, err := range w.blue.Ask(speaker, "RequestPinCode", "") {
		if err != nil {
			t.Errorf("BlueZ was answered %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		pin, err := another.Call(ctx, agent, agentPath, agentType, "RequestPinCode", "o", named)
		cancel()
		var no *dbus.Error
		if !errors.As(err, &no) {
			t.Errorf("another program was answered %q, %v", pin, err)
		}
	}
}

func TestConnecting(t *testing.T) {
	for name, x := range map[string]struct {
		change func(*bluez.Device)
		want   string // "" when it plays
	}{
		"late":            {func(d *bluez.Device) { d.ConnectAfter = 200 * time.Millisecond }, ""},
		"at the third":    {func(d *bluez.Device) { d.ConnectFails = 2 }, ""},
		"by itself":       {func(d *bluez.Device) { d.Paired, d.ComesBack = false, true }, ""},
		"output late":     {func(d *bluez.Device) { d.OutputAfter = 200 * time.Millisecond }, ""},
		"not at all":      {func(d *bluez.Device) { d.ConnectFails = 9 }, "br-connection-unknown"},
		"refused":         {func(d *bluez.Device) { d.ConnectError = "br-connection-refused" }, "connected to a phone"},
		"forgotten there": {func(d *bluez.Device) { d.ConnectError = "br-connection-key-missing" }, "doesn't know this computer any more"},
		"off":             {func(d *bluez.Device) { d.Open = func() bool { return false } }, `"JBL Go 3" doesn't answer. Switch it on`},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, bluez.Options{Devices: with(paired, x.change)})
			if x.want == "" {
				w.plays(Plan{Name: "JBL Go 3"})
				if loudest := w.sound.State().Loudest[output1]; loudest != 60 {
					t.Errorf("it was at %d %% there", loudest)
				}
				return
			}
			contains(t, w.ends(w.start(Plan{Name: "JBL Go 3"})), x.want)
			w.asItWas()
		})
	}
	t.Run("without an output", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired, func(d *bluez.Device) { d.NoOutput = true })})
		w.pace.output = short
		contains(t, w.ends(w.start(Plan{Name: "JBL Go 3"})), "connected, but this computer's sound server has no output for it")
		w.asItWas()
		if w.blue.Device(speaker).Linked {
			t.Error("it's still connected")
		}
	})
	t.Run("gone before its output came", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired, func(d *bluez.Device) { d.OutputAfter = time.Minute })})
		w.pace.output = 2 * time.Second
		r := w.start(Plan{Name: "JBL Go 3"})
		w.await("a connection", func() bool { return w.blue.Device(speaker).Linked })
		w.blue.Leave(speaker)
		contains(t, w.ends(r), `the Bluetooth connection to "JBL Go 3" ended`)
		w.asItWas()
	})
	t.Run("switched off meanwhile", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired, func(d *bluez.Device) { d.ConnectAfter = long })})
		r := w.start(Plan{Name: "JBL Go 3"})
		w.await("a connection", func() bool { return slices.Contains(w.blue.Log(), "ConnectProfile "+speaker) })
		w.blue.Power(false)
		contains(t, w.ends(r), "Bluetooth is off on this computer")
		w.asItWas()
	})
}

// What was connected before stays so, and only what Rimokon added is taken away again.
func TestConnectedBefore(t *testing.T) {
	other := "00:00:00:00:00:07"
	headphones := bluez.Device{Address: other, Name: "Headphones", Class: bluez.Speaker, Paired: true, Linked: true}
	for name, x := range map[string]struct {
		change func(*bluez.Device)
		linked bool
		log    string
	}{
		"with its sound":    {func(d *bluez.Device) { d.Paired, d.Connected = true, true }, true, ""},
		"without its sound": {func(d *bluez.Device) { d.Paired, d.Linked = true, true }, true, "DisconnectProfile"},
		"not at all":        {paired, false, "Disconnect"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, bluez.Options{Devices: append(with(x.change), headphones)})
			w.sound.Run("set-default-sink", soundserver.Speakers)
			r := w.plays(Plan{Name: "JBL Go 3"})
			if d := w.sound.State().Default; d != output1 {
				t.Errorf("the sound goes to %s", d)
			}
			r.End()
			if why := w.ends(r); why != "" {
				t.Error(why)
			}
			w.asItWas()
			if d := w.blue.Device(speaker); d.Linked != x.linked || !w.blue.Device(other).Linked {
				t.Errorf("connected: %v, the headphones: %v", d.Linked, w.blue.Device(other).Linked)
			}
			log := w.blue.Log()
			if last := log[len(log)-1]; x.log != "" && last != x.log+" "+speaker || x.log == "" && strings.Contains(strings.Join(log, " "), "Disconnect") {
				t.Errorf("Bluetooth was asked %q", log)
			}
		})
	}
}

// A person who has chosen the device already needs nothing, and keeps it.
func TestChosenAlready(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.Paired, d.Connected = true, true })})
	if d := w.sound.State().Default; d != output1 {
		t.Fatalf("the sound goes to %s", d)
	}
	r := w.start(Plan{Name: "JBL Go 3"})
	var already *Already
	if s := w.step(Ended); !errors.As(s.Err, &already) || already.Name != "JBL Go 3" {
		t.Errorf("it says %v", s.Err)
	}
	<-r.Done()
	if changes := w.sound.State().Changes; len(changes) > 0 || len(w.blue.Log()) > 0 {
		t.Errorf("it changed %q and %q", changes, w.blue.Log())
	}
}

// With one device on, another gets the sound, and then the first has it again.
func TestFromHeadphones(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: append(with(paired),
		bluez.Device{Address: "00:00:00:00:00:07", Name: "Headphones", Class: bluez.Speaker, Paired: true, Connected: true, Volume: 30})})
	before := w.sound.State().Default
	r := w.plays(Plan{Name: "JBL Go 3"})
	if s := w.sound.State(); s.Default != output1 || s.Loudest[output1] != 30 {
		t.Errorf("the sound goes to %s, and was at %d %%", s.Default, s.Loudest[output1])
	}
	r.End()
	w.ends(r)
	if d := w.sound.State().Default; d != before || !w.blue.Device("00:00:00:00:00:07").Linked {
		t.Errorf("the sound goes to %s", d)
	}
}

// The volume: never above the limit, nor above what it was; only ever down; and muted if it was.
func TestVolume(t *testing.T) {
	for name, x := range map[string]struct {
		its, limit, want int
		muted            bool
	}{
		"as it was":      {100, 0, 60, false},
		"the limit":      {100, 25, 25, false},
		"a higher limit": {100, 80, 60, false},
		"its own":        {20, 50, 20, false},
		"muted":          {100, 0, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, bluez.Options{Devices: with(paired, func(d *bluez.Device) { d.Volume = x.its })})
			if x.muted {
				w.sound.Run("set-sink-mute", soundserver.Speakers, "1")
			}
			r := w.plays(Plan{Name: "JBL Go 3", Limit: func() (int, bool) { return x.limit, x.limit > 0 }})
			if s := w.sound.State(); s.Loudest[output1] != x.want {
				t.Errorf("it was at %d %% there", s.Loudest[output1])
			}
			if x.muted {
				contains(t, r.State().Message, "muted")
			}
			r.End()
			w.ends(r)
			if o, there := w.sound.Output(output1); there && o.Muted {
				t.Error("it stays muted for the next time")
			}
		})
	}
	t.Run("muted there, by the person", func(t *testing.T) { // it stays so, and that's said at once
		w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.Paired, d.Connected = true, true })})
		w.sound.Run("set-default-sink", soundserver.Speakers)
		w.sound.Run("set-sink-mute", output1, "1")
		r := w.start(Plan{Name: "JBL Go 3"})
		contains(t, w.step(Playing).Message, "muted")
		r.End()
		w.ends(r)
		if o, _ := w.sound.Output(output1); !o.Muted {
			t.Error("at the end it isn't muted any more")
		}
	})
	t.Run("the device turns itself up", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		var up bool // once, right after its volume was set
		w.sound.Before = func(args []string) {
			if o, there := w.sound.Output(output1); there && o.Volume == 60 && !up {
				up = true
				w.sound.Turn(output1, 100)
			}
		}
		w.plays(Plan{Name: "JBL Go 3"})
		if s := w.sound.State(); s.Loudest[output1] != 60 || !up {
			t.Errorf("it was at %d %% there", s.Loudest[output1])
		}
	})
	t.Run("and once it plays", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		var up bool
		w.sound.Before = func(args []string) {
			if w.sound.State().Default == output1 && !up {
				up = true
				w.sound.Turn(output1, 100)
			}
		}
		r := w.plays(Plan{Name: "JBL Go 3"})
		if o, _ := w.sound.Output(output1); o.Volume != 60 || !up {
			t.Errorf("it's at %d %% there", o.Volume)
		}
		if v := r.State().Volume; v != 60 {
			t.Errorf("it says %d %%", v)
		}
	})
	// BlueZ knows a device's own volume some time after the sound is connected (Volume in org.bluez.MediaTransport(5)),
	// and PipeWire takes it for the output then (bluez5.hw-volume in pipewire-props(7))
	t.Run("the device tells its own later", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		w.pace.first = long
		r := w.plays(Plan{Name: "JBL Go 3"})
		w.sound.Turn(output1, 100)
		w.await("turning down", func() bool { o, _ := w.sound.Output(output1); return o.Volume == 60 })
		if v := r.State().Volume; v != 60 {
			t.Errorf("it says %d %%", v)
		}
	})
	t.Run("somebody turns it up", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		w.pace.first = 0
		w.plays(Plan{Name: "JBL Go 3"})
		w.sound.Turn(output1, 80)
		w.until("80 %", func(s State) bool { return s.Volume == 80 })
		if o, _ := w.sound.Output(output1); o.Volume != 80 {
			t.Errorf("it's at %d %%", o.Volume)
		}
	})
	t.Run("can't be read", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		w.sound.Refuse("set-sink-volume", true)
		if why := w.ends(w.start(Plan{Name: "JBL Go 3"})); why == "" {
			t.Error("it plays at a volume that nobody knows")
		}
		if loud := w.sound.State().Loudest[output1]; loud != 0 {
			t.Errorf("it was at %d %% there", loud)
		}
		w.asItWas()
	})
}

// A device may take minutes: somebody has to switch it on first, or allow this computer there. What the person does
// to this computer's sound meanwhile counts, and not how it was when they asked.
func TestWhatChangesMeanwhile(t *testing.T) {
	usb := soundserver.Output{Name: "usb", Priority: 1, Volume: 50}
	for name, x := range map[string]struct {
		usb     bool // it's the output that they have, until they change it
		change  func(*soundserver.Server)
		loudest int    // on the device
		after   string // what has the sound at the end
	}{
		"turned down":    {false, func(s *soundserver.Server) { s.Turn(soundserver.Speakers, 20) }, 20, soundserver.Speakers},
		"muted":          {false, func(s *soundserver.Server) { s.Run("set-sink-mute", soundserver.Speakers, "1") }, 0, soundserver.Speakers},
		"another output": {false, func(s *soundserver.Server) { s.Plug(usb); s.Run("set-default-sink", "usb") }, 50, "usb"},
		"unplugged":      {true, func(s *soundserver.Server) { s.Unplug("usb") }, 60, soundserver.Speakers},
	} {
		waits := map[string]func(*testing.T, *bluez.Device) (Step, func()){
			"while it's looked for": func(_ *testing.T, d *bluez.Device) (Step, func()) {
				var on atomic.Bool
				d.Open = on.Load
				return Looking, func() { on.Store(true) }
			},
			"while it pairs": func(_ *testing.T, d *bluez.Device) (Step, func()) {
				allowed := make(chan struct{})
				d.PairWaits = allowed
				return Pairing, func() { close(allowed) }
			},
		}
		for when, wait := range waits {
			t.Run(name+" "+when, func(t *testing.T) {
				var step Step
				var comes func()
				w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { step, comes = wait(t, d) })})
				if x.usb {
					w.sound.Plug(usb)
					w.sound.Run("set-default-sink", "usb")
				}
				r := w.start(Plan{Name: "JBL Go 3"})
				w.step(step)
				x.change(w.sound)
				comes()
				if s := w.until("playing", func(s State) bool { return s.Step == Playing || s.Step == Ended }); s.Step == Ended {
					t.Fatalf("it ended: %v", s.Err)
				}
				if got := w.sound.State().Loudest[output1]; got != x.loudest {
					t.Errorf("it was at %d %% there, and not at %d %%", got, x.loudest)
				}
				r.End()
				if why := w.ends(r); why != "" {
					t.Error(why)
				}
				if s := w.sound.State(); s.Default != x.after || s.Streams[soundserver.Player] != x.after {
					t.Errorf("the sound goes to %s, the player to %s", s.Default, s.Streams[soundserver.Player])
				}
			})
		}
	}
	t.Run("no output is left", func(t *testing.T) { // the last one's volume still counts
		var on atomic.Bool
		w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.Open = on.Load })})
		w.start(Plan{Name: "JBL Go 3"})
		w.step(Looking)
		w.sound.Unplug(soundserver.Speakers)
		on.Store(true)
		if s := w.until("playing", func(s State) bool { return s.Step == Playing || s.Step == Ended }); s.Volume != 60 || s.Err != nil {
			t.Errorf("it's %+v", s)
		}
	})
}

// A device that's lost for a moment goes on by itself, as loud as it was last; one that stays away ends
// it, and this computer has its sound again.
func TestGoesAway(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(paired)})
	r := w.plays(Plan{Name: "JBL Go 3"})
	w.sound.Turn(output1, 40)
	w.until("40 %", func(s State) bool { return s.Volume == 40 })
	w.blue.Leave(speaker)
	contains(t, w.step(Connecting).Message, "lost the connection to JBL Go 3")
	if d := w.sound.State().Default; d != soundserver.Speakers {
		t.Errorf("meanwhile the sound goes to %s", d)
	}
	w.blue.Return(speaker)
	w.blue.Reconnect(speaker)
	w.step(Playing)
	if s := w.sound.State(); s.Default != output1 {
		t.Errorf("the sound goes to %s", s.Default)
	}
	if o, _ := w.sound.Output(output1); o.Volume != 40 {
		t.Errorf("it's at %d %%", o.Volume)
	}
	// The sound server would give it the sound at once, and it comes at full volume
	if s := w.sound.State(); s.Loudest[output1] > 60 || s.Streams[soundserver.Player] != output1 {
		t.Errorf("it was at %d %% there, and the player is on %s", s.Loudest[output1], s.Streams[soundserver.Player])
	}
	w.blue.Leave(speaker)
	w.step(Connecting)
	r.End() // (the other wait is TestStaysAway's)
	if why := w.ends(r); why != "" {
		t.Error(why)
	}
	if d := w.sound.State().Default; d != soundserver.Speakers {
		t.Errorf("the sound goes to %s", d)
	}
}

// Muted here it comes back muted. What somebody chooses while it's gone is kept, and so is what they chose
// before.
func TestComesBackToAnotherOutput(t *testing.T) {
	back := func(w *world) {
		w.blue.Return(speaker)
		w.blue.Reconnect(speaker)
		w.step(Playing)
	}
	t.Run("muted", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		r := w.plays(Plan{Name: "JBL Go 3"})
		w.sound.Run("set-sink-mute", output1, "1")
		w.until("muted", func(s State) bool { return s.Message == "it's muted on this computer" })
		w.blue.Leave(speaker)
		w.step(Connecting)
		back(w)
		if o, _ := w.sound.Output(output1); !o.Muted || r.State().Message != "it's muted on this computer" {
			t.Errorf("muted: %v, and it says %q", o.Muted, r.State().Message)
		}
	})
	t.Run("the one before has gone", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		w.sound.Plug(soundserver.Output{Name: "usb", Priority: 1, Volume: 50})
		w.plays(Plan{Name: "JBL Go 3"})
		w.blue.Leave(speaker)
		w.step(Connecting)
		w.sound.Unplug(soundserver.Speakers)
		w.await("the output that's left to be kept", func() bool { return w.sound.State().Chosen[0] == "usb" })
		back(w)
		if s := w.sound.State(); s.Default != output1 || s.Loudest[output1] > 60 {
			t.Errorf("the sound goes to %s; it was at %d %% there", s.Default, s.Loudest[output1])
		}
	})
	for name, first := range map[string]bool{"chosen before": true, "chosen meanwhile": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, bluez.Options{Devices: with(paired)})
			w.sound.Plug(soundserver.Output{Name: "usb", Priority: 1, Volume: 50})
			w.plays(Plan{Name: "JBL Go 3"})
			if first {
				w.sound.Run("set-default-sink", "usb")
				w.step(Playing)
			}
			w.blue.Leave(speaker)
			w.step(Connecting)
			if !first {
				w.sound.Run("set-default-sink", "usb")
			}
			back(w)
			if s := w.sound.State(); s.Default != "usb" || s.Streams[soundserver.Player] != "usb" || s.Loudest[output1] > 60 {
				t.Errorf("the sound goes to %s, the player to %s; it was at %d %% there", s.Default, s.Streams[soundserver.Player], s.Loudest[output1])
			}
		})
	}
}

// A connection that comes and goes. What was lost before the device was back isn't lost once more: this
// computer would play out loud for a moment. And one that goes again just as it gets the sound is waited for
// as the first time.
func TestComesAndGoes(t *testing.T) {
	t.Run("back for a moment first", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		var waits, moment atomic.Bool
		var looks atomic.Int32
		w.sound.Before = func(args []string) {
			if args[0] == "get-sink-volume" {
				looks.Add(1)
			}
			if waits.CompareAndSwap(true, false) { // between two looks at Bluetooth
				w.blue.Return(speaker)
				w.blue.Reconnect(speaker)
				w.blue.Leave(speaker)
				moment.Store(true)
			}
		}
		w.plays(Plan{Name: "JBL Go 3"})
		w.blue.Leave(speaker)
		w.step(Connecting)
		waits.Store(true)
		w.await("moment", moment.Load)
		w.blue.Return(speaker)
		w.blue.Reconnect(speaker)
		w.step(Playing)
		since := looks.Load()
		w.await("more looks at it", func() bool { return looks.Load() > since+3 })
		w.mu.Lock()
		defer w.mu.Unlock()
		if i := slices.IndexFunc(w.states, func(s State) bool { return s.Step != Playing }); i >= 0 {
			t.Errorf("it's back, and then: %+v", w.states[i])
		}
	})
	t.Run("again as it gets the sound", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		var again atomic.Bool
		w.sound.Before = func(args []string) {
			if strings.Join(args, " ") == "set-default-sink "+output1 && again.CompareAndSwap(true, false) {
				w.blue.Leave(speaker)
			}
		}
		w.plays(Plan{Name: "JBL Go 3"})
		w.sound.Turn(output1, 40)
		w.until("40 %", func(s State) bool { return s.Volume == 40 })
		w.blue.Leave(speaker)
		w.step(Connecting)
		here := func() (n int) {
			for _, c := range w.sound.State().Changes {
				if c == "set-default-sink "+soundserver.Speakers {
					n++
				}
			}
			return n
		}
		once := here()
		again.Store(true)
		w.blue.Return(speaker)
		w.blue.Reconnect(speaker)
		w.await("sound from this computer again", func() bool { return here() > once })
		w.blue.Return(speaker)
		w.blue.Reconnect(speaker)
		w.step(Playing)
		if o, _ := w.sound.Output(output1); o.Volume != 40 || w.sound.State().Default != output1 || w.sound.State().Loudest[output1] > 60 {
			t.Errorf("it's at %d %%, and was at %d %%; the sound goes to %s", o.Volume, w.sound.State().Loudest[output1], w.sound.State().Default)
		}
	})
	t.Run("the first time", func(t *testing.T) {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		w.sound.Before = func(args []string) {
			if strings.Join(args, " ") == "set-default-sink "+output1 {
				w.blue.Leave(speaker)
			}
		}
		contains(t, w.ends(w.start(Plan{Name: "JBL Go 3"})), `the Bluetooth connection to "JBL Go 3" ended`)
		w.asItWas()
	})
}

func TestStaysAway(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(paired)})
	w.pace.back = short
	r := w.plays(Plan{Name: "JBL Go 3"})
	w.blue.Leave(speaker)
	contains(t, w.ends(r), `the Bluetooth connection to "JBL Go 3" ended`)
	s := w.sound.State()
	if s.Default != soundserver.Speakers || s.Streams[soundserver.Player] != soundserver.Speakers || s.Chosen[0] != soundserver.Speakers {
		t.Errorf("the sound: %+v", s)
	}
	if _, left := Left(w.file); left {
		t.Error("the note is left")
	}
}

// Somebody who chooses another output keeps it, also at the end.
func TestAnotherOutputIsChosen(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(paired)})
	r := w.plays(Plan{Name: "JBL Go 3"})
	w.sound.Plug(soundserver.Output{Name: "usb", Priority: 1000, Volume: 50})
	w.sound.Run("set-default-sink", "usb")
	contains(t, w.step(Playing).Message, "another sound output was chosen", "JBL Go 3")
	w.sound.Run("set-default-sink", output1)
	if s := w.step(Playing); s.Message != "" {
		t.Errorf("it's chosen again, and it says %q", s.Message)
	}
	w.sound.Run("set-default-sink", "usb")
	contains(t, w.step(Playing).Message, "another sound output was chosen")
	r.End()
	if why := w.ends(r); why != "" {
		t.Error(why)
	}
	if s := w.sound.State(); s.Default != "usb" || w.blue.Device(speaker).Linked {
		t.Errorf("the sound goes to %s, connected: %v", s.Default, w.blue.Device(speaker).Linked)
	}
}

// Without the output from before, the sound server finds another once the device is gone.
func TestTheOldOutputIsGone(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(paired)})
	w.sound.Plug(soundserver.Output{Name: "usb", Priority: 1000, Volume: 50})
	r := w.plays(Plan{Name: "JBL Go 3"})
	w.sound.Unplug(soundserver.Speakers)
	r.End()
	if why := w.ends(r); why != "" {
		t.Error(why)
	}
	if s := w.sound.State(); s.Default != "usb" {
		t.Errorf("the sound goes to %s", s.Default)
	}
}

// PulseAudio before version 14 leaves what plays where it is when another output becomes the default one.
func TestAnOldSoundServer(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.Paired, d.Connected = true, true })})
	w.sound.Ends(soundserver.Player)
	w.sound.Stays = true
	w.sound.Play("80") // on the device already, by a person's choice
	w.sound.Run("set-default-sink", soundserver.Speakers)
	w.sound.Play(soundserver.Player)
	r := w.plays(Plan{Name: "JBL Go 3"})
	if s := w.sound.State(); s.Streams[soundserver.Player] != output1 {
		t.Errorf("the player is on %s", s.Streams[soundserver.Player])
	}
	r.End()
	w.ends(r)
	w.asItWas()
	if s := w.sound.State(); s.Streams["80"] != output1 {
		t.Errorf("what was there before is on %s", s.Streams["80"])
	}
}

// A sound server that doesn't put the sound back is asked again with the next stop.
func TestTheSoundDoesntComeBack(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(func(d *bluez.Device) { d.Paired, d.Connected = true, true })})
	w.sound.Run("set-default-sink", soundserver.Speakers)
	r := w.plays(Plan{Name: "JBL Go 3"})
	w.sound.Refuse("set-default-sink", true)
	r.End()
	contains(t, w.ends(r), `this computer's sound may still go to "JBL Go 3"`, "rimokon cast stop")
	if name, left := Left(w.file); !left || name != "JBL Go 3" {
		t.Errorf("noted: %q, %v", name, left)
	}
	if err := Undo(w.file, sounds{w.sound}, nil); err == nil {
		t.Error("the second time it says that it's done")
	}
	w.sound.Refuse("set-default-sink", false)
	if err := Undo(w.file, sounds{w.sound}, nil); err != nil {
		t.Error(err)
	}
	w.asItWas()
}

// A Rimokon that crashed has left the sound where it was. The next one puts it back.
func TestAfterACrash(t *testing.T) {
	crashed := func(t *testing.T, tv *tv) *world {
		w := newWorld(t, bluez.Options{Devices: with(paired)})
		plan := Plan{Name: "JBL Go 3"}
		if tv != nil {
			plan.TV = tv
		}
		r := w.plays(plan)
		b, err := os.ReadFile(w.file)
		if err != nil {
			t.Fatal(err)
		}
		r.End()
		w.ends(r)
		// As it was when it played
		w.blue.Reconnect(speaker)
		w.sound.Run("set-default-sink", output1)
		if err := os.WriteFile(w.file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return w
	}
	t.Run("on the same day", func(t *testing.T) {
		its := &tv{t: t, shows: "netflix"}
		w := crashed(t, its)
		its.shows = bluetoothScreen
		asked := ""
		if err := Undo(w.file, sounds{w.sound}, func(name string) TV { asked = name; return its }); err != nil {
			t.Error(err)
		}
		w.asItWas()
		if w.blue.Device(speaker).Linked || asked != "living-room" || its.shows != "netflix" {
			t.Errorf("connected: %v; the TV %q shows %s", w.blue.Device(speaker).Linked, asked, its.shows)
		}
	})
	t.Run("after another start of the computer", func(t *testing.T) {
		w := crashed(t, &tv{t: t, shows: "netflix"})
		b, _ := os.ReadFile(w.file)
		os.WriteFile(w.file, []byte(strings.Replace(string(b), bootID(), "another", 1)), 0o600)
		if err := Undo(w.file, sounds{w.sound}, func(string) TV { t.Error("it asked for the TV"); return nil }); err != nil {
			t.Error(err)
		}
		w.asItWas()
		if !w.blue.Device(speaker).Linked {
			t.Error("it ended a connection that somebody else made")
		}
	})
	t.Run("with a note that says nothing", func(t *testing.T) {
		w := newWorld(t, bluez.Options{})
		if err := Undo(w.file, sounds{w.sound}, nil); err != nil {
			t.Error(err)
		}
		os.MkdirAll(strings.TrimSuffix(w.file, "/bluetooth.json"), 0o700)
		os.WriteFile(w.file, []byte("{"), 0o600)
		if err := Undo(w.file, sounds{w.sound}, nil); err != nil {
			t.Error(err)
		}
		w.asItWas()
	})
}

// A second route starts from where the first has put everything back.
func TestTheNextOne(t *testing.T) {
	other := "00:00:00:00:00:07"
	w := newWorld(t, bluez.Options{Devices: append(with(paired), bluez.Device{Address: other, Name: "Soundbar", Class: bluez.Speaker, Paired: true})})
	for _, name := range []string{"JBL Go 3", "Soundbar", "JBL Go 3"} {
		r := w.plays(Plan{Name: name})
		if on := w.blue.Device(other).Linked; on != (name == "Soundbar") || w.blue.Device(speaker).Linked == on {
			t.Errorf("%s: the other one is connected: %v", name, on)
		}
		r.End()
		w.ends(r)
		w.asItWas()
	}
}

// The wireless screen has this computer's sound on the TV already.
func TestWithTheWirelessScreen(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(paired)})
	w.sound.Plug(soundserver.Output{Name: "sink-sunshine-stereo", Priority: 1000, Volume: 100})
	w.sound.Run("set-default-sink", "sink-sunshine-stereo")
	contains(t, w.ends(w.start(Plan{Name: "JBL Go 3"})), "rimokon screen audio local")
}

// Without a sound server nothing is asked of Bluetooth.
func TestNoSoundServer(t *testing.T) {
	w := newWorld(t, bluez.Options{Devices: with(paired)})
	w.sound.Refuse("info", true)
	w.start(Plan{Name: "JBL Go 3"})
	if s := w.step(Ended); s.Err != ErrNoServer || len(w.blue.Log()) > 0 {
		t.Errorf("it says %v", s.Err)
	}
}

func TestPaceOfATest(t *testing.T) {
	if asked() != usual {
		t.Error("not the usual pace")
	}
	t.Setenv(naming.Variable("RIMOKON_TEST_BLUETOOTH_PACE"), "0.5")
	if p := asked(); p.search != usual.search/2 || p.sound != usual.sound/2 {
		t.Errorf("%+v", p)
	}
}
