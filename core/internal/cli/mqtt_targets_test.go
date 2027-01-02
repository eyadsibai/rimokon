package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/mqtt"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/sim/denonavr"
	simlg "github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/roku"
	simsonos "github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

func TestMQTTOnlySelectedSpeakerAndReviewedScene(t *testing.T) {
	ctx := t.Context()
	room := `default = 'different'
[tv.different]
kind='lg'
host='127.0.0.1'
[tv.den]
kind='lg'
host='127.0.0.1'
speaker='bar'
[speaker.bar]
kind='sonos'
host='127.0.0.1'
`
	home := sandbox(t, room)
	sound, err := simsonos.Start(simsonos.Options{Host: "127.0.0.1", Port: simsonos.DefaultPort})
	if err != nil {
		t.Fatal(err)
	}
	defer sound.Close()
	scene := filepath.Join(scenesDir(), "quiet")
	if err := os.MkdirAll(scenesDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scene, []byte("-s =bar vol 18\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := mqtt.Profile{Export: []mqtt.Export{{Name: "den", Kind: "tv"}, {Name: "bar", Kind: "speaker"}, {Name: "quiet", TV: "den", Kind: "scene"}}}
	devices, err := mqttTargets(p)
	if err != nil || len(devices) != 3 {
		t.Fatal("selected only", err)
	}
	if devices[0].Name != "den" || devices[1].Name != "bar" {
		t.Fatal("the default TV took over")
	}
	for _, f := range devices[0].Fields {
		if f.Key == "volume" || f.Key == "mute" {
			t.Fatal("linked speaker exported twice")
		}
	}
	if len(devices[2].Uses) != 1 || devices[2].Uses[0] != "speaker/bar" {
		t.Fatalf("reserve the scene's actual output: %v", devices[2].Uses)
	}
	speaker, sceneTarget := devices[1].Device, devices[2].Device
	if err := speaker.Set(ctx, "volume", "24"); err != nil {
		t.Fatal(err)
	}
	if got := speaker.Observe(ctx)["volume"]; got != "24" {
		t.Fatalf("read volume = %s", got)
	}
	for _, bad := range []string{"24 -s =different", "101", "-1", "00", "setup"} {
		if speaker.Set(ctx, "volume", bad) == nil {
			t.Fatal("accepted an invalid volume")
		}
	}
	if err := sceneTarget.Set(ctx, "activate", "PRESS"); err != nil || sound.State().Volume != 18 {
		t.Fatal("reviewed scene didn't reach its exact speaker", err)
	}
	if err := os.WriteFile(scene, []byte("-s =bar vol 19\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if sceneTarget.Set(ctx, "activate", "PRESS") == nil || sound.State().Volume != 18 {
		t.Fatal("changed scene ran")
	}
	rewrite(t, home, strings.ReplaceAll(room, "127.0.0.1", "127.0.0.2"))
	if speaker.Set(ctx, "volume", "28") == nil || sound.State().Volume != 18 {
		t.Fatal("a new zone inherited permission")
	}
}

func TestMQTTTVPollAndExplicitCommands(t *testing.T) {
	ctx := t.Context()
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n")
	sim, err := simlg.Start(simlg.Options{Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	allow := mqtt.Profile{Export: []mqtt.Export{{Name: "den", Kind: "tv", Apps: []string{"Plex"}}}}
	targets, err := mqttTargets(allow)
	if err != nil {
		t.Fatal(err)
	}
	tv := targets[0].Device
	tv.Observe(ctx)
	if _, known := device.Paired("lg", "den"); known == false {
		t.Fatal("invalid simulation")
	}
	if paired, _ := device.Paired("lg", "den"); paired {
		t.Fatal("poll paired a device")
	}
	if tv.Set(ctx, "mute", "ON") == nil {
		t.Fatal("unpaired control was allowed")
	}
	driver, err := device.Open(device.Config{Kind: "lg", Name: "den", Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := driver.Connect(ctx, device.PairIfNeeded)
	if err != nil {
		t.Fatal(err)
	}
	session.Close()
	if tv.Set(ctx, "volume", "22") == nil {
		t.Fatal("a new pairing inherited permission")
	}
	targets, err = mqttTargets(allow)
	if err != nil {
		t.Fatal(err)
	}
	tv = targets[0].Device
	if err := tv.Set(ctx, "volume", "22"); err != nil {
		t.Fatal(err)
	}
	if sim.State().Volume != 22 {
		t.Fatal("LG did not change")
	}
	if err := tv.Set(ctx, "app", "https://example.invalid"); err == nil {
		t.Fatal("arbitrary app allowed")
	}
	// Home Assistant disables the selector entirely when the current
	// app isn't one of the choices. It still has to be possible to open
	// an approved app when the person is looking at live TV.
	if app := tv.Observe(ctx)["app"]; app != "None" {
		t.Errorf("no usable selector from live TV: %q", app)
	}
	if tv.Set(ctx, "app", "None") == nil {
		t.Fatal("treated unknown state as a launch request")
	}
	if err := tv.Set(ctx, "app", "Plex"); err != nil {
		t.Fatal(err)
	}
	// Use the real MQTT deadline. An LG can answer over webOS while
	// its separate renderer is still silent.
	probe, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	if got := tv.Observe(probe); probe.Err() != nil || got["power"] != "ON" || got["volume"] != "22" || got["app"] != "Plex" || got["mute"] != "OFF" {
		t.Fatalf("observed only %+v", got)
	}
}

func TestMQTTRequiresExactTargetsAndSceneScope(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n[tv.den2]\nkind='lg'\nhost='127.0.0.1'\n")
	if err := os.MkdirAll(scenesDir(), 0700); err != nil {
		t.Fatal(err)
	}
	for i, line := range []string{"settings forget den", "-t =den2 mute", "cast link", "setup", "message private", "app url --params {}", "mute"} {
		if err := os.WriteFile(filepath.Join(scenesDir(), "movie"), []byte(line+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{{Kind: "tv", Name: "den"}, {Kind: "scene", Name: "movie", TV: "den"}}})
		if (err == nil) != (i == 6) {
			t.Fatalf("scene %q, error %v", line, err)
		}
	}
	for _, bad := range []string{"", "de", "all", "den+", "*"} {
		if _, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{{Kind: "tv", Name: bad}}}); err == nil {
			t.Fatal("accepted a selector")
		}
	}
}

func TestMQTTNoCastButtonsOutsideTheObservedMovie(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n")
	targets, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{{Kind: "tv", Name: "den"}}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range targets[0].Fields {
		got[f.Key] = true
	}
	for _, field := range []string{"cast", "seconds", "length", "pause_cast", "resume_cast", "stop_cast"} {
		if !got[field] {
			t.Errorf("no %s", field)
		}
	}
	// A dead player is not an invitation to create a new one.
	for _, key := range []string{"pause_cast", "resume_cast", "stop_cast"} {
		if targets[0].Device.Set(t.Context(), key, "PRESS") == nil {
			t.Fatal("controlled another session")
		}
	}
}

func TestMQTTMustBeExplicitAndAddressed(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n")
	for _, help := range [][]string{{"mqtt", "--help"}, {"help", "mqtt"}} {
		code, out, errs, _ := runRimokon(t, help...)
		if code != 0 || !strings.Contains(out, "mqtt review") || !strings.Contains(out, "withdraw") || errs != "" {
			t.Fatalf("help refused, exit %d", code)
		}
	}
	for _, args := range [][]string{{"mqtt", "pass=do-not-print"}, {"mqtt", "setup", "--token=do-not-print"}, {"mqtt", "review"}} {
		code, _, errs, _ := runRimokon(t, args...)
		if code == 0 || !strings.Contains(errs, "mqtt") || strings.Contains(errs, "do-not-print") {
			t.Fatal("unreviewed MQTT session or unsafe diagnostic", code)
		}
	}
	path := filepath.Join(config.ConfigDir(), "mqtt.json")
	if err := os.WriteFile(path, []byte(`{"broker":"mqtts://broker.example:8883","username":"ha","password":"do-not-print","export":[{"kind":"tv","name":"den"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, errs, _ := runRimokon(t, "mqtt", "review"); code != 0 || !strings.Contains(out, "den") || strings.Contains(out+errs, "do-not-print") {
		t.Fatalf("offline review: %d %s", code, errs)
	}
	if _, err := os.Stat(filepath.Join(config.StateDir(), "mqtt", "discovery.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(config.ConfigDir()), "systemd", "user", "rimokon-mqtt.service")); !os.IsNotExist(err) {
		t.Fatal("review enabled a service")
	}
}

func TestMQTTReceiverHasNoPercentageControl(t *testing.T) {
	receiver, err := denonavr.Start(denonavr.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	sandbox(t, fmt.Sprintf("[speaker.sound]\nkind='denon-avr'\nhost='%s'\nport=%d\n", receiver.Host(), receiver.Port()))
	exports, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{{Name: "sound", Kind: "speaker"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range exports[0].Fields {
		if field.Key == "volume" || field.Key == "playback" {
			t.Errorf("advertised %s on a dB-only receiver", field.Key)
		}
	}
	target := exports[0].Device
	want := receiver.State().Volume
	if target.Set(t.Context(), "volume", "50") == nil || receiver.State().Volume != want {
		t.Fatal("interpreted a percentage as dB")
	}
	if got := target.Observe(t.Context()); got["level_db"] != "-34.5 dB" || got["mute"] != "OFF" || got["volume"] != "" {
		t.Fatal("native receiver observation", got)
	}
}

// It can't be sent a video, and never says how loud it is or whether it's muted. What it does say is offered.
func TestMQTTDoesNotOfferCastOnAControlOnlyTV(t *testing.T) {
	tv, err := roku.Start(roku.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tv.Close()
	sandbox(t, fmt.Sprintf("[tv.room]\nkind='roku'\nhost='%s'\n", tv.Host()))
	exports, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{{Name: "room", Kind: "tv"}}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range exports[0].Fields {
		got = append(got, f.Key)
	}
	if want := []string{"power", "app", "playback"}; !slices.Equal(got, want) {
		t.Errorf("it offers %v, want %v", got, want)
	}
	if says := exports[0].Device.Observe(t.Context()); says["power"] != "ON" || says["app"] == "" || says["mute"] != "" {
		t.Errorf("a Roku that's on says %v", says)
	}
}

// A Fire TV offers no volume there, so it isn't asked for one by itself. A stick takes its time for each connection, and
// a look that takes too long is thrown away.
func TestMQTTLooksAtAFireTVOnce(t *testing.T) {
	tv := pairedFireTV(t)
	den := exported(t, mqtt.Export{Name: "den", Kind: "tv"})[0].Device
	before := tv.State().Authenticated
	if says := den.Observe(t.Context()); says["power"] != "ON" || says["app"] == "" {
		t.Errorf("a Fire TV that's on says %v", says)
	}
	if n := tv.State().Authenticated - before; n != 1 {
		t.Errorf("one look made %d connections", n)
	}
}

func TestMQTTUnitIsInTheUserManagersTree(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("user service is Linux-only")
	}
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n")
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	sd := filepath.Join(config.StateDir(), "mqtt")
	if err := os.MkdirAll(sd, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sd, "discovery.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "systemd", "user", "rimokon-mqtt.service")
	if code, _, errs, _ := runRimokon(t, "mqtt", "install"); code != 0 {
		t.Fatal(code, errs)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("systemd cannot find the installed unit", err)
	}
	if code, _, errs, _ := runRimokon(t, "mqtt", "remove"); code != 0 {
		t.Fatal(code, errs)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unit left behind", err)
	}
}

func TestMQTTReviewWarnsAboutTheHomeNetwork(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n")
	path := filepath.Join(config.ConfigDir(), "mqtt.json")
	if err := os.WriteFile(path, []byte(`{"broker":"mqtt://broker.local:1883","plaintext":true,"username":"owner","password":"private-text","export":[{"kind":"tv","name":"den"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, errs, _ := runRimokon(t, "mqtt", "review")
	if code != 0 || !strings.Contains(out+errs, "home network unencrypted") || strings.Contains(out+errs, "private-text") {
		t.Fatal("missing private broker warning", code)
	}
}

func TestMQTTReviewOfLoopbackStaysOnThisComputer(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n")
	file := filepath.Join(config.ConfigDir(), "mqtt.json")
	for _, choice := range []string{"local_plaintext", "plaintext"} {
		for _, host := range []string{"127.0.0.1", "[::1]"} {
			body := fmt.Sprintf(`{"broker":"mqtt://%s:1883","%s":true,"username":"owner","password":"do-not-print","export":[{"kind":"tv","name":"den"}]}`, host, choice)
			if err := os.WriteFile(file, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			code, out, errs, _ := runRimokon(t, "mqtt", "review")
			if code != 0 || errs != "" || !strings.Contains(out, "approved tv den") {
				t.Errorf("loopback %s %s: %d %q %q", host, choice, code, out, errs)
			}
		}
	}
}

// An explicit wait for the TV is part of a reviewed scene.
func TestMQTTSceneMayWaitForItsTV(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n")
	if err := os.MkdirAll(scenesDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenesDir(), "cinema"), []byte("on\nwait-tv 40\napp Plex\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rooms, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{
		{Kind: "tv", Name: "den"},
		{Kind: "scene", Name: "cinema", TV: "den"},
	}})
	if err != nil || len(rooms) != 2 {
		t.Fatalf("on, wait-tv and app: %v", err)
	}
}

func TestMQTTReviewSaysTheLineAndKeepsTheSavedTitle(t *testing.T) {
	room := "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n[show.movie]\nservice='Netflix'\nid='movie:5039'\n"
	home := sandbox(t, room)
	sim, err := simlg.Start(simlg.Options{Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer sim.Close()
	d, err := device.Open(device.Config{Kind: "lg", Name: "den", Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	link, err := d.Connect(t.Context(), device.PairIfNeeded)
	if err != nil {
		t.Fatal(err)
	}
	link.Close()
	if err := os.MkdirAll(scenesDir(), 0700); err != nil {
		t.Fatal(err)
	}
	p := mqtt.Profile{Export: []mqtt.Export{{Kind: "tv", Name: "den"}, {Kind: "scene", Name: "film", TV: "den"}}}
	write := func(line string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(scenesDir(), "film"), []byte("# chosen by the owner\nwait-tv 12\n"+line+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"message private-text", "cast private-text", "shows remove movie", "show missing", "show movie private-text", "app Plex --arg private-text"} {
		write(bad)
		if _, e := mqttTargets(p); e == nil || !strings.Contains(e.Error(), "line 3") || strings.Contains(e.Error(), "private-text") {
			t.Errorf("line 3: expected a refusal without the text, got %v", e)
		}
	}
	write("show movie")
	targets, err := mqttTargets(p)
	if err != nil {
		t.Fatal(err)
	}
	scene := targets[1].Device
	if err := scene.Set(t.Context(), "activate", "PRESS"); err != nil {
		t.Fatal(err)
	}
	if sent := sim.State().Launches; len(sent) != 1 || sent[0].ID != "netflix" || !strings.Contains(sent[0].ContentID, "5039") {
		t.Fatalf("saved title didn't reach paired LG: %v", sent)
	}
	// The first thing a scene does can teach Rimokon the TV's MAC address. The next step is for the same TV.
	if err := config.LearnTV(config.OpenedTV{Kind: "lg", Name: "den", Host: "127.0.0.1"}, "127.0.0.1", "02:00:00:00:00:20"); err != nil {
		t.Fatal(err)
	}
	if err := scene.Set(t.Context(), "activate", "PRESS"); err != nil || len(sim.State().Launches) != 2 {
		t.Fatalf("with a MAC address learned the scene stopped: %v", err)
	}
	rewrite(t, home, strings.Replace(room, "5039", "5040", 1))
	if scene.Set(t.Context(), "activate", "PRESS") == nil || len(sim.State().Launches) != 2 {
		t.Fatal("a different show with the same name inherited approval")
	}
}

func TestMQTTLoginStaysOutOfDoctorAndTheLog(t *testing.T) {
	sandbox(t, "")
	file := filepath.Join(config.ConfigDir(), "mqtt.json")
	const secret = "mqtt-private-canary"
	body := `{"broker":"mqtts://broker.example:8883","username":"owner","password":"` + secret + `","export":[]}`
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"mqtt", "review"}, {"doctor"}, {"doctor", "--json"}} {
		_, out, errs, _ := runRimokon(t, args...)
		if args[0] == "doctor" && !strings.Contains(out, "config") {
			t.Fatalf("no report for %v", args)
		}
		if strings.Contains(out+errs, secret) {
			t.Fatalf("MQTT login in output of %v", args)
		}
	}
	err := filepath.WalkDir(config.StateDir(), func(path string, entry os.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), secret) {
			t.Error("MQTT login in", filepath.Base(path))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// sleepingLG uses the real LG target and emulates only the receipt of
// its wake packet. The sealed test doesn't open a UDP listener.
type sleepingLG struct {
	mqtt.Device
	tv *simlg.Sim
}

func (d sleepingLG) Set(ctx context.Context, key, v string) error {
	if err := d.Device.Set(ctx, key, v); err != nil {
		return err
	}
	if key == "power" && v == "ON" {
		// The sealed runner suppresses the datagram; use the driver's
		// accepted-wake marker, so an ignored ON can't pass this trial.
		marks, err := filepath.Glob(filepath.Join(config.StateDir(), "lg-wake-*"))
		if err != nil || len(marks) != 1 {
			return mqtt.ErrRefused
		}
		return d.tv.Set(map[string]any{"power": "on"})
	}
	return nil
}

// HA needs both the bridge and the power entity online before it can
// publish ON. Run the real command handler even while SSAP is asleep.
func TestMQTTPowerSwitchWakesASilentTV(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\nmac='"+simlg.DefaultMAC+"'\n")
	t.Setenv("RIMOKON_TEST_NO_WOL", "1")
	tv, err := simlg.Start(simlg.Options{Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer tv.Close()
	pairLG(t, "den", "127.0.0.1")
	if err := tv.Set(map[string]any{"power": "off"}); err != nil {
		t.Fatal(err)
	}
	room := mqtt.Export{Kind: "tv", Name: "den"}
	settings := mqtt.Profile{Broker: "mqtts://broker.example:8883", Export: []mqtt.Export{room}}
	targets := exported(t, room)
	targets[0].Device = sleepingLG{targets[0].Device, tv}
	x, err := mqtt.Review(settings, filepath.Join(t.TempDir(), "discovery.json"), targets)
	if err != nil {
		t.Fatal(err)
	}
	bus := &bridgeBus{values: map[string]string{}, messages: make(chan mqtt.Message), lost: make(chan struct{})}
	ctx, stop := context.WithCancel(t.Context())
	availability := x.Availability
	served := make(chan error, 1)
	go func() { served <- x.Serve(ctx, bus, time.Minute) }()
	defer func() { stop(); <-served }()
	eventually(t, "first poll", func() bool { return bus.has(availability, "online") })
	if !bus.has("/power/available", "online") || !bus.has("/power/state", "OFF") {
		t.Fatal("Home Assistant can't turn on a sleeping TV: the switch isn't available and off")
	}
	for _, field := range []string{"mute", "volume", "app", "playback"} {
		if !bus.has("/"+field+"/available", "offline") || !bus.has("/"+field+"/state", "") {
			t.Errorf("sleeping TV supplied %s", field)
		}
	}
	// Polling must not wake it. Switch on by the discovered topic;
	// only the actual TV reading after that should enable the level.
	if tv.State().Power != "off" {
		t.Fatal("a poll woke the TV")
	}
	bus.deliver(t, "/power/set", "ON")
	eventually(t, "the simulated LG to wake", func() bool { return tv.State().Power == "Active" })
	eventually(t, "an observed ON and volume", func() bool { return bus.has("/power/state", "ON") && bus.has("/volume/available", "online") })
}

func TestMQTTSilenceNeedsAWakeAddress(t *testing.T) {
	for _, tc := range []struct{ name, extra string }{
		{"no MAC", ""},
		{"no receiver", "mac='" + strings.Repeat("00:", 5) + "00" + "'\n"},
		{"group address", "mac='" + strings.Repeat("ff:", 5) + "ff'\n"},
		{"remote route", "remote=true\nmac='" + simlg.DefaultMAC + "'\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n"+tc.extra)
			target := exported(t, mqtt.Export{Kind: "tv", Name: "den"})[0]
			if power := target.Device.Observe(t.Context())["power"]; power != "" {
				t.Errorf("offered %q for a TV we cannot wake", power)
			}
		})
	}
}

func TestMQTTDoesNotGuessPowerWhenAnotherReadingCameThrough(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\nmac='"+simlg.DefaultMAC+"'\n")
	tv, err := simlg.Start(simlg.Options{Host: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer tv.Close()
	pairLG(t, "den", "127.0.0.1")
	if err := tv.Set(map[string]any{"app": "netflix", "errors": map[string]any{"ssap://com.webos.service.tvpower/power/getPowerState": "401 refused"}}); err != nil {
		t.Fatal(err)
	}
	target := exported(t, mqtt.Export{Kind: "tv", Name: "den"})[0]
	got := target.Device.Observe(t.Context())
	if got["power"] != "" || got["app"] != "netflix" {
		t.Errorf("power was refused but the foreground answered: %v", got)
	}
}
