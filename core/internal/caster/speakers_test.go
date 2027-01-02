package caster

import (
	"bytes"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/caster/rooms"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

var plainFormats = device.SpeakerFormats{Types: []string{"audio/mpeg", "audio/mp4", "audio/flac", "application/ogg"}, Rate: 48000, Channels: 2}

// A file goes to speakers as it is when it's of a type that they play, and has no more in it than they take.
func TestWhatSpeakersPlayAsItIs(t *testing.T) {
	for _, c := range []struct {
		name, format, codec string
		rate, channels      int
		want                string
	}{
		{"a.mp3", "mp3", "mp3", 44100, 2, "audio/mpeg"},
		{"a.mp3", "mp3", "mp3", 0, 0, "audio/mpeg"}, // ffprobe doesn't say
		{"a.m4a", "mov,mp4,m4a,3gp,3g2,mj2", "aac", 48000, 2, "audio/mp4"},
		{"a.m4a", "mov,mp4,m4a,3gp,3g2,mj2", "aac", 48000, 6, ""},
		{"a.m4a", "mov,mp4,m4a,3gp,3g2,mj2", "alac", 48000, 2, ""},
		{"a.flac", "flac", "flac", 44100, 2, "audio/flac"},
		{"a.flac", "flac", "flac", 96000, 2, ""},
		{"a.ogg", "ogg", "vorbis", 44100, 2, "application/ogg"},
		{"a.ogg", "ogg", "opus", 48000, 2, ""},
		{"a.wav", "wav", "pcm_s16le", 44100, 2, ""}, // these don't say that they play it
		{"a.mp3", "flac", "flac", 44100, 2, ""},
	} {
		info := Info{Format: c.format, Streams: []Stream{{Type: "audio", Codec: c.codec, Rate: c.rate, Channels: c.channels}}}
		if got := info.playedAs("/music/"+c.name, &plainFormats); got != c.want {
			t.Errorf("%s (%s in %s, %d Hz, %d channels): %q, not %q", c.name, c.codec, c.format, c.rate, c.channels, got, c.want)
		}
	}
}

// piece passes on what's between, however it comes.
func TestPartOfWhatIsWritten(t *testing.T) {
	const all = "0123456789"
	for size := 1; size <= len(all); size++ {
		var got bytes.Buffer
		p := &piece{to: &got, skip: 3, left: 4}
		wrote := 0
		var err error
		for at := 0; at < len(all) && err == nil; at += size {
			piece := all[at:min(at+size, len(all))]
			var n int
			n, err = p.Write([]byte(piece))
			if wrote += n; err == nil && n != len(piece) {
				t.Errorf("%d at a time: it took %d of %q", size, n, piece)
			}
		}
		if got.String() != "3456" || !errors.Is(err, errCut) || wrote != 7 {
			t.Errorf("%d at a time: %q, %v, after %d", size, got.String(), err, wrote)
		}
	}
}

// Sound that's converted for speakers is a file to them: it has a length, and each part of it that they ask for is
// converted from the frame on that it begins in.
func TestSoundAsAFile(t *testing.T) {
	const pattern = "0123456789abcdef"
	sound := strings.Repeat(pattern, 400)
	_, ran := tools(t, map[string]string{"ffmpeg": `while printf '` + pattern + `'; do :; done`})
	c := Target{Speakers: &plainFormats}.sound(0.1, "song.ape") // in 5 frames of 24 ms
	v := &Sent{Convert: c}
	_, get, log := serving(t, v)
	path := v.FilePath()
	if !strings.HasSuffix(path, "/audio.mp3") || !c.isFile() {
		t.Error(path)
	}
	resp, _ := get("HEAD", path)
	if resp.StatusCode != 200 || resp.ContentLength != 4800 || resp.Header.Get("Content-Type") != "audio/mpeg" || resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("HEAD: %d %v", resp.StatusCode, resp.Header)
	}
	if got := ran(); got[0] != "" {
		t.Errorf("a HEAD ran %q", got)
	}
	for _, c := range []struct {
		asks string
		code int
		says string
		body string
		from string // where ffmpeg begins
	}{
		{"", 200, "", sound[:4800], ""},
		{"bytes=0-", 206, "bytes 0-4799/4800", sound[:4800], ""},
		{"bytes=960-", 206, "bytes 960-4799/4800", sound[:3840], " -ss 0.024 "},
		{"bytes=1000-", 206, "bytes 1000-4799/4800", sound[40:3840], " -ss 0.024 "},
		{"bytes=1000-1009", 206, "bytes 1000-1009/4800", sound[40:50], " -ss 0.024 "},
		{"bytes=-10", 206, "bytes 4790-4799/4800", sound[950:960], " -ss 0.096 "},
	} {
		var headers []string
		if c.asks != "" {
			headers = []string{"Range", c.asks}
		}
		resp, body := get("GET", path, headers...)
		if resp.StatusCode != c.code || body != c.body || resp.Header.Get("Content-Range") != c.says {
			t.Errorf("%s: %d, %d bytes, %v", c.asks, resp.StatusCode, len(body), resp.Header)
		}
		got := ran()
		if len(got) != 1 || !strings.Contains(got[0], "-reservoir 0 -write_xing 0 -id3v2_version 0") ||
			c.from == "" && strings.Contains(got[0], " -ss ") || !strings.Contains(got[0], c.from) {
			t.Errorf("%s ran %q", c.asks, got)
		}
	}
	if resp, _ := get("GET", path, "Range", "bytes=4800-"); resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("past its end: %d", resp.StatusCode)
	}
	if resp, _ := get("GET", v.StreamPath(0, 1)); resp.StatusCode != 404 {
		t.Errorf("as a stream: %d, want 404", resp.StatusCode)
	}
	if log() != "" || v.Failed() {
		t.Errorf("log: %s", log())
	}
}

