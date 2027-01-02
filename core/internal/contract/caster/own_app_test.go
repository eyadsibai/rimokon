//go:build linux || darwin

package caster

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/firetv"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	rokusim "github.com/eyadsibai/rimokon/core/internal/sim/roku"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// A broadcast of a YouTube link, on TVs that open it in their own YouTube app (#139). The program is the real
// one throughout: what the service has it do for a TV reaches that TV's simulator.

// table is a TV in the settings, with these fields besides its kind and address.
func table(name, kind, host string, fields ...string) string {
	return fmt.Sprintf("[tv.%s]\nkind = '%s'\nhost = '%s'\n%s\n", name, kind, host, strings.Join(fields, "\n"))
}

func rokuTV(t *testing.T) *rokusim.Sim {
	t.Helper()
	sim, err := rokusim.Start(rokusim.Options{Host: contract.Loopback(t), Port: rokusim.FreePort, SSDPPort: rokusim.FreePort})
	must(t, err)
	t.Cleanup(func() { sim.Close() })
	return sim
}

func rokuTable(name string, sim *rokusim.Sim) string {
	return table(name, "roku", sim.Host(), fmt.Sprintf("api_port = %d", sim.Port()))
}

// fireTV is a simulated Fire TV that has allowed this computer, and its table in the settings.
func (f *fixture) fireTV(name string) (*firetv.Sim, string) {
	f.t.Helper()
	sim, err := firetv.Start(firetv.Options{Host: contract.Loopback(f.t), Port: firetv.FreePort, DIALPort: firetv.FreePort, SSDPPort: firetv.FreePort,
		TV: object{"prompt": firetv.Allowed}})
	must(f.t, err)
	f.t.Cleanup(func() { sim.Close() })
	line := table(name, "firetv", sim.Host(), fmt.Sprintf("api_port = %d", sim.Port()))
	f.ConfigTOML(line)
	if r := f.Run("rimokon", "-t", name, "pair"); r.Code != 0 {
		f.t.Fatalf("pair: exit %d %q", r.Code, r.Err)
	}
	return sim, line
}

// fireTVPlays is what its YouTube app says once it has the video, this many seconds in.
func fireTVPlays(at int) object {
	return object{"playing": object{"package": firetv.YouTube, "title": "A video", "state": 3, "position": at, "jump": 10}}
}

// androidTV is a simulated Android TV that knows this computer, and its table in the settings. It's on any address when
// opts says none.
func (f *fixture) androidTV(name string, opts atvremote.Options) (*contract.Sim, string) {
	f.t.Helper()
	cert, key, err := remotev2.MakeIdentity("Beam")
	must(f.t, err)
	b, _ := pem.Decode(cert)
	known, err := x509.ParseCertificate(b.Bytes)
	must(f.t, err)
	opts.Paired = []*x509.Certificate{known}
	if opts.Host == "" {
		opts.Host = contract.Loopback(f.t)
	}
	tv := contract.NewSim(f.t, func() (contract.Simulator, error) { return atvremote.Start(opts) })
	sim := tv.Simulator.(*atvremote.Sim)
	must(f.t, os.MkdirAll(f.Path("config/rimokon/keys"), 0o700))
	f.File("config/rimokon/keys/androidtv-cert.pem", string(cert), 0o600)
	f.File("config/rimokon/keys/androidtv-key.pem", string(key), 0o600)
	return tv, table(name, "androidtv", sim.Host(), fmt.Sprintf("api_port = %d", sim.APIPort()),
		fmt.Sprintf("pair_port = %d", sim.PairPort()), fmt.Sprintf("mac = '%s'", sim.MAC()))
}

// line is what a broadcast says of this TV: its state, and the words beside it.
func (f *fixture) line(name string) string {
	f.t.Helper()
	for _, row := range list(f.status()["group"]) {
		if r := obj(row); r["name"] == name {
			return text(r["state"]) + " " + text(r["message"])
		}
	}
	return ""
}

func (f *fixture) says(name, want string) {
	f.t.Helper()
	f.Until(name+" to say "+want, func() bool { return f.line(name) == want })
}

