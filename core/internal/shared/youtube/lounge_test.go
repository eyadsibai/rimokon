package youtube

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

func TestEventsJoinPiecesSplitOverLines(t *testing.T) {
	text := "12\n[[0,[\"c\",\"SID1\"]],\n[1,[\"S\",\"GS1\"]]]\n30\n[[2,[\"onStateChange\",{\"state\":\"1\"}]]]\n"
	var got []string
	Events(LinesOf(text), func(e Event) bool {
		got = append(got, jsonv.Repr([]any{jsonv.Number(strconv.Itoa(e.N)), e.Name, e.Data}))
		return true
	})
	want := []string{"[0, 'c', 'SID1']", "[1, 'S', 'GS1']", "[2, 'onStateChange', {'state': '1'}]"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestUUIDs(t *testing.T) {
	// The same TV host must always give the same UUID in the DNS namespace.
	if got, want := UUID5DNS("host.lgtv"), "33d49976-69e3-5e38-8747-ca4d34d05f11"; got != want {
		t.Errorf("UUID5DNS = %q", got)
	}
	a, b := UUID4(), UUID4()
	if a == b || len(a) != 36 || a[14] != '4' {
		t.Errorf("UUID4: %q %q", a, b)
	}
}

// fakeLounge is YouTube's lounge for a test: it binds, takes setPlaylist, and says the
// video it was told plays. Lounge points at it until the test ends. It returns what it
// was told so far, as a copy.
func fakeLounge(t *testing.T) func() []string {
	var told []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch {
		case r.URL.Path == "/pairing/get_lounge_token_batch":
			w.Write([]byte(`{"screens": [{"loungeToken": "tok-` + r.PostForm.Get("screen_ids") + `"}]}`))
		case r.URL.Path == "/bc/bind" && r.URL.Query().Get("RID") == "1":
			w.Write([]byte("40\n[[0,[\"c\",\"SID1\"]],\n[1,[\"S\",\"GS1\"]]]\n"))
		case r.URL.Path == "/bc/bind" && r.URL.Query().Get("RID") == "rpc":
			mu.Lock()
			vid := ""
			if len(told) > 0 {
				vid = told[len(told)-1]
			}
			mu.Unlock()
			w.Write([]byte("60\n[[2,[\"nowPlaying\",{\"videoId\":\"" + vid + "\",\"state\":\"1\"}]]]\n"))
		case r.URL.Path == "/bc/bind":
			mu.Lock()
			told = append(told, r.PostForm.Get("req0_videoId"))
			mu.Unlock()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := Lounge
	Lounge = srv.URL
	t.Cleanup(func() { Lounge = old })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(told)
	}
}

func TestPlayOn(t *testing.T) {
	told := fakeLounge(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	q, opening, err := Bind(ctx, "screen-1", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := PlayOn(ctx, NewLink(q, opening), "dQw4w9WgXcQ", 0, func() error { t.Error("told twice"); return nil })
	if got := told(); !ok || err != nil || !slices.Equal(got, []string{"dQw4w9WgXcQ"}) {
		t.Errorf("PlayOn: %v %v, told %q", ok, err, got)
	}
	// A missing lounge must give an error without the link.
	Lounge = "http://127.0.0.1:9/api/lounge"
	_, _, err = Bind(ctx, "screen-1", "", "")
	if _, told := PlayOn(ctx, NewLink(q, nil), "dQw4w9WgXcQ", 0, func() error { return nil }); told == nil || err == nil || told.Error() != err.Error() ||
		!strings.HasPrefix(err.Error(), "<urlopen error ") || strings.Contains(err.Error(), "127.0.0.1:9") {
		t.Errorf("no lounge: %v, and %v", err, told)
	}
}

// Before it tells the app again, PlayOn asks, and what it's told then ends it: nothing is sent after that.
// So does the end of ctx.
func TestPlayOnStops(t *testing.T) {
	old := Resend
	Resend = 0
	defer func() { Resend = old }()
	stop := errors.New("nobody is there")
	for _, c := range []struct {
		name string
		want error
	}{{"asked", stop}, {"ctx", context.Canceled}} {
		t.Run(c.name, func(t *testing.T) {
			told := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("RID") != "rpc" {
					told++
				}
			}))
			defer srv.Close()
			was := Lounge
			Lounge = srv.URL
			defer func() { Lounge = was }()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ok, err := PlayOn(ctx, NewLink(nil, nil), "dQw4w9WgXcQ", 0, func() error {
				if c.want == stop {
					return stop
				}
				cancel()
				return nil
			})
			if ok || err == nil || c.want == stop && err != stop || told != 1 {
				t.Errorf("PlayOn: %v, %v, told %d times", ok, err, told)
			}
		})
	}
}

// What plays is what the app answers when it's asked, and not what it said before.
func TestPlays(t *testing.T) {
	const (
		nothing = `["nowPlaying",{"listId":"RQ"}]`
		ours    = `["nowPlaying",{"videoId":"dQw4w9WgXcQ","state":"1","currentTime":"2.2"}]`
	)
	for name, c := range map[string]struct {
		opening, answer string
		late            time.Duration // a tenth of a real one's
		plays           bool
		err             string
	}{
		"nothing":                  {"", nothing, 0, false, ""},
		"a video":                  {"", ours, 0, true, ""},
		"one that's paused":        {"", `["nowPlaying",{"videoId":"dQw4w9WgXcQ","state":"2"}]`, 0, true, ""},
		"an ad without a name":     {"", `["nowPlaying",{"state":"1081"}]`, 0, true, ""},
		"nothing until just now":   {nothing, ours, 0, true, ""},
		"something until now":      {ours, nothing, 0, false, ""},
		"no answer":                {nothing, "", 0, false, ErrSilent.Error()},
		"an answer about its list": {nothing, `["playlistModified",{"videoId":"dQw4w9WgXcQ"}]`, 0, false, ErrSilent.Error()},
		"a link that's gone":       {"gone", "", 0, false, "HTTP Error 400: Bad Request"},
		"on a link that's new":     {"", nothing, 600 * time.Millisecond, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			answers := make(chan string, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.ParseForm()
				switch {
				case c.opening == "gone":
					w.WriteHeader(http.StatusBadRequest)
				case r.URL.Query().Get("RID") != "rpc":
					if got := r.PostForm.Get("req0__sc"); got != "getNowPlaying" {
						t.Errorf("sent %q", got)
					}
					answers <- c.answer
				default:
					w.(http.Flusher).Flush()
					select {
					case answer := <-answers:
						if time.Sleep(c.late); answer != "" {
							piece := "[[3," + answer + "]]"
							fmt.Fprintf(w, "%d\n%s\n", len(piece), piece)
							w.(http.Flusher).Flush()
						}
					case <-r.Context().Done():
					}
					<-r.Context().Done()
				}
			}))
			defer srv.Close()
			t.Setenv("RIMOKON_TEST_LOUNGE_URL", srv.URL)
			t.Setenv("RIMOKON_NO_DISCOVERY", "1")
			t.Setenv("RIMOKON_TEST_YOUTUBE_PACE", "0.1")
			var opening []Event
			if c.opening != "" && c.opening != "gone" {
				Events(LinesOf("1\n[[2,"+c.opening+"]]\n"), func(e Event) bool { opening = append(opening, e); return true })
			}
			link := NewLink(nil, opening)
			ctx, stop := context.WithCancel(t.Context())
			listened := make(chan struct{})
			go func() { defer close(listened); link.Listen(ctx) }()
			defer func() { stop(); <-listened }()
			plays, err := link.Plays(ctx)
			said := ""
			if err != nil {
				said = err.Error()
			}
			if plays != c.plays || said != c.err {
				t.Errorf("Plays: %v, %q, want %v, %q", plays, said, c.plays, c.err)
			}
		})
	}
}

