//go:build linux || darwin

package caster

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// How speakers' groups go back after a cast, whatever becomes of it (#139), and what the rooms get to play.

// onBoth plays a song in the kitchen and the bath, which leaves the office's group for it.
func onBoth(t *testing.T, more ...string) *castRooms {
	t.Helper()
	r := newCastRooms(t, append([]string{"kitchen", "bath", "office"}, more...)...)
	r.house.Put("Office", "Bath")
	r.rimokonCast("--speakers", "kitchen,bath", "--yes", r.song("song.mp3")).Want(0, "", "")
	r.playing(nil)
	r.tells("kitchen", "have song.mp3", "play")
	r.tells("bath", "join kitchen")
	r.groups("Kitchen+Bath, Office")
	return r
}

const wereThen = "Kitchen, Office+Bath"

func TestSpeakersPutBackAtTheEnd(t *testing.T) {
	r := onBoth(t)
	r.ends("kitchen")
	mediaEqual(t, r.until(object{"state": "idle", "regrouping": nil})["message"], "Finished")
	r.groups(wereThen)
	r.tells("office")

	// The queue is still for them, and a change that was said yes to needs no other yes
	r.rimokonCast("restart").Want(0, "", "")
	mediaEqual(t, r.playing(nil)["speakers"], []any{"kitchen", "bath"})
	r.groups("Kitchen+Bath, Office")
	r.rimokonCast("quit").Want(0, "", "") // ends what plays there, and waits for the groups
	r.groups(wereThen)
	mediaEqual(t, r.sim["kitchen"].State().Playback, "STOPPED")
	mediaEqual(t, r.saved("rooms.json"), nil)
	r.rimokonCast("resume").Want(0, "", "")
	mediaEqual(t, r.playing(nil)["speakers"], []any{"kitchen", "bath"})
}

func TestSpeakersPutBackAfterAFailedStart(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath", "office")
	r.house.Put("Office", "Bath")
	song := r.song("song.mp3")
	play := []string{"--speakers", "kitchen,bath", "--yes", song}

	// A room that doesn't join
	must(t, r.sim["bath"].Set(object{"errors": object{"SetAVTransportURI": 714}}))
	r.rimokonCast(play...).Want(0, "", "")
	st := r.until(object{"state": "error", "regrouping": nil})
	if m := text(st["message"]); !strings.Contains(m, "Error 714 received") {
		t.Errorf("it says %q", m)
	}
	r.groups(wereThen)
	r.tells("kitchen")
	mediaEqual(t, r.saved("rooms.json"), nil)

	// The one that leads them takes no sound: as it is, or converted
	must(t, r.sim["bath"].Set(object{"errors": object{}}))
	must(t, r.sim["kitchen"].Set(object{"errors": object{"SetAVTransportURI": 714}}))
	r.rimokonCast(play...).Want(0, "", "")
	st = r.until(object{"state": "error", "regrouping": nil, "message": func(v any) bool { return strings.HasPrefix(text(v), "The speakers refused") }})
	if m := text(st["message"]); !strings.HasPrefix(m, "The speakers refused the sound: ") {
		t.Errorf("it says %q", m)
	}
	r.tells("kitchen", "have song.mp3", "have audio.mp3")
	r.groups(wereThen)
}

// What somebody has changed meanwhile stays, and it's said.
func TestSpeakersThatSomebodyChanged(t *testing.T) {
	r := onBoth(t)
	r.house.Put("Kitchen", "Bath", "Office")                                     // from the Sonos app
	const says = "bath stays as it is, as somebody has changed its group since." // (the kitchen's group wasn't changed for it)
	r.rimokonCast("stop").Want(0, says+"\n", "")
	r.groups("Kitchen+Bath+Office")
	r.tells("kitchen", "stop")
	r.tells("bath")
	r.tells("office")
	mediaEqual(t, r.status()["message"], says)
	mediaEqual(t, r.saved("rooms.json"), nil)
}

