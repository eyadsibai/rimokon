//go:build linux || darwin

package androidtv

// These tests check refusals, device identity and which details of a failed request stay private.

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	rimokonconfig "github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
)

// ---------- what Android TV can't do ----------

// cant checks that unsupported commands exit 2 without contacting the TV or adb.
func (h *home) cant(what string, args ...string) {
	h.t.Helper()
	h.Rimokon(args...).Want(2, "", "rimokon: the living (androidtv) can't "+what+"\n")
	if c := h.state().Connections; c != 0 {
		h.t.Errorf("%d connections to the TV", c)
	}
	h.wantADB()
}

func TestCant_Notify(t *testing.T) {
	h := newTV(t)
	h.cant("show a message", "notify", "hello")
	h.cant("show a message", "tv", "notify", "hello")
}

func TestCant_Screen(t *testing.T) { newTV(t).cant("turn its screen off or on", "tv", "screen", "off") }

func TestCant_Gridtype(t *testing.T) {
	h := newTV(t)
	h.cant("type on an app's letter grid", "gridtype")
	h.cant("type on an app's letter grid", "tv", "gridtype")
}

func TestCant_Unknown(t *testing.T) {
	newTV(t).Rimokon("tv", "nonsense").Want(2, "", errf("unknown command 'nonsense'; see: rimokon tv --help"))
}

// ---------- what the TV reports as an error ----------
//
// Links can carry tokens. Report only the field names in a refused request (#100).

const refusedText = "rimokon: the TV reported an error (it refused remote_ime_batch_edit)\n"

func TestLeaks_AKeyTheTVRefuses(t *testing.T) {
	// A refusal can arrive after the key was sent.
	h := newTV(t)
	h.sim.Set(to{"refuse_keys": true})
	h.Rimokon("key", "up").Want(0, "", errf("the TV reported an error (it refused remote_key_inject)"))
	h.wantKeys("DPAD_UP")
}

func TestLeaks_ALinkTheTVRefusesTwice(t *testing.T) {
	// The first refusal sends the package to adb; the second comes while adb opens it
	h := newTV(t)
	h.withADB(map[string]string{"slow": "1"})
	h.sim.Set(to{"refuse_link": 2, "refuse_gap": 0.3})
	h.Rimokon("app", "com.example.app").Want(0, "", errf("the TV reported an error (it refused remote_app_link_launch_request)"))
	h.wantLaunches(market + "com.example.app")
}

func TestLeaks_ARefusedLinkIsntQuoted(t *testing.T) {
	// A link can contain a token. The error may name the app but must keep the link private.
	h := newTV(t)
	h.sim.Set(to{"refuse_link": 1})
	h.Rimokon("app", tokenLink).Want(1, "", errf("the TV couldn't open the link"))
	h.wantLaunches(tokenLink)
}

func TestLeaks_ARefusedLinkWithNoSlashes(t *testing.T) {
	// (a link all the same: a track, a torrent, a video id)
	h := newTV(t)
	h.sim.Set(to{"refuse_link": 1})
	link := "spotify:track:s3cr3t"
	h.Rimokon("app", link).Want(1, "", errf("the TV couldn't open the link"+playStoreHint))
	h.wantLaunches(link)
}

func TestLeaks_OnAndAKeyTheTVRefuses(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"power": "standby", "refuse_keys": true})
	h.Rimokon("on").Want(0, "on\n", errf("the TV reported an error (it refused remote_key_inject)"))
}

func TestLeaks_TextTheTVRefuses(t *testing.T) {
	h := newTV(t)
	h.sim.Set(to{"refuse_text": true})
	h.Rimokon("type", "my secret words").Want(0, "", refusedText)
}

func TestLeaks_TextTheTVRefusesInThePipe(t *testing.T) {
	// The pipe says each one as it comes
	h := newTV(t)
	h.sim.Set(to{"refuse_text": true})
	h.input("text my secret words\n").Rimokon("tv", "pipe").WantMatch(0, `(?s).*`, regexp.QuoteMeta(refusedText))
}

// Device identity and pairing

const otherMAC = "02:00:00:00:00:99" // a MAC address no TV here has

func TestDifferences_ADifferentDeviceAtTheAddress(t *testing.T) {
	// A second TV may have taken the same address. Check its MAC against the one saved at pairing (#100).
	h := newTV(t)
	h.tv(line{mac: otherMAC})
	h.Rimokon("key", "up").Want(1, "", anotherDevice("living"))
	h.wantKeys()
}