func TestSpeakersInACommand(t *testing.T) {
	kitchen := "kitchen"
	for _, c := range []struct {
		args, rest string
		want       speakerOptions
	}{
		{"a.mp3 --from-start", "a.mp3 --from-start", speakerOptions{}},
		{"--speakers kitchen a.mp3", "a.mp3", speakerOptions{names: &kitchen}},
		{"a.mp3 --speakers=kitchen --yes", "a.mp3", speakerOptions{names: &kitchen, yes: rooms.Anything}},
		{"a.mp3 --all-speakers --yes=3f2a", "a.mp3", speakerOptions{all: true, yes: "3f2a"}},
		{"a.mp3 --yes=", "a.mp3 --yes=", speakerOptions{}}, // refused as an option that there isn't
	} {
		rest, got, err := forSpeakers(strings.Fields(c.args))
		if err != nil || strings.Join(rest, " ") != c.rest || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, %+v, %v", c.args, rest, got, err)
		}
	}
}

// The queue's file and a command have speakers alike, and nothing odd in there makes some.
func TestSpeakersAreWrittenDown(t *testing.T) {
	s := &speakers{named: []speaker{{name: "kitchen"}, {kind: "sonos", host: "192.0.2.5"}}, all: true}
	v, err := jsonv.LoadText([]byte(jsonv.Dumps(s.object(), true)))
	if err != nil || !reflect.DeepEqual(speakersOf(v), s) {
		t.Errorf("%+v, %v", speakersOf(v), err)
	}
	if s.id() != "speakers:192.0.2.5,kitchen" { // in whichever order they were named
		t.Error(s.id())
	}
	for _, odd := range []string{`null`, `[]`, `"kitchen"`, `{}`, `{"named": []}`, `{"named": "kitchen"}`, `{"named": [{}]}`, `{"named": ["kitchen"]}`, `{"all": true}`} {
		v, _ := jsonv.LoadText([]byte(odd))
		if got := speakersOf(v); got != nil {
			t.Errorf("%s: %+v", odd, got)
		}
	}
}

// This computer's sound over Bluetooth, or a broadcast, takes the queue's place. Speakers that it had are given back, as
// they are for a stop: their groups may have to be put back. The queue is still for them.
func TestWhatTakesTheQueuesPlaceGivesSpeakersBack(t *testing.T) {
	k := newTable(t)
	k.house = rooms.Open(filepath.Join(k.dir, "rooms.json"), func(_, line string) { k.lines = append(k.lines, line) })
	k.toSpeakers(&speakers{named: []speaker{{"den", "sonos", "192.0.2.9"}}})
	k.state = "playing"
	k.stopQueue()
	if k.tv.onSpeakers() != nil || k.returning != 1 {
		t.Errorf("they're kept, with %d groups to put back", k.returning)
	}
	if s := k.tv.wants(); s == nil || s.names()[0] != "den" {
		t.Errorf("the queue is for %v now", s)
	}
}

// What's said of speakers' groups that aren't back yet is what the last try found, and it's said once.
func TestGroupsThatArentBackYet(t *testing.T) {
	k := newTable(t)
	k.state, k.message = "idle", "Finished"
	tried := func(why error, words ...string) string {
		k.returning++
		k.gaveBack(&rooms.Back{Words: words, Err: why})
		return k.message
	}
	not := func(why string) string {
		return " The speakers' groups aren't all back yet (" + why + "). It's tried again; to try now, run: rimokon cast stop"
	}
	const left = "office stays as somebody put it since."
	for _, c := range []struct {
		why   error
		words []string
		want  string
	}{
		{errors.New("bath is off"), []string{left}, "Finished. " + left + not("bath is off")},
		{errors.New("bath is off"), nil, "Finished. " + left + not("bath is off")},
		{errors.New("bath doesn't answer"), nil, "Finished. " + left + not("bath doesn't answer")},
		{nil, nil, "Finished. " + left},
		{nil, nil, "Finished. " + left},
	} {
		if got := tried(c.why, c.words...); got != c.want {
			t.Errorf("after %v, %q:\n%s\nwant\n%s", c.why, c.words, got, c.want)
		}
	}
}
