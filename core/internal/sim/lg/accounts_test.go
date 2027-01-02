//go:build linux || darwin

package lg

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// asksWho has YouTube on the screen, opened on the TV itself and asking who's watching as said.
func asksWho(t *testing.T, s *Sim, question map[string]any) {
	t.Helper()
	setTV(t, s, map[string]any{"app": youTube, "youtube_accounts": question})
}

func pressAll(t *testing.T, s *Sim, keys string) {
	t.Helper()
	setTV(t, s, map[string]any{"remote": strings.Fields(strings.ReplaceAll(keys, "OK", "ENTER"))})
}

// OK chooses what the ring is on, which LEFT and RIGHT move along the row.
func TestAccounts_Keys(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	for _, tc := range []struct {
		what, keys, chosen string
		question           map[string]any
	}{
		{what: "the first", keys: "OK", chosen: "1"},
		{what: "the second", keys: "RIGHT OK", chosen: "2"},
		{what: "back from the second", question: map[string]any{"at": 1}, keys: "LEFT LEFT LEFT OK", chosen: "1"},
		{what: "after the accounts", keys: "RIGHT RIGHT OK", chosen: "add"},
		{what: "the end of the row", keys: strings.Repeat("RIGHT ", 9) + "LEFT OK", chosen: "2"},
		{what: "a key that's lost", question: map[string]any{"loses": 1}, keys: "RIGHT OK", chosen: "1"},
		{what: "one that does nothing", question: map[string]any{"ignores": "LEFT"}, keys: "RIGHT LEFT OK", chosen: "2"},
		{what: "the gear under an account", keys: "RIGHT DOWN RIGHT OK", chosen: "settings"},
		{what: "and up again", keys: "DOWN RIGHT UP RIGHT OK", chosen: "2"},
		{what: "the button for a guest", keys: "RIGHT DOWN DOWN DOWN OK", chosen: "guest"},
		{what: "under the end of the row", keys: "RIGHT RIGHT DOWN OK", chosen: "guest"},
		{what: "and from there", keys: "RIGHT RIGHT DOWN UP OK", chosen: "add"},
		{what: "no button for a guest", question: map[string]any{"no_guest": true}, keys: "RIGHT RIGHT DOWN OK", chosen: "add"},
		{what: "after it was chosen", keys: "RIGHT OK LEFT OK", chosen: "2"},
	} {
		if tc.question == nil {
			tc.question = map[string]any{}
		}
		asksWho(t, s, tc.question)
		pressAll(t, s, tc.keys)
		if got := s.State().Accounts.Chosen; got != tc.chosen {
			t.Errorf("%s: chose %q, want %q", tc.what, got, tc.chosen)
		}
	}
}

// onScreen is the picture that a screenshot has now.
func onScreen(t *testing.T, s *Sim) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(s.Screen()))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func shadeAt(img image.Image, x, y float64) int {
	r, g, b, _ := img.At(int(math.Round(x)), int(math.Round(y))).RGBA()
	return int(r>>8+g>>8+b>>8) / 3
}

// ringsAt are the places that have a ring around them: what's light between 82 and 86 pixels from its middle, and
// dark beyond 88.
func ringsAt(img image.Image) (at []int) {
	for x := 90.0; x <= 870; x++ {
		light := func(r float64) bool {
			return shadeAt(img, x-r, chosenY) > 180 && shadeAt(img, x+r, chosenY) > 180 && shadeAt(img, x, chosenY-r) > 180 && shadeAt(img, x, chosenY+r) > 180
		}
		if light(84) && shadeAt(img, x-90, chosenY) < 90 && shadeAt(img, x+90, chosenY) < 90 && shadeAt(img, x, chosenY-90) < 90 {
			at = append(at, int(x))
		}
	}
	return at
}