// A Roku takes no video from this computer, but its YouTube app takes a link: it has that one, and nothing else.
func TestBroadcastOnARoku(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f := newFixture(t, "living")
	f.runsItself()
	den := rokuTV(t)
	f.ConfigTOML("default = 'living'\n" + table("living", "dlna", f.tv.Host()) + rokuTable("den", den))
	f.setPlan(youtubePlan())
	f.ok("play", youtubeLink, "--all")
	tvs := f.groupStates(object{"living": "playing", "den": "playing"})
	equal(t, []any{tvs["living"]["mode"], tvs["den"]["mode"]}, []any{"stream", "tvapp"})
	if on := den.State().Playing; on == nil || on.App != "837" || on.ContentID != "dQw4w9WgXcQ" {
		t.Errorf("the Roku plays %+v", on)
	}
	f.ok("stop")

	// A file, another link, and one that's converted here or only heard are nothing for it
	const skips = "rimokon: skipping den: Roku can't take a video\n"
	f.cast("play", "--all", f.video("a.mp4", nil, nil)).Want(0, "", skips)
	tvs = f.groupStates(object{"living": "playing", "den": "skipped"})
	equal(t, tvs["den"]["message"], "Roku can't take a video")
	for _, args := range [][]string{{"https://example.com/a.mp4"}, {"--transcode", youtubeLink}, {"--audio", youtubeLink}} {
		f.cast(append([]string{"play", "--all"}, args...)...).Want(0, "", skips)
	}
	f.ok("stop")
	if opened := den.State().Launches; len(opened) != 1 {
		t.Errorf("the Roku was told to open %+v", opened)
	}
}

// With only a Roku the link is for it all the same, however it's named, and from stdin, which only the caster
// reads. What it can't have is refused before the caster has it.
func TestBroadcastOnARokuAlone(t *testing.T) {
	f := bareFixture(t)
	f.runsItself()
	den := rokuTV(t)
	f.ConfigTOML("default = 'den'\n" + rokuTable("den", den))
	t.Cleanup(f.end)
	opens := func(n int, r *contract.Result) {
		t.Helper()
		r.Did("", "")
		f.groupStates(object{"den": "playing"})
		if opened := den.State().Launches; len(opened) != n {
			t.Fatalf("the Roku was told to open %+v", opened)
		}
	}
	opens(1, f.Run("rimokon", "cast", "--all", youtubeLink))
	opens(2, f.Run("rimokon", "cast", "--to", "den", youtubeLink))
	opens(3, f.Input(youtubeLink+"\n").Rimokon("cast", "--to=den", "--stdin"))
	f.ok("stop")
	for _, args := range [][]string{{"--all", "--transcode", youtubeLink}, {"--to", "den", "https://example.com/a.mp4"}, {"--all", "a.mp4"}} {
		f.Run("rimokon", append([]string{"cast"}, args...)...).Want(2, "", "rimokon: the den (roku) can't cast media\n")
	}
	f.Input("https://example.com/a.mp4\n").Rimokon("cast", "--all", "--stdin").
		Want(1, "", "rimokon: skipping den: Roku can't take a video\nrimokon: none of those TVs can take a video\n")
}

const (
	inItsApp = "playing In its YouTube app"
	noEnd    = ". Rimokon can't tell when the video ends there"
	wentOff  = "stopped The TV was turned off"
)

