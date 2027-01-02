//go:build linux || darwin

package sonos

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// home is two rooms that play together, den leading, and a third one on its own.
func home(t *testing.T) (house *sonos.Household, den, kitchen, office *Speaker, sims []*sonos.Sim) {
	t.Helper()
	sims = []*sonos.Sim{room(t, "Den"), room(t, "Kitchen"), room(t, "Office")}
	for _, s := range sims {
		if err := s.Set(map[string]any{"playback": "STOPPED"}); err != nil {
			t.Fatal(err)
		}
	}
	house = sonos.House(sims...)
	house.Put("Den", "Kitchen")
	at := func(name string, i int) *Speaker { return called(name, "127.0.0.1", sims[i].Port()) }
	return house, at("den", 0), at("kitchen", 1), at("office", 2), sims
}

// plays waits until the speaker says state.
func plays(t *testing.T, s *Speaker, state string) device.SpeakerPlaying {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		p, err := s.Playing(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if p.State == state {
			return p
		}
		if time.Now().After(end) {
			t.Fatalf("it's %+v, want %s", p, state)
		}
	}
}

func refuses(t *testing.T, err error, words string) {
	t.Helper()
	if !errors.Is(err, device.ErrRefused) || !strings.Contains(err.Error(), words) {
		t.Errorf("%v, want a refusal with %s", err, words)
	}
}

func TestPlayingAnAddress(t *testing.T) {
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(strings.Repeat("s", 2000)))
	}))
	t.Cleanup(files.Close)
	_, den, kitchen, office, sims := home(t)
	ctx := t.Context()
	song := device.Sound{URL: files.URL + "/song.mp3?a=1&n=2", Title: "Salt & <Pepper>\x1b[31m", MIME: "audio/mpeg", Length: 200 * time.Second}
	if err := den.Hand(ctx, song); err != nil {
		t.Fatal(err)
	}
	if given, err := den.Given(ctx); err != nil || given != song.URL {
		t.Errorf("it was given %q (%v)", given, err)
	}
	if p := plays(t, den, "STOPPED"); p.Follows || p.At != 0 {
		t.Errorf("before it plays: %+v", p)
	}
	if err := den.Play(ctx); err != nil {
		t.Fatal(err)
	}
	if p := plays(t, den, "PLAYING"); p.Address != song.URL || p.Length != song.Length || p.At < 0 || p.At > 10*time.Second {
		t.Errorf("it plays %+v", p)
	}
	if p := plays(t, kitchen, "PLAYING"); !p.Follows {
		t.Errorf("the one that follows plays %+v", p)
	}
	refuses(t, kitchen.Pause(ctx), "800")
	refuses(t, kitchen.Hand(ctx, song), "800")
	refuses(t, kitchen.Seek(ctx, time.Minute), "701")
	if err := errors.Join(den.Pause(ctx), den.Seek(ctx, 100*time.Second), den.Play(ctx)); err != nil {
		t.Fatal(err)
	}
	if p := plays(t, den, "PLAYING"); p.At < 100*time.Second || p.At > 110*time.Second {
		t.Errorf("after the jump: %+v", p)
	}
	if err := den.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	plays(t, den, "STOPPED")
	if p := plays(t, office, "STOPPED"); p.Follows || p.Address == song.URL {
		t.Errorf("the one that wasn't told plays %+v", p)
	}

	var sent string
	for _, a := range sims[0].State().Actions {
		if a.Action == "SetAVTransportURI" {
			sent = html.UnescapeString(a.Args.Get("CurrentURIMetaData")) // as it came
		}
	}
	for _, want := range []string{"<dc:title>Salt &amp; &lt;Pepper&gt;[31m</dc:title>", `protocolInfo="http-get:*:audio/mpeg:*" duration="0:03:20"`,
		"?a=1&amp;n=2</res>", "object.item.audioItem.musicTrack"} {
		if !strings.Contains(sent, want) {
			t.Errorf("the metadata %q doesn't have %q", sent, want)
		}
	}
}

// What has no end goes as a radio station, which a Sonos has another kind of address for.
func TestPlayingALiveStream(t *testing.T) {
	_, den, _, _, _ := home(t)
	live := device.Sound{URL: "http://127.0.0.1:9/radio.mp3", Title: "Radio", MIME: "audio/mpeg", Live: true}
	if err := den.Hand(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	if given, err := den.Given(t.Context()); err != nil || given != "x-rincon-mp3radio://127.0.0.1:9/radio.mp3" {
		t.Errorf("it was given %q (%v)", given, err)
	}
	if p := plays(t, den, "STOPPED"); p.Length >= 0 {
		t.Errorf("a station has a length: %+v", p)
	}
	live.URL = "https://127.0.0.1:9/radio.mp3"
	if err := den.Hand(t.Context(), live); !errors.Is(err, device.ErrCantDo) {
		t.Errorf("an https:// stream: %v", err)
	}
}

func TestSystem(t *testing.T) {
	house, den, kitchen, office, sims := home(t)
	gone := room(t, "Gone")
	off := called("off", "127.0.0.1", gone.Port())
	gone.Close()
	id := func(i int) string { return sims[i].State().UID }
	look := func() string {
		t.Helper()
		system, err := office.System(t.Context(), []device.Speaker{kitchen, off, den, office})
		if err != nil {
			t.Fatal(err)
		}
		if want := []device.RoomPlace{{ID: id(1)}, {}, {ID: id(0)}, {ID: id(2)}}; !reflect.DeepEqual(system.Places, want) {
			t.Errorf("the speakers are %v, want %v", system.Places, want)
		}
		var said []string
		for _, group := range system.Groups {
			for _, r := range group {
				if info := r.Speaker.Info(); info.Name != r.Name || info.Kind != "sonos" {
					t.Errorf("%s's speaker is %+v", r.Name, info)
				}
				said = append(said, r.Name+" "+r.ID)
			}
			said = append(said, "|")
		}
		return strings.Join(said, " ")
	}
	if want := fmt.Sprintf("Den %s Kitchen %s | Office %s |", id(0), id(1), id(2)); look() != want {
		t.Errorf("the groups are %s, want %s", look(), want)
	}
	house.Put("Office", "Kitchen")
	if want := fmt.Sprintf("Den %s | Office %s Kitchen %s |", id(0), id(2), id(1)); look() != want {
		t.Errorf("the groups are %s, want %s", look(), want)
	}
}

// The second speaker of a stereo pair has no room of its own.
func TestSystemWithAPair(t *testing.T) {
	sims := []*sonos.Sim{room(t, "Den"), room(t, "Den R"), room(t, "Kitchen")}
	house := sonos.House(sims...)
	house.Pair("Den", "Den R")
	den, second := called("den", "127.0.0.1", sims[0].Port()), called("second", "127.0.0.1", sims[1].Port())
	system, err := den.System(t.Context(), []device.Speaker{den, second})
	if err != nil || len(system.Groups) != 2 || len(system.Groups[0]) != 1 || system.Groups[0][0].Name != "Den" {
		t.Errorf("the groups are %+v (%v)", system.Groups, err)
	}
	if want := []device.RoomPlace{{ID: sims[0].State().UID}, {ID: sims[1].State().UID, Part: true}}; !reflect.DeepEqual(system.Places, want) {
		t.Errorf("the speakers are %v, want %v", system.Places, want)
	}
}
