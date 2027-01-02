package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/mpris"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	rundir "github.com/eyadsibai/rimokon/core/internal/shared/runtime"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	castsim "github.com/eyadsibai/rimokon/core/internal/sim/cast"
	lgsim "github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// tube is YouTube's lounge, with the app on each screen: what it plays, which its links are told.
type tube struct {
	mu      sync.Mutex
	screens map[string]*tubeScreen
	plays   func(screen, video string, at int) // called when one is told to play
}

type tubeScreen struct {
	video, state string
	at           int
	changed      chan struct{}
}

func newTube(t *testing.T) *tube {
	y := &tube{screens: map[string]*tubeScreen{}}
	srv := httptest.NewServer(y)
	old := youtube.Lounge
	youtube.Lounge = srv.URL
	t.Cleanup(func() { youtube.Lounge = old; srv.CloseClientConnections(); srv.Close() })
	return y
}

func (y *tube) screen(name string) *tubeScreen {
	if y.screens[name] == nil {
		y.screens[name] = &tubeScreen{changed: make(chan struct{})}
	}
	return y.screens[name]
}

// set has a screen play video from at, in the lounge's word for the state ("1" playing, "2" paused).
func (y *tube) set(name, video, state string, at int) {
	y.mu.Lock()
	defer y.mu.Unlock()
	s := y.screen(name)
	s.video, s.state, s.at = video, state, at
	close(s.changed)
	s.changed = make(chan struct{})
}

func (y *tube) is(name string) (video, state string, at int) {
	y.mu.Lock()
	defer y.mu.Unlock()
	s := y.screen(name)
	return s.video, s.state, s.at
}

func (y *tube) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	q := r.URL.Query()
	piece := func(events ...any) {
		b, _ := json.Marshal(events)
		fmt.Fprintf(w, "%d\n%s\n", len(b), b)
	}
	now := func(s *tubeScreen) any {
		return []any{3, []any{"nowPlaying", map[string]any{"videoId": s.video, "state": s.state, "currentTime": strconv.Itoa(s.at), "duration": "600"}}}
	}
	if strings.HasSuffix(r.URL.Path, "get_lounge_token_batch") {
		fmt.Fprintf(w, `{"screens": [{"loungeToken": %q}]}`, r.PostForm.Get("screen_ids"))
		return
	}
	token := q.Get("loungeIdToken")
	if token == "" {
		token = r.Header.Get("X-YouTube-LoungeId-Token")
	}
	y.mu.Lock()
	s := y.screen(token)
	changed := s.changed
	switch command := r.Form.Get("req0__sc"); {
	case command == "setPlaylist":
		at, _ := strconv.Atoi(r.Form.Get("req0_currentTime"))
		video := r.Form.Get("req0_videoId")
		plays := y.plays
		y.mu.Unlock()
		y.set(token, video, "1", at)
		if plays != nil {
			plays(token, video, at)
		}
		return
	case command == "pause":
		video, at := s.video, s.at
		y.mu.Unlock()
		y.set(token, video, "2", at)
		return
	case q.Get("RID") == "rpc":
		if s.video != "" {
			piece(now(s))
		}
		y.mu.Unlock()
		w.(http.Flusher).Flush()
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
		y.mu.Lock()
		piece(now(s))
		y.mu.Unlock()
		w.(http.Flusher).Flush()
		select {
		case <-time.After(2100 * time.Millisecond): // a stream that ends at once is a link that's gone
		case <-r.Context().Done():
		}
		return
	}
	events := []any{[]any{0, []any{"c", "SID1", "", 8}}, []any{1, []any{"S", "GS1"}}}
	if s.video != "" {
		events = append(events, now(s))
	}
	y.mu.Unlock()
	piece(events...)
}

// moveIt is rimokon -t =from move =to, as moveApp does it.
func moveIt(t *testing.T, from, to string, off bool) (string, error) {
	t.Helper()
	return moveWithNotice(t, from, to, off, false)
}

func moveWithNotice(t *testing.T, from, to string, off, ad bool) (string, error) {
	t.Helper()
	var out, errs bytes.Buffer
	b := &rimokon{stdout: &out, stderr: &errs}
	said, err := b.moveApp(t.Context(), from, to, off)
	want := ""
	if ad {
		want = "rimokon: an ad plays on bed first; living goes on until the video starts\n"
	}
	if out.Len() != 0 || errs.String() != want {
		t.Errorf("stdout %q, stderr %q; want an empty stdout and stderr %q", out.String(), errs.String(), want)
	}
	return said, err
}

