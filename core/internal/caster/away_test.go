package caster

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

func TestAwayWhatIsRefusedAtOnce(t *testing.T) {
	roomRoutes(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\nremote=true\n[tv.hall]\nkind='chromecast'\nhost='127.0.0.2'\nremote=true\n[tv.bare]\nkind='dlna'\nhost='127.0.0.3'\nremote=true\n")
	const link, video = "https://films.example/a.mp4", "https://youtu.be/dQw4w9WgXcQ"
	for _, c := range []struct {
		tv, words string
		want      error
	}{
		{"den", "play " + link, nil}, {"den", "add " + link + " " + link, nil}, {"den", video, errAwayYouTube},
		{"den", "--stdin", nil}, {"den", "play", nil}, {"den", "--nonsense a.mp4", nil}, // the caster's to say
		{"den", "a.mp4", route.ErrMedia}, {"den", "play " + link + " a.mp4", route.ErrMedia}, {"den", "--transcode " + link, route.ErrMedia},
		{"den", "--audio " + link, route.ErrMedia}, {"den", "--library jf:1", route.ErrMedia},
		{"hall", video, nil}, {"hall", link + " " + video, nil}, {"hall", "--transcode " + video, route.ErrMedia}, {"hall", "--audio " + video, route.ErrMedia},
		{"bare", link, nil}, {"bare", video, route.ErrMedia}, // it has no YouTube app that Rimokon knows of
	} {
		t.Setenv("RIMOKON_TV", c.tv)
		if got := Away(strings.Fields(c.words)); got != c.want {
			t.Errorf("%s: cast %s: %v, not %v", c.tv, c.words, got, c.want)
		}
	}
}

// films is a web server; what it has of a request is in the path.
func films(t *testing.T) *httptest.Server {
	t.Helper()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "|")
		w.Header().Set("Content-Type", kind)
		switch {
		case strings.Contains(r.URL.Path, "gone"):
			http.NotFound(w, r)
		case strings.Contains(r.URL.Path, "moved"):
			http.Redirect(w, r, "/application/octet-stream|film.webm", http.StatusFound)
		case strings.Contains(r.URL.Path, "station"): // it goes on
			w.Write([]byte("sound"))
			w.(http.Flusher).Flush()
		case strings.Contains(r.URL.Path, "whole"): // whatever part is asked for
			w.Header().Set("Content-Length", "6")
			w.Write([]byte("a film"))
		case strings.Contains(r.URL.Path, "list"):
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader("#EXTM3U\n#EXTINF:4,\none.ts\n"))
		case strings.Contains(r.URL.Path, "manifest"):
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader("<?xml version=\"1.0\"?>\n<MPD/>"))
		default:
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader("a film"))
		}
	}))
	t.Cleanup(web.Close)
	return web
}

