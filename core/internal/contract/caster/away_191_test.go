//go:build linux || darwin

package caster

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A TV on a remote route (#191) can't fetch from this computer. It plays a link straight to a video or music file,
// which it fetches by itself: nothing is converted for it, and no port is open here.

const secretQuery = "?token=" + mediaSecret

// listening says whether this computer serves anything on the caster's port.
func (f *fixture) listening() bool {
	f.t.Helper()
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(f.port)), 2*time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// wantOnlyTheTV fails the test if anything was made for a TV here, or a link's secret was written down.
func (f *mediaLinks) wantOnlyTheTV() {
	f.t.Helper()
	if runs := f.toolRuns(""); len(runs) != 0 {
		f.t.Errorf("tools ran here: %v", runs)
	}
	if f.listening() {
		f.t.Error("this computer serves something")
	}
	mediaNoSecret(f.t, f.daemonLog()+f.beamText(), mediaSecret)
}

func TestAwayLinkIsHandedToTheTV(t *testing.T) {
	f := newMediaLinks(t)
	f.Away()
	f.web.put("/song", mediaPage{kind: "audio/mpeg", data: mediaWebBody})
	f.web.put("/by-its-name.mkv", mediaPage{kind: "text/plain", data: mediaWebBody}) // as a server that doesn't know MKV says
	f.web.put("/moved", mediaPage{redirect: "/media.mp4"})
	for _, c := range []struct {
		path, mime string
		gets       int
	}{
		{"/media.mp4", "video/mp4", len(mediaWebBody)}, {"/song", "audio/mpeg", len(mediaWebBody)}, {"/by-its-name.mkv", "video/x-matroska", len(mediaWebBody)},
		{"/moved", "video/mp4", 0}, // it's the TV's to follow: where that leads may be for who asked, and not for long
	} {
		link := f.web.URL + c.path + secretQuery
		f.web.clear()
		f.Input(link+"\n").Run("cast", "play", "--stdin").Did("", "")
		f.until(object{"state": "playing", "mode": "direct", "src": link})
		tv := f.tv.State()
		if tv.URI != link || !strings.Contains(f.metadata(), "http-get:*:"+c.mime+":") {
			t.Errorf("%s: the TV has %q, told of it %s", c.path, tv.URI, f.metadata())
		}
		f.Until("the TV to fetch "+c.path, func() bool {
			got := f.tv.State().Fetches
			return len(got) > 0 && got[len(got)-1].Done && got[len(got)-1].Bytes == int64(c.gets)
		})
		f.wantOnlyTheTV()
	}
	// What can be done with it at home can be done with it there
	f.ok("pause")
	f.until(object{"state": "paused"})
	f.ok("resume")
	f.until(object{"state": "playing"})
	f.Input(f.web.URL+"/media.mp4\n").Run("cast", "add", "--stdin").Did("", "")
	f.ok("next")
	f.until(object{"state": "playing", "index": 1, "src": f.web.URL + "/media.mp4"})
	f.ok("stop")
	f.wantOnlyTheTV()
}

// At home the same link goes as it did: by way of this computer, which finds out what's in it.
func TestAwayIsNotHome(t *testing.T) {
	f := newMediaLinks(t)
	f.playLink("/media.mp4", nil)
	if uri := f.tv.State().URI; !strings.Contains(uri, ":"+strconv.Itoa(f.port)+"/") || !f.listening() {
		t.Errorf("the TV at home has %q", uri)
	}
}

// What a TV can't play by itself isn't given to it, and the reason is said.
func TestAwayLinkThatNeedsThisComputer(t *testing.T) {
	f := newMediaLinks(t)
	f.Away()
	f.web.put("/page", mediaPage{kind: "text/html; charset=utf-8", data: []byte("<!doctype html><title>A film</title>")})
	f.web.put("/page.mp4", mediaPage{kind: "text/html", data: []byte("<!doctype html><title>File: page.mp4</title>")})
	f.web.put("/live.m3u8", mediaPage{kind: mediaM3U8, data: []byte("#EXTM3U\n#EXTINF:4,\none.ts\n")})
	f.web.put("/unnamed", mediaPage{kind: "video/mp4", data: []byte("#EXTM3U\n#EXTINF:4,\none.ts\n")})
	f.web.put("/film.mpd", mediaPage{kind: "application/dash+xml", data: []byte(`<?xml version="1.0"?><MPD/>`)})
	const (
		page = "this TV uses a remote route, so it has to fetch a link by itself. This one doesn't lead straight to a video or music file. " +
			"Run Rimokon at home to cast it, or use the TV's own app"
		pieces = "this TV uses a remote route, so it has to fetch a link by itself. This one is a playlist, or a stream in pieces (HLS or DASH), which has to be converted. " +
			"Run Rimokon at home to cast it, or use the TV's own app"
	)
	for path, want := range map[string]string{
		"/page": page, "/page.mp4": page, "/live.m3u8": pieces, "/unnamed": pieces, "/film.mpd": pieces,
		"/gone.mp4": "couldn't fetch the link: HTTP 404",
	} {
		f.Input(f.web.URL+path+secretQuery+"\n").Run("cast", "play", "--stdin").Did("", "")
		if got := f.until(object{"state": "error"})["message"]; got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	link := f.web.URL + "/media.mp4"
	for _, words := range [][]string{{"play", "--transcode", link}, {"play", "--audio", link}, {"add", f.video("a.mp4", nil, nil)}, {"play", youtubeLink}} {
		f.cast(words...).WantMatch(1, "", `cast: this TV uses a remote route\. Run Rimokon at home to serve files, .*\n`)
		f.beamCast(words...).WantMatch(1, "", `beam: this TV uses a remote route\. Run Rimokon at home to serve files, .*\n`)
	}
	if got := f.actions(); slices.Contains(got, "SetAVTransportURI") {
		t.Errorf("the TV was told %q", got)
	}
	f.wantOnlyTheTV()
}

// A plan says the same of it, and asks for nothing.
func TestAwayPlan(t *testing.T) {
	f := bareFixture(t)
	f.configure(tvConfig{"living", "lg", "127.0.0.9"})
	f.ForbidTools("ffmpeg")
	movie := f.Path("movie.mkv")
	must(t, os.WriteFile(movie, nil, 0o600))
	const refused = `cast\n  tv living \(lg\); .*; unsupported\n    skipped: (this TV uses a remote route.*)\n`
	f.Beam("cast", "--plan", movie).WantMatch(0, `(?s)cast\n  tv living \(lg\); .*; supported\n.*`, "")
	f.Away()
	for _, words := range [][]string{{movie}, {"--audio", "https://films.example/a.mp4"}, {"--library", "jf:1"}, {"--library", "--stdin"}, {youtubeLink}} {
		f.Beam(append([]string{"cast", "--plan"}, words...)...).WantMatch(1, `(?s)`+refused+`.*Plan incomplete\.\n`, "")
	}
	f.Beam("cast", "--plan", "https://films.example/a.mp4").WantMatch(0, `(?s)cast\n  tv living \(lg\); .*; supported\n    unknown: .*`, "")
	f.Beam("cast", "--plan", "--stdin").WantMatch(0, `(?s)cast\n  tv living \(lg\); .*; supported\n.*Plan incomplete\.\n`, "") // what it will be isn't known yet
}

// A TV that doesn't take the link, or can't play it, says so: and then what that means there is said too.
func TestAwayLinkThatTheTVRefuses(t *testing.T) {
	f := newMediaLinks(t)
	f.Away()
	f.setTV(f.tv, object{"refuse": true})
	f.ok("play", f.web.URL+"/media.mp4")
	f.until(object{"state": "error", "message": "The TV refused the video. " + asItIs})
	f.wantOnlyTheTV()
	// Its server may not answer this computer, only the TV, say when that's on the server's network
	link := "http://" + offHost + "/media.mp4"
	f.setTV(f.tv, object{"refuse": false})
	f.ok("play", link)
	f.Until("the TV to be told", func() bool { return f.tv.State().URI == link })
	f.ok("stop")
	f.setTV(f.tv, object{"refuse": true})
	f.ok("play", link)
	f.until(object{"state": "error", "message": "The TV refused the video. The link's server didn't answer this computer either: check the link"})
	f.ok("play", "http://"+offHost+"/media") // nothing tells what it would be
	f.until(object{"state": "error", "message": "couldn't fetch the link: its server didn't answer"})
}

const asItIs = "The TV uses a remote route, so it has to play a link as it is. Run Rimokon at home to convert it"

// A Cast device gets it the same way; a radio station, which has no end, as a live stream.
func TestAwayLinkForACastDevice(t *testing.T) {
	f, device := newCastFixture(t)
	f.Away()
	web := newMediaSite(t, map[string]mediaPage{"/media.mp4": {kind: "video/mp4", data: mediaWebBody}})
	radio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		for r.Context().Err() == nil {
			if _, err := w.Write(mediaWebBody); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(10 * time.Millisecond) // what a station sends comes as it's played
		}
	}))
	t.Cleanup(radio.Close)
	for i, c := range []struct {
		link, mime, how string
		live            any
	}{{web.URL + "/media.mp4", "video/mp4", "BUFFERED", nil}, {radio.URL + "/station", "audio/mpeg", "LIVE", true}} {
		f.ok("play", c.link)
		f.until(object{"state": "playing", "mode": "direct", "src": c.link, "live": c.live})
		loads := deviceLoads(device)
		if len(loads) != i+1 {
			t.Fatalf("loads %v", loads)
		}
		media := obj(obj(loads[i])["media"])
		equal(t, []any{media["contentId"], media["contentType"], media["streamType"]}, []any{c.link, c.mime, c.how})
	}
	f.fails("a live stream can't be jumped in", "seek", "50")
	if f.listening() || len(f.toolRuns("")) != 0 {
		t.Errorf("made here: %v", f.toolRuns(""))
	}
	device.Set(object{"refuse_load": true})
	f.ok("play", web.URL+"/media.mp4")
	f.until(object{"state": "error", "message": "The Cast device refused the video: the Cast device refused the video (LOAD_FAILED). " + asItIs})
}