// What somebody starts there goes on, and is theirs: nothing of it is stopped, and its rooms stay together.
func TestSpeakersThatSomebodyTookOver(t *testing.T) {
	r := onBoth(t)
	r.house.Queue("Kitchen")
	st := r.until(object{"state": "stopped", "regrouping": nil})
	mediaEqual(t, st["message"], "Something else was started on the speakers. bath stays in its group, as something else plays there now.")
	r.groups("Kitchen+Bath, Office")
	mediaEqual(t, r.sim["kitchen"].State().Playback, "PLAYING")
	r.rimokonCast("stop").Want(0, "", "")
	r.tells("kitchen")
	r.tells("bath")
}

// A service that's killed can put nothing back: the next one does.
func TestSpeakersAfterACrash(t *testing.T) {
	r := onBoth(t)
	r.signal(syscall.SIGKILL)
	r.Until("the service to be gone", func() bool { return len(r.services()) == 0 })
	r.groups("Kitchen+Bath, Office")
	const says = "The groups of kitchen and bath are still as a cast that ended early left them. To put them back, run: rimokon cast stop"
	mediaEqual(t, r.status()["message"], says)
	mediaEqual(t, r.sim["kitchen"].State().Playback, "PLAYING")
	r.rimokonCast("stop").Want(0, "", "")
	r.groups(wereThen)
	mediaEqual(t, []any{r.sim["kitchen"].State().Playback, r.status()["message"]}, []any{"STOPPED", ""})

	// And without being told to, once it runs for something else
	r.rimokonCast("play", "--speakers", "kitchen,bath", "--yes", r.song("other.mp3")).Want(0, "", "")
	r.playing(nil)
	r.groups("Kitchen+Bath, Office")
	r.signal(syscall.SIGKILL)
	r.Until("the service to be gone", func() bool { return len(r.services()) == 0 })
	r.rimokonCast("speakers", "office")
	r.waitFor(wereThen)
	r.Until("the kitchen to be quiet", func() bool { return r.sim["kitchen"].State().Playback == "STOPPED" })
}

// A speaker that's off at the end has the others go back, and its own turn comes later.
func TestSpeakersThatAreGoneAtTheEnd(t *testing.T) {
	r := onBoth(t)
	must(t, r.sim["bath"].Set(object{"silent": []any{"*"}}))
	stop := r.rimokonCast("stop")
	if stop.Code != 0 || !strings.Contains(stop.Out, "aren't all back yet") {
		t.Errorf("exit %d: %q %s", stop.Code, stop.Out, stop.Err)
	}
	r.groups("Kitchen+Bath, Office")
	must(t, r.sim["bath"].Set(object{"silent": []any{}}))
	r.rimokonCast("stop").Want(0, "", "")
	r.groups(wereThen)
}

// The one that leads them loses its power in the middle of a song. The other one goes back to its group.
func TestSpeakersThatGoAwayInTheMiddle(t *testing.T) {
	r := onBoth(t)
	must(t, r.sim["kitchen"].Close())
	st := r.untilFor(90*time.Second, object{"state": func(v any) bool { return v != "playing" }, "regrouping": nil})
	mediaEqual(t, []any{st["state"], st["message"]}, []any{"stopped", "Lost the speakers"})
	r.groups(wereThen)
	mediaEqual(t, r.saved("rooms.json"), nil)
}

// rimokon cast vol is for speakers. A cast may be on any of the TVs, or on several, so it says how to name one.
const notOnSpeakers = "rimokon: this cast isn't on speakers; for a TV's volume, run: rimokon -t NAME vol\n"

// A film on the TV gives the speakers back.
func TestSpeakersThenATV(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath")
	tv := r.withTVs("living")["living"]
	r.rimokonCast("--all-speakers", "--yes", r.song("song.mp3")).Want(0, "", "")
	r.playing(nil)
	r.groups("Kitchen+Bath")
	r.rimokonCast(r.video("film.mp4", nil, nil)).Want(0, "", "")
	st := r.until(object{"state": "playing", "title": "film.mp4", "regrouping": nil})
	mediaEqual(t, []any{st["tv"], st["via"], st["speakers"]}, []any{"living", "dlna", nil})
	r.rimokonCast("vol").Want(1, "", notOnSpeakers)
	r.groups("Bath, Kitchen")
	mediaEqual(t, r.sim["kitchen"].State().Playback, "STOPPED")

	// and the other way round
	r.rimokonCast("--speakers", "kitchen", r.song("other.mp3")).Want(0, "", "")
	r.playing(object{"title": "other.mp3"})
	r.Until("the TV to have stopped", func() bool { return tv.State().State != "PLAYING" })
}

