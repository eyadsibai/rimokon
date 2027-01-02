//go:build linux || darwin

package caster

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// A cast to speakers (#139): one sound in some Sonos rooms, which play together for it.

// castRooms are a home with Sonos rooms in one system, each at an address of its own, and no TV. Nothing plays there.
type castRooms struct {
	*fixture
	sim    map[string]*sonos.Sim
	house  *sonos.Household
	tables string         // of the speakers, in the settings
	read   map[string]int // how many of a room's actions told has had
}

func newCastRooms(t *testing.T, names ...string) *castRooms {
	t.Helper()
	t.Parallel()
	if len(names) > 1 && contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	r := &castRooms{fixture: bareFixture(t), sim: map[string]*sonos.Sim{}, read: map[string]int{}}
	var all []*sonos.Sim
	port := sonos.FreePort
	for _, name := range names {
		s := newRoom(t, titled(name), port)
		port = s.Port()
		r.sim[name], all = s, append(all, s)
		r.tables += r.table(name)
	}
	r.house = sonos.House(all...)
	r.Home = r.With(fmt.Sprintf("RIMOKON_SONOS_PORT=%d", port))
	r.ConfigTOML(r.tables)
	t.Cleanup(r.end) // before the rooms and the home go away
	return r
}

// withTVs adds TVs to the home.
func (r *castRooms) withTVs(names ...string) map[string]*dlnasim.Sim {
	r.t.Helper()
	tvs, tables := map[string]*dlnasim.Sim{}, r.tables
	for _, name := range names {
		tv, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(r.t, 1900), Name: name + " TV"})
		must(r.t, err)
		r.t.Cleanup(func() { tv.Close() })
		tvs[name] = tv
		tables += fmt.Sprintf("[tv.%s]\nkind = 'dlna'\nhost = '%s'\n", name, tv.Host())
		r.File("tv-hosts/"+name, tv.Host()+"\n", 0o600)
	}
	r.ConfigTOML(tables)
	r.t.Cleanup(r.end)
	return tvs
}

// newRoom is a Sonos that plays nothing, at an address of its own.
func newRoom(t *testing.T, name string, port int) *sonos.Sim {
	t.Helper()
	var ports []int
	if port != sonos.FreePort {
		ports = append(ports, port)
	}
	s, err := sonos.Start(sonos.Options{Host: contract.Loopback(t, ports...), Port: port, Name: name})
	must(t, err)
	t.Cleanup(func() { s.Close() })
	must(t, s.Set(object{"playback": "STOPPED"}))
	return s
}

func titled(name string) string { return strings.ToUpper(name[:1]) + name[1:] }

func (r *castRooms) table(name string) string {
	return fmt.Sprintf("[speaker.%s]\nkind = 'sonos'\nhost = '%s'\n", name, r.sim[name].Host())
}

// song is a music file that a Sonos plays as it is, 600 s long.
func (r *castRooms) song(name string) string {
	return r.video(name, []byte(strings.Repeat(name+" ", 5000)), musicProbe("mp3", "mp3"))
}

// told is what a room was told to do since the last time, without what it was asked.
func (r *castRooms) told(name string) []string {
	r.t.Helper()
	told := []string{}
	actions := r.sim[name].State().Actions
	for _, a := range actions[r.read[name]:] {
		uri := a.Args.Get("CurrentURI")
		leader, joins := strings.CutPrefix(uri, "x-rincon:")
		file, _, _ := strings.Cut(path.Base(uri), "?")
		switch {
		case strings.HasPrefix(a.Action, "Get"):
		case joins:
			told = append(told, "join "+r.called(leader))
		case a.Action == "SetAVTransportURI":
			told = append(told, "have "+file)
		case a.Action == "BecomeCoordinatorOfStandaloneGroup":
			told = append(told, "leave")
		case a.Action == "Seek":
			told = append(told, "seek "+a.Args.Get("Target"))
		default:
			told = append(told, strings.ToLower(a.Action))
		}
	}
	r.read[name] = len(actions)
	return told
}

func (r *castRooms) called(uid string) string {
	for name, s := range r.sim {
		if s.State().UID == uid {
			return name
		}
	}
	return uid
}

func (r *castRooms) tells(name string, want ...string) {
	r.t.Helper()
	if got := r.told(name); !slices.Equal(got, want) {
		r.t.Errorf("%s was told %q, want %q", name, got, want)
	}
}