func TestAwayWhatALinkLeadsTo(t *testing.T) {
	web := films(t)
	p := &preparer{visit: visit}
	type is struct {
		mime                    string
		ranges, endless, unseen bool
	}
	for path, want := range map[string]is{
		"video/mp4|film":                     {"video/mp4", true, false, false},
		"Video/MP4; codecs=avc1|film":        {"video/mp4", true, false, false},
		"audio/flac|song":                    {"audio/flac", true, false, false},
		"application/octet-stream|film.MKV":  {"video/x-matroska", true, false, false},
		"text/plain|film.mp4?a=b.webm":       {"video/mp4", true, false, false},
		"application/octet-stream|song.flac": {"audio/flac", true, false, false}, // what web servers often don't know
		"binary/octet-stream|song.Opus":      {"audio/ogg", true, false, false},
		"|film.mpg":                          {"video/mpeg", true, false, false},
		"application/mp4|film":               {"video/mp4", true, false, false},
		"application/ogg|film.ogv":           {"video/ogg", true, false, false},
		"application/ogg|station":            {"audio/ogg", false, true, false},  // many a radio station
		"application/octet-stream|moved":     {"video/webm", true, false, false}, // by the name it has there
		"application/octet-stream|whole.mp4": {"video/mp4", false, false, false},
		"audio/mpeg|station":                 {"audio/mpeg", false, true, false},
	} {
		got, err := p.lookUpFile(t.Context(), web.URL+"/"+path, "127.0.0.2")
		if err != nil {
			t.Errorf("%s: %v", path, err)
		} else if has := (is{got.mime, got.ranges, got.endless, got.unseen}); has != want {
			t.Errorf("%s: %+v, not %+v", path, has, want)
		}
	}
	for path, want := range map[string]string{
		"text/html|film.mp4": errAwayPage.Error(), "application/octet-stream|film": errAwayPage.Error(), "image/png|film": errAwayPage.Error(),
		"video/mp4|list": errAwayList.Error(), "application/vnd.apple.mpegurl|film": errAwayList.Error(), "video/mp4|film.m3u8": errAwayList.Error(),
		"video/mp4|manifest": errAwayList.Error(), "application/dash+xml|film": errAwayList.Error(), "audio/x-scpls|station": errAwayList.Error(),
		"video/mp4|gone": "couldn't fetch the link: HTTP 404",
	} {
		if _, err := p.lookUpFile(t.Context(), web.URL+"/"+path, "127.0.0.2"); err == nil || err.Error() != want {
			t.Errorf("%s: %v, not %s", path, err, want)
		}
	}
	// A TV elsewhere can't reach this computer; one at a loopback address is on it
	if _, err := p.lookUpFile(t.Context(), web.URL+"/video/mp4|film", "192.0.2.9"); err != route.ErrMedia {
		t.Errorf("a link to this computer: %v", err)
	}
	// A server that answers nobody here may still answer the TV: then the file's name is all there is to go by
	web.Close()
	if got, err := p.lookUpFile(t.Context(), web.URL+"/film.mkv", "127.0.0.2"); err != nil || (is{got.mime, got.ranges, got.endless, got.unseen}) != (is{"video/x-matroska", true, false, true}) {
		t.Errorf("a server that doesn't answer: %+v %v", got, err)
	}
	if _, err := p.lookUpFile(t.Context(), web.URL+"/film", "127.0.0.2"); err == nil || err.Error() != "couldn't fetch the link: its server didn't answer" {
		t.Errorf("nothing to go by: %v", err)
	}
	// A newer command ends it
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := p.lookUpFile(ctx, web.URL+"/film.mkv", "127.0.0.2"); err != context.Canceled {
		t.Errorf("once it's over: %v", err)
	}
}

func TestAwayOnlyHere(t *testing.T) {
	for _, c := range []struct {
		link, home, tv string
		here           bool
	}{
		{"http://127.0.0.1:8000/a.mp4", "127.0.0.1", "192.0.2.9", true}, {"http://localhost/a.mp4", "127.0.0.1", "192.0.2.9", true},
		{"http://[::1]/a.mp4", "", "192.0.2.9", true}, {"http://192.0.2.77/a.mp4", "192.0.2.77", "192.0.2.9", false},
		{"https://films.example/a.mp4", "", "192.0.2.9", false}, {"http://localhost/a.mp4", "127.0.0.1", "127.0.0.1", false},
		{"http://localhost/a.mp4", "127.0.0.1", "tv.example", true},
	} {
		u, err := url.Parse(c.link)
		if err != nil {
			t.Fatal(err)
		}
		page := &Page{URL: c.link}
		if c.home != "" {
			page.home = netip.MustParseAddr(c.home)
		}
		if got := onlyHere(u, page, c.tv); got != c.here {
			t.Errorf("%s for a TV at %s: %v", c.link, c.tv, got)
		}
	}
}