const anLG = "youtube.leanback.v4"

// The video in an LG TV's YouTube app goes on at the same second on another LG, and on a Cast device;
// from there it comes back.
func TestMoveYouTube(t *testing.T) {
	y := newTube(t)
	living, bed := lgSim(t), lgSim(t)
	kitchen, err := castsim.Start(castsim.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer kitchen.Close()
	sandbox(t, fmt.Sprintf("default = 'living'\n[tv.living]\nkind = 'lg'\nhost = '%s'\n[tv.bed]\nkind = 'lg'\nhost = '%s'\n[tv.kitchen]\nkind = 'chromecast'\nhost = '%s'\n",
		living.Host(), bed.Host(), kitchen.Host()))
	for _, name := range []string{"living", "bed"} {
		if code, _, errs, _ := runRimokon(t, "-t", name, "tv", "status"); code != 0 {
			t.Fatalf("pair %s: %s", name, errs)
		}
	}
	// living plays a video, which DIAL gives a screen for
	const video = "dQw4w9WgXcQ"
	if code, _, errs, _ := runRimokon(t, "-t", "living", "youtube", "https://youtu.be/"+video); code != 0 {
		t.Fatal(errs)
	}
	t.Setenv("RIMOKON_LG_HOST", living.Host())
	if _, err := moveIt(t, "living", "bed", false); err == nil || !strings.Contains(err.Error(), "RIMOKON_LG_HOST says another address than bed's") {
		t.Errorf("with living's address set for every LG TV: %v", err)
	}
	os.Unsetenv("RIMOKON_LG_HOST")
	here := living.State().DIAL.Screen
	y.set(here, video, "1", 125)
	said, err := moveIt(t, "living", "bed", false)
	if err != nil || !strings.HasPrefix(said, "The YouTube video goes on at 2:0") || !strings.HasSuffix(said, " on bed. living is paused.") {
		t.Fatalf("%q, %v", said, err)
	}
	if v, state, at := y.is(bed.State().DIAL.Screen); v != video || state != "1" || at < 125 || at > 135 || bed.State().App != anLG {
		t.Errorf("bed: %s %s %d", v, state, at)
	}
	if _, state, _ := y.is(here); state != "2" {
		t.Error("living goes on", state)
	}
	// On to the Cast device: its app says what it plays over Google Cast, not over the lounge
	there := bed.State().DIAL.Screen
	y.plays = func(screen, video string, at int) {
		if screen != there && screen != here {
			if err := kitchen.Set(map[string]any{"playing": map[string]any{"url": video, "position": at, "in_app": true}}); err != nil {
				t.Error(err)
			}
		}
	}
	y.set(there, video, "1", 200)
	if said, err = moveIt(t, "bed", "kitchen", true); err != nil || !strings.HasPrefix(said, "The YouTube video goes on at 3:2") || !strings.HasSuffix(said, " on kitchen. bed is off.") || bed.State().Power != "off" {
		t.Fatalf("%q, %v, bed is %s", said, err, bed.State().Power)
	}
	if said, err = moveIt(t, "kitchen", "living", false); err != nil || !strings.HasSuffix(said, " on living. kitchen is paused.") {
		t.Fatalf("%q, %v; living is %s at %s, bed at %s", said, err, living.State().Power, living.Host(), bed.Host())
	}
	if v, state, at := y.is(living.State().DIAL.Screen); v != video || state != "1" || at < 200 || at > 215 {
		t.Errorf("living: %s %s %d", v, state, at)
	}
}

// room is an invented TV, which says and does what a test wants. Its log has what it was told.
type room struct {
	device.Config
	*roomState
}

type roomState struct {
	offAt   string // the address that got the power command
	log     []string
	app     string           // on its screen
	name    string           // and what it calls that
	videos  []device.Playing // what its YouTube app says, a look at a time; the last goes on
	first   []device.Playing // before the requested video, after opening it
	waits   []string         // what the driver says before that
	plays   *device.Playing  // what it says once it was given a video
	playErr error
	pause   error
	opens   func(*roomState, string) error
}

func (r room) Info() device.Info { return device.Info{Kind: r.Kind, Name: r.Name, Host: r.Host} }
func (r room) Connect(context.Context, device.PairMode) (device.Session, error) {
	return roomSession{Session: nil, roomState: r.roomState, host: r.Host}, nil
}
func (r room) PlayYouTube(_ context.Context, link string, say func(string)) error {
	r.log = append(r.log, "youtube "+link)
	for _, line := range r.waits {
		say(line)
	}
	if r.playErr == nil && r.plays != nil {
		r.videos = append(r.first, *r.plays)
	}
	return r.playErr
}

// followedRoom is one whose YouTube app says what it plays.
type followedRoom struct{ room }

func (r followedRoom) FollowYouTube(context.Context) (device.YouTubeApp, error) {
	return roomApp{r.roomState}, nil
}

type roomApp struct{ *roomState }

func (a roomApp) Close() error { return nil }
func (a roomApp) Now(context.Context) (*device.Playing, error) {
	if len(a.videos) == 0 {
		return nil, nil
	}
	now := a.videos[0]
	if len(a.videos) > 1 {
		a.videos = a.videos[1:]
	}
	return &now, nil
}
func (a roomApp) Pause(context.Context) error {
	a.log = append(a.log, "pause")
	return a.pause
}

type roomSession struct {
	host string
	device.Session
	*roomState
}

func (roomSession) Close() error { return nil }
func (roomSession) Status(context.Context) (device.Status, error) {
	return device.Status{Power: "Active", Answered: device.Answered{Power: true}}, nil
}
func (s roomSession) Foreground(context.Context) (device.App, error) {
	return device.App{ID: s.app, Name: s.name}, nil
}
func (s roomSession) Media(_ context.Context, action string) error {
	s.log = append(s.log, action)
	return s.pause
}
func (s roomSession) Power(context.Context, bool) error {
	s.offAt = s.host
	s.log = append(s.log, "off")
	return nil
}
func (s roomSession) Resolve(_ context.Context, words []string) (device.App, error) {
	return device.App{ID: words[0]}, nil
}
func (s roomSession) Launch(_ context.Context, a device.App, _ device.Params) error {
	s.log = append(s.log, "open "+a.ID)
	if s.opens != nil {
		return s.opens(s.roomState, a.ID)
	}
	s.app = a.ID
	return nil
}

// rooms are two TVs of invented kinds, with what's known of each kind.
func rooms(t *testing.T, a, b device.Kind, from, to *roomState, mute bool) {
	t.Helper()
	moveOpens, moveAd, moveLook = 50*time.Millisecond, 110*time.Millisecond, time.Millisecond
	t.Cleanup(func() { moveOpens, moveAd, moveLook = 25*time.Second, 90*time.Second, time.Second })
	name := func(k device.Kind, s *roomState, silent bool) string {
		kind := fmt.Sprintf("room-%d", screenDriverNumber.Add(1))
		k.New = func(c device.Config) device.Driver {
			if silent {
				return room{c, s}
			}
			return followedRoom{room{c, s}}
		}
		device.Register(kind, k)
		return kind
	}
	sandbox(t, fmt.Sprintf("[tv.living]\nkind = '%s'\nhost = '127.0.0.8'\n[tv.bed]\nkind = '%s'\nhost = '127.0.0.9'\n", name(a, from, false), name(b, to, mute)))
}

// Two CLI callers can start a move in the same instant, before either
// has seen the app open on the destination. Only the first may act.
func TestMoveDoesNotRaceAnotherAppMove(t *testing.T) {
	a, b := roomState{app: "netflix"}, roomState{}
	k := device.Kind{Remote: true, OpensApps: true, SaysApp: true, AppID: lazy.Pattern(`^[a-z.]+$`)}
	rooms(t, k, k, &a, &b, true)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	run := func() (int, string) {
		var errs bytes.Buffer
		cmd := &rimokon{explicitTV: "=living", explicitTVSet: true, stdout: io.Discard, stderr: &errs}
		return cmd.movePlayback(t.Context(), []string{"=bed"}), errs.String()
	}
	b.opens = func(s *roomState, id string) error {
		s.opens = nil
		if code, why := run(); code == 0 || !strings.Contains(why, "another move") {
			t.Errorf("second move: %d, %q", code, why)
		}
		s.app = id
		return nil
	}
	if code, why := run(); code != 0 || !slices.Equal(a.log, []string{"pause"}) || !slices.Equal(b.log, []string{"open netflix"}) {
		t.Fatalf("first move: %d, %q; commands %v / %v", code, why, a.log, b.log)
	}
}

func TestMoveOffFollowsOnlyTheOriginalTV(t *testing.T) {
	const old, next = "127.0.0.8", "127.0.0.10"
	mac := strings.Repeat("02:", 5) + "01"
	for _, tc := range []struct {
		name  string
		known bool
		offAt string // empty when the command must be refused
	}{
		{"swapped names", false, ""},
		{"learned MAC", false, old},
		{"learned address", true, next},
		{"new address without proof", false, ""},
		{"changed kind", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := roomState{}, roomState{}
			rooms(t, device.Kind{Remote: true}, device.Kind{Remote: true}, &a, &b, true)
			cfg, err := config.Settings()
			if err != nil {
				t.Fatal(err)
			}
			_, tvs := config.TVs(cfg)
			from := config.OpenedTV{Name: "living", Kind: tvs["living"].Value("kind"), Host: old}
			if tc.known {
				if err := config.LearnTV(from, old, mac); err != nil {
					t.Fatal(err)
				}
				from.MAC = mac
			}
			code, why := moveAfterEdit(t, func() error {
				switch tc.name {
				case "learned MAC":
					return config.LearnTV(from, old, mac)
				case "learned address":
					return config.LearnTV(from, next, mac)
				case "new address without proof":
					return config.LearnTV(from, next, "")
				case "swapped names":
					tvs["living"], tvs["bed"] = tvs["bed"], tvs["living"]
				case "changed kind":
					tvs["living"].Set("kind", tvs["bed"].Value("kind"))
				}
				var text strings.Builder
				for _, name := range []string{"living", "bed"} {
					tv := tvs[name]
					fmt.Fprintf(&text, "[tv.%s]\nkind = '%s'\nhost = '%s'\n", name, tv.Value("kind"), tv.Value("host"))
				}
				return os.WriteFile(config.ConfigFile(), []byte(text.String()), 0600)
			})
			if tc.offAt != "" {
				if code != 0 || a.offAt != tc.offAt || !slices.Equal(a.log, []string{"off"}) || len(b.log) != 0 {
					t.Fatalf("exit %d, %q, living %v at %q, bed %v", code, why, a.log, a.offAt, b.log)
				}
			} else if code != 1 || !strings.Contains(why, "Moved.") || !strings.Contains(why, "changed") || len(a.log)+len(b.log) != 0 {
				t.Fatalf("exit %d, %q, living %v, bed %v", code, why, a.log, b.log)
			}
		})
	}
}