func (r *castRooms) groups(want string) {
	r.t.Helper()
	if got := r.house.Groups(); got != want {
		r.t.Errorf("the groups are %s, want %s", got, want)
	}
}

// playing waits until a cast plays.
func (r *castRooms) playing(more object) object {
	r.t.Helper()
	want := object{"state": func(v any) bool { return v == "playing" || v == "error" || v == "stopped" }}
	for k, v := range more {
		want[k] = v
	}
	st := r.until(want)
	if st["state"] != "playing" {
		r.t.Fatalf("it doesn't play: %v\n%s", st, r.daemonLog())
	}
	return st
}

// ends has the song come to its end, at the room that leads them.
func (r *castRooms) ends(leader string) {
	r.t.Helper()
	r.rimokonCast("seek", "595").Want(0, "", "")
	r.until(object{"position": func(v any) bool { return inRange(v, 595, 600) }})
	r.sim[leader].Ends()
}

// whole waits until a room has fetched all of a file.
func (r *castRooms) whole(name string, bytes int64) sonos.Fetch {
	r.t.Helper()
	var got sonos.Fetch
	r.Until("the whole file at "+name, func() bool {
		for _, f := range r.sim[name].State().Fetches {
			if f.Method == "GET" && f.Done && f.Bytes == bytes {
				got = f
				return true
			}
		}
		return false
	})
	return got
}

// A home with one speaker, and no TV.
func TestSpeakersOne(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	song, size := r.song("song.mp3"), int64(5000*len("song.mp3 "))
	r.rimokonCast("--speakers", "kitchen", song).Want(0, "", "")
	st := r.playing(nil)
	mediaEqual(t, []any{st["speakers"], st["via"], st["mode"], st["duration"], st["tv"], st["message"]},
		[]any{[]any{"kitchen"}, "speakers", "direct", 600, nil, ""})
	r.tells("kitchen", "have song.mp3", "play")
	got := r.whole("kitchen", size)
	mediaEqual(t, []any{got.Status, got.Type}, []any{200, "audio/mpeg"})
	if out := r.rimokonCast("status").Out; !strings.HasPrefix(out, "playing on kitchen  0:0") || !strings.Contains(out, " / 10:00\n▶  1. song.mp3\n") {
		t.Errorf("the status is %q", out)
	}
	if !contract.OneLoopback() { // it's only for the speaker
		address, _ := strings.CutPrefix(got.URL, "http://127.0.0.1:"+fmt.Sprint(r.port))
		code, _, _ := r.mediaRequest(address, offHost, "GET", 0)
		mediaEqual(t, code, http.StatusForbidden)
	}

	r.rimokonCast("pause").Want(0, "", "")
	r.until(object{"state": "paused"})
	r.Until("the speaker to pause", func() bool { return r.sim["kitchen"].State().Playback == "PAUSED_PLAYBACK" })
	r.rimokonCast("resume").Want(0, "", "")
	r.until(object{"state": "playing"})
	r.rimokonCast("seek", "300").Want(0, "", "")
	r.until(object{"position": func(v any) bool { return inRange(v, 300, 330) }})
	r.Until("the rest of the song", func() bool {
		return slices.ContainsFunc(r.sim["kitchen"].State().Fetches, func(f sonos.Fetch) bool {
			return f.Range == fmt.Sprintf("bytes=%d-", size/2) && f.Status == http.StatusPartialContent
		})
	})
	r.rimokonCast("stop").Want(0, "", "")
	mediaEqual(t, r.status()["state"], "stopped")
	r.tells("kitchen", "pause", "play", "seek 0:05:00", "stop") // and never its volume, or its group

	r.rimokonCast("--speakers", "kitchen", "--at", "1:00", song).Want(0, "", "") // and not where it was stopped
	r.until(object{"state": "playing", "position": func(v any) bool { return inRange(v, 60, 90) }})
	r.tells("kitchen", "have song.mp3", "play", "seek 0:01:00")
}