// A film on several TVs gives the speakers back too, and a song on speakers ends it on all of them.
func TestSpeakersThenSeveralTVs(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath")
	tvs := r.withTVs("living", "bedroom")
	r.rimokonCast("--all-speakers", "--yes", r.song("song.mp3")).Want(0, "", "")
	r.playing(nil)
	r.groups("Kitchen+Bath")
	r.rimokonCast(r.video("film.mp4", nil, nil), "--to", "living,bedroom").Want(0, "", "")
	r.groupStates(object{"living": "playing", "bedroom": "playing"})
	r.waitFor("Bath, Kitchen")
	mediaEqual(t, []any{r.status()["speakers"], r.sim["kitchen"].State().Playback}, []any{nil, "STOPPED"})
	r.rimokonCast("vol").Want(1, "", notOnSpeakers)

	// and the other way round
	r.rimokonCast("--speakers", "kitchen", r.song("other.mp3")).Want(0, "", "")
	mediaEqual(t, r.playing(object{"title": "other.mp3"})["group"], nil)
	for name, tv := range tvs {
		r.Until(name+" to have stopped", func() bool { return tv.State().State != "PLAYING" })
	}
}

// A broadcast has one video and no queue, so what's added on speakers comes in its place. What changes there is asked
// first, and the TVs go on until somebody has said yes.
func TestSpeakersInPlaceOfABroadcast(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath")
	r.withTVs("living", "bedroom")
	r.rimokonCast(r.video("film.mp4", nil, nil), "--to", "living,bedroom").Want(0, "", "")
	both := object{"living": "playing", "bedroom": "playing"}
	r.groupStates(both)
	song := r.song("song.mp3")
	r.rimokonCast("add", "--speakers", "kitchen,bath", song).Want(3, "", "rimokon: kitchen and bath play together until this is over. To go on, add --yes\n")
	r.groupStates(both)
	r.rimokonCast("add", "--speakers", "kitchen,bath", "--yes", song).Want(0, "", "")
	mediaEqual(t, r.playing(object{"title": "song.mp3"})["speakers"], []any{"kitchen", "bath"})
}

// What a speaker kept of a cast goes back with the next stop, also when that stops a broadcast.
func TestSpeakersPutBackWithABroadcastsStop(t *testing.T) {
	r := onBoth(t)
	r.withTVs("living", "bedroom")
	must(t, r.sim["bath"].Set(object{"garbled": object{"BecomeCoordinatorOfStandaloneGroup": "hangup", "SetAVTransportURI": "hangup"}}))
	if stop := r.rimokonCast("stop"); stop.Code != 0 || !strings.Contains(stop.Out, "to try now, run: rimokon cast stop") {
		t.Errorf("exit %d: %q %s", stop.Code, stop.Out, stop.Err)
	}
	r.rimokonCast(r.video("film.mp4", nil, nil), "--to", "living,bedroom").Want(0, "", "")
	r.groupStates(object{"living": "playing", "bedroom": "playing"})
	must(t, r.sim["bath"].Set(object{"garbled": object{}}))
	r.groups("Kitchen+Bath, Office")
	r.rimokonCast("stop").Want(0, "", "")
	r.waitFor(wereThen)
}

// ---------- what they get to play ----------

// given is what a room was given to play first.
func (r *castRooms) given(name string) sonos.Args {
	r.t.Helper()
	for _, a := range r.sim[name].State().Actions {
		if a.Action == "SetAVTransportURI" {
			return a.Args
		}
	}
	r.t.Fatalf("%s was given nothing", name)
	return nil
}