// The ring goes along a row that fits on the screen. A longer one moves once the ring would leave it.
func TestAccounts_Picture(t *testing.T) {
	for _, tc := range []struct {
		accounts int
		at       []int // the ring's place on each tile of the row
	}{
		{3, []int{213, 388, 564, 739}}, // as measured
		{1, []int{388, 564}},
		{0, []int{476}},
		{4, []int{125, 301, 476, 651, 827}},
		{6, []int{125, 301, 476, 651, 827, 827, 827}},
	} {
		for n, want := range tc.at {
			img, err := jpeg.Decode(bytes.NewReader(Accounts{Accounts: tc.accounts, At: n}.Picture()))
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds() != image.Rect(0, 0, 960, 540) {
				t.Fatalf("%d accounts: %v", tc.accounts, img.Bounds())
			}
			// The ring is some pixels wide, so a few places beside each other have it around them
			if at := ringsAt(img); !slices.Contains(at, want) || at[len(at)-1]-at[0] > 4 {
				t.Errorf("%d accounts, on tile %d the ring is at %v, want %d", tc.accounts, n+1, at, want)
			}
		}
	}
}

// DOWN takes the ring away, and makes the gear white, or the button for a guest.
func TestAccounts_Under(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	for _, tc := range []struct {
		keys        string
		ring        bool
		gear, guest bool // white
	}{
		{"", true, false, false},
		{"DOWN", false, true, false},
		{"DOWN DOWN", false, false, true},
		{"RIGHT RIGHT RIGHT", true, false, false},
		{"RIGHT RIGHT RIGHT DOWN", false, false, true},
	} {
		asksWho(t, s, map[string]any{"accounts": 3})
		pressAll(t, s, tc.keys)
		img := onScreen(t, s)
		if ring, gear, guest := len(ringsAt(img)) > 0, shadeAt(img, 213+14, gearY) > 220, shadeAt(img, 430, guestY) > 220; ring != tc.ring || gear != tc.gear || guest != tc.guest {
			t.Errorf("after %q: a ring %v, the gear white %v, the guest's button %v", tc.keys, ring, gear, guest)
		}
	}
}

// With the ring on a child's account the sign is YouTube Kids', which comes later than the ring.
func TestAccounts_Kids(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	// signAt is where the red sign begins, 0 without one
	signAt := func() int {
		img := onScreen(t, s)
		for x := 400; x < 560; x++ {
			if r, g, b, _ := img.At(x, 88).RGBA(); r>>8 > 180 && g>>8 < 95 && b>>8 < 95 {
				return x
			}
		}
		return 0
	}
	asksWho(t, s, map[string]any{"accounts": 3, "kids": 2, "fades": 0.1})
	if at := signAt(); at < 430 || at > 434 {
		t.Errorf("YouTube's sign is at %d", at)
	}
	pressAll(t, s, "RIGHT")
	if at, rings := signAt(), ringsAt(onScreen(t, s)); at != 0 || !slices.Contains(rings, 388) {
		t.Errorf("right after the key its sign is at %d, and the ring at %v", at, rings)
	}
	eventually(t, "YouTube Kids' sign", func() bool { at := signAt(); return at >= 445 && at <= 449 })
	setTV(t, s, map[string]any{"youtube_accounts": map[string]any{"accounts": 3, "fades": 1000}})
	if pressAll(t, s, "RIGHT"); signAt() == 0 {
		t.Error("between two accounts of grown-ups the sign went")
	}
}