// settings is the native config projected onto Rimokon's existing record interface.
func (h *home) settings() map[string]string {
	h.t.Helper()
	parsed, err := rimokonconfig.ReadSettings(h.Path(config))
	must(h.t, err)
	got := map[string]string{}
	for _, k := range parsed.Keys() {
		got[k] = parsed.Value(k)
	}
	return got
}

func TestDifferences_PairingASecondTV(t *testing.T) {
	// Pairing by address must save the second TV's MAC without changing the first TV's entry.
	eachPairing(t, func(t *testing.T, h *home, args []string) {
		const otherMAC = "02:00:00:00:00:41"
		other := h.usualPorts(atvremote.Options{MAC: otherMAC})
		r := h.pair(other, nil, slices.Concat(args, []string{other.Host()})...)
		if r.Code != 0 || r.Err != "" {
			t.Fatalf("exit %d, stderr %q", r.Code, r.Err)
		}
		want := map[string]string{"RIMOKON_TV": "androidtv", "RIMOKON_TV_living": h.line(line{}),
			"RIMOKON_TV_androidtv": "androidtv " + other.Host() + " mac=" + otherMAC}
		if got := h.settings(); !equalMaps(got, want) {
			t.Errorf("the config is %q, want %q", got, want)
		}
		h.wantKeyUpOn("living", h.sim)
		h.wantKeyUpOn("androidtv", other)
	})
}

func equalMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// wantKeyUpOn checks rimokon <tv> key up reaches that TV.
func (h *home) wantKeyUpOn(tv string, sim *contract.Sim) {
	h.t.Helper()
	before := len(state(h.t, sim).Keys)
	h.Rimokon(tv, "key", "up").Want(0, "", "")
	if ks := state(h.t, sim).Keys; len(ks) != before+1 || keycodes()[ks[len(ks)-1].Code] != "DPAD_UP" {
		h.t.Errorf("rimokon %s key up: the TV got %+v", tv, ks[before:])
	}
}

func TestDifferences_AMACSavedOnTheWrongTV(t *testing.T) {
	// Follow the instructions in the refusal. They must repair the right entry even if another TV is current.
	h := newTV(t)
	other := h.usualPorts(atvremote.Options{MAC: "02:00:00:00:00:41"})
	if r := h.pair(other, nil, "pair", other.Host()); r.Code != 0 {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Err)
	}
	h.ConfigTOML("default = 'androidtv'\n" + h.table("living", line{mac: "02:00:00:00:00:41"}) + h.table("androidtv", line{sim: other, noMAC: true, noPorts: true}))
	r := h.Rimokon("living", "key", "up")
	if r.Code != 1 || !strings.HasPrefix(r.Err, "rimokon: living: a different device answers at the TV's address than ") {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Err)
	}
	h.wantKeys()
	_, fix, _ := strings.Cut(strings.TrimSpace(r.Err), "pair it again with: rimokon ")
	if r := h.pair(nil, nil, strings.Fields(fix)...); r.Code != 0 || r.Err != "" {
		t.Fatalf("rimokon %s: exit %d, stderr %q", fix, r.Code, r.Err)
	}
	if h.settings()["RIMOKON_TV_living"] != h.line(line{}) {
		t.Errorf("the config is %q", h.read(config))
	}
	h.wantKeyUpOn("living", h.sim)
	h.wantKeyUpOn("androidtv", other)
}

func TestDifferences_AMACAReadOnlyConfigSets(t *testing.T) {
	// The MAC in the settings overrides the learned one. A read-only file needs instructions for a manual fix.
	h := newTV(t)
	h.tv(line{mac: otherMAC})
	folder := h.Path("config/rimokon")
	must(t, os.Chmod(h.Path(config), 0o444))
	must(t, os.Chmod(folder, 0o500))
	writable := func() {
		os.Chmod(folder, 0o700)
		os.Chmod(h.Path(config), 0o644)
	}
	t.Cleanup(writable)
	if syscall.Access(h.Path(config), 2) == nil { // W_OK
		t.Skip("root can write a read-only file")
	}
	r := h.pair(nil, nil, "-t", "living", "pair")
	r.Want(1, prompt, errf("paired, but the TV's MAC address couldn't be saved: your config (%s) is read-only "+
		"(e.g. managed by home-manager) and sets mac = '%s' on [tv.living]; set mac = '%s' there", h.Path(config), otherMAC, mac))
	writable()
	h.tv(line{}) // as told
	h.Rimokon("key", "up").Want(0, "", "")
}