// What a Sonos doesn't play as it is comes as an MP3 file of a known size, which it can jump in. It's told the song's
// own title. Its cover is only for a TV, so none is made.
func TestSpeakersGetMP3(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	flac := withCover(song("flac", "flac", itsTags))
	flac["streams"].([]object)[0]["sample_rate"], flac["streams"].([]object)[0]["channels"] = "96000", 2
	r.setPlan(object{"stream": object{"bytes": 30_000_000}, "cover": itsPicture})
	r.rimokonCast("--speakers", "kitchen", r.video("song.flac", nil, flac)).Want(0, "", "")
	st := r.playing(nil)
	mediaEqual(t, []any{st["mode"], st["duration"], st["title"], st["artist"]}, []any{"direct", 600, "Rock & <Roll>", "An artist"})
	if about := html.UnescapeString(r.given("kitchen").Get("CurrentURIMetaData")); !strings.Contains(about, "<dc:title>Rock &amp; &lt;Roll&gt;</dc:title>") {
		t.Errorf("it was told of %s", about)
	}
	if runs := r.coverRuns(); len(runs) > 0 {
		t.Errorf("a cover was made of %q", runs)
	}
	r.tells("kitchen", "have audio.mp3", "play")
	// 600 s are 25000 frames of 1152 samples at 48000 a second, and each has 960 bytes
	r.whole("kitchen", 25000*960)
	r.rimokonCast("seek", "60").Want(0, "", "")
	r.Until("the song from a minute on", func() bool {
		return slices.ContainsFunc(r.sim["kitchen"].State().Fetches, func(f sonos.Fetch) bool {
			return f.Range == fmt.Sprintf("bytes=%d-", 2500*960) && f.Status == http.StatusPartialContent && f.Done && f.Bytes == 22500*960
		})
	})
	last := r.conversions()[len(r.conversions())-1]
	if at := slices.Index(last, "-ss"); at < 0 || !strings.HasPrefix(last[at+1], "60") {
		t.Errorf("ffmpeg was run as %q", last)
	}
}

// The real ffmpeg makes that file: every part of it is as long as it's said to be, and begins with a whole frame.
func TestSpeakersGetMP3FromTheRealFFmpeg(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	r.realMediaTools("ffmpeg", "ffprobe")
	song := filepath.Join(t.TempDir(), "song.flac")
	out, err := r.mediaCommand("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=5:r=96000", "-c:a", "flac", song).CombinedOutput()
	contract.Need(t, err == nil, fmt.Sprintf("this ffmpeg can't make a FLAC: %v: %s", err, out))
	r.rimokonCast("--speakers", "kitchen", song).Want(0, "", "")
	r.playing(nil)
	const size = 209 * 960 // 5 s in frames of 24 ms, the last one whole
	got := r.whole("kitchen", size)
	address, _ := strings.CutPrefix(got.URL, fmt.Sprintf("http://127.0.0.1:%d", r.port))
	for _, c := range []struct {
		asks string
		code int
		from int
	}{{"bytes=0-", 206, 0}, {"bytes=96000-", 206, 96000}, {"bytes=100000-", 206, 100000}, {fmt.Sprintf("bytes=%d-", size-960), 206, size - 960}} {
		code, headers, data := r.mediaRequest(address, r.sim["kitchen"].Host(), "GET", 0, "Range", c.asks)
		mediaEqual(t, []any{code, headers.Get("Content-Range"), len(data)}, []any{c.code, fmt.Sprintf("bytes %d-%d/%d", c.from, size-1, size), size - c.from})
		for at := (960 - c.from%960) % 960; at < len(data); at += 960 {
			if data[at] != 0xff || data[at+1]&0xe0 != 0xe0 {
				t.Fatalf("for %s, no frame begins at %d", c.asks, at)
			}
		}
	}
	code, _, _ := r.mediaRequest(address, r.sim["kitchen"].Host(), "GET", 0, "Range", fmt.Sprintf("bytes=%d-", size))
	mediaEqual(t, code, http.StatusRequestedRangeNotSatisfiable)
}