// The question is on the screen only while YouTube is, and once it's loaded, and a key works only then.
// The app asks again when it's started again.
func TestAccounts_OnlyInYouTube(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	asked := func() bool { return len(ringsAt(onScreen(t, s))) > 0 }
	setTV(t, s, map[string]any{"youtube_accounts": map[string]any{}, "remote": []string{"RIGHT", "ENTER"}})
	if s.State().Accounts.Chosen != "" || asked() {
		t.Error("it asks with Live TV in front")
	}
	dialYouTube(t, s)
	if !asked() {
		t.Error("it doesn't ask in YouTube")
	}
	pressAll(t, s, "OK")
	if s.State().Accounts.Chosen != "1" || asked() {
		t.Errorf("after OK: %+v", s.State().Accounts)
	}
	s.mu.Lock()
	s.stopApp(youTube)
	s.mu.Unlock()
	dialYouTube(t, s)
	if s.State().Accounts.Chosen != "" || !asked() {
		t.Error("started again, it doesn't ask")
	}
	setTV(t, s, map[string]any{"app": homeApp, "youtube_accounts": map[string]any{"loads": 1000}})
	dialYouTube(t, s)
	if pressAll(t, s, "OK"); asked() || s.State().Accounts.Chosen != "" {
		t.Error("it asks before it's loaded")
	}
	setTV(t, s, map[string]any{"youtube_accounts": nil})
	if s.State().Accounts != nil || asked() {
		t.Error("it asks though there's nothing to ask")
	}
}

// One that asks only when it's opened on the TV itself names no screen over DIAL then, however often it's launched
// there. Stopped and started over DIAL it doesn't ask, and plays what it's sent.
func TestAccounts_Opened(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	asked := func() bool { return len(ringsAt(onScreen(t, s))) > 0 }
	asksWho(t, s, map[string]any{"opened": true})
	if !asked() {
		t.Error("opened on the TV, it doesn't ask")
	}
	dialYouTube(t, s)
	if st := s.State(); st.DIAL.Screen != "" || !asked() {
		t.Errorf("launched over DIAL as well, its screen is %q, and it asks: %v", st.DIAL.Screen, asked())
	}
	s.mu.Lock()
	s.stopApp(youTube)
	s.mu.Unlock()
	r, _ := linked(t, s)
	if asked() {
		t.Error("started over DIAL, it asks")
	}
	heard := r.listen(2)
	r.tell("setPlaylist", "jNQXAC9IVRw", "0")
	wantHeard(t, heard, heardPiece{playing, "jNQXAC9IVRw", "1"})
}

// While it asks, a video waits, or plays behind it. By itself the app says only that it's in the list. Asked what
// plays it answers, unless it's told otherwise. Once an account is chosen the video plays, and everybody is told.
func TestAccounts_Plays(t *testing.T) {
	simtest.Alone(t)
	const video = "jNQXAC9IVRw"
	for _, behind := range []bool{false, true} {
		t.Run(map[bool]string{false: "the video waits", true: "it plays behind"}[behind], func(t *testing.T) {
			s := tvOn(t)
			setTV(t, s, map[string]any{"youtube_accounts": map[string]any{"behind": behind}})
			r, _ := linked(t, s)
			heard := r.listen(2)
			wantPlays := func(video, state string) {
				t.Helper()
				r.tell("getNowPlaying", "", "")
				wantHeard(t, heard, heardPiece{"nowPlaying ", video, state})
			}
			wantPlays("", "")
			r.tell("setPlaylist", video, "42")
			wantHeard(t, heard, listed(video))
			if behind {
				wantPlays(video, "1")
			} else {
				wantPlays("", "")
			}
			pressAll(t, s, "RIGHT OK")
			wantHeard(t, heard, heardPiece{playing, video, "1"})
			wantPlays(video, "1")
			if start := s.State().Lounge.Start; start != 42 {
				t.Errorf("it plays from %d", start)
			}
			setTV(t, s, map[string]any{"youtube_plays": map[string]any{"videoId": "dQw4w9WgXcQ", "state": "2"}})
			wantPlays("dQw4w9WgXcQ", "2")
			setTV(t, s, map[string]any{"youtube_plays": false})
			r.tell("getNowPlaying", "", "")
			wantSilence(t, heard)
			setTV(t, s, map[string]any{"youtube_plays": nil})
			wantPlays(video, "1")
		})
	}
}