func TestSpeakersSeveral(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath", "office", "den")
	r.house.Put("Office", "Den")
	must(t, r.sim["bath"].Set(object{"volume": 40}))
	song := r.song("song.mp3")

	// Nobody is there to ask
	r.rimokonCast("--speakers", "bath,kitchen", song).Want(3, "",
		"rimokon: bath and kitchen play together until this is over. To go on, add --yes\n")
	r.groups("Bath, Kitchen, Office+Den")
	mediaEqual(t, r.status()["state"], "idle")

	r.rimokonCast("--speakers", "bath,kitchen", "--yes", song).Want(0, "", "")
	mediaEqual(t, r.playing(nil)["speakers"], []any{"bath", "kitchen"})
	var said object // and a panel, which asks only for this
	must(t, json.Unmarshal([]byte(r.Rimokon("status", "--json").Out), &said))
	if now := obj(said["cast"]); !jsonEqual(now["speakers"], []any{"bath", "kitchen"}) || now["tv"] != nil {
		t.Errorf("rimokon status --json says %v", now)
	}
	r.groups("Bath+Kitchen, Office+Den")
	r.tells("bath", "have song.mp3", "play")
	r.tells("kitchen", "join bath")
	if out := r.rimokonCast("status").Out; !strings.HasPrefix(out, "playing on bath and kitchen  ") {
		t.Errorf("the status is %q", out)
	}
	for _, name := range []string{"office", "den"} { // nobody named them: all that's asked is who plays with whom
		for _, a := range r.sim[name].State().Actions {
			if a.Action != "GetZoneGroupState" {
				t.Errorf("%s was asked for something: %v", name, a)
			}
		}
	}
	r.rimokonCast("stop").Want(0, "", "")
	r.groups("Bath, Kitchen, Office+Den")
	r.tells("bath", "stop")
	r.tells("kitchen", "leave")
	mediaEqual(t, []any{r.sim["bath"].State().Volume, r.sim["kitchen"].State().Volume}, []any{40, 25})
	mediaEqual(t, r.saved("rooms.json"), nil)
}

// Somebody at the terminal is asked, with what it would change for whom.
func TestSpeakersAsked(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath", "office")
	r.house.Put("Kitchen", "Office")
	r.house.Queue("Kitchen")
	song := r.song("song.mp3")
	const asks = "kitchen and bath play together until this is over.\nkitchen leaves office, which goes on without it.\n" +
		"Something else plays in kitchen now, and that stops.\nGo on? [y/N] "
	no := r.OnATerminal([]contract.Answer{{After: "Go on? [y/N] ", Type: ""}}, "cast", "--speakers", "kitchen,bath", song)
	no.Want(1, asks+"\nrimokon: nothing was changed\n", "")
	r.groups("Bath, Kitchen+Office")
	mediaEqual(t, []any{r.status()["state"], r.sim["kitchen"].State().Playback}, []any{"idle", "PLAYING"})

	yes := r.OnATerminal([]contract.Answer{{After: "Go on? [y/N] ", Type: "y"}}, "cast", "--speakers", "kitchen,bath", song)
	if yes.Code != 0 || !strings.HasPrefix(yes.Out, asks) {
		t.Fatalf("exit %d: %s%s", yes.Code, yes.Out, yes.Err)
	}
	r.playing(nil)
	r.groups("Bath+Kitchen, Office")
	mediaEqual(t, r.sim["office"].State().Playback, "PLAYING") // it goes on
	r.tells("office")

	// Another song for the same rooms changes nothing for anybody
	r.rimokonCast("--speakers", "kitchen,bath", r.song("other.mp3")).Want(0, "", "")
	r.playing(object{"title": "other.mp3"})
	r.groups("Bath+Kitchen, Office")

	r.rimokonCast("stop").Want(0, "", "")
	r.groups("Bath, Office+Kitchen")
	mediaEqual(t, r.sim["office"].State().Playback, "PLAYING")
	r.tells("office")
}

func TestSpeakersAll(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath", "office")
	must(t, r.sim["bath"].Close())
	r.rimokonCast("--all-speakers", "--yes", r.song("song.mp3")).Want(0, "", "")
	mediaEqual(t, r.playing(nil)["speakers"], []any{"kitchen", "office"})
	r.rimokonCast("stop").Want(0, "", "")
	r.groups("Bath, Kitchen, Office")

	// Named, it has to be there
	r.rimokonCast("--speakers", "kitchen,bath", "--yes", r.song("song.mp3")).WantMatch(1, "", `rimokon: bath: no answer from the Sonos \((?s:.*)`)
	r.groups("Bath, Kitchen, Office")
}