// A station has no end, so it comes as a radio station's stream. It goes on from where it is after a pause.
func TestSpeakersGetAStation(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	link := radio(t).URL + "/listen?token=" + mediaSecret
	r.setPlan(object{"stream": object{"hold": true}, "link": object{"title": "Radio", "duration": nil, "acodec": nil, "vcodec": "none", "url": link}})
	r.Input(link+"\n").Run("cast", "play", "--speakers", "kitchen", "--stdin").Want(0, "", "")
	st := r.playing(nil)
	mediaEqual(t, []any{st["live"], st["duration"], st["title"]}, []any{true, 0, "Radio"})
	if uri := r.given("kitchen").Get("CurrentURI"); !strings.HasPrefix(uri, "x-rincon-mp3radio://127.0.0.1:") {
		t.Errorf("it was given %q", uri)
	}
	if out := r.rimokonCast("status").Out; !strings.HasPrefix(out, "playing on kitchen  live\n") {
		t.Errorf("the status is %q", out)
	}
	r.rimokonCast("seek", "+30").Want(1, "", "rimokon: a live stream can't be jumped in\n")
	r.rimokonCast("pause").Want(0, "", "")
	r.until(object{"state": "paused"})
	r.rimokonCast("resume").Want(0, "", "")
	r.until(object{"state": "playing"})
	r.Until("the kitchen to play on", func() bool { return r.sim["kitchen"].State().Playback == "PLAYING" })
	r.rimokonCast("stop").Want(0, "", "")
	mediaNoSecret(t, r.daemonLog()+r.rimokonText(), mediaSecret)
}

// This computer's sound has no end either, on a Mac as on Linux.
func TestSpeakersGetThisComputersSound(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	r.macPlays()
	r.setPlan(object{"stream": object{"hold": true}})
	r.rimokonCast("--speakers", "kitchen", "desktop").Want(0, "", "")
	st := r.playing(nil)
	mediaEqual(t, []any{st["title"], st["live"], st["speakers"]}, []any{"This computer's sound", true, []any{"kitchen"}})
}

// The sound of a film's link, which has a length.
func TestSpeakersGetTheSoundOfALink(t *testing.T) {
	f := newMediaLinks(t)
	kitchen := newRoom(t, "Kitchen", sonos.FreePort)
	sonos.House(kitchen)
	t.Cleanup(f.end)
	f.Home = f.With(fmt.Sprintf("RIMOKON_SONOS_PORT=%d", kitchen.Port()))
	f.ConfigTOML(fmt.Sprintf("[speaker.kitchen]\nkind = 'sonos'\nhost = '%s'\n", kitchen.Host()))
	f.web.put("/sound.m4a", mediaPage{kind: "audio/mp4", data: []byte("sound")})
	f.setPlan(object{"stream": object{"bytes": 9_000_000}})
	st := f.soundLink("/sound.m4a", nil, "--speakers", "kitchen")
	mediaEqual(t, []any{st["state"], st["title"], st["duration"], st["mode"]}, []any{"playing", "A song", 100, "direct"})
	onlyItsSound := f.conversion(0)
	if slices.Contains(onlyItsSound, "-c:v") || !slices.Contains(onlyItsSound, "-vn") {
		t.Errorf("ffmpeg was run as %q", onlyItsSound)
	}
	mediaNoSecret(t, f.daemonLog()+f.rimokonText(), mediaSecret)
}

// ---------- the rest ----------

