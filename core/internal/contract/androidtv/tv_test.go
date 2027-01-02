//go:build linux || darwin

package androidtv

import (
	"encoding/json"
	"image/color"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
)

// adbFresh empties adb's folder: it knows of no device, and has run for nobody.
func (h *home) adbFresh() {
	h.t.Helper()
	must(h.t, os.RemoveAll(h.Path("adb")))
	must(h.t, os.Mkdir(h.Path("adb"), 0o700))
}

func TestCommands_ATVOnlyInTheLearnedFile(t *testing.T) {
	// The read-only config can leave the TV's whole line to the learned file.
	h := newTV(t)
	must(t, os.MkdirAll(h.Path("state/rimokon"), 0o700))
	h.File("state/rimokon/learned", "RIMOKON_TV=living\nRIMOKON_TV_living='"+h.line(line{})+"'\n", 0o600)
	h.File(config, "", 0o600)
	h.Rimokon("tv", "status").Want(0, status, "")
	h.Rimokon("tv", "vol", "28").Want(0, "28\n", "")
	h.Rimokon("living", "vol").Want(0, "28\n", "")
	h.sim.Set(to{"clear": true})
	h.Rimokon("tv", "key", "up").Want(0, "", "")
	h.Rimokon("key", "up").Want(0, "", "")
	h.wantKeys("DPAD_UP", "DPAD_UP")
	h.Rimokon("tv", "app", "netflix").Want(0, "", "")
	h.wantLaunches(market + "com.netflix.ninja")
	h.Rimokon("tv", "adb").Want(1, h.adbStatus("set up:   no (rimokon -t living tv adb setup)\n"), "")
	h.sim.Set(to{"app": launcher})
	p := h.started()
	if e := p.finish(); e != "" {
		t.Errorf("stderr %q", e)
	}
	h.Rimokon("tv", "frob").Want(2, "", errf("unknown command 'frob'; see: rimokon tv --help"))
	r := h.Rimokon("tv", "--help")
	if r.Code != 0 || !strings.Contains(r.Out, "On an Android TV or Google TV") || r.Err != "" {
		t.Errorf("rimokon tv --help: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
}

func TestCommands_TheBar(t *testing.T) {
	// rimokon status --json is what the bar and web remote read.
	h := newTV(t)
	h.withADB(map[string]string{"dump": fixture("adb/uptime.txt") + fixture("adb/dumpsys-media_session-13.txt")})
	r := h.Rimokon("status", "--json")
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Err)
	}
	var got struct{ TV map[string]any }
	must(t, json.Unmarshal([]byte(r.Out), &got))
	if got.TV["reachable"] != true || got.TV["app"] != launcher {
		t.Errorf("the TV: %v", got.TV)
	}
}

