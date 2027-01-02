package caster

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What goes as it is to a TV that lists its type, and under which name: the file's own, its container and its
// codec have to agree, as a TV that gets something else may load it without end.
func TestTheMusicThatATVLists(t *testing.T) {
	all := []string{"audio/flac", "audio/x-wav", "audio/x-ogg", "audio/vnd.dlna.adts", "audio/x-ms-wma", "audio/mpeg"}
	for _, c := range []struct {
		name, format, codec string
		plays               []string
		want                string
	}{
		{"a.flac", "flac", "flac", all, "audio/flac"},
		{"a.FLAC", "flac", "flac", []string{"audio/x-flac"}, "audio/x-flac"},
		{"a.wav", "wav", "pcm_s16le", all, "audio/x-wav"},
		{"a.wav", "wav", "pcm_s24le", []string{"audio/x-wav", "audio/wav"}, "audio/wav"},
		{"a.ogg", "ogg", "vorbis", all, "audio/x-ogg"},
		{"a.oga", "ogg", "vorbis", []string{"application/ogg"}, "application/ogg"},
		{"a.aac", "aac", "aac", all, "audio/vnd.dlna.adts"},
		{"a.wma", "asf", "wmav2", all, "audio/x-ms-wma"},
		{"a.flac", "flac", "flac", []string{"*"}, "audio/flac"},
		{"a.flac", "flac", "flac", []string{"audio/*"}, "audio/flac"},
		{"a.flac", "flac", "flac", []string{"audio/mpeg", "video/*"}, ""},
		{"a.flac", "flac", "flac", nil, ""},
		{"a.ogg", "ogg", "opus", all, ""},
		{"a.opus", "ogg", "opus", all, ""},
		{"a.wav", "wav", "pcm_f32le", all, ""},
		{"a.wav", "flac", "flac", all, ""},
		{"a.mp3", "flac", "flac", all, ""},
		{"a.wma", "asf", "wmapro", all, ""},
		{"a.aiff", "aiff", "pcm_s16be", []string{"*"}, ""},
	} {
		info := Info{Format: c.format, Streams: []Stream{{Type: "audio", Codec: c.codec}}}
		if got := info.listedAs("/music/"+c.name, c.plays); got != c.want {
			t.Errorf("%s (%s in %s) on a TV that plays %q: %q, not %q", c.name, c.codec, c.format, c.plays, got, c.want)
		}
	}
}

// sings has every file be 10 minutes of music.
func (k *table) sings(format, codec string) {
	script(k.t, filepath.Join(k.dir, "bin"), "ffprobe",
		fmt.Sprintf(`echo '{"streams":[{"index":0,"codec_type":"audio","codec_name":"%s"}],"format":{"format_name":"%s","duration":"600"}}'`, codec, format))
}

// A song goes as it is to a TV that says it plays it. Otherwise it's converted: to MP3, and to WAV for an LG.
func TestHowASongGoesToATV(t *testing.T) {
	const file, mp3, wav = "/file/", "/audio.mp3?", "/audio.wav?"
	flac := []string{"audio/mpeg", "audio/x-flac"}
	for _, c := range []struct {
		name, kind, format, codec string
		lists                     []string
		transcode                 bool
		path, mime                string
	}{
		{"a.flac", "dlna", "flac", "flac", flac, false, file, "audio/x-flac"},
		{"a.flac", "lg", "flac", "flac", flac, false, file, "audio/x-flac"},
		{"a.flac", "dlna", "flac", "flac", nil, false, mp3, "audio/mpeg"},
		{"a.flac", "lg", "flac", "flac", []string{"audio/mpeg"}, false, wav, "audio/wav"},
		{"a.flac", "dlna", "flac", "flac", flac, true, mp3, "audio/mpeg"},
		{"a.flac", "lg", "flac", "flac", flac, true, wav, "audio/wav"},
		{"a.flac", "chromecast", "flac", "flac", flac, false, mp3, "audio/mpeg"},
		{"a.mp3", "lg", "mp3", "mp3", nil, false, file, "audio/mpeg"},
		{"a.mp3", "lg", "mp3", "mp3", flac, true, wav, "audio/wav"},
		{"a.opus", "lg", "ogg", "opus", []string{"*"}, false, wav, "audio/wav"},
	} {
		t.Run(fmt.Sprintf("%s to %s that lists %d, %v", c.name, c.kind, len(c.lists), c.transcode), func(t *testing.T) {
			k := newTable(t)
			k.sings(c.format, c.codec)
			k.finder.kind = func(string) string { return c.kind }
			to := on("192.0.2.2").Set("transcode", c.transcode)
			if c.kind == "chromecast" {
				to = cast(to)
			}
			tv := k.tvs["192.0.2.2"]
			tv.lists = c.lists
			k.do("play", to, k.film(c.name))
			k.settle()
			k.is("starting", "Starting on the TV…")
			if got := tv.last; !strings.Contains(got.url, c.path) || got.mime != c.mime || got.seekable != (c.path == file) {
				t.Errorf("the TV was handed %s as %s, seekable %v", got.url, got.mime, got.seekable)
			}
		})
	}
}

