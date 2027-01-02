package lg

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wstest"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
	lgsim "github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// Choosing an account on the simulated LG, whose question is drawn after a real one's, and whose app says over the
// lounge what a real one's said (#152).

type object = map[string]any

func setSim(t *testing.T, tv *lgsim.Sim, changes object) {
	t.Helper()
	if err := tv.Set(changes); err != nil {
		t.Fatal(err)
	}
}

// askingTV is a paired LG with a YouTube that DIAL started, which asks who's watching as said, as after a video, and
// its driver, whose settings name an account. Waits for YouTube are a tenth.
func askingTV(t *testing.T, account string, question object) (*lgsim.Sim, *Driver) {
	t.Helper()
	return askingBehind(t, nil, account, question)
}

// askingBehind is askingTV with the gate as its network.
func askingBehind(t *testing.T, gate *simkit.Gate, account string, question object) (*lgsim.Sim, *Driver) {
	t.Helper()
	tv, err := lgsim.Start(lgsim.Options{PromptTime: time.Millisecond, Gate: gate})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	t.Setenv("RIMOKON_TEST_LOUNGE_URL", lgsim.LoungeURL(tv.Host()))
	t.Setenv("RIMOKON_TEST_YOUTUBE_PACE", "0.1")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // a key is kept for a TV that's set up
	if err := config.WritePrivate(config.ConfigFile(), []byte("[tv.den]\nkind = 'lg'\nhost = '"+tv.Host()+"'\nmac = '"+lgsim.DefaultMAC+"'\n")); err != nil {
		t.Fatal(err)
	}
	oldSettle := ytSettle
	ytSettle = 0
	t.Cleanup(func() { ytSettle = oldSettle })
	screenOf(t, tv)
	setSim(t, tv, object{"youtube_accounts": question})
	d := New(device.Config{Name: "den", Kind: "lg", Host: tv.Host(),
		Fields: map[string]string{"mac": lgsim.DefaultMAC, "youtube_account": account}}).(*Driver)
	openedOn(t, d)
	return tv, d
}