func TestCommands_WithASpeakerLinked(t *testing.T) {
	// The TV's own volume, not the speaker's (which nothing answers for here)
	h := newTV(t)
	h.ConfigTOML("default = 'living'\n" + h.table("living", line{}) + "speaker = 'den'\n[speaker.den]\nkind = 'heos'\nhost = '" + nowhere + "'\n")
	louder := strings.Replace(status, "25", "26", 1)
	h.reset()
	h.Rimokon("tv", "vol").Want(0, "25\n", "")
	h.Rimokon("tv", "vol", "up").Want(0, "", "")
	h.Rimokon("tv", "mute").Want(0, "", "")
	if s := h.state(); s.Volume == nil || *s.Volume != 26 || !s.Muted {
		t.Errorf("the TV is at %v, muted: %v", s.Volume, s.Muted)
	}
	h.Rimokon("tv", "unmute").Want(0, "", "")
	h.Rimokon("tv", "status").Want(0, louder, "")
	// rimokon status and pipe also work with a linked speaker.
	h.Rimokon("status").Want(0, louder+"heos:    volume ?\n", "")
	h.sim.Set(to{"clear": true})
	r := h.input("key up\n").Home.Rimokon("pipe")
	if r.Code != 0 || r.Err != "" || !strings.Contains(r.Out, `"ready"`) {
		t.Errorf("rimokon pipe: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
	h.wantKeys("DPAD_UP")
}

func TestCommands_EveryNameOfTheKind(t *testing.T) {
	h := newTV(t)
	for _, kind := range []string{"androidtv", "android", "googletv", "AndroidTV"} {
		h.ConfigTOML("default = 'living'\n" + strings.Replace(h.table("living", line{}), "kind = 'androidtv'", "kind = '"+kind+"'", 1))
		h.Rimokon("tv", "key", "up").Want(0, "", "")
	}
	h.wantKeys(slices.Repeat([]string{"DPAD_UP"}, 4)...)
}

func TestCommands_AScene(t *testing.T) {
	h := newTV(t)
	must(t, os.MkdirAll(h.Path("config/rimokon/scenes"), 0o700))
	h.File("config/rimokon/scenes/movie", "tv vol 27\nkey up\napp netflix\n", 0o600)
	h.Rimokon("movie").Want(0, "> rimokon tv vol 27\n27\n> rimokon key up\n> rimokon app netflix\n", "")
	s := h.state()
	if ks := h.keys(); s.Volume == nil || *s.Volume != 27 || len(ks) == 0 || ks[len(ks)-1] != "DPAD_UP" {
		t.Errorf("the TV is at %v, got the keys %q", s.Volume, ks)
	}
	h.wantLaunches(market + "com.netflix.ninja")
}

func TestCommands_WaitTV(t *testing.T) {
	// Wait for the TV to answer.
	h := newTV(t)
	h.Home.Rimokon("wait-tv", "5").Want(0, "waiting for the TV (up to 5s)...\n", "")
	h.tv(line{host: nowhere})
	h.Home.Rimokon("wait-tv", "1").Want(1, "waiting for the TV (up to 1s)...\n", "rimokon: TV didn't come up within 1s\n")
}

func TestCommands_Help(t *testing.T) {
	h := newTV(t)
	want := h.Home.Rimokon("tv", "--help").Out
	if !strings.Contains(want, "On an Android TV or Google TV") || strings.Contains(want, "androidtv ") {
		t.Errorf("rimokon tv --help says %q", want) // (rimokon: a command that's gone)
	}
	if out := h.Home.Rimokon("tv").Out; out != want { // rimokon tv alone
		t.Errorf("rimokon tv says %q", out)
	}
}

func TestYouTubeSearchOnTVIsRefused(t *testing.T) {
	newTV(t).Rimokon("youtube", "search", "--on-tv", "cats").Want(2, "",
		"rimokon: the living (androidtv) can't show a YouTube search on its screen; without --on-tv it's listed here\n")
}

// ---------- rimokon setup with the simulator's address ----------
//
// One on this computer is asked even under RIMOKON_NO_DISCOVERY. On a whole network:
// core/internal/contract/setup.

// newSetup is a home whose TV is on a TV's own ports, as setup saves an address alone, and
// knows no client; its config empty.
func newSetup(t *testing.T) *home {
	t.Helper()
	h := newUnpaired(t, atvremote.Options{APIPort: 6466, PairPort: 6467})
	h.File(config, "", 0o600)
	return h
}

// saved returns the complete native config.
func (h *home) saved() string { return h.read(config) }

func TestSetup_ANewTV(t *testing.T) {
	h := newSetup(t)
	r := h.typeCodes(h.sim, []func(string) string{same}, []string{"setup", h.host})
	if r.Code != 0 || !strings.Contains(r.Err, "pairing: the TV shows a code; type it here\n") {
		t.Errorf("exit %d, stderr %q", r.Code, r.Err)
	}
	if got, want := h.saved(), "default = 'androidtv'\n"+h.table("androidtv", line{noPorts: true}); got != want {
		t.Errorf("the config is %q, want %q", got, want)
	}
}

func TestSetup_OneSetUpAlreadyIsntPairedAgain(t *testing.T) {
	h := newSetup(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nadb = true\nadbport = 37123\nkind = 'androidtv'\nhost = '" + (h.host) + "'\n")
	if r := h.pair(nil, nil, "pair"); r.Code != 0 {
		t.Fatalf("pair: exit %d, stderr %q", r.Code, r.Err)
	}
	config := h.saved()
	h.sim.Set(to{"clear": true})
	if r := h.Home.Rimokon("setup", h.host); r.Code != 0 {
		t.Errorf("setup: exit %d, stderr %q", r.Code, r.Err)
	}
	if got := h.saved(); got != config {
		t.Errorf("the config is %q, was %q", got, config)
	}
	// Setup may read which TV is there at the pair port (#252); it asks no pairing
	if n := h.state().PairRequests; n != 0 {
		t.Errorf("%d pairing requests", n)
	}
}

func TestSetup_NetworkDebuggingIsSetUpOnTheTVFound(t *testing.T) {
	// ...and not on the current one, another Android TV
	h := newTV(t)
	other := h.usualPorts(atvremote.Options{})
	h.ConfigTOML("default = 'den'\n" + h.table("living", line{}) + h.table("den", line{sim: other, noMAC: true, noPorts: true}))
	if r := h.pair(other, nil, "pair"); r.Code != 0 {
		t.Fatalf("pair: exit %d, stderr %q", r.Code, r.Err)
	}
	h.ConfigTOML("default = 'living'\n" + h.table("living", line{}) + h.table("den", line{sim: other, mac: mac, noPorts: true}))
	h.adb(map[string]string{"connect": "connected to " + other.Host() + ":5555"})
	tm := h.Terminal("setup", other.Host())
	tm.WaitFor("also turn on network debugging (ADB)")
	tm.Type("y\n")
	tm.WaitFor(`Wireless debugging"? [y/N] `)
	tm.Type("n\n")
	tm.WaitFor("press Enter to connect to " + other.Host())
	tm.Type("\n")
	tm.WaitFor("Now: rimokon -t den tv shot")
	if r := tm.End(); r.Code != 0 {
		t.Errorf("exit %d; the terminal shows %q", r.Code, tm.Screen())
	}
	want := "default = 'den'\n" + h.table("living", line{}) + h.table("den", line{sim: other, mac: mac, noPorts: true, adb: true})
	if got := h.saved(); got != want {
		t.Errorf("the config is %q, want %q", got, want)
	}
}

func TestSetup_APairingThatFails(t *testing.T) {
	h := newSetup(t)
	r := h.input("zz\nzz\nzz\n").Home.Rimokon("setup", h.host)
	if r.Code != 1 || !strings.Contains(r.Err, "pairing didn't finish; run rimokon setup again") {
		t.Errorf("exit %d, stderr %q", r.Code, r.Err)
	}
	if c := h.read(config); strings.Contains(c, "androidtv") { // forgotten again
		t.Errorf("the config is %q", c)
	}
}

// A saved pairing must still work after an update. Keep the certificate, key,
// MAC address and debugging port intact.

// Keep a copy of the saved files so each test can check them byte for byte.
func savedPairing(t *testing.T, kind string) (*home, map[string]string) {
	t.Helper()
	h := newPairedTV(t, atvremote.Options{APIPort: 6466, PairPort: 6467})
	must(t, os.MkdirAll(h.Path("state/rimokon"), 0o700))
	files := map[string]string{keys + "/androidtv-cert.pem": h.read(keys + "/androidtv-cert.pem"),
		keys + "/androidtv-key.pem": h.read(keys + "/androidtv-key.pem")}
	if kind == "config-writable" {
		files[config] = "default = 'androidtv'\n[tv.androidtv]\nkind = 'androidtv'\nhost = '" + h.host +
			"'\nmac = '" + mac + "'\nadb = true\nadbport = 37123\n"
	} else {
		files[config] = "default = 'living'\n[tv.living]\nkind = 'androidtv'\nhost = '" + h.host + "'\n"
		b, err := os.ReadFile(contract.Repo("tests/fixtures/androidtv-pairing", kind, "learned"))
		must(t, err)
		files["state/rimokon/learned"] = strings.ReplaceAll(string(b), "{host}", h.host)
		h.File("state/rimokon/learned", files["state/rimokon/learned"], 0o644)
	}
	h.File(config, files[config], 0o644)
	if kind == "config-read-only" {
		must(t, os.Chmod(h.Path(config), 0o444))
		must(t, os.Chmod(h.Path("config/rimokon"), 0o555))
		t.Cleanup(func() { os.Chmod(h.Path("config/rimokon"), 0o755) })
	}
	return h, files
}

// wantFiles checks these files of the home are as they were.
func (h *home) wantFiles(files map[string]string) {
	h.t.Helper()
	for f, text := range files {
		if got := h.read(f); got != text {
			h.t.Errorf("%s is %q, was %q", f, got, text)
		}
	}
}

var savedPairings = map[string]string{"config-writable": "androidtv", "config-read-only": "living"} // and the TV's name

func TestSavedPairing_NothingIsSetUpAgain(t *testing.T) {
	t.Parallel()
	shot := pngOf(4, 2, color.NRGBA{10, 20, 30, 255})
	for kind, name := range savedPairings {
		t.Run(kind, func(t *testing.T) {
			h, files := savedPairing(t, kind)
			h.adbFresh()
			h.adb(map[string]string{"screen.png": shot})
			h.sim.Set(to{"clear": true})
			h.Rimokon("status").Want(0, status, "")
			h.Rimokon("key", "up").Want(0, "", "")
			h.Rimokon(name, "key", "down").Want(0, "", "")
			h.wantKeys("DPAD_UP", "DPAD_DOWN")
			h.Rimokon("shot", "-").Want(0, shot, "")
			if !hasCall(h.adbCalls(), []string{"connect", h.host + ":37123"}) {
				t.Errorf("adb was run with %q", h.adbCalls())
			}
			if r := h.Home.Rimokon("tv", "adb", "status"); !strings.Contains(r.Out, h.host+":37123") {
				t.Errorf("rimokon tv adb status says %q", r.Out)
			}
			if n := h.state().PairConnections; n != 0 {
				t.Errorf("%d pairing connections", n)
			}
			h.wantFiles(files)
		})
	}
}

func TestSavedPairing_ADifferentDeviceIsRefusedByTheMACItSaved(t *testing.T) {
	h, _ := savedPairing(t, "config-writable")
	h.File(config, strings.ReplaceAll(h.read(config), mac, otherMAC), 0o644)
	h.Rimokon("key", "up").Want(1, "", anotherDevice("androidtv"))
}

func TestSavedPairing_PairingAgainPutsRightAnotherTVsMAC(t *testing.T) {
	// Pairing again must repair a MAC saved against the wrong TV.
	t.Parallel()
	for kind, name := range savedPairings {
		t.Run(kind, func(t *testing.T) {
			h, _ := savedPairing(t, kind)
			file := config
			if kind == "config-read-only" {
				file = "state/rimokon/learned"
			}
			if !strings.Contains(h.read(file), mac) {
				t.Fatalf("%s is %q", file, h.read(file))
			}
			h.File(file, strings.ReplaceAll(h.read(file), mac, otherMAC), 0o644)
			h.Rimokon("key", "up").Want(1, "", anotherDevice(name))
			if r := h.pair(nil, nil, "-t", name, "pair"); r.Code != 0 || r.Err != "" {
				t.Fatalf("pair: exit %d, stderr %q", r.Code, r.Err)
			}
			if text := h.read(file); !strings.Contains(text, mac) || strings.Contains(text, otherMAC) {
				t.Errorf("%s is %q", file, text)
			}
			h.sim.Set(to{"clear": true})
			h.Rimokon("key", "up").Want(0, "", "")
			h.wantKeys("DPAD_UP")
		})
	}
}

func TestSavedPairing_PairingAnotherTVKeepsTheCertificate(t *testing.T) {
	// Every TV knows this machine by the one certificate: a new one would unpair them all
	h, files := savedPairing(t, "config-writable")
	h.sim.Set(to{"forget_client": true})
	if r := h.pair(nil, nil, "pair"); r.Code != 0 || r.Err != "" {
		t.Fatalf("pair: exit %d, stderr %q", r.Code, r.Err)
	}
	h.wantFiles(files)
	h.Rimokon("status").Want(0, status, "")
}