func TestDifferences_PairingABoxThatsAChromecastToo(t *testing.T) {
	// A TV box may have two entries at one address. Pairing must change only the Android TV entry.
	t.Parallel()
	for _, c := range []struct{ name, current string }{{"living", "cast"}, {"pair", "living"}} {
		t.Run(c.name, func(t *testing.T) {
			h := newTV(t)
			cast := "chromecast " + h.host + " speaker=den"
			castTable := "[tv.cast]\nkind = 'chromecast'\nhost = '" + h.host + "'\nspeaker = 'den'\n"
			h.ConfigTOML("default = '" + c.current + "'\n" + castTable + h.table("living", line{mac: otherMAC}))
			args := []string{"living", "pair"}
			if c.name == "pair" {
				args = []string{"pair", h.host}
			}
			if r := h.pair(nil, nil, args...); r.Code != 0 || r.Err != "" {
				t.Fatalf("exit %d, stderr %q", r.Code, r.Err)
			}
			want := map[string]string{"RIMOKON_TV": "living", "RIMOKON_TV_cast": cast, "RIMOKON_TV_living": h.line(line{})}
			if got := h.settings(); !equalMaps(got, want) {
				t.Errorf("the config is %q, want %q", got, want)
			}
			if !strings.Contains(h.read(config), castTable) {
				t.Errorf("pairing changed the unrelated Chromecast table: %q", h.read(config))
			}
			h.Rimokon("living", "key", "up").Want(0, "", "")
		})
	}
}

func TestDifferences_TheCommandToPairAgainWithAndroidTVHost(t *testing.T) {
	// RIMOKON_ANDROIDTV_HOST at the TV set up: the command given works with it still set
	h := newTV(t)
	h.tv(line{mac: otherMAC})
	at := h.with("RIMOKON_ANDROIDTV_HOST=" + h.host)
	at.Rimokon("key", "up").Want(1, "", anotherDevice("living"))
	if r := at.pair(nil, nil, "-t", "living", "pair"); r.Code != 0 || r.Err != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Err)
	}
	if h.settings()["RIMOKON_TV_living"] != h.line(line{}) {
		t.Errorf("the config is %q", h.read(config))
	}
	at.Rimokon("key", "up").Want(0, "", "")
}

func TestDifferences_TheCommandToPairAgainATVNamedLikeACommand(t *testing.T) {
	// -t in the command given: rimokon open pair would open "pair"
	h := newTV(t)
	h.ConfigTOML("default = 'open'\n" + h.table("open", line{mac: otherMAC}))
	h.Rimokon("key", "up").Want(1, "", anotherDevice("open"))
	if r := h.pair(nil, nil, "-t", "open", "pair"); r.Code != 0 || r.Err != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Err)
	}
	if h.settings()["RIMOKON_TV_open"] != h.line(line{}) {
		t.Errorf("the config is %q", h.read(config))
	}
	h.Rimokon("key", "up").Want(0, "", "")
}

func TestDifferences_TheConnectionLostPartway(t *testing.T) {
	// Report the disconnect because the TV may have missed the last keys.
	t.Parallel()
	for name, args := range map[string][]string{"vol": {"vol", "90"}, "key": append([]string{"key"}, strings.Fields(strings.Repeat("up ", 30))...)} {
		t.Run(name, func(t *testing.T) {
			h := newTV(t)
			p := h.Start(args...)
			p.CloseInput()
			h.Until("a few keys", func() bool { return len(h.state().Keys) > 3 })
			h.sim.Set(to{"forget_client": true})
			if r := p.Wait(); r.Code != 1 || r.Err != errf("the connection to the TV closed") {
				t.Errorf("exit %d, stderr %q", r.Code, r.Err)
			}
		})
	}
}

func TestDifferences_AKeyThatIsText(t *testing.T) {
	// Never echo the text in a refused key. It could contain a password.
	h := newTV(t)
	for _, key := range []string{"text:my secret", " text:my secret", "KEYCODE_text:my secret"} {
		h.Rimokon("key", key).Want(2, "", errf("unknown key 'text:...'"))
	}
	h.wantEdits()
}

func TestDifferences_NoMACSavedIsntADifferentDevice(t *testing.T) {
	// The check can only refuse: with no MAC saved (or none in the certificate), it lets be
	h := newTV(t)
	h.tv(line{noMAC: true})
	h.Rimokon("key", "up").Want(0, "", "")
	h.tv(line{mac: "02-00-00-00-00-40"}) // the same MAC, written another way
	h.Rimokon("key", "down").Want(0, "", "")
	h.wantKeys("DPAD_UP", "DPAD_DOWN")
}