func TestSpeakersVolume(t *testing.T) {
	r := onBoth(t)
	must(t, r.sim["bath"].Set(object{"volume": 40}))
	r.rimokonCast("vol").Want(0, "kitchen  25\nbath     40\n", "")
	r.rimokonCast("vol", "up").Want(0, "", "")
	r.rimokonCast("vol", "--json").Want(0, `[{"name": "kitchen", "volume": 30}, {"name": "bath", "volume": 45}]`+"\n", "")
	r.rimokonCast("vol", "12").Want(0, "", "")
	mediaEqual(t, []any{r.sim["kitchen"].State().Volume, r.sim["bath"].State().Volume, r.sim["office"].State().Volume}, []any{12, 12, 25})
	r.rimokonCast("vol", "101").Want(2, "", "rimokon: usage: rimokon cast vol [0-100|up|down] [--json]\n")
	r.ConfigTOML(r.table("kitchen") + r.table("bath") + "[volume_limits]\ntimezone = 'UTC'\n[volume_limits.speaker.bath]\n" +
		"quiet_hours = [{from = '00:00', to = '12:00', max = 15}, {from = '12:00', to = '00:00', max = 15}]\n")
	r.rimokonCast("vol", "20").Want(1, "", "rimokon: bath: volume limit is 15 right now\n") // each keeps to its own, and the others do as they're told
	mediaEqual(t, []any{r.sim["kitchen"].State().Volume, r.sim["bath"].State().Volume}, []any{20, 12})
	must(t, r.sim["bath"].Set(object{"errors": object{"SetVolume": 402}}))
	quiet := r.rimokonCast("vol", "10")
	if quiet.Code != 1 || !strings.HasPrefix(quiet.Err, "rimokon: bath: ") || r.sim["kitchen"].State().Volume != 10 {
		t.Errorf("exit %d: %s", quiet.Code, quiet.Err)
	}
	r.rimokonCast("stop").Want(0, "", "")
	r.rimokonCast("vol").Want(1, "", "rimokon: nothing is playing\n")
	r.rimokonCast("quit").Want(0, "", "")
	r.rimokonCast("vol").Want(1, "", "rimokon: nothing is playing\n")
	mediaEqual(t, r.pid(), 0)
}

// What a cast would change can be asked first, and the yes is to just that.
func TestSpeakersPreview(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath", "office")
	r.house.Put("Office", "Bath")
	r.rimokonCast("speakers", "kitchen").Want(0, "nothing changes in the speakers' groups, and nothing plays there now\n", "")
	r.rimokonCast("speakers", "kitchen,bath").Want(0, "kitchen and bath play together until this is over.\nbath leaves office, which goes on without it.\n", "")
	p := r.preview("kitchen,bath")
	mediaEqual(t, subset(p, "rooms", "groups", "leaves", "stops", "without"), object{"rooms": []any{"kitchen", "bath"}, "groups": true,
		"leaves": []any{object{"rooms": []any{"bath"}, "from": []any{"office"}}}, "stops": []any{}, "without": []any{}})
	r.groups(wereThen)
	r.house.Queue("Office") // bath plays along with it now
	song := r.song("song.mp3")
	no := r.rimokonCast("--speakers", "kitchen,bath", "--yes="+text(p["key"]), song)
	no.Want(3, "", "rimokon: kitchen and bath play together until this is over. bath leaves office, which goes on without it. "+
		"Something else plays in bath now, and that stops. To go on, add --yes\n")
	r.groups(wereThen)
	r.rimokonCast("--speakers", "kitchen,bath", "--yes="+text(r.preview("kitchen,bath")["key"]), song).Want(0, "", "")
	r.playing(nil)
	r.groups("Kitchen+Bath, Office")
	mediaEqual(t, r.sim["office"].State().Playback, "PLAYING")
	r.rimokonCast("speakers").Want(2, "", "rimokon: usage: rimokon cast speakers <name>,<name>...|--all-speakers [--json]\n")
}

// A program gets the question as JSON, asks by itself, and says yes to just that.
func TestSpeakersAskAProgram(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath")
	asks := func(args ...string) object {
		t.Helper()
		out := r.rimokonCast(append(args, "--json")...)
		if out.Code != 3 || out.Err != "rimokon: kitchen and bath play together until this is over. To go on, add --yes\n" {
			t.Fatalf("exit %d: %s", out.Code, out.Err)
		}
		var p object
		must(t, json.Unmarshal([]byte(out.Out), &p))
		mediaEqual(t, subset(p, "rooms", "groups", "lines"), object{"rooms": []any{"kitchen", "bath"}, "groups": true,
			"lines": []any{"kitchen and bath play together until this is over."}})
		return p
	}
	stops := func() {
		t.Helper()
		r.playing(nil)
		r.rimokonCast("stop").Want(0, "", "")
		r.groups("Bath, Kitchen")
	}
	song := r.song("song.mp3")
	p := asks("play", "--speakers", "=kitchen,=bath", song)
	r.groups("Bath, Kitchen")
	r.rimokonCast("play", "--speakers", "=kitchen,=bath", "--json", "--yes="+text(p["key"]), song).Want(0, "", "")
	stops()
	r.rimokonCast("resume", "--json").Want(0, "", "") // the same again was agreed to
	stops()
	r.rimokonCast("play", "--speakers", "kitchen,bath", "--yes", song).Want(0, "", "")
	stops()
	r.rimokonCast("resume", "--json").Want(0, "", "") // and so it was with a yes to whatever it is
	stops()
	r.house.Put("Kitchen", "Bath") // somebody does it, so nobody has to say yes to anything
	r.rimokonCast("play", "--speakers", "kitchen,bath", "--json", song).Want(0, "", "")
	r.playing(nil)
	r.rimokonCast("stop").Want(0, "", "")
	r.groups("Kitchen+Bath")
	r.house.Put("Kitchen")
	p = asks("resume")
	r.groups("Bath, Kitchen")
	r.rimokonCast("resume", "--json", "--yes="+text(p["key"])).Want(0, "", "")
	r.playing(nil)
	r.rimokonCast("play", "--json", song).Want(2, "", "rimokon: unknown option --json\n")
}

