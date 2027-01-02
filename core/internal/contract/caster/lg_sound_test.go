//go:build linux || darwin

package caster

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// soundLG has as its TV an LG that takes sound as a real one does, only sooner.
func soundLG(t *testing.T, fails string) (*fixture, *lg.Sim) {
	t.Helper()
	f := bareFixture(t)
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, Sound: &lg.Sound{Takes: 300 * time.Millisecond, Fails: fails}})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	return f, sim
}

// plays waits for a song to play, or to fail, and says how it went: its state, its mode, and the address.
func (f *fixture) plays(sim *lg.Sim, title string) []any {
	f.t.Helper()
	st := f.untilFor(20*time.Second, object{"title": title, "state": func(v any) bool { return v == "playing" || v == "error" }})
	uri := sim.State().DLNA.URI
	return []any{st["state"], st["mode"], uri[strings.LastIndexByte(uri, '/')+1 : strings.IndexByte(uri+"?", '?')]}
}

// An LG plays music that it lists as it is. What it doesn't is converted to WAV: it refuses MP3 that's made as
// it goes. After that ends the queue goes on.
func TestMusicOnALG(t *testing.T) {
	f, sim := soundLG(t, "")
	f.setPlan(object{"stream": object{"bytes": 1_000_000}}) // some 5 s of WAV
	f.ok("play", f.video("1.mp3", nil, musicProbe("mp3", "mp3")), f.video("2.flac", nil, musicProbe("flac", "flac")),
		f.video("3.opus", nil, musicProbe("ogg", "opus")), f.video("4.m4a", nil, musicProbe(mediaMP4, "aac")))
	mediaEqual(t, f.plays(sim, "1.mp3"), []any{"playing", "direct", "1.mp3"})
	f.ok("next")
	mediaEqual(t, f.plays(sim, "2.flac"), []any{"playing", "direct", "2.flac"})
	f.ok("seek", "30")
	f.Until("the TV received Seek", func() bool { return slices.Contains(sim.State().DLNA.Actions, "Seek") })
	f.ok("next")
	mediaEqual(t, f.plays(sim, "3.opus"), []any{"playing", "stream", "audio.wav"})
	mediaEqual(t, f.plays(sim, "4.m4a"), []any{"playing", "direct", "4.m4a"})
}

func TestSoundOfAFilmOnALG(t *testing.T) {
	f, sim := soundLG(t, "")
	f.setPlan(object{"stream": object{"hold": true}})
	f.ok("play", "--audio", f.video("film.mp4", nil, nil))
	mediaEqual(t, f.plays(sim, "film.mp4"), []any{"playing", "stream", "audio.wav"})
	run := f.conversion(0)
	want := []string{"-map", "0:a:0", "-vn", "-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2", "-f", "s16le", "pipe:1"}
	mediaEqual(t, run[len(run)-len(want):], want)
	f.ok("seek", "30")
	f.Until("the sound from 30 seconds", func() bool { return strings.Contains(sim.State().DLNA.URI, "/audio.wav?t=30&") })
	mediaEqual(t, f.plays(sim, "film.mp4"), []any{"playing", "stream", "audio.wav"})
}

func TestSoundOfThisComputerOnALG(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("refused on a Mac")
	}
	f, sim := soundLG(t, "")
	f.setPlan(object{"stream": object{"hold": true}})
	f.ok("play", "--audio", "desktop")
	mediaEqual(t, f.plays(sim, "This computer's sound"), []any{"playing", "stream", "audio.wav"})
	mediaEqual(t, f.status()["live"], true)
}

// What it lists and then doesn't play is converted. If it doesn't play that either, that's said in seconds.
func TestMusicThatAnLGRefuses(t *testing.T) {
	t.Run("as it is", func(t *testing.T) {
		atOnce(t)
		f, sim := soundLG(t, "audio/flac")
		f.setPlan(object{"stream": object{"hold": true}})
		f.ok("play", f.video("song.flac", nil, musicProbe("flac", "flac")))
		mediaEqual(t, f.plays(sim, "song.flac"), []any{"playing", "stream", "audio.wav"})
	})
	t.Run("converted", func(t *testing.T) {
		atOnce(t)
		f, sim := soundLG(t, "audio/wav")
		f.ok("play", f.video("song.opus", nil, musicProbe("ogg", "opus")))
		mediaEqual(t, f.plays(sim, "song.opus")[0], "error")
		mediaEqual(t, f.status()["message"], "The TV fetched the start of the video but didn't play it: it answered Play with HTTP 500, UPnP error 501")
	})
}

// A plain DLNA TV that refuses what it lists gets MP3.
func TestMusicThatADLNATVRefuses(t *testing.T) {
	f := bareFixture(t)
	sim, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900), Plays: []string{"audio/flac", "audio/mpeg"}})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "dlna", sim.Host()})
	t.Cleanup(f.end)
	song := f.video("song.flac", nil, musicProbe("flac", "flac"))
	for _, c := range []struct{ refuses, mode string }{{"", "direct"}, {"audio/flac", "stream"}} {
		sim.Refuses(c.refuses)
		f.ok("play", song)
		st := f.untilFor(20*time.Second, object{"state": "playing"})
		mediaEqual(t, st["mode"], c.mode)
	}
}

// An LG among other TVs gets its own stream, which they may not play.
func TestMusicOnAnLGAndOthers(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f, sim := soundLG(t, "")
	other, err := dlnasim.Start(dlnasim.Options{Host: contract.Loopback(t, 1900)})
	must(t, err)
	t.Cleanup(func() { must(t, other.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()}, tvConfig{"bedroom", "dlna", other.Host()})
	f.setPlan(object{"stream": object{"hold": true}})
	f.ok("play", f.video("song.flac", nil, musicProbe("flac", "flac")), "--all")
	f.groupStates(object{"living": "playing", "bedroom": "playing"})
	for name, c := range map[string]struct{ uri, want string }{"living": {sim.State().DLNA.URI, "audio.wav"}, "bedroom": {other.State().URI, "audio.mp3"}} {
		if got, _, _ := strings.Cut(filepath.Base(c.uri), "?"); got != c.want {
			t.Errorf("%s was given %s, not %s", name, got, c.want)
		}
	}
}
