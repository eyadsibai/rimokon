//go:build linux || darwin

package lg

import (
	"bufio"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// remote is a client of the simulated lounge, as shared/youtube is one.
type remote struct {
	t    *testing.T
	s    *Sim
	link url.Values
	sent int
}

func (r *remote) post(path string, query, form url.Values) (int, string) {
	r.t.Helper()
	resp, err := simtest.HTTP.PostForm(LoungeURL(r.s.Host())+path+"?"+query.Encode(), form)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// dialYouTube starts the app as a phone does, and returns its screen's id.
func dialYouTube(t *testing.T, s *Sim) string {
	t.Helper()
	resp, err := simtest.HTTP.Post("http://"+at(s, dialPort)+"/apps/YouTube", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return s.State().DIAL.Screen
}

// linked is a remote linked to the app, and what the link opened with.
func linked(t *testing.T, s *Sim) (*remote, string) {
	t.Helper()
	r := &remote{t: t, s: s}
	_, text := r.post("/pairing/get_lounge_token_batch", nil, url.Values{"screen_ids": {dialYouTube(t, s)}})
	token := regexp.MustCompile(`"loungeToken": "([^"]+)"`).FindStringSubmatch(text)
	if token == nil {
		t.Fatalf("no token: %s", text)
	}
	code, opening := r.post("/bc/bind", url.Values{"RID": {"1"}, "loungeIdToken": {token[1]}, "name": {"test"}}, url.Values{"count": {"0"}})
	sid := regexp.MustCompile(`"c","([^"]+)"`).FindStringSubmatch(opening)
	if code != 200 || sid == nil {
		t.Fatalf("no link: %d %s", code, opening)
	}
	r.link = url.Values{"SID": {sid[1]}}
	return r, opening
}

func (r *remote) tell(command, video, start string) int {
	r.t.Helper()
	q := url.Values{"SID": r.link["SID"], "RID": {strconv.Itoa(r.sent + 2)}}
	r.sent++
	code, _ := r.post("/bc/bind", q, url.Values{"count": {"1"}, "req0__sc": {command}, "req0_videoId": {video}, "req0_currentTime": {start}})
	return code
}

// heard is one piece of what the app says: its events' names, and the last of its states.
type heardPiece struct {
	names, video, state string
}

// listen has the pieces that come on the link, from the event after aid on. The channel closes with
// the listen.
func (r *remote) listen(aid int) <-chan heardPiece {
	r.t.Helper()
	q := url.Values{"SID": r.link["SID"], "RID": {"rpc"}, "AID": {strconv.Itoa(aid)}}
	resp, err := simtest.HTTP.Get(LoungeURL(r.s.Host()) + "/bc/bind?" + q.Encode())
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 {
		r.t.Fatalf("listening: %s", resp.Status)
	}
	heard := make(chan heardPiece, 8)
	go func() {
		defer close(heard)
		for lines := bufio.NewScanner(resp.Body); lines.Scan(); {
			if n, err := strconv.Atoi(lines.Text()); err != nil || !lines.Scan() || len(lines.Text()) != n {
				return
			}
			var events [][2]any
			if json.Unmarshal(lines.Bytes(), &events) != nil {
				return
			}
			var p heardPiece
			for _, e := range events {
				what := e[1].([]any)
				p.names += what[0].(string) + " "
				said, _ := what[1].(map[string]any)
				if v, ok := said["videoId"].(string); ok {
					p.video = v
				}
				if v, ok := said["state"].(string); ok {
					p.state = v
				}
			}
			heard <- p
		}
	}()
	return heard
}

const playing = "nowPlaying onStateChange "

// listed is the app's word on a video that it has in its list while it asks who's watching.
func listed(video string) heardPiece {
	return heardPiece{"playlistModified ", video, ""}
}

func wantHeard(t *testing.T, heard <-chan heardPiece, want heardPiece) {
	t.Helper()
	select {
	case got, ok := <-heard:
		if !ok || got != want {
			t.Errorf("heard %+v (on: %v), want %+v", got, ok, want)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("heard nothing, want %+v", want)
	}
}

func wantSilence(t *testing.T, heard <-chan heardPiece) {
	t.Helper()
	select {
	case got, ok := <-heard:
		t.Errorf("heard %+v (on: %v), want nothing", got, ok)
	case <-time.After(200 * time.Millisecond):
	}
}

func wantOver(t *testing.T, heard <-chan heardPiece) {
	t.Helper()
	select {
	case got, ok := <-heard:
		if ok {
			t.Errorf("heard %+v, want the listen to end", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("the listen goes on")
	}
}

func setTV(t *testing.T, s *Sim, changes map[string]any) {
	t.Helper()
	if err := s.Set(changes); err != nil {
		t.Fatal(err)
	}
}

// A remote tells the app what to play, and the app says to every remote that it does.
func TestLounge_Plays(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	r, _ := linked(t, s)
	other, _ := linked(t, s)
	heard, too := r.listen(2), other.listen(2)
	if code := r.tell("setPlaylist", "jNQXAC9IVRw", "42"); code != 200 {
		t.Fatalf("setPlaylist: %d", code)
	}
	wantHeard(t, heard, heardPiece{playing, "jNQXAC9IVRw", "1"})
	wantHeard(t, too, heardPiece{playing, "jNQXAC9IVRw", "1"})
	r.tell("pause", "", "") // the simulated app doesn't know it
	wantSilence(t, heard)
	want := LoungeState{Picker: []string{}, Links: 2, Video: "jNQXAC9IVRw", Start: 42, Sent: []LoungeSent{
		{Remote: "test", Command: "setPlaylist", Video: "jNQXAC9IVRw", Start: 42}, {Remote: "test", Command: "pause"}}}
	if got, _ := json.Marshal(s.State().Lounge); string(got) != string(must(json.Marshal(want))) {
		t.Errorf("the lounge is %s", got)
	}
	// A remote that links itself now is told at once
	if _, opening := linked(t, s); !strings.Contains(opening, `"videoId":"jNQXAC9IVRw"`) {
		t.Errorf("a new link opens with %s", opening)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// Asking who's watching, the app plays the video behind its accounts, and nobody is told that it plays before
// one is chosen: with the whole row of keys, pressed in YouTube, whoever presses them.
func TestLounge_AsksWhosWatching(t *testing.T) {
	simtest.Alone(t)
	for _, by := range []string{"the TV's remote", "a client"} {
		t.Run(by, func(t *testing.T) {
			s := tvOn(t)
			setTV(t, s, map[string]any{"youtube_picker": []string{"RIGHT", "ENTER"}})
			r, _ := linked(t, s)
			heard := r.listen(2)
			for range 2 {
				r.tell("setPlaylist", "jNQXAC9IVRw", "0")
				wantHeard(t, heard, listed("jNQXAC9IVRw"))
			}
			wantSilence(t, heard)
			if got := s.State().Lounge; got.Video != "jNQXAC9IVRw" || len(got.Picker) != 2 {
				t.Errorf("the lounge is %+v, want the video behind the accounts", got)
			}
			if _, opening := linked(t, s); strings.Contains(opening, "nowPlaying") || !strings.Contains(opening, `"firstVideoId":"jNQXAC9IVRw"`) {
				t.Errorf("a new link opens with %s", opening)
			}
			press := func(keys ...string) {
				if by == "a client" {
					for _, key := range keys {
						s.pointerInput()(nil, "type:button\nname:"+key+"\n\n")
					}
					return
				}
				setTV(t, s, map[string]any{"remote": keys})
			}
			press("RIGHT", "RIGHT", "LEFT", "ENTER") // not the row
			setTV(t, s, map[string]any{"app": "netflix"})
			press("RIGHT", "ENTER") // not in YouTube
			setTV(t, s, map[string]any{"app": youTube})
			wantSilence(t, heard)
			press("RIGHT", "RIGHT", "ENTER")
			wantHeard(t, heard, heardPiece{playing, "jNQXAC9IVRw", "1"})
			if got := s.State(); len(got.Lounge.Picker) != 0 || (len(got.Keys) == 0) != (by == "the TV's remote") {
				t.Errorf("accounts %v, a client's keys %v", got.Lounge.Picker, got.Keys)
			}
		})
	}
}

// An account that's chosen without keys.
func TestLounge_ChosenAnotherWay(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	setTV(t, s, map[string]any{"youtube_picker": []string{"ENTER"}})
	r, _ := linked(t, s)
	heard := r.listen(2)
	r.tell("setPlaylist", "jNQXAC9IVRw", "0")
	wantHeard(t, heard, listed("jNQXAC9IVRw"))
	setTV(t, s, map[string]any{"youtube_picker": []string{}})
	wantHeard(t, heard, heardPiece{playing, "jNQXAC9IVRw", "1"})
}

// With the app closed, or out of YouTube's reach, its links are gone and its screen isn't known. With
// the TV off, nothing is said.
func TestLounge_TheAppGoes(t *testing.T) {
	simtest.Alone(t)
	for name, changes := range map[string]map[string]any{
		"closed": nil, "not online": {"youtube_online": false},
	} {
		t.Run(name, func(t *testing.T) {
			s := tvOn(t)
			r, _ := linked(t, s)
			heard := r.listen(2)
			r.tell("setPlaylist", "jNQXAC9IVRw", "0")
			wantHeard(t, heard, heardPiece{playing, "jNQXAC9IVRw", "1"})
			screen := s.State().DIAL.Screen
			if changes == nil {
				s.mu.Lock()
				s.stopApp(youTube)
				s.mu.Unlock()
			} else {
				setTV(t, s, changes)
			}
			wantOver(t, heard)
			if code := r.tell("setPlaylist", "jNQXAC9IVRw", "0"); code != 400 {
				t.Errorf("a command on a link that's gone: %d", code)
			}
			if _, text := r.post("/pairing/get_lounge_token_batch", nil, url.Values{"screen_ids": {screen}}); text != `{"screens": []}` {
				t.Errorf("a screen that's gone: %s", text)
			}
			if code, _ := r.post("/bc/bind", url.Values{"RID": {"1"}, "loungeIdToken": {loungeToken(screen)}}, nil); code != 401 {
				t.Errorf("a link with its token: %d", code)
			}
			if got := s.State().Lounge; got.Video != "" {
				t.Errorf("it plays %q", got.Video)
			}
		})
	}
	t.Run("the TV off", func(t *testing.T) {
		s := tvOn(t)
		r, _ := linked(t, s)
		heard := r.listen(2)
		setTV(t, s, map[string]any{"power": "off"})
		if code := r.tell("setPlaylist", "jNQXAC9IVRw", "0"); code != 200 {
			t.Errorf("a command with the TV off: %d", code)
		}
		wantSilence(t, heard)
		if got := s.State().Lounge; got.Video != "" {
			t.Errorf("it plays %q", got.Video)
		}
	})
}

func TestLounge_SetRefuses(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	for _, changes := range []map[string]any{
		{"youtube_picker": "ENTER"}, {"youtube_picker": []any{1}}, {"remote": []string{""}}, {"youtube_online": "no"},
	} {
		if err := s.Set(changes); err == nil {
			t.Errorf("took %v", changes)
		}
	}
	if got := s.State().Lounge; got != nil {
		t.Errorf("the lounge is %+v, want none before it's used", got)
	}
}
