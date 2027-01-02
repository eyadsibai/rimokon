//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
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
	s.write("status.json", statusOf("androidtv", true), 0600)
	s.open()
	s.does("down PLUS;up PLUS") // a step: this TV hasn't said its level yet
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

// statusOf is a TV that hasn't said its level, if it has one.
func statusOf(kind string, level bool) string {
	return fmt.Sprintf(`{"tv":{"id":"living_room","backend":%[1]q,"can_level":%[2]t,"reachable":true,"on":true},"speaker":{},"screen":{},`+
		`"setup":{"configured":true},"scenes":[],"tvs":[{"id":"living_room","kind":%[1]q,"host":"192.0.2.10"}]}`, kind, level)
}

// A TV without a level takes the volume as keys, in order with the others, over the connection that the window has. A command
// of its own would find an HDMI-CEC adapter in use for seconds after each key, and come too late. Without a connection it's
// a command all the same.
func TestWithoutALevelTheVolumeIsKeys(t *testing.T) {
	t.Parallel()
	s := newHand(t, "")
	s.write("status.json", statusOf("cec", false), 0600)
	s.open()
	s.does("down UP;up UP;down PLUS;up PLUS;down MINUS;up MINUS;down M;up M;icon;down DOWN;up DOWN")
	s.wants("the volume between two keys", "key UP", "key VOLUMEUP", "key VOLUMEDOWN", "key MUTE", "key MUTE", "key DOWN")
	s.does("down PLUS;again PLUS;again PLUS;again PLUS")
	s.holds("key VOLUMEUP", 3)
	s.does("up EQUAL") // Shift was let go first
	s.repeated("+ held", "key VOLUMEUP")
	if ran := s.volumeCommands(); ran != nil {
		t.Errorf("commands of their own: %q", ran)
	}
	s.write("no-pipe", "", 0600)
	s.endPipe()
	s.until("a step without a connection", func() bool { s.does("down MINUS;up MINUS"); return slices.Contains(s.volumeCommands(), " vol down") })
	s.does("down M;up M") // the same key: nobody knows whether the TV is muted
	s.until("the mute key without a connection", func() bool { return slices.Contains(s.volumeCommands(), " tv key MUTE") })
	s.quit()
}

// volumeCommands are the commands that the remote ran for the volume.
func (s *hand) volumeCommands() []string {
	return regexp.MustCompile(`(?m) (vol .*|mute|unmute|tv key .*)$`).FindAllString(s.calls(), -1)
}

// With a speaker for the TV's sound the volume is the speaker's, whether that says its level or not. The TV's own keys
// would change what nobody hears.
func TestWithASpeakerTheVolumeIsTheSpeakers(t *testing.T) {
	t.Parallel()
	s := newHand(t, "")
	s.write("status.json", strings.Replace(statusOf("cec", false), `"speaker":{}`,
		`"speaker":{"id":"den","kind":"sonos","kind_name":"Receiver","host":"192.0.2.20","reachable":true,"can_level":false,"muted":false}`, 1), 0600)
	s.open()
	s.does("down UP;up UP;down PLUS;up PLUS;down M;up M;down DOWN;up DOWN")
	s.until("the speaker's volume and mute", func() bool { return slices.Equal(s.volumeCommands(), []string{" vol up", " mute"}) })
	s.does("icon")
	s.until("the mute button's", func() bool { return len(s.volumeCommands()) == 3 })
	s.wants("two keys, and no volume", "key UP", "key DOWN")
	s.quit()
}

// So are a speaker's Play, Pause and mute. That it didn't take one is said where its state stands, and of the speaker:
// no TV had that press.
func TestASpeakersPauseIsAPress(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			words := appWords(t, lang)
			s := newSpeakerRemote(t)
			s.write("status.json", speakerStatus("kitchen", "PLAYING", false, "kitchen"), 0600)
			s.write("speaker-kitchen.json", speakerStatus("kitchen", "PLAYING", false, "kitchen"), 0600)
			s.write("late-default", keypress.ErrLate.Error(), 0600)
			s.start("remote", "RIMOKON_TV=", "LANGUAGE="+lang)
			state, silent := words["service.speaker"].(string), strings.Replace(words["service.speakerNoAnswer"].(string), "%1", "Sonos", 1)
			place := slices.Index(s.onSpeaker("kitchen", state).Texts, state)
			said := func(press string) {
				t.Helper()
				if texts := s.onSpeaker("kitchen", silent).Texts; slices.Index(texts, silent) != place {
					t.Errorf("%s: it's said elsewhere: %q", press, texts)
				}
			}
			s.one("testPress", "remote", words["service.pause"].(string))
			said("pause")
			s.call("testFailure", "mute") // which clears what was said
			said("mute")
			s.wantPresses("sonos pause", "mute")
			s.quit()
		})
	}
}