// Somebody else's music in the one room that was named isn't stopped without a yes.
func TestSpeakersThatPlayForSomebody(t *testing.T) {
	r := newCastRooms(t, "kitchen")
	r.house.Queue("Kitchen")
	song := r.song("song.mp3")
	r.rimokonCast("--speakers", "kitchen", song).Want(3, "", "rimokon: Something else plays in kitchen now, and that stops. To go on, add --yes\n")
	mediaEqual(t, r.sim["kitchen"].State().Playback, "PLAYING")
	r.tells("kitchen")
	r.rimokonCast("--speakers", "kitchen", "--yes", song).Want(0, "", "")
	r.playing(nil)

	// Nor by going on with the queue later
	r.rimokonCast("stop").Want(0, "", "")
	r.house.Queue("Kitchen")
	r.rimokonCast("resume").Want(3, "", "rimokon: Something else plays in kitchen now, and that stops. To go on, add --yes\n")
	r.rimokonCast("resume", "--yes").Want(0, "", "")
	r.playing(nil)
}

// What's added goes on where the queue plays.
func TestSpeakersAndTheQueue(t *testing.T) {
	r := newCastRooms(t, "kitchen", "bath")
	r.rimokonCast("--speakers", "kitchen", r.song("1.mp3")).Want(0, "", "")
	r.playing(nil)
	r.rimokonCast("add", r.song("2.mp3"), "--speakers", "bath").Want(1, "",
		"rimokon: the queue plays on kitchen now; add it without naming speakers, or start over there with rimokon cast play\n")
	r.rimokonCast("add", r.song("2.mp3"), "--speakers", "kitchen").Want(0, "", "")
	mediaEqual(t, r.titles(), []any{"1.mp3", "2.mp3"})
	r.rimokonCast("next").Want(0, "", "")
	mediaEqual(t, r.playing(object{"title": "2.mp3"})["speakers"], []any{"kitchen"})
	r.tells("bath")
	started := time.Now()
	r.rimokonCast("--speakers", "bath", r.song("3.mp3")).Want(0, "", "")
	r.playing(object{"title": "3.mp3"})
	r.Until("the kitchen to be quiet", func() bool { return r.sim["kitchen"].State().Playback == "STOPPED" })
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("that took %v", took)
	}

	// Two speakers are the same ones, whichever is named first
	r.rimokonCast("--speakers", "kitchen,bath", "--yes", r.song("4.mp3")).Want(0, "", "")
	r.playing(object{"title": "4.mp3"})
	r.rimokonCast("add", r.song("5.mp3"), "--speakers", "bath,kitchen").Want(0, "", "")
	mediaEqual(t, r.titles(), []any{"4.mp3", "5.mp3"})
}

func (r *castRooms) preview(names string) object {
	r.t.Helper()
	out := r.rimokonCast("speakers", names, "--json")
	if out.Code != 0 {
		r.t.Fatalf("exit %d: %s", out.Code, out.Err)
	}
	var p object
	must(r.t, json.Unmarshal([]byte(out.Out), &p))
	return p
}