// The last reply can come after someone has reassigned the first name,
// or after the driver has learned a new address.
func moveAfterEdit(t *testing.T, edit func() error) (int, string) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", ".")
	dir, err := rundir.Dir("cast")
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := l.(*net.UnixListener).SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	cmd := &rimokon{explicitTV: "=living", explicitTVSet: true, stdout: io.Discard, stderr: &errs}
	result := make(chan int, 1)
	go func() { result <- cmd.movePlayback(t.Context(), []string{"=bed", "--off"}) }()
	// Simulate the player acknowledging the handover just after the edit.
	for _, answer := range []string{
		`{"ok":true,"state":{"state":"playing","group":[{"name":"living"}]}}`,
		`{"ok":true,"note":"Moved."}`,
	} {
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		line, err := bufio.NewReader(c).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(line, "handoff") {
			if err := edit(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := fmt.Fprintln(c, answer); err != nil {
			t.Fatal(err)
		}
	}
	return <-result, errs.String()
}

// A second address on the same TV is not somewhere to move a film to.
func TestMoveRejectsTheSameTVWithAnotherMACSpelling(t *testing.T) {
	a, b := roomState{app: "netflix"}, roomState{}
	k := device.Kind{Remote: true, OpensApps: true, SaysApp: true, AppID: lazy.Pattern(`^[a-z.]+$`)}
	rooms(t, k, k, &a, &b, true)
	data, err := os.ReadFile(config.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Replace(string(data), "[tv.bed]", "mac = '"+strings.Repeat("02:", 5)+"01'\n[tv.bed]", 1)
	lines += "mac = '" + strings.Repeat("02-", 5) + "01'\n"
	if err := os.WriteFile(config.ConfigFile(), []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
	if said, err := moveIt(t, "living", "bed", true); err == nil || !strings.Contains(err.Error(), "same TV") || len(a.log)+len(b.log) != 0 {
		t.Fatalf("move: %q, %v; commands %v / %v", said, err, a.log, b.log)
	}
}

// The first TV is left alone unless the second says that it plays the same video, from about there.
func TestMoveYouTubeNeedsProof(t *testing.T) {
	const video = "dQw4w9WgXcQ"
	playing := func(id, state string, at int) device.Playing {
		return device.Playing{App: "YouTube", ID: id, State: state, Position: time.Duration(at) * time.Second}
	}
	is := func(p device.Playing) *device.Playing { return &p }
	here := playing(video, "playing", 90)
	for _, c := range []struct {
		name     string
		from, to roomState
		mute     bool // bed can't say what it plays
		off      bool
		want     string
		log      []string // what living was told
		opened   bool
	}{
		{"moved", roomState{videos: []device.Playing{here}}, roomState{plays: is(here)}, false, false, "The YouTube video goes on at 1:30 on bed. living is paused.", []string{"pause"}, true},
		{"only an ad there", roomState{videos: []device.Playing{here}}, roomState{plays: is(playing(video, "ad", 3))}, false, true, "couldn't confirm that it plays there from 1:30", nil, true},
		{"an anonymous ad there", roomState{videos: []device.Playing{here}}, roomState{plays: is(playing("", "ad", 3))}, false, true, "couldn't confirm that it plays there from 1:30", nil, true},
		{"another ID in an ad there", roomState{videos: []device.Playing{here}}, roomState{plays: is(playing("the-ad", "ad", 3))}, false, true, "couldn't confirm that it plays there from 1:30", nil, true},
		{"after an ad there", roomState{videos: []device.Playing{here}}, roomState{first: []device.Playing{playing("", "ad", 1), playing(video, "ad", 2)}, plays: is(here)}, false, false, "The YouTube video goes on at 1:30 on bed. living is paused.", []string{"pause"}, true},
		{"paused before", roomState{videos: []device.Playing{playing(video, "paused", 90)}}, roomState{plays: is(here)}, false, false, "The YouTube video goes on at 1:30 on bed. living is paused.", nil, true},
		{"from its start there", roomState{videos: []device.Playing{here}}, roomState{plays: is(playing(video, "playing", 2))}, false, true, "couldn't confirm that it plays there from 1:30", nil, true},
		{"another video there", roomState{videos: []device.Playing{here}}, roomState{plays: is(playing("another-one", "playing", 90))}, false, false, "couldn't confirm", nil, true},
		{"it can't say", roomState{videos: []device.Playing{here}}, roomState{}, true, true, "couldn't confirm", nil, true},
		{"it won't", roomState{videos: []device.Playing{here}}, roomState{playErr: errors.New("no account")}, false, false, "bed didn't take the video, and living goes on: no account", nil, true},
		{"bed is in use", roomState{videos: []device.Playing{here}}, roomState{videos: []device.Playing{here}}, false, false, "bed already plays something", nil, false},
		{"nothing plays", roomState{}, roomState{plays: is(here)}, false, false, "no YouTube video plays on living", nil, false},
		{"an ad here", roomState{videos: []device.Playing{playing(video, "ad", 3)}}, roomState{plays: is(here)}, false, false, "an ad plays on living", nil, false},
		{"living goes on to another", roomState{videos: []device.Playing{here, here, playing("another-one", "playing", 0)}}, roomState{plays: is(here)}, false, true, "living was left alone, as it went on to something else", nil, true},
		{"someone seeks on living", roomState{videos: []device.Playing{here, here, playing(video, "playing", 420)}}, roomState{plays: is(here)}, false, true, "living was left alone", nil, true},
		{"someone rewinds on living", roomState{videos: []device.Playing{here, here, playing(video, "playing", 2)}}, roomState{plays: is(here)}, false, false, "living was left alone", nil, true},
		{"a pause here while opening", roomState{videos: []device.Playing{here, here, playing(video, "paused", 91)}}, roomState{plays: is(here)}, false, false, "The YouTube video goes on at 1:30 on bed. living is paused.", nil, true},
		{"an ad comes on living", roomState{videos: []device.Playing{here, here, playing(video, "ad", 2)}}, roomState{plays: is(here)}, false, false, "The YouTube video goes on at 1:30 on bed. living is paused.", []string{"pause"}, true},
		{"it won't pause", roomState{videos: []device.Playing{here}, pause: errors.New("refused")}, roomState{plays: is(here)}, false, false, "But living may go on, as it didn't pause: refused", []string{"pause"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			rooms(t, device.Kind{Remote: true, YouTube: true}, device.Kind{YouTube: true}, &c.from, &c.to, c.mute)
			said, err := moveWithNotice(t, "living", "bed", c.off, c.to.plays != nil && (c.to.plays.State == "ad" || len(c.to.first) != 0))
			if err != nil {
				said = err.Error()
			}
			if !strings.Contains(said, c.want) || (err == nil) != strings.HasPrefix(said, "The YouTube video goes on at 1:30 on bed. living is ") {
				t.Errorf("%q, %v", said, err)
			}
			if !slices.Equal(c.from.log, c.log) {
				t.Errorf("living was told %q, want %q", c.from.log, c.log)
			}
			if want := []string{"youtube https://www.youtube.com/watch?t=90&v=" + video}; c.opened && !slices.Equal(c.to.log, want) || !c.opened && c.to.log != nil {
				t.Errorf("bed was told %q", c.to.log)
			}
		})
	}
}

// What a call on this computer paused is theirs who moves it: the first TV mustn't play on when the call is over (#190).
func TestAMoveIsToldToTheMediaKeys(t *testing.T) {
	video := device.Playing{App: "YouTube", ID: "dQw4w9WgXcQ", State: "paused", Position: 90 * time.Second}
	plays := video
	plays.State = "playing"
	tube := device.Kind{Remote: true, YouTube: true}
	others := device.Kind{Remote: true, OpensApps: true, SaysApp: true, AppID: lazy.Pattern(`^[a-z.]+$`)}
	for name, c := range map[string]struct {
		kind     device.Kind
		from, to roomState
	}{
		"a video in YouTube": {tube, roomState{videos: []device.Playing{video}}, roomState{plays: &plays}},
		"another app":        {others, roomState{app: "netflix"}, roomState{}},
	} {
		t.Run(name, func(t *testing.T) {
			rooms(t, c.kind, c.kind, &c.from, &c.to, false)
			player := listeningPlayer(t)
			if said, err := moveIt(t, "living", "bed", false); err != nil {
				t.Fatal(said, err)
			}
			if told := keysTold(t, player); !slices.Equal(told, []mpris.Pressed{{TV: "living", Default: true}}) {
				t.Errorf("they were told %+v", told)
			}
		})
	}
}

// The clock may have run since the link went out. It can't run faster
// than the elapsed time plus the rounding and start-up allowance.
func TestMoveYouTubeLateClock(t *testing.T) {
	for _, c := range []struct {
		name            string
		since, position int
		want            bool
	}{
		{"no answer twice then a running clock", 18, 108, true},
		{"already a minute ahead", 0, 150, false},
		{"still a minute behind", 18, 30, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			bed := &roomState{videos: []device.Playing{{}, {}, {State: "playing", ID: "requested", Position: time.Duration(c.position) * time.Second}}}
			rooms(t, device.Kind{Remote: true}, device.Kind{YouTube: true}, &roomState{}, bed, false)
			m, err := (&rimokon{stdout: io.Discard, stderr: io.Discard}).movePair("living", "bed")
			if err != nil {
				t.Fatal(err)
			}
			sent := time.Now().Add(-time.Duration(c.since) * time.Second)
			got, err := m.playsYouTube(t.Context(), "requested", 90, sent)
			if err != nil || got != c.want {
				t.Fatalf("sent %v ago: at %d, confirmed %v, %v; want %v", time.Since(sent), c.position, got, err, c.want)
			}
		})
	}
}

// The second TV may have to wake up first, and its YouTube may ask who's watching (#152). Whoever moves the
// video hears that at once, and which TV it is.
func TestMoveYouTubeSaysWhatItWaitsFor(t *testing.T) {
	here := device.Playing{ID: "the-video", State: "playing", Position: 45 * time.Second}
	living := &roomState{videos: []device.Playing{here}}
	bed := &roomState{waits: []string{youtube.Waking, youtube.Waiting}, plays: &here}
	rooms(t, device.Kind{Remote: true, YouTube: true}, device.Kind{YouTube: true}, living, bed, false)
	var out, errs bytes.Buffer
	_, err := (&rimokon{stdout: &out, stderr: &errs}).moveApp(t.Context(), "living", "bed", false)
	if want := "rimokon: bed: " + youtube.Waking + "\nrimokon: bed: " + youtube.Waiting + "\n"; err != nil || out.Len() != 0 || errs.String() != want {
		t.Errorf("%v, stdout %q, stderr %q; want %q there", err, out.String(), errs.String(), want)
	}
}

// An ad can outlast normal startup. It gives no permission to pause the
// first TV. Only the right video at the right time can do that.
func TestMoveYouTubeAdWait(t *testing.T) {
	here := device.Playing{ID: "the-video", State: "playing", Position: 45 * time.Second}
	ad := device.Playing{State: "ad"}
	for _, interrupt := range []bool{false, true} {
		t.Run(fmt.Sprintf("interrupt=%v", interrupt), func(t *testing.T) {
			living := &roomState{videos: []device.Playing{here}}
			bed := &roomState{first: []device.Playing{ad, ad}, plays: &here}
			rooms(t, device.Kind{Remote: true, YouTube: true}, device.Kind{YouTube: true}, living, bed, false)
			moveOpens, moveLook, moveAd = 20*time.Millisecond, 15*time.Millisecond, time.Second
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var lines bytes.Buffer
			b := &rimokon{stdout: io.Discard, stderr: &lines}
			if interrupt {
				b.stderr = onMoveNotice{cancel}
			}
			_, err := b.moveApp(ctx, "living", "bed", true)
			if interrupt {
				if !errors.Is(err, context.Canceled) || len(living.log) != 0 || len(bed.log) != 1 {
					t.Fatalf("cancel during ad: %v, actions %v and %v", err, living.log, bed.log)
				}
			} else if err != nil || !slices.Equal(living.log, []string{"pause", "off"}) || strings.Count(lines.String(), "an ad plays on bed") != 1 {
				t.Fatalf("after two ad reports: %v, actions %v, notice %q", err, living.log, lines.String())
			}
		})
	}
}

type onMoveNotice struct{ cancel context.CancelFunc }

func (w onMoveNotice) Write(p []byte) (int, error) {
	w.cancel()
	return len(p), nil
}

// Nor for an app that the second TV doesn't say is on its screen.
func TestMoveAppNeedsProof(t *testing.T) {
	const pkg = "netflix"
	says := device.Kind{Remote: true, OpensApps: true, SaysApp: true, AppID: lazy.Pattern(`^[a-z.]+$`)}
	quiet := says
	quiet.SaysApp = false
	for _, c := range []struct {
		name     string
		from, to roomState
		bed      device.Kind
		want     string
		log      []string
	}{
		{"moved", roomState{app: pkg}, roomState{app: "launcher"}, says, "Netflix is open on bed. Find the show in its own list of what to continue watching. living is paused.", []string{"pause"}},
		{"the store opens", roomState{app: pkg}, roomState{opens: func(r *roomState, _ string) error { r.app = "com.android.vending"; return nil }}, says, "bed was asked to open Netflix but didn't say that it's on its screen, so living was left as it is", nil},
		{"bed can't say", roomState{app: pkg}, roomState{}, quiet, "didn't say that it's on its screen", nil},
		{"bed refuses", roomState{app: pkg}, roomState{opens: func(*roomState, string) error { return errors.New("not now") }}, says, "bed didn't open Netflix, and living goes on: ", nil},
		{"bed opens no apps", roomState{app: pkg}, roomState{}, device.Kind{}, "Rimokon can't open apps on bed", nil},
		{"it can't pause", roomState{app: pkg, pause: errors.New("refused")}, roomState{}, says, "living may go on, as it didn't pause: refused", []string{"pause"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			rooms(t, says, c.bed, &c.from, &c.to, true)
			said, err := moveIt(t, "living", "bed", false)
			if err != nil {
				said = err.Error()
			}
			if !strings.Contains(said, c.want) || (err == nil) != (c.name == "moved") || !slices.Equal(c.from.log, c.log) {
				t.Errorf("%q, %v; living was told %q", said, err, c.from.log)
			}
		})
	}
}

// What a TV says is on its screen can be anything. It's opened on another TV only as the ID of an app,
// never as a link, and nothing it says reaches the terminal as it is.
func TestMoveDoesntTrustWhatATVSays(t *testing.T) {
	box := func(host, mac string) *atvremote.Sim {
		t.Helper()
		s, err := atvremote.Start(atvremote.Options{Host: host, MAC: mac})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	living, bed, lg, other := box("127.0.0.31", "02:00:00:00:00:31"), box("127.0.0.32", "02:00:00:00:00:32"), lgSim(t), lgSim(t)
	conf := "default = 'living'\n"
	for name, s := range map[string]*atvremote.Sim{"living": living, "bed": bed} {
		conf += fmt.Sprintf("[tv.%s]\nkind = 'androidtv'\nhost = '%s'\napi_port = %d\npair_port = %d\n", name, s.Host(), s.APIPort(), s.PairPort())
	}
	for name, s := range map[string]*lgsim.Sim{"den": lg, "attic": other} {
		conf += fmt.Sprintf("[tv.%s]\nkind = 'lg'\nhost = '%s'\n", name, s.Host())
	}
	sandbox(t, conf)
	for name, s := range map[string]*atvremote.Sim{"living": living, "bed": bed} {
		drv, err := device.Open(device.Config{Name: name, Kind: "androidtv", Host: s.Host(),
			Fields: map[string]string{"api_port": strconv.Itoa(s.APIPort()), "pair_port": strconv.Itoa(s.PairPort())}})
		if err != nil {
			t.Fatal(err)
		}
		in, typed := io.Pipe()
		defer in.Close()
		if _, err := drv.(device.CodePairer).PairWithCode(t.Context(), "", in, codeTyper{s, typed}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"den", "attic"} {
		if code, _, errs, _ := runRimokon(t, "-t", name, "tv", "status"); code != 0 {
			t.Fatalf("pair %s: %s", name, errs)
		}
	}
	moveOpens, moveLook = 100*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { moveOpens, moveLook = 25*time.Second, time.Second })
	appOn := func(app string) {
		raw, _ := json.Marshal(app)
		if err := living.Set(map[string]json.RawMessage{"app": raw}); err != nil {
			t.Fatal(err)
		}
		if err := lg.Set(map[string]any{"app": app}); err != nil {
			t.Fatal(err)
		}
	}
	for _, app := range []string{"https://example.com/x", "market://details?id=com.example.app", "intent:#Intent;component=a/.b;end", "tel:123",
		"com.example.app&url=https://example.com", "com.example.app\x1b]0;x\x07", "com.example.app\nliving is paused.", "\x1b[2J", "../x", "com.example.app/.Main", "--params"} {
		appOn(app)
		for from, to := range map[string]string{"living": "bed", "den": "attic"} {
			said, err := moveIt(t, from, to, false)
			if err == nil || !strings.Contains(err.Error(), "isn't an app's ID") {
				t.Errorf("%q on %s: %q, %v", app, from, said, err)
			}
			if err != nil && strings.IndexFunc(err.Error(), unicode.IsControl) >= 0 {
				t.Errorf("%q on %s is said as it is: %q", app, from, err)
			}
		}
		if got := bed.State().Launches; len(got) > 0 {
			t.Fatalf("%q: bed was told to open %q", app, got)
		}
		if got := other.State().Launches; len(got) > 0 {
			t.Fatalf("%q: attic was told to open %q", app, got)
		}
	}
	// An app that Rimokon doesn't know is opened by its ID
	appOn("com.example.app")
	if said, err := moveIt(t, "living", "bed", false); err != nil || !strings.Contains(said, "is open on bed") {
		t.Errorf("%q, %v", said, err)
	}
	if got := bed.State().Launches; !slices.Equal(got, []string{"market://launch?id=com.example.app"}) {
		t.Errorf("bed was told to open %q", got)
	}
	// What the second TV says that it plays, and why it doesn't open one
	esc := "\x1b[2J\nliving is paused."
	from, to := roomState{app: "netflix"}, roomState{videos: []device.Playing{{App: "Player" + esc, State: "playing"}}}
	says := device.Kind{Remote: true, OpensApps: true, SaysApp: false, AppID: lazy.Pattern(`^[a-z.]+$`)}
	first := says
	first.SaysApp = true
	rooms(t, first, says, &from, &to, false)
	_, playing := moveIt(t, "living", "bed", false)
	to = roomState{opens: func(*roomState, string) error { return errors.New("no" + esc) }}
	_, refused := moveIt(t, "living", "bed", false)
	from.app, from.name = "tvinput.x", "Input"+esc
	_, input := moveIt(t, "living", "bed", false)
	for want, err := range map[string]error{"already plays something": playing, "didn't open": refused, "which can't be moved": input} {
		if err == nil || !strings.Contains(err.Error(), want) || strings.IndexFunc(err.Error(), unicode.IsControl) >= 0 {
			t.Errorf("%s: %q", want, err)
		}
	}
}

// codeTyper types the code that the TV shows, when it's asked for.
type codeTyper struct {
	tv *atvremote.Sim
	w  io.Writer
}

func (c codeTyper) Write(b []byte) (int, error) {
	if string(b) == "code: " {
		code := c.tv.State().Code
		go io.WriteString(c.w, code+"\n")
	}
	return len(b), nil
}