func TestDifferences_ACertificateWithoutItsKey(t *testing.T) {
	// A certificate without its private key is an incomplete pairing.
	h := newTV(t)
	must(t, os.Remove(h.Path(keys, "androidtv-key.pem")))
	h.Rimokon("key", "up").Want(1, "", errf("not paired yet. Run: rimokon -t living pair"))
	if c := h.state().Connections; c != 0 {
		t.Errorf("%d connections to the TV", c)
	}
}

func TestDifferences_AppParams(t *testing.T) {
	// Refuse unsupported options before sending an app name to the TV.
	h := newTV(t)
	h.Rimokon("app", "netflix", "--params", `{"a": 1}`).Want(2, "", "rimokon: the living (androidtv) can't open an app with --params\n")
	if c := h.state().Connections; c != 0 {
		t.Errorf("%d connections to the TV", c)
	}
}

func TestDifferences_AVolumeAbove100(t *testing.T) {
	// The volume is 0 to 100 on every TV, also on one that goes further
	h := newTV(t)
	h.sim.Set(to{"volume": 99, "max": 150})
	h.Rimokon("vol", "102").Want(2, "", "rimokon: the volume is a number from 0 to 100, up or down\n")
	h.Rimokon("vol", "100").Want(0, "100\n", "")
	if v := h.state().Volume; v == nil || *v != 100 {
		t.Errorf("the TV's volume is %v", v)
	}
}

func TestDifferences_AnInputWithAZeroBeforeIt(t *testing.T) {
	// 04 is 4, and ١ is 1
	h := newTV(t)
	for _, n := range []string{"04", "١"} {
		h.Rimokon("input", n).Want(0, "", "")
	}
	h.wantKeys("TV_INPUT_HDMI_4", "TV_INPUT_HDMI_1")
}

func TestDifferences_OffInAWhile(t *testing.T) {
	// A sleep timer must leave the TV on until it expires.
	h := newTV(t)
	for _, args := range [][]string{{"off", "--in", "5m"}, {"tv", "off", "--in", "5m"}} {
		r := h.Home.Rimokon(args...)
		if r.Code != 0 || r.Err != "" || !strings.Contains(r.Out, "living turns off in 5 min") {
			t.Errorf("rimokon %s: exit %d, stdout %q, stderr %q", strings.Join(args, " "), r.Code, r.Out, r.Err)
		}
		h.Home.Rimokon("tv", "off", "--cancel")
	}
	h.wantKeys()
}

func TestDifferences_AMoveInThePipeWithOneValue(t *testing.T) {
	newTV(t).input("move x\n").Rimokon("tv", "pipe").WantMatch(0, `(?s).*`,
		regexp.QuoteMeta("rimokon: pipe: move: not enough values to unpack (expected 2, got 1)\n"))
}

func TestDifferences_CtrlC(t *testing.T) {
	// The shell needs to know that Ctrl-C interrupted the command.
	h := newTV(t)
	h.sim.Set(to{"silent": []string{"api"}})
	p := h.Start("key", "up")
	h.Until("the connection", func() bool { return h.state().Admitted > 0 })
	p.CtrlC()
	p.Wait().Want(-int(syscall.SIGINT), "", "")
}

// ---------- what's never logged ----------

func TestLog_NothingSecretIsLogged(t *testing.T) {
	// Neither the log nor stderr has the pairing code, this machine's certificate or key, the
	// TV's MAC address, a link or a video id, even with RIMOKON_LOG_DEBUG=1, from pairing on.
	newTV(t).with("RIMOKON_LOG_DEBUG=1").nothingSecretIsLogged()
}