// An error to Play is a refusal once the TV has also said it's stopped for some seconds, look after look.
func TestWhenAnErrorToPlayIsARefusal(t *testing.T) {
	k := newTable(t)
	k.sings("mp3", "mp3")
	k.do("play", on("192.0.2.2"), k.film("a.mp3"))
	k.settle()
	tv := k.tvs["192.0.2.2"]
	tv.say = looked{state: "STOPPED"}
	k.after(20 * time.Second) // without an answer it may still load
	k.is("starting", "Starting on the TV…")
	tv.said = toPlay{why: "HTTP 500, UPnP error 501"}
	k.after(time.Second)
	k.after(refusedFor - time.Second)
	tv.say = looked{state: "TRANSITIONING"} // it loads on after all
	k.after(time.Second)
	tv.say = looked{state: "STOPPED"}
	k.after(time.Second)
	k.after(refusedFor - time.Second)
	k.is("starting", "Starting on the TV…")
	k.after(time.Second)
	// it has fetched nothing, so a conversion is no help
	k.is("error", "The TV didn't start playing: it answered Play with HTTP 500, UPnP error 501. If it never fetched the video, run: rimokon firewall")
}

// In a broadcast a song goes as it is only when every DLNA TV says it plays it. Otherwise the others share an
// MP3 stream, and an LG, which wouldn't play that, has its own of WAV. LGs among themselves share theirs.
func TestHowASongGoesToSeveralTVs(t *testing.T) {
	flac := []string{"audio/flac"}
	for _, c := range []struct {
		name  string
		tvs   []string
		lists map[string][]string
		want  map[string]string // what each got
	}{
		{"all list it", []string{"a lg", "b dlna"}, map[string][]string{"a": flac, "b": {"audio/mpeg", "audio/flac"}},
			map[string]string{"a": "/file/ audio/flac", "b": "/file/ audio/flac"}},
		{"one doesn't", []string{"a lg", "b dlna", "c dlna"}, map[string][]string{"a": flac, "b": flac},
			map[string]string{"a": "/audio.wav? audio/wav", "b": "/audio.mp3? audio/mpeg", "c": "/audio.mp3? audio/mpeg"}},
		{"only LGs", []string{"a lg", "b lg", "hub chromecast cast"}, nil,
			map[string]string{"a": "/audio.wav? audio/wav", "b": "/audio.wav? audio/wav", "hub": "/audio.mp3? audio/mpeg"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, to := newWall(t, c.tvs...)
			w.sings("flac", "flac")
			for name, types := range c.lists {
				w.tvs[name].lists = types
			}
			w.plays(to, w.film("a.flac"))
			check := func(from string) {
				t.Helper()
				urls := map[string]string{}
				for name, want := range c.want {
					got := w.last(name)
					path, mime, _ := strings.Cut(want, " ")
					if !strings.Contains(got.url, path) || got.mime != mime || path != "/file/" && !strings.Contains(got.url, "?t="+from+"&") {
						t.Errorf("%s was handed %s as %s", name, got.url, got.mime)
					}
					if was := urls[want]; was != "" && was != got.url {
						t.Errorf("%s and another get the same at two addresses", name)
					}
					urls[want] = got.url
				}
			}
			check("0")
			if c.want["a"] != c.want["b"] || c.lists == nil { // a jump takes them all there, in new streams
				w.do("seek", nil, "60")
				check("60")
			}
		})
	}
}