// awayTable is a table whose tv1 (Google Cast) and tv2 (DLNA) are away from home.
func awayTable(t *testing.T) *table {
	t.Helper()
	roomRoutes(t, "[tv.tv1]\nkind='androidtv'\nhost='127.0.0.1'\nremote=true\n[tv.tv2]\nkind='lg'\nhost='127.0.0.2'\nremote=true\n")
	k := newTable(t)
	for name, host := range map[string]string{"tv1": "127.0.0.1", "tv2": "127.0.0.2"} {
		k.tvs[host] = k.tvs[k.settings[name].host]
		k.settings[name].host = host
	}
	k.prep.visit = visit
	k.prep.resolve = func(context.Context, string, *Encoder) (*Link, error) {
		t.Error("the link was looked up to be streamed from here")
		return nil, errors.New("no")
	}
	return k
}

func TestAwayALinkOnTheTV(t *testing.T) {
	k, web := awayTable(t), films(t)
	film, station := web.URL+"/video/mp4|film", web.URL+"/audio/mpeg|station"
	tv := k.plays(on("127.0.0.2"), film)
	if got := tv.last; got.url != film || got.mime != "video/mp4" || !got.seekable || got.live || got.token != "" || k.on.mode != "direct" || k.attempt.sent != nil {
		t.Errorf("the TV was handed %+v", got)
	}
	// It's called by the name that the file has there, as at home
	for name, title := range map[string]string{"The%20Film%20(2008).mp4": "The Film (2008)", "%D9%81%D9%8A%D9%84%D9%85.mkv": "فيلم", "a%1B%5B31m%0Ab.v2": "a[31m b.v2"} {
		if got := k.plays(on("127.0.0.2"), web.URL+"/video/mp4|/"+name); got.last.title != title || k.Status().State.Get("title") != title {
			t.Errorf("%q is called %q on the TV, and %q here", name, got.last.title, k.Status().State.Get("title"))
		}
	}
	if got := fileTitle(&url.URL{Path: "/"}); got != "" { // it's called by its address then
		t.Errorf("a link without a name is called %q", got)
	}
	k.plays(on("127.0.0.2"), film)
	// It goes on from where it was stopped, as at home
	tv.at, tv.length = 200, 600
	k.after(time.Second)
	k.do("stop", nil)
	k.told(tv, "stop")
	k.do("resume", nil)
	k.settle()
	tv.say = looked{state: "PLAYING"}
	k.after(time.Second)
	k.told(tv, "load", "seek 200")
	// A server that sends no part of a file has it start at the beginning
	whole := web.URL + "/video/mp4|whole"
	if err := k.positions.Remember(whole, 200, 600); err != nil {
		t.Fatal(err)
	}
	k.plays(on("127.0.0.2"), whole)
	if tv.last.url != whole || tv.last.seekable || k.on.resumed != 0 {
		t.Errorf("the TV was handed %+v, from %d", tv.last, k.on.resumed)
	}
	// What has no end can't be jumped in, or gone on from
	cast1 := k.plays(cast(on("127.0.0.1")), station)
	if got := cast1.last; got.url != station || !got.live || got.seekable || k.Status().State.Get("live") != true {
		t.Errorf("the Cast device was handed %+v", got)
	}
	var no refusal
	if err := k.Do("seek", []any{"50"}, nil); !errors.As(err, &no) || no != noJumpLive {
		t.Errorf("a jump in a live stream: %v", err)
	}
	cast1.at = 100
	k.after(time.Second)
	if err := k.Do("prev", nil, nil); !errors.As(err, &no) || no != "there's nothing before this one in the queue" {
		t.Errorf("Previous in a live stream: %v", err)
	}
}