// A folder's songs go on in the same rooms, one after the other, and the groups are back after the last.
func TestSpeakersFolder(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath")
	first := r.song("album/1.mp3")
	r.song("album/2.mp3")
	r.rimokonCast("--speakers", "kitchen,bath", "--yes", path.Dir(first)).Want(0, "", "")
	r.playing(object{"title": "1.mp3"})
	r.ends("kitchen")
	r.playing(object{"title": "2.mp3", "index": 1})
	r.rimokonCast("prev").Want(0, "", "")
	r.playing(object{"title": "1.mp3", "index": 0})
	r.rimokonCast("next").Want(0, "", "")
	r.playing(object{"title": "2.mp3", "index": 1})
	r.tells("bath", "join kitchen")
	r.groups("Kitchen+Bath")
	r.ends("kitchen")
	r.until(object{"state": "idle", "message": "Finished", "regrouping": nil})
	r.groups("Bath, Kitchen")
	r.tells("bath", "leave")
}

// What's wrong with a command is said before a service is started.
func TestSpeakersMistakes(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	r.ConfigTOML(r.table("kitchen") + "[speaker.attic]\nkind = 'heos'\nhost = '" + offHost + "'\n[tv.living]\nkind = 'dlna'\nhost = '" + offHost + "'\n")
	song := r.song("song.mp3")
	const names = "--speakers takes the speakers' names, with commas between them: --speakers kitchen,bath"
	for _, c := range []struct {
		code int
		says string
		args []string
	}{
		{2, names, []string{song, "--speakers"}},
		{2, names, []string{song, "--speakers="}},
		{2, names, []string{song, "--speakers", " , "}},
		{2, "--speakers or --all-speakers, not both", []string{song, "--speakers", "kitchen", "--all-speakers"}},
		{2, "--yes is for --speakers and --all-speakers: nothing else asks", []string{song, "--yes"}},
		{2, "a cast plays on speakers or on TVs, not on both: leave out --to and --all, or --speakers and --all-speakers",
			[]string{song, "--speakers", "kitchen", "--to", "living"}},
		{2, "Rimokon can't play this on attic: a cast plays on Sonos speakers", []string{song, "--speakers", "kitchen,attic"}},
	} {
		r.rimokonCast(c.args...).Want(c.code, "", "rimokon: "+c.says+"\n")
	}
	if got := r.rimokonCast(song, "--speakers", "cellar"); got.Code == 0 || !strings.Contains(got.Err, "cellar") {
		t.Errorf("exit %d: %s", got.Code, got.Err)
	}
	r.ConfigTOML("[speaker.attic]\nkind = 'heos'\nhost = '" + offHost + "'\n")
	r.rimokonCast(song, "--all-speakers").Want(2, "", "rimokon: none of the speakers that are set up can play this: a cast plays on Sonos speakers\n")
	r.ConfigTOML("")
	r.rimokonCast(song, "--all-speakers").Want(1, "", "rimokon: no speakers are set up yet; run: rimokon setup\n")
	mediaEqual(t, r.pid(), 0)
	r.tells("kitchen")
}

// A firewall is the likeliest reason for speakers that never ask for the sound: what lets them in is said word for word.
func TestSpeakersThatNeverFetch(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath")
	for _, s := range r.sim {
		must(t, s.Set(map[string]any{"blocked": true}))
	}
	r.rimokonCast("--speakers", "kitchen,bath", "--yes", r.song("song.mp3")).Want(0, "", "")
	r.until(object{"state": "error", "message": "The speakers never fetched the sound from this computer. If it has a firewall, run: " +
		"rimokon firewall --speakers kitchen,bath"})
	r.waitFor("Bath, Kitchen")
}

// In a home without a TV, a cast that names nothing says how to hear it on the speakers.
func TestSpeakersInAHomeWithoutATV(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	r.ConfigTOML(r.table("kitchen"))
	r.rimokonCast(r.song("song.mp3")).Want(0, "", "")
	r.until(object{"state": "error", "message": "no TV is set up yet. To hear it on speakers, run: rimokon cast --speakers kitchen <file>"})
	r.tells("kitchen")
}

// waitFor is for what ends by itself a moment later.
func (r *castRooms) waitFor(groups string) {
	r.t.Helper()
	r.Within(30*time.Second, "the groups "+groups, func() bool { return r.house.Groups() == groups })
}