// An Android TV that's off is turned on first, and has the link once it's on, from where the others are by then. Turned
// off later it has left the broadcast, and the others play on.
func TestBroadcastWakesAnAndroidTVForItsOwnApp(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f := newFixture(t, "living")
	f.runsItself()
	f.Home = f.With("RIMOKON_TEST_NO_WOL=1")
	gate := simkit.NewGate()
	den, line := f.androidTV("den", atvremote.Options{Gate: gate})
	f.ConfigTOML("default = 'living'\n" + table("living", "dlna", f.tv.Host()) + line)
	f.setPlan(youtubePlan())
	gate.Hold(simkit.Both) // in deep standby: nothing there answers
	f.ok("play", youtubeLink, "--all")
	f.says("den", "connecting Waking the TV…")
	f.Until("the other TV to be well under way", func() bool { return f.tv.State().Position >= 7 })
	if said := f.line("den"); said != "connecting Waking the TV…" {
		t.Fatalf("den: %s", said)
	}
	gate.Release()
	f.says("den", inItsApp+noEnd)
	var state atvremote.State
	den.State(&state)
	if opened := state.Launches; len(opened) != 1 || !regexp.MustCompile(`^https://www\.youtube\.com/watch\?v=dQw4w9WgXcQ&t=(\d|\d\d)s$`).MatchString(opened[0]) {
		t.Errorf("the TV opened %q", opened)
	}
	// Somebody turns it off
	den.Set(object{"power": "standby"})
	f.says("den", wentOff)
	f.groupStates(object{"living": "playing", "den": "stopped"})
	keys := len(state.Keys)
	f.ok("stop")
	if den.State(&state); len(state.Keys) != keys || state.Power != "standby" {
		t.Errorf("a TV that had left was told %v", state.Keys)
	}
}

// A Roku that's off is turned on first too. Its app begins the video at the start, and Rimokon says so, and that it can't
// take it anywhere else. Once it's off again the broadcast, which was on that TV alone, is over.
func TestBroadcastWakesARokuForItsOwnApp(t *testing.T) {
	f := bareFixture(t)
	f.runsItself()
	den := rokuTV(t)
	must(t, den.Set(object{"power": "DisplayOff"}))
	f.ConfigTOML("default = 'den'\n" + rokuTable("den", den))
	t.Cleanup(f.end)
	f.ok("play", "--all", youtubeLink+"&t=30s")
	f.says("den", inItsApp+", from the beginning"+noEnd)
	st := den.State()
	if st.Power != "PowerOn" || !slices.Equal(st.Keys, []string{"PowerOn"}) || len(st.Launches) != 1 {
		t.Errorf("the Roku is %s, and was told %v and to open %+v", st.Power, st.Keys, st.Launches)
	}
	const stays = "Rimokon can't jump in the YouTube app of den, so the video goes on there as it was"
	f.fails(stays, "seek", "60")
	f.fails("no TV in the broadcast says where it is in the video", "resync")
	must(t, den.Set(object{"power": "DisplayOff"}))
	f.says("den", wentOff)
	f.until(object{"state": "stopped"})
}

// A Fire TV says what its apps play over the same debugging that Rimokon controls it with. So a broadcast follows the video
// there, and can take it to another place.
func TestBroadcastWakesAFireTVForItsOwnApp(t *testing.T) {
	f := bareFixture(t)
	f.runsItself()
	den, line := f.fireTV("den")
	must(t, den.Set(object{"power": "Asleep"}))
	f.ConfigTOML("default = 'den'\n" + line)
	t.Cleanup(f.end)
	f.ok("play", "--all", youtubeLink+"&t=30s")
	f.Until("the TV to have the link", func() bool { return den.State().VideoURL != "" })
	if st := den.State(); st.Power != "Awake" || st.VideoURL != youtubeLink+"&t=30s" {
		t.Errorf("the TV is %s, and opened %s", st.Power, st.VideoURL)
	}
	must(t, den.Set(fireTVPlays(30)))
	f.until(object{"state": "playing", "leader": "den"}) // it's known by then where the video is
	f.says("den", inItsApp)
	f.ok("seek", "60")
	st := den.State()
	if p := st.Playing; p == nil || p.Position < 54 || p.Position > 90 {
		t.Errorf("after the jump it plays %+v", p)
	}
	if len(st.Unknown) > 0 {
		t.Errorf("the TV doesn't know %q", st.Unknown)
	}
}

