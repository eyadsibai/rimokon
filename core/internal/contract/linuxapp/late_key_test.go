//go:build linux

package linuxapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
)

// A press that the TV didn't take in time is said where the TV's state stands, each time there and in the window's
// language, whether the TV's pipe dropped it or a command did. The state is back soon (#760).
func TestRemoteSaysThatAPressWasDropped(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			var words map[string]any
			if err := json.Unmarshal([]byte(readSource(t, "apps", "linux", "i18n", lang+".json")), &words); err != nil {
				t.Fatal(err)
			}
			s := newSmoke(t)
			s.withColourProbe()
			s.write("late-living_room", keypress.ErrLate.Error(), 0600)
			s.start("remote", "LANGUAGE="+lang)
			s.waitFor("connection", func(state appState) bool { return state.Connected })
			at := func(key string) int {
				return slices.IndexFunc(s.colours().Texts, func(x seenText) bool { return strings.HasPrefix(x.Text, words[key].(string)) })
			}
			const on = "remote.status.on"
			place := at(on)
			if place < 0 {
				t.Fatalf("the window doesn't say that the TV is on: %+v", s.colours().Texts)
			}
			for _, press := range [][]string{{"testKey", "UP"}, {"testFailure", "mute"}, {"testKey", "DOWN"}} {
				s.until("the TV's state", func() bool { return at(on) == place })
				s.call(press...)
				s.until("the dropped press in its place", func() bool { return at("service.keyLate") == place })
			}
			s.quit()
		})
	}
}

// wantPresses wants these commands, and no others, to have been told that they're for a press made just now.
func (s *smoke) wantPresses(presses ...string) {
	s.t.Helper()
	told := func() []string {
		b, _ := os.ReadFile(filepath.Join(s.home, "presses"))
		return strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' })
	}
	s.until("the presses", func() bool { return len(told()) >= len(presses) })
	age, got := regexp.MustCompile(`^[0-9]{1,3}x1 `), told()
	for i, press := range got {
		got[i] = age.ReplaceAllString(press, "")
	}
	if !slices.Equal(got, presses) {
		s.t.Errorf("told to be for a press: %q, want %q", told(), presses)
	}
	s.waitFor("them to end", func(state appState) bool { return !state.PendingActions })
}

// Each press that runs a command is told to it, and when it was made, so that the TV doesn't get it late. A level is no
// press: the last one counts, whenever it comes (#760).
func TestRemotesCommandsKnowWhatIsAPress(t *testing.T) {
	t.Parallel()
	s := newHand(t, "")
	s.write("status.json", `{"tv":{"id":"living_room","backend":"cec","can_level":false,"reachable":true,"on":true},"speaker":{},"screen":{},`+
		`"setup":{"configured":true},"scenes":[],"tvs":[{"id":"living_room","kind":"cec","host":"auto"}]}`, 0600)
	s.open()
	s.does("down PLUS;up PLUS") // a step: this TV has no level
	s.wantPresses("vol up")
	s.does("down M;up M")
	s.wantPresses("vol up", "mute")
	s.call("testMedia", "ff")
	s.wantPresses("vol up", "mute", "tv ff")
	s.call("testFailure", "power")
	s.until("the TV to be turned off", func() bool { return strings.Contains(s.calls(), " tv off\n") })
	s.write("status.json", fakeStatus, 0600)
	s.waitFor("a level", func(state appState) bool { return !state.PendingActions && state.Volume == 12 })
	s.call("testVolume", "22")
	s.until("the level", func() bool { return strings.Contains(s.calls(), " vol 22\n") })
	s.wantPresses("vol up", "mute", "tv ff")
	s.quit()
}

// So are a speaker's Play and Pause. That one was dropped is said where the speaker's state stands.
func TestASpeakersPauseIsAPress(t *testing.T) {
	t.Parallel()
	s := newSpeakerRemote(t)
	s.write("status.json", speakerStatus("kitchen", "PLAYING", false, "kitchen"), 0600)
	s.write("speaker-kitchen.json", speakerStatus("kitchen", "PLAYING", false, "kitchen"), 0600)
	s.write("late-default", keypress.ErrLate.Error(), 0600)
	s.start("remote", "BEAM_TV=")
	place := slices.Index(s.onSpeaker("kitchen", "Speaker").Texts, "Speaker")
	s.one("testPress", "remote", "Pause")
	const dropped = "Not sent, the TV is taking too long"
	if texts := s.onSpeaker("kitchen", dropped).Texts; slices.Index(texts, dropped) != place {
		t.Errorf("it's said elsewhere: %q", texts)
	}
	s.wantPresses("sonos pause")
	s.quit()
}