// PlayOnce begins no request once it's given up on: the video isn't sent after the bind.
func TestPlayOnceGivenUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var told []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		told = append(told, r.URL.Path+" "+r.URL.Query().Get("RID"))
		mu.Unlock()
		switch r.URL.Path {
		case "/pairing/get_lounge_token_batch":
			w.Write([]byte(`{"screens": [{"loungeToken": "tok"}]}`))
		case "/bc/bind":
			cancel() // given up on while it binds
			w.Write([]byte(`[[0,["c","SID1","",8]],[1,["S","GS1"]]]`))
		}
	}))
	defer srv.Close()
	old := Lounge
	Lounge = srv.URL
	defer func() { Lounge = old }()
	err := PlayOnce(ctx, "screen-1", "dQw4w9WgXcQ", 0)
	mu.Lock()
	defer mu.Unlock()
	if !errors.Is(err, context.Canceled) || !slices.Equal(told, []string{"/pairing/get_lounge_token_batch ", "/bc/bind 0"}) {
		t.Error(err, told)
	}
}

// A video's wait is known by the whole words of a line, also where another TV's name comes first.
func TestWaitsFor(t *testing.T) {
	for line, want := range map[string]string{
		Waking: ForTV, Waiting: ForAccount, "den: " + Waking: ForTV, "den: " + Waiting: ForAccount,
		"": "", "den": "", Waiting + "!": "", "the TV's YouTube app didn't start the video; if it asks who's watching, pick an account and try again": "",
	} {
		if got := WaitsFor(line); got != want {
			t.Errorf("%q waits for %q, want %q", line, got, want)
		}
	}
	for out, want := range map[string]string{
		"": "", Waking: "", Waking + "\n" + Waiting + "\n": "", "one\n" + Waking + "\ntwo\n": "one\ntwo\n", "one\n\ntwo": "one\n\ntwo",
	} {
		if got := WithoutWaits(out); got != want {
			t.Errorf("of %q is left %q, want %q", out, got, want)
		}
	}
}