// The command that opens a Samsung's app wakes it. Until it's on nothing else is tried, as it would be for a TV that is cast to.
func TestBroadcastOnASamsungThatsOff(t *testing.T) {
	f := bareFixture(t)
	f.runsItself()
	f.Home = f.With("RIMOKON_TEST_NO_WOL=1")
	den := contract.NewSim(t, func() (contract.Simulator, error) {
		return samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...)})
	})
	f.ConfigTOML("default = 'den'\n" + table("den", "samsung", den.Host(), "mac = '"+samsung.DefaultMAC+"'"))
	t.Cleanup(f.end)
	f.Run("rimokon", "-t", "den", "tv", "pair").Want(0, "Accept the prompt on the TV...\npaired.\n", "")
	den.Set(object{"power": "standby"})
	f.ok("play", "--all", youtubeLink)
	f.says("den", "connecting Waking the TV…")
	den.Set(object{"power": "on"})
	f.says("den", inItsApp+noEnd)
	var state samsung.State
	if den.State(&state); len(state.Launches) != 1 || len(state.DLNA.Actions) != 0 {
		t.Errorf("the Samsung was told to open %+v, and cast to with %q", state.Launches, state.DLNA.Actions)
	}
	den.Set(object{"power": "standby"})
	f.says("den", wentOff)
	f.until(object{"state": "stopped"})
}

// ownAppTV is a TV that plays a link in its own YouTube app, for what a stop does there.
type ownAppTV struct {
	line    string
	youtube func() // it has opened the link (the simulators don't always show that)
	netflix func() // and somebody something else
	told    func() int
}

func (f *fixture) ownAppTV(kind string) (tv ownAppTV) {
	f.t.Helper()
	shows := func(den *contract.Sim, app string) func() { return func() { den.Set(object{"app": app}) } }
	switch kind {
	case "lg":
		f.youtube()
		den, line := f.lgTV("den")
		tv.line, tv.youtube, tv.netflix = line, shows(den, "youtube.leanback.v4"), shows(den, "netflix")
		tv.told = func() int {
			var st lg.State
			den.State(&st)
			return count(st.Media, "stop")
		}
	case "androidtv":
		den, line := f.androidTV("den", atvremote.Options{})
		tv.line, tv.youtube, tv.netflix = line, shows(den, "com.google.android.youtube.tv"), shows(den, "com.netflix.ninja")
		tv.told = func() int {
			var st atvremote.State
			den.State(&st)
			return len(slices.DeleteFunc(st.Keys, func(k atvremote.Key) bool { return k.Code != mediaStop }))
		}
	case "firetv":
		den, line := f.fireTV("den")
		tv.line, tv.youtube = line, func() { must(f.t, den.Set(fireTVPlays(5))) }
		tv.netflix = func() { must(f.t, den.Set(object{"app": "com.netflix.ninja", "playing": nil})) }
		tv.told = func() int {
			return len(slices.DeleteFunc(den.State().Keys, func(code int) bool { return code != mediaStop }))
		}
	case "roku":
		den := rokuTV(f.t)
		tv.line, tv.youtube = rokuTable("den", den), func() {}
		tv.netflix = func() { must(f.t, den.Set(object{"app": "12"})) }
		tv.told = func() int { return count(den.State().Keys, "Home") }
	}
	return tv
}

// A person's stop goes to a TV in its own app, whatever is in front there by then. A caster that ends by itself asks the TV
// first, and leaves another app alone (#824).
func TestStopInATVsOwnApp(t *testing.T) {
	for _, kind := range []string{"lg", "androidtv", "firetv", "roku"} {
		t.Run(kind, func(t *testing.T) {
			f := bareFixture(t)
			f.runsItself()
			tv := f.ownAppTV(kind)
			f.ConfigTOML("default = 'den'\n" + tv.line)
			t.Cleanup(f.end)
			told := 0
			for _, c := range []struct {
				what  string
				other bool
				ends  func()
				stops int
			}{
				{"a person's stop", false, func() { f.ok("stop") }, 1},
				{"a person's stop, with Netflix on", true, func() { f.ok("stop") }, 1},
				{"the caster's end", false, f.end, 1},
				{"the caster's end, with Netflix on", true, f.end, 0},
			} {
				f.ok("play", "--all", youtubeLink)
				f.groupStates(object{"den": "playing"})
				if tv.youtube(); c.other {
					tv.netflix()
				}
				c.ends()
				if n := tv.told() - told; n != c.stops {
					t.Errorf("%s: the TV got %d stops, not %d", c.what, n, c.stops)
				}
				told = tv.told()
			}
		})
	}
}