func TestAwayWhyALinkDidntPlay(t *testing.T) {
	const asItIs = ". The TV uses a remote route, so it has to play a link as it is. Run Rimokon at home to convert it"
	k, web := awayTable(t), films(t)
	film := web.URL + "/video/mp4|film"
	player, device := k.tvs["127.0.0.2"], k.tvs["127.0.0.1"]
	// It takes the link, and doesn't play it
	k.do("play", on("127.0.0.2"), film)
	k.settle()
	player.say = looked{state: "STOPPED"}
	k.after(startWait + time.Second)
	k.is("error", "The TV didn't start playing"+asItIs)
	player.refuse = &notTaken{"HTTP 500"}
	k.do("play", on("127.0.0.2"), film)
	k.settle()
	k.is("error", "The TV refused the video"+asItIs)
	k.do("play", cast(on("127.0.0.1")), film)
	k.settle()
	device.say = looked{state: "STOPPED", why: "ERROR"}
	k.after(time.Second)
	k.is("error", "The Cast device couldn't play the video"+asItIs)
	device.refuse = errors.New("no")
	k.do("play", cast(on("127.0.0.1")), film)
	k.settle()
	k.is("error", "The Cast device refused the video: no"+asItIs)
	// A queue from its file may hold what can't go there
	player.told = nil
	for src, want := range map[string]string{
		k.film("a.mp4"): route.ErrMedia.Error(), "https://youtu.be/dQw4w9WgXcQ": errAwayYouTube.Error(), web.URL + "/text/html|page": errAwayPage.Error(),
	} {
		k.do("play", on("127.0.0.2"), src)
		k.settle()
		k.is("error", want)
	}
	k.told(player)
}

// A TV that's on, and whose player isn't found: its answer comes from another port, and may not get through.
func TestAwayAPlayerThatIsntFound(t *testing.T) {
	k, web := awayTable(t), films(t)
	silent := fmt.Errorf("127.0.0.2 %w", dlna.ErrDiscoveryTimeout)
	k.finder.dlna = func(context.Context, string, int) (screen, error) { return nil, silent }
	play := func(kind, want string, ran ...string) {
		t.Helper()
		k.finder.kind = func(string) string { return kind }
		k.prep.kind, k.runs = k.finder.kind, nil
		k.do("play", on("127.0.0.2"), web.URL+"/video/mp4|film")
		k.settle()
		k.is("error", want)
		if !slices.Equal(k.runs, ran) {
			t.Errorf("%s: ran %q", kind, k.runs)
		}
	}
	play("samsung", "the TV's player didn't answer, and on a remote route its answer may not get through. To open the link on the TV instead, run: rimokon open <link>",
		"tv2|tv on", "tv2|wait-tv 45")
	// Nothing turns on a TV set up for casting only. Its player's silence is all there is to say
	rimokon := k.finder.rimokon
	k.finder.rimokon = func(ctx context.Context, name, in string, wait time.Duration, args ...string) bool {
		rimokon(ctx, name, in, wait, args...)
		return false
	}
	play("dlna", silent.Error(), "tv2|tv on")
}

// A TV that doesn't answer may be off. There's no use in waiting for one that nothing could turn on.
func TestAwayATVThatIsOff(t *testing.T) {
	k, web := awayTable(t), films(t)
	film := web.URL + "/video/mp4|film"
	tv, woken := k.tvs["127.0.0.2"], false
	var waited time.Duration
	k.finder.rimokon = func(_ context.Context, name, _ string, wait time.Duration, args ...string) bool {
		k.posted <- func() { k.runs = append(k.runs, name+"|"+strings.Join(args, " ")) }
		if args[0] == "tv" {
			waited = wait
			tv.off = !woken
		}
		return woken
	}
	tv.off = true
	k.do("play", on("127.0.0.2"), film)
	k.settle()
	k.is("error", errAwayOff.Error())
	if want := []string{"tv2|tv on"}; !slices.Equal(k.runs, want) || waited < 35*time.Second { // as long as the relay has (route.Wake)
		t.Errorf("ran %q, which had %v", k.runs, waited)
	}
	k.runs, woken = nil, true
	k.do("play", on("127.0.0.2"), film)
	k.settle()
	k.begins(tv)
	if want := []string{"tv2|tv on", "tv2|wait-tv 45"}; !slices.Equal(k.runs, want) {
		t.Errorf("ran %q", k.runs)
	}
}