// Any program on this computer can read another's command line, so what Rimokon starts has neither the code for the remote
// control nor the one for wireless debugging on its own.
func TestPairingCodesAreOnNoCommandLine(t *testing.T) {
	h := newTV(t)
	h.Home = h.NotingStarts()
	secrets := []string{"123456"}
	note := func(code string) string { secrets = append(secrets, code); return code }
	if r := h.pair(nil, []func(string) string{note}, "pair"); r.Code != 0 {
		t.Fatalf("pair: exit %d, %q", r.Code, r.Err)
	}
	if r := h.Rimokon("tv", "adb", "pair", "37099", "123456"); !strings.HasPrefix(r.Out, "paired.\n") {
		t.Errorf("adb pair: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
	h.withADB(nil)
	for _, args := range [][]string{{"tv", "adb", "connect"}, {"status"}, {"vol", "20"}, {"key", "up"}, {"app", "netflix"}, {"tv", "apps"}, {"doctor"}} {
		h.Rimokon(args...)
	}
	starts := h.Starts()
	if !slices.ContainsFunc(starts, func(l string) bool { return strings.HasPrefix(l, "adb pair "+h.host+":37099") }) {
		t.Errorf("adb wasn't told to pair: %q", starts)
	}
	for _, secret := range secrets {
		for _, line := range starts {
			if strings.Contains(line, secret) {
				t.Errorf("the code %s is on a command line: %s", secret, line)
			}
		}
	}
}

func (h *home) nothingSecretIsLogged() {
	t := h.t
	const video = "dQw4w9WgXcQ"
	var code string
	note := func(c string) string { code = c; return c }
	must(t, os.RemoveAll(h.Path(keys))) // (pairing makes the certificate, too)
	r := h.pair(nil, []func(string) string{note}, "pair")
	if r.Code != 0 {
		t.Fatalf("pair: exit %d, stderr %q", r.Code, r.Err)
	}
	stderr := r.Err
	h.reset()
	for _, args := range [][]string{{"status"}, {"key", "up"}, {"app", "netflix"}, {"youtube", "https://youtu.be/" + video},
		{"open", tokenLink}, {"play"}, {"vol", "20"}, {"off"}, {"on"}, {"type", "my secret words"},
		{"type", "--adb", "my secret words"}, {"status"}, {"tv", "open", tokenLink}, {"tv", "adb", "status"}, {"tv", "pipe"}} {
		h.tv(line{adb: slicesHasAny(args, "--adb", "adb", "pipe")})
		run := h
		if args[len(args)-1] == "pipe" {
			run = h.input("text my secret words\nkey text:my secret\n")
		}
		r := run.Home.Rimokon(args...)
		if r.Code != 0 {
			t.Errorf("rimokon %s: exit %d, stderr %q", strings.Join(args, " "), r.Code, r.Err)
		}
		stderr += r.Err
	}
	h.sim.Set(to{"refuse_link": 1})
	stderr += h.Home.Rimokon("open", tokenLink).Err
	stderr += h.Home.Rimokon("app", "spotify:track:s3cr3t-t0ken").Err
	for _, key := range []string{"text:my secret words", " text:my secret words", "KEYCODE_text:my secret words"} {
		stderr += h.Home.Rimokon("key", key).Err
	}
	h.sim.Set(to{"forget_client": true})
	stderr += h.Home.Rimokon("key", "up").Err
	log := h.read("state/rimokon/rimokon.log")
	if !strings.Contains(log, "androidtv") {
		t.Errorf("nothing was logged: %q", log)
	}
	log = said(log)
	secrets := []string{code, mac, strings.ReplaceAll(mac, ":", ""), video, "example.com", "s3cr3t-t0ken", "my secret", "PRIVATE KEY"}
	for _, f := range []string{"cert", "key"} {
		for _, l := range strings.Split(h.read(keys+"/androidtv-"+f+".pem"), "\n") {
			if l != "" && !strings.HasPrefix(l, "-----") {
				secrets = append(secrets, l)
			}
		}
	}
	for _, s := range secrets {
		if strings.Contains(log, s) {
			t.Errorf("the log has %q", s)
		}
		if strings.Contains(stderr, s) {
			t.Errorf("stderr had %q", s)
		}
	}
}

// said strips log prefixes. A process ID can contain every digit of a pairing code.
func said(log string) string { return logPrefix.ReplaceAllString(log, "") }

var logPrefix = regexp.MustCompile(`(?m)^\S+ \S+ [A-Z]+ \[\d+\] `)

func TestSaid_LeavesOutEachLinesTimeAndPid(t *testing.T) {
	log := "2026-12-15T17:05:31.871+0300 rimokon INFO [123456] pair: exit 0 in 0.31s\n" +
		"2026-12-15T17:05:32.001+0300 androidtv DEBUG [4412] key: 654321 [99]\n"
	if got, want := said(log), "pair: exit 0 in 0.31s\nkey: 654321 [99]\n"; got != want {
		t.Errorf("said %q, want %q", got, want)
	}
}

func slicesHasAny(list []string, words ...string) bool {
	return slices.ContainsFunc(list, func(w string) bool { return slices.Contains(words, w) })
}