// screenOf starts YouTube over DIAL, as another program would have, and is its screen.
func screenOf(t *testing.T, tv *lgsim.Sim) string {
	t.Helper()
	screen, err := youtubeScreen(t.Context(), tv.Host(), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	launchedMu.Lock()
	clear(launched)
	launchedMu.Unlock()
	return screen
}

func openedOn(t *testing.T, d *Driver) *session {
	t.Helper()
	s, err := d.Connect(t.Context(), device.PairIfNeeded)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s.(*session)
}

func linkTo(t *testing.T, tv *lgsim.Sim) *youtube.Link {
	t.Helper()
	q, opening, err := youtube.Bind(t.Context(), tv.State().DIAL.Screen, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return youtube.NewLink(q, opening)
}

// chooses has the account chosen. before is called ahead of each key, between the two looks at the screen, and told
// how many keys there were; true is something else that was asked for.
func chooses(t *testing.T, tv *lgsim.Sim, d *Driver, before func(keys int) (passed bool)) error {
	t.Helper()
	a := chooser{tv: openedOn(t, d), link: linkTo(t, tv), account: d.conf.account, passed: func() bool {
		return before != nil && before(len(tv.State().Keys))
	}}
	return a.choose(t.Context(), false)
}

// tvSays is the TV's own word of what the app on its screen plays, from webOS 7 on: an app in this state, or none.
func tvSays(state string) object {
	apps := []object{}
	if state != "" {
		apps = append(apps, object{"appId": youtubeApp, "playState": state, "type": "media", "mediaId": "_1", "windowId": "_Window_Id_1"})
	}
	return object{"answers": object{whatPlays: object{"foregroundAppInfo": apps}}}
}

func wantKeys(t *testing.T, tv *lgsim.Sim, want string) {
	t.Helper()
	if got := strings.Join(tv.State().Keys, " "); got != want {
		t.Errorf("pressed %q, want %q", got, want)
	}
}

func untilAKey(t *testing.T, tv *lgsim.Sim) {
	for len(tv.State().Keys) == 0 && t.Context().Err() == nil {
		time.Sleep(time.Millisecond)
	}
}

// told is how often the app was sent a command.
func told(tv *lgsim.Sim, command string) (times int) {
	for _, sent := range tv.State().Lounge.Sent {
		if sent.Command == command {
			times++
		}
	}
	return times
}

func TestAccountIsChosen(t *testing.T) {
	for what, tc := range map[string]struct {
		question     object
		account      string
		keys, chosen string
	}{
		"the only one":                         {object{"accounts": 1}, "1", "ENTER", "1"},
		"the last, over a child's":             {object{"accounts": 3, "kids": 2, "fades": 0.1}, "3", "RIGHT RIGHT ENTER", "3"},
		"a child's, from the end":              {object{"accounts": 3, "kids": 2, "at": 3, "fades": 0.1}, "2", "LEFT LEFT LEFT RIGHT ENTER", "2"},
		"the first, from the middle":           {object{"accounts": 2, "at": 1}, "1", "LEFT ENTER", "1"},
		"all with one picture":                 {object{"accounts": 3, "alike": true}, "2", "RIGHT ENTER", "2"},
		"a row that's as long as the screen":   {object{"accounts": 4}, "2", "LEFT LEFT RIGHT ENTER", "2"},
		"a longer one, and back to its end":    {object{"accounts": 6, "at": 5}, "6", "LEFT LEFT LEFT LEFT LEFT LEFT LEFT RIGHT RIGHT RIGHT RIGHT RIGHT ENTER", "6"},
		"a key that does nothing":              {object{"accounts": 3, "loses": 1}, "2", "RIGHT RIGHT ENTER", "2"},
		"a key that does nothing, on the left": {object{"accounts": 3, "at": 1, "loses": 1}, "1", "LEFT LEFT ENTER", "1"},
		"a slow TV":                            {object{"accounts": 3, "slow": 0.2}, "3", "RIGHT RIGHT ENTER", "3"},
		"a guest":                              {object{"accounts": 3}, "guest", "DOWN DOWN ENTER", "guest"},
		"a guest, from a child's":              {object{"accounts": 3, "kids": 2, "at": 1, "fades": 0.1}, "guest", "DOWN DOWN ENTER", "guest"},
		"a guest, from the end of the row":     {object{"accounts": 3, "at": 3}, "guest", "DOWN ENTER", "guest"},
		"a guest, with no account":             {object{"accounts": 0}, "guest", "DOWN ENTER", "guest"},
		"a guest, and a key that does nothing": {object{"accounts": 3, "loses": 1}, "guest", "DOWN DOWN DOWN ENTER", "guest"},
	} {
		t.Run(what, func(t *testing.T) {
			tv, d := askingTV(t, tc.account, tc.question)
			// YouTube is asked what plays ahead of each key, and there was no other command to it
			if err := chooses(t, tv, d, func(keys int) bool {
				if asked := told(tv, "getNowPlaying"); asked < keys {
					t.Errorf("it was asked %d times what plays, and %d keys were pressed", asked, keys)
				}
				return false
			}); err != nil {
				t.Error(err)
			}
			st := tv.State()
			if st.Accounts.Chosen != tc.chosen || told(tv, "getNowPlaying") < len(st.Keys) || told(tv, "getNowPlaying") != len(st.Lounge.Sent) {
				t.Errorf("chose %q, want %q, and the app was sent %+v", st.Accounts.Chosen, tc.chosen, st.Lounge.Sent)
			}
			wantKeys(t, tv, tc.keys)
		})
	}
}

// A TV with webOS 7 or later says it too, and older ones refuse, as the simulated one does elsewhere here. What's
// over, or paused, doesn't play.
func TestAccountOnANewerTV(t *testing.T) {
	for _, state := range []string{"", "paused", "unloaded"} {
		t.Run(state, func(t *testing.T) {
			tv, d := askingTV(t, "2", object{"accounts": 3})
			setSim(t, tv, tvSays(state))
			if err := chooses(t, tv, d, nil); err != nil {
				t.Error(err)
			}
			wantKeys(t, tv, "RIGHT ENTER")
		})
	}
}

// What nobody needs to press a key to find out: none is pressed.
func TestAccountIsLeftToThem(t *testing.T) {
	const (
		front = "ssap://com.webos.applicationManager/getForegroundAppInfo"
		keys  = "ssap://com.webos.service.networkinput/getPointerInputSocket"
	)
	light := []int{180, 180, 180}
	for what, tc := range map[string]struct {
		changes object
		want    error
		shots   int // -1: any number, as in the dark it looks again
	}{
		"a video plays":              {object{"youtube_plays": object{"videoId": askedVideo, "state": "1"}}, errAccountPlays, 1},
		"one that's paused":          {object{"youtube_plays": object{"videoId": askedVideo, "state": "2"}}, errAccountPlays, 1},
		"an ad":                      {object{"youtube_plays": object{"state": "1081"}}, errAccountPlays, 1},
		"no answer to what plays":    {object{"youtube_plays": false}, errAccountSilent, 1},
		"the TV says that it plays":  {tvSays("playing"), errAccountPlays, 1},
		"and that it's about to":     {tvSays("loaded"), errAccountPlays, 1},
		"and in a word not known":    {tvSays("streaming"), errAccountPlays, 1},
		"or doesn't answer":          {object{"unanswered": []string{whatPlays}}, errAccountSilent, 1},
		"or answers in another way":  {object{"answers": object{whatPlays: object{"foregroundAppInfo": object{"playState": "playing"}}}}, errAccountSilent, 1},
		"or says nothing of it":      {object{"answers": object{whatPlays: object{}}}, errAccountSilent, 1},
		"no screenshot":              {object{"errors": object{"ssap://tv/executeOneShot": "401 insufficient permissions"}}, errAccountUnseen, -1},
		"no button for a guest":      {object{"youtube_accounts": object{"accounts": 3, "no_guest": true}}, errNotAsked, -1},
		"a page of YouTube's":        {object{"youtube_accounts": nil, "screenshot": light}, errNotAsked, 1},
		"a dark screen":              {object{"youtube_accounts": nil, "screenshot": []int{9, 9, 9}}, errNotAsked, -1},
		"the TV's screen saver":      {object{"youtube_accounts": object{"accounts": 3, "saver": true}}, errAccountSaver, 1},
		"another app":                {object{"app": "netflix"}, errNotAsked, 0},
		"no word of what's in front": {object{"errors": object{front: "500 Application error"}}, errAccountOdd, 0},
		"no keys":                    {object{"errors": object{keys: "401 insufficient permissions"}}, errAccountKeys, 1},
	} {
		t.Run(what, func(t *testing.T) {
			tv, d := askingTV(t, "2", object{"accounts": 3})
			old := whatPlaysWait
			whatPlaysWait = time.Second
			defer func() { whatPlaysWait = old }()
			setSim(t, tv, tc.changes)
			if err := chooses(t, tv, d, nil); err != tc.want {
				t.Errorf("got %v, want %v", err, tc.want)
			}
			wantKeys(t, tv, "")
			if got := tv.State().Shots; tc.shots >= 0 && got != tc.shots {
				t.Errorf("took %d screenshots, want %d", got, tc.shots)
			}
		})
	}
}

// What shows only once a key was pressed: no more are, and never OK.
func TestAccountNotFound(t *testing.T) {
	const has = "YouTube on the TV has "
	for what, tc := range map[string]struct {
		question  object
		want, key string
	}{
		"fewer accounts":       {object{"accounts": 2}, has + "only 2 accounts, and youtube_account is 4", "RIGHT RIGHT"},
		"one":                  {object{"accounts": 1}, has + "only one account, and youtube_account is 4", "RIGHT"},
		"none":                 {object{"accounts": 0}, has + "no account, and youtube_account is 4", ""},
		"from the end":         {object{"accounts": 3, "at": 3}, has + "only 3 accounts, and youtube_account is 4", "LEFT LEFT LEFT RIGHT RIGHT RIGHT"},
		"keys that do nothing": {object{"accounts": 3, "at": 1, "loses": 9}, string(errAccountOdd), "LEFT LEFT"},
	} {
		t.Run(what, func(t *testing.T) {
			tv, d := askingTV(t, "4", tc.question)
			if err := chooses(t, tv, d, nil); err == nil || err.Error() != tc.want {
				t.Errorf("got %v, want %q", err, tc.want)
			}
			wantKeys(t, tv, tc.key)
		})
	}
}

// What changes on the way, after the first key was pressed: no more are, unless it's only the ring that somebody moved
// back. A guest's OK is pressed on that button alone, never on an account's gear.
func TestAccountStopsOnTheWay(t *testing.T) {
	const shot = "ssap://tv/executeOneShot"
	plays := object{"youtube_plays": object{"videoId": askedVideo, "state": "1"}}
	gone := errors.New("the TV has gone, in any words")
	for what, tc := range map[string]struct {
		account string
		changes object
		passed  bool
		want    error
		keys    string
	}{
		"a video starts behind it":        {"3", plays, false, errAccountPlays, "RIGHT"},
		"a sound that YouTube denies":     {"3", tvSays("playing"), false, errAccountPlays, "RIGHT"}, // (#149)
		"YouTube says nothing any more":   {"3", object{"youtube_plays": false}, false, errAccountSilent, "RIGHT"},
		"YouTube leaves the lounge":       {"3", object{"youtube_online": false}, false, gone, "RIGHT"},
		"somebody goes to another app":    {"3", object{"app": "netflix"}, false, errNotAsked, "RIGHT"},
		"something else was asked for":    {"3", nil, true, errNotAsked, "RIGHT"},
		"the TV goes off":                 {"3", object{"power": "off"}, false, gone, "RIGHT"},
		"no more screenshots":             {"3", object{"errors": object{shot: "500 Application error"}}, false, errAccountUnseen, "RIGHT"},
		"somebody presses a key as well":  {"3", object{"remote": []string{"RIGHT"}}, false, errAccountOdd, "RIGHT"},
		"somebody goes back to the first": {"3", object{"remote": []string{"LEFT"}}, false, nil, "RIGHT RIGHT RIGHT ENTER"},
		"somebody chooses an account":     {"3", object{"remote": []string{"ENTER"}}, false, errNotAsked, "RIGHT"},
		"other accounts":                  {"3", object{"youtube_accounts": object{"accounts": 2, "at": 1}}, false, errAccountOdd, "RIGHT"},

		"a guest, and a video starts":              {"guest", plays, false, errAccountPlays, "DOWN"},
		"a guest, and the TV goes off":             {"guest", object{"power": "off"}, false, gone, "DOWN"},
		"a guest, and keys do nothing any more":    {"guest", object{"youtube_accounts": object{"accounts": 3, "loses": 9}}, false, errAccountOdd, "DOWN DOWN"},
		"a guest, and somebody goes to another":    {"guest", object{"remote": []string{"UP", "RIGHT"}}, false, errNotAsked, "DOWN"},
		"a guest, and somebody goes up again":      {"guest", object{"remote": []string{"UP"}}, false, nil, "DOWN DOWN DOWN ENTER"},
		"a guest, and somebody chooses an account": {"guest", object{"remote": []string{"UP", "ENTER"}}, false, errNotAsked, "DOWN"},
		"a guest, and somebody opens the settings": {"guest", object{"remote": []string{"ENTER"}}, false, errNotAsked, "DOWN"},
	} {
		t.Run(what, func(t *testing.T) {
			tv, d := askingTV(t, tc.account, object{"accounts": 3})
			changed := false
			err := chooses(t, tv, d, func(keys int) bool {
				if keys != 1 || changed {
					return false
				}
				if changed = true; tc.changes != nil {
					setSim(t, tv, tc.changes)
				}
				return tc.passed
			})
			var left accountError
			if tc.want == gone {
				if err == nil || errors.As(err, &left) || err == errNotAsked {
					t.Errorf("got %v", err)
				}
			} else if chosen := tv.State().Accounts.Chosen; err != tc.want || err == nil && chosen != tc.account {
				t.Errorf("got %v, want %v, and %q is chosen", err, tc.want, chosen)
			}
			wantKeys(t, tv, tc.keys)
		})
	}
}

// A key that's only late isn't lost: pressed once more it goes two accounts on, and OK would choose the wrong one. On a
// computer that's slow itself the looks take so long that they see the first key's work in time, and the right account is
// chosen, or that they see it just as they're about to end, and no other key is pressed. Then the TV is slower still.
func TestAccountOnATVThatIsLate(t *testing.T) {
	for what, tc := range map[string]struct {
		question      object
		account, keys string
	}{
		"the second":             {object{"accounts": 3}, "2", "RIGHT RIGHT"},
		"from the middle":        {object{"accounts": 4, "at": 1}, "3", ""},
		"the last, from the end": {object{"accounts": 3, "at": 2}, "3", ""},
	} {
		t.Run(what, func(t *testing.T) {
			for slow := 0.6; slow < 20; slow *= 2 {
				tc.question["slow"] = slow
				tv, d := askingTV(t, tc.account, tc.question)
				err := chooses(t, tv, d, nil)
				time.Sleep(time.Duration((slow + 0.4) * float64(time.Second))) // what was pressed last has come
				st := tv.State()
				if st.Accounts.Chosen == tc.account || err == errAccountOdd && len(st.Keys) < len(strings.Fields(tc.keys)) {
					continue
				}
				if err != errAccountOdd || st.Accounts.Chosen != "" || slices.Contains(st.Keys, "ENTER") {
					t.Errorf("got %v, chose %q with %q", err, st.Accounts.Chosen, st.Keys)
				} else if tc.keys != "" {
					wantKeys(t, tv, tc.keys)
				}
				return
			}
			t.Error("no TV was slow enough for this computer")
		})
	}
}

// Between the last look at the question and a key somebody may choose an account, and the key would land in what they
// watch. So nothing that takes its time comes between the two.
func TestAccountTheyChooseMeanwhile(t *testing.T) {
	they := object{"remote": []string{"ENTER"}, "youtube_plays": object{"videoId": otherAsked, "state": "1"}}
	t.Run("while the keys' connection opens", func(t *testing.T) {
		tv, d := askingTV(t, "2", object{"accounts": 3})
		chosen := make(chan struct{})
		err := chooses(t, tv, d, func(int) bool {
			if tv.State().StallHandshakes == 0 && tv.State().Stalled == 0 { // a real one ignores a connection now and then
				setSim(t, tv, object{"stall_handshakes": 1})
				go func() {
					defer close(chosen)
					for tv.State().Stalled == 0 && t.Context().Err() == nil {
						time.Sleep(time.Millisecond)
					}
					tv.Set(they)
				}()
			}
			return false
		})
		if <-chosen; err != errAccountPlays || tv.State().Accounts.Chosen != "1" {
			t.Errorf("got %v, and %q is chosen", err, tv.State().Accounts.Chosen)
		}
		wantKeys(t, tv, "")
	})
	t.Run("while a screenshot comes", func(t *testing.T) {
		tv, d := askingTV(t, "2", object{"accounts": 3})
		old := lookFresh
		lookFresh = 500 * time.Millisecond
		defer func() { lookFresh = old }()
		shots := 0
		shotsBy(t, tv, func(w http.ResponseWriter, _ *http.Request) {
			shot := tv.Screen()
			if shots++; shots == 2 { // the last look at the question
				tv.Set(they)
				time.Sleep(lookFresh)
			}
			w.Write(shot)
		})
		if err := chooses(t, tv, d, nil); err != errAccountSlow || shots != 2 {
			t.Errorf("got %v after %d screenshots", err, shots)
		}
		wantKeys(t, tv, "")
	})
}

// A busy TV takes its time for a screenshot. Then it's from long before, maybe from while the sign changed, and says
// nothing about how the question is once it stands still.
func TestAccountByScreenshotsThatTakeLong(t *testing.T) {
	tv, d := askingTV(t, "2", object{"accounts": 3, "kids": 2, "at": 3, "fades": 0.1})
	keys := 0
	shotsBy(t, tv, func(w http.ResponseWriter, _ *http.Request) {
		shot := tv.Screen()
		if now := len(tv.State().Keys); now != keys { // the first after each key
			keys = now
			time.Sleep(youtube.Paced(keyShows))
		}
		w.Write(shot)
	})
	if err := chooses(t, tv, d, nil); err != nil || tv.State().Accounts.Chosen != "2" {
		t.Errorf("got %v, and %q is chosen", err, tv.State().Accounts.Chosen)
	}
	wantKeys(t, tv, "LEFT LEFT LEFT RIGHT ENTER")
}

// shotsBy has the TV's screenshots fetched here instead: some take their time.
func shotsBy(t *testing.T, tv *lgsim.Sim, serve http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(serve)
	t.Cleanup(srv.Close)
	setSim(t, tv, object{"answers": object{"ssap://tv/executeOneShot": object{"imageUri": srv.URL + "/capture.jpg"}}})
}

// OK is pressed once. A question that stays is left to the people there, and a TV that goes off after it isn't
// asked again. OK may also only be late, so nobody says then that no account was chosen.
func TestAccountOneOK(t *testing.T) {
	for account, keys := range map[string]string{"1": "ENTER", "guest": "DOWN DOWN ENTER"} {
		t.Run("does nothing for "+account, func(t *testing.T) {
			tv, d := askingTV(t, account, object{"accounts": 3, "ignores": "ENTER"})
			if err := chooses(t, tv, d, nil); err != errAccountStill {
				t.Errorf("got %v", err)
			}
			wantKeys(t, tv, keys)
		})
	}
	t.Run("is late", func(t *testing.T) {
		tv, d := askingTV(t, "1", object{"accounts": 3, "slow": 15})
		if err := chooses(t, tv, d, nil); err != errAccountStill || strings.Contains(err.Error(), "no account") {
			t.Errorf("got %v", err)
		}
		wantKeys(t, tv, "ENTER")
	})
	t.Run("the TV goes off", func(t *testing.T) {
		tv, d := askingTV(t, "1", object{"accounts": 3, "ignores": "ENTER"})
		go func() {
			untilAKey(t, tv)
			tv.Set(object{"power": "off"})
		}()
		if err := chooses(t, tv, d, nil); err != nil {
			t.Error(err)
		}
		wantKeys(t, tv, "ENTER")
	})
}

// played is a whole rimokon youtube, and what it said on the way. These keys are pressed on the TV's own remote once
// it says that it waits, and the question is there.
func played(t *testing.T, tv *lgsim.Sim, d *Driver, keys ...string) (said []string, err error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	err = d.PlayYouTube(ctx, askedVideo, func(line string) {
		said = append(said, line)
		if !strings.HasSuffix(line, youtube.Waiting) || keys == nil {
			return
		}
		for asks := false; !asks && ctx.Err() == nil; time.Sleep(10 * time.Millisecond) {
			_, asks = readQuestion(decoded(t, tv.Screen()))
		}
		setSim(t, tv, object{"remote": keys})
	})
	return said, err
}

// The account is chosen before the app is told the video, and that once.
func TestAccountThenTheVideo(t *testing.T) {
	const chose = "chose account 3 in YouTube on the TV"
	for what, tc := range map[string]struct {
		question object
		before   func(*testing.T, *lgsim.Sim)
		said     []string
		links    int
	}{
		"asked before the video":             {object{"kids": 2}, nil, []string{chose}, 1},
		"started for the video, and asks":    {object{"loads": 0.2}, closed, []string{chose}, 1},
		"the app comes back to the lounge":   {object{"relinks": true}, nil, []string{chose}, 2},
		"opened on the TV, without a screen": {object{"opened": true}, openedThere, nil, 1},
	} {
		t.Run(what, func(t *testing.T) {
			tc.question["accounts"] = 3
			tv, d := askingTV(t, "3", tc.question)
			if tc.before != nil {
				tc.before(t, tv)
			}
			said, err := played(t, tv, d)
			if err != nil || !slices.Equal(said, tc.said) {
				t.Errorf("got %v, said %q, want %q", err, said, tc.said)
			}
			chosen := ""
			if tc.said != nil {
				chosen = "3"
			}
			if st := tv.State(); st.Accounts.Chosen != chosen || st.Lounge.Video != askedVideo || told(tv, "setPlaylist") != 1 || st.Lounge.Links != tc.links {
				t.Errorf("chose %q, the lounge is %+v", st.Accounts.Chosen, st.Lounge)
			}
		})
	}
}

// closed stops YouTube. Started again, it has a dark screen first.
func closed(t *testing.T, tv *lgsim.Sim) {
	t.Helper()
	if err := dialStop(t.Context(), tv.Host(), "YouTube", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	setSim(t, tv, object{"screenshot": []int{9, 9, 9}})
}

// openedThere is YouTube opened on the TV itself: it names no screen over DIAL.
func openedThere(t *testing.T, tv *lgsim.Sim) {
	t.Helper()
	closed(t, tv)
	setSim(t, tv, object{"app": youtubeApp})
}

// With no account chosen for them the people there choose one, and the video plays then. Why is said with the hint.
func TestAccountTheyChoose(t *testing.T) {
	plays := object{"youtube_plays": object{"videoId": otherAsked, "state": "1"}}
	for what, tc := range map[string]struct {
		account  string
		question object
		changes  object
		why      string // ahead of the hint
		keys     string
	}{
		"a video behind the question": {"2", object{}, plays, string(errAccountPlays) + "; ", ""},
		"no answer to what plays":     {"guest", object{}, object{"youtube_plays": false}, string(errAccountSilent) + "; ", ""},
		"fewer accounts":              {"4", object{"at": 3}, nil, "YouTube on the TV has only 3 accounts, and youtube_account is 4; ", "LEFT LEFT LEFT RIGHT RIGHT RIGHT"},
		"it asks once it has a video": {"2", object{"loads": 2}, nil, "", ""},
		"no account for it":           {"", object{}, nil, "", ""},
	} {
		t.Run(what, func(t *testing.T) {
			tc.question["accounts"] = 3
			tv, d := askingTV(t, tc.account, tc.question)
			if tc.changes != nil {
				setSim(t, tv, tc.changes)
			}
			if tc.question["loads"] != nil { // started for the video
				closed(t, tv)
			}
			said, err := played(t, tv, d, "LEFT", "LEFT", "LEFT", "ENTER")
			if want := []string{tc.why + youtube.Waiting}; err != nil || !slices.Equal(said, want) {
				t.Errorf("got %v, said %q, want %q", err, said, want)
			}
			if st := tv.State(); st.Accounts.Chosen != "1" || st.Lounge.Video != askedVideo {
				t.Errorf("they chose %q, and the lounge is %+v", st.Accounts.Chosen, st.Lounge)
			}
			wantKeys(t, tv, tc.keys)
		})
	}
}

func TestAccountNeedsPairing(t *testing.T) {
	tv, d := askingTV(t, "1", object{"accounts": 3})
	prompts := tv.State().Prompts
	key, err := d.conf.keyFile()
	if err == nil {
		err = os.Remove(key)
	}
	if err != nil {
		t.Fatal(err)
	}
	w := youtubeWait{d: d, host: tv.Host(), say: func(line string) { t.Errorf("said %q before the video waits", line) }}
	if w.chooseAccount(t.Context(), linkTo(t, tv), false); w.theirs != errAccountUnpaired {
		t.Errorf("says %q", w.theirs)
	}
	if st := tv.State(); st.Prompts != prompts || len(st.Keys) != 0 {
		t.Errorf("it asked %d times whether this computer may, and pressed %q", st.Prompts-prompts, st.Keys)
	}
}

// Chosen once, it isn't chosen a second time: asked again, somebody went back.
func TestAccountOnlyOnce(t *testing.T) {
	tv, d := askingTV(t, "2", object{"accounts": 3})
	w := youtubeWait{d: d, host: tv.Host(), say: func(string) {}}
	w.chooseAccount(t.Context(), linkTo(t, tv), false)
	if chosen := tv.State().Accounts.Chosen; chosen != "2" {
		t.Fatalf("it chose %q", chosen)
	}
	setSim(t, tv, object{"youtube_accounts": object{"accounts": 3}})
	w.chooseAccount(t.Context(), linkTo(t, tv), false)
	if chosen := tv.State().Accounts.Chosen; chosen != "" || w.theirs != "" {
		t.Errorf("it chose %q as well, and says %q", chosen, w.theirs)
	}
	wantKeys(t, tv, "RIGHT ENTER")
}

const otherAsked = "jNQXAC9IVRw"

// Two videos at once: the last one plays, and the account was chosen once.
func TestAccountTwoVideos(t *testing.T) {
	tv, d := askingTV(t, "3", object{"accounts": 3, "slow": 0.05})
	first := make(chan error, 1)
	go func() { first <- d.PlayYouTube(t.Context(), otherAsked, func(string) {}) }()
	untilAKey(t, tv)
	if _, err := played(t, tv, d); err != nil {
		t.Errorf("the second: %v", err)
	}
	if err := <-first; err != errYTAnother && err != nil {
		t.Errorf("the first: %v", err)
	}
	st := tv.State()
	if oks := len(st.Keys) - len(slices.DeleteFunc(slices.Clone(st.Keys), func(k string) bool { return k == "ENTER" })); st.Accounts.Chosen != "3" ||
		st.Lounge.Video != askedVideo || oks != 1 {
		t.Errorf("chose %q with %q, and plays %q", st.Accounts.Chosen, st.Keys, st.Lounge.Video)
	}
}

// RIMOKON_LG_HOST at another TV: the account is one of the configured TV's.
func TestAccountOfAnotherTV(t *testing.T) {
	tv, d := askingTV(t, "2", object{"accounts": 3})
	d.conf.host = "192.0.2.7"
	t.Setenv("RIMOKON_LG_HOST", tv.Host())
	w := youtubeWait{d: d, host: tv.Host(), say: func(line string) { t.Errorf("said %q", line) }}
	if w.chooseAccount(t.Context(), linkTo(t, tv), false); w.theirs != "" {
		t.Errorf("it says %q", w.theirs)
	}
	if st := tv.State(); st.Shots != 0 || len(st.Keys) != 0 {
		t.Errorf("%d screenshots, and %q", st.Shots, st.Keys)
	}
}

// Another command that's at it goes first. One that never ends doesn't hold this one for good.
func TestAccountWaitsForAnother(t *testing.T) {
	tv, d := askingTV(t, "2", object{"accounts": 3})
	old := askMost
	askMost = 2 * time.Second // a tenth of it
	defer func() { askMost = old }()
	w := youtubeWait{d: d, host: tv.Host(), say: func(line string) { t.Errorf("said %q", line) }}
	unlock, err := config.LockState(t.Context(), accountLock(tv.Host()))
	if err != nil {
		t.Fatal(err)
	}
	if w.chooseAccount(t.Context(), linkTo(t, tv), false); w.theirs != "" {
		t.Errorf("it says %q", w.theirs)
	}
	unlock()
	wantKeys(t, tv, "")
}

// A TV that's too slow for it is left to the people there, as long as there's time for them.
func TestAccountTakesTooLong(t *testing.T) {
	tv, d := askingTV(t, "6", object{"accounts": 6}) // at least nine keys, and a look takes 30 ms and more
	old := askMost
	defer func() { askMost = old }()
	var said []string
	// A tenth of it. That may be too short to find the question on a slow computer: then nothing is said yet, and nothing
	// pressed. The keys take many times as long as that
	for askMost = 2 * time.Second; len(said) == 0 && askMost < 10*time.Minute; askMost *= 2 {
		w := youtubeWait{d: d, host: tv.Host(), say: func(line string) { said = append(said, line) }}
		w.chooseAccount(t.Context(), linkTo(t, tv), false)
	}
	if want := []string{string(errAccountSlow) + "; " + youtube.Waiting}; !slices.Equal(said, want) || tv.State().Accounts.Chosen != "" {
		t.Errorf("said %q, want %q, and chose %q", said, want, tv.State().Accounts.Chosen)
	}
}

// A TV whose connection for it hangs, or whose screenshots do, while YouTube on it works: the video doesn't wait for
// that for long.
func TestAccountOnATVThatHangs(t *testing.T) {
	opens, look := askOpens, lookMost
	askOpens, lookMost = 500*time.Millisecond, 500*time.Millisecond
	defer func() { askOpens, lookMost = opens, look }()
	for what, hangs := range map[string]func(*testing.T, *lgsim.Sim, *Driver){
		"its connection": func(t *testing.T, tv *lgsim.Sim, d *Driver) {
			l, err := net.Listen("tcp", net.JoinHostPort(tv.Host(), "0"))
			if err != nil {
				t.Fatal(err)
			}
			_, silent := wstest.Handler(t, nil, nil) // it takes the connection, and answers nothing on it
			srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: silent}}
			srv.StartTLS()
			t.Cleanup(srv.Close)
			_, d.port, _ = net.SplitHostPort(l.Addr().String())
		},
		"a screenshot": func(t *testing.T, tv *lgsim.Sim, _ *Driver) {
			setSim(t, tv, object{"unanswered": []string{"ssap://tv/executeOneShot"}})
		},
	} {
		t.Run(what, func(t *testing.T) {
			tv, d := askingTV(t, "2", object{"accounts": 3})
			setSim(t, tv, object{"youtube_accounts": nil})
			hangs(t, tv, d)
			began := time.Now()
			said, err := played(t, tv, d)
			if took := time.Since(began); err != nil || said != nil || took > 6*time.Second { // 3 s are for what's on the screen
				t.Errorf("got %v after %v, said %q", err, took, said)
			}
		})
	}
}

// A video that waits for an account leaves a note, by which rimokon screen setup offers the setting: one screenshot at
// each look, until the question was seen. (contract/screensetup has the whole of it.)
func TestAskedWho(t *testing.T) {
	for what, tc := range map[string]struct {
		account string
		changes object
		want    bool
		shots   int // for two looks
	}{
		"it asks":                         {"", object{}, true, 1},
		"another page of YouTube's":       {"", object{"youtube_accounts": nil, "screenshot": []int{180, 180, 180}}, false, 2},
		"no screenshot":                   {"", object{"errors": object{"ssap://tv/executeOneShot": "401 insufficient permissions"}}, false, -1},
		"another app":                     {"", object{"app": "netflix"}, false, 0},
		"with an account in the settings": {"2", object{}, false, 0},
	} {
		t.Run(what, func(t *testing.T) {
			tv, d := askingTV(t, tc.account, object{"accounts": 3})
			setSim(t, tv, tc.changes)
			w := youtubeWait{d: d, host: tv.Host()}
			if d.AskedWho() {
				t.Error("there's a note already")
			}
			for range 2 {
				w.notice(t.Context())
			}
			if got, shots := d.AskedWho(), tv.State().Shots; got != tc.want || tc.shots >= 0 && shots != tc.shots {
				t.Errorf("seen asking: %v, with %d screenshots, want %v and %d", got, shots, tc.want, tc.shots)
			}
			wantKeys(t, tv, "")
			if _, err := config.ForgetTV("den"); err != nil {
				t.Fatal(err)
			}
			if d.AskedWho() {
				t.Error("another TV that gets its name asked as well")
			}
		})
	}
}

// A row that has "Add account" on its left isn't counted from there.
func TestAccountOfARowFromTheRight(t *testing.T) {
	a := chooser{}
	if err := a.toAccount(t.Context(), question{left: empty, places: map[int]place{1: {taken: true}}}, 1); err != errAccountOdd {
		t.Errorf("got %v", err)
	}
}