// An app that comes back to the lounge once an account is chosen has dropped every link, and its video.
func TestAccounts_Relinks(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	setTV(t, s, map[string]any{"youtube_accounts": map[string]any{"relinks": true}})
	r, _ := linked(t, s)
	heard := r.listen(2)
	r.tell("setPlaylist", "jNQXAC9IVRw", "42")
	wantHeard(t, heard, listed("jNQXAC9IVRw"))
	pressAll(t, s, "OK")
	wantOver(t, heard)
	if st := s.State(); st.Lounge.Video != "" || st.DIAL.Screen == "" {
		t.Errorf("the lounge is %+v, its screen %q", st.Lounge, st.DIAL.Screen)
	}
	again, _ := linked(t, s)
	heard = again.listen(2)
	again.tell("setPlaylist", "jNQXAC9IVRw", "42")
	wantHeard(t, heard, heardPiece{playing, "jNQXAC9IVRw", "1"})
}

// "Add account" opens a page to sign in on, and the gear an account's settings, which play nothing.
func TestAccounts_Pages(t *testing.T) {
	simtest.Alone(t)
	for _, keys := range []string{"RIGHT OK", "DOWN OK"} {
		t.Run(keys, func(t *testing.T) {
			s := tvOn(t)
			setTV(t, s, map[string]any{"youtube_accounts": map[string]any{"accounts": 1, "behind": true}})
			r, _ := linked(t, s)
			heard := r.listen(2)
			r.tell("setPlaylist", "jNQXAC9IVRw", "42")
			wantHeard(t, heard, listed("jNQXAC9IVRw"))
			pressAll(t, s, keys)
			wantSilence(t, heard)
		})
	}
}

// Under the TV's screen saver nothing of it is seen, though YouTube is still the app in front. The first key ends that
// and does nothing else.
func TestAccounts_Saver(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	asksWho(t, s, map[string]any{"at": 1, "saver": true})
	look := func() (power, app any, asks bool) {
		s.mu.Lock()
		power, app = s.says(powerState)[1], s.says(foregroundApp)[1]
		s.mu.Unlock()
		return power, app, len(ringsAt(onScreen(t, s))) > 0
	}
	if power, app, asks := look(); power != "Screen Saver" || app != youTube || asks {
		t.Errorf("under it the TV is %v with %v, and it's seen asking: %v", power, app, asks)
	}
	pressAll(t, s, "OK")
	if power, app, asks := look(); power != active || app != youTube || !asks || s.State().Accounts.Chosen != "" {
		t.Errorf("after a key the TV is %v with %v, it's seen asking: %v, and %q is chosen", power, app, asks, s.State().Accounts.Chosen)
	}
	pressAll(t, s, "OK")
	if got := s.State().Accounts.Chosen; got != "2" {
		t.Errorf("the next key chose %q", got)
	}
}

func TestAccounts_SlowKeys(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	asksWho(t, s, map[string]any{"slow": 0.05})
	pressAll(t, s, "RIGHT")
	if at := s.State().Accounts.At; at != 0 {
		t.Errorf("the ring is on %d at once", at)
	}
	eventually(t, "the key moves the ring", func() bool { return s.State().Accounts.At == 1 })
}

func TestAccounts_SetRefuses(t *testing.T) {
	simtest.Alone(t)
	s := tvOn(t)
	for _, v := range []any{"two", map[string]any{"account": 2}, map[string]any{"accounts": 10}, map[string]any{"at": 3},
		map[string]any{"kids": 3}, map[string]any{"slow": -1}, map[string]any{"chosen": "1"}} {
		if err := s.Set(map[string]any{"volume": 40, "youtube_accounts": v}); err == nil || !strings.HasPrefix(err.Error(), "youtube_accounts is ") {
			t.Errorf("%v: %v", v, err)
		}
	}
	for _, v := range []any{"nothing", true, map[string]any{}, map[string]any{"state": 1}} {
		if err := s.Set(map[string]any{"youtube_plays": v}); err == nil {
			t.Errorf("youtube_plays took %v", v)
		}
	}
	if st := s.State(); st.Volume == 40 || st.Accounts != nil {
		t.Errorf("a refused setting changed the TV: %+v", st)
	}
}
