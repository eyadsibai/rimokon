//go:build linux

package linuxapp

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
)

// The remote's microphone (#188): its key, or v, is held to talk, and it's there only where the TV listens. What ends it
// is in TestWhatEndsAHeldKey. The fixture's pipe says what an Android TV's does (contract/androidtv has the real one).

// talker is a hand on the remote, that also sees what it shows.
type talker struct {
	*hand
	eyes  *controls
	words map[string]any
	films int
}

func newTalker(t *testing.T, ready, lang string) *talker {
	t.Helper()
	s := unopened(t, ready, lang)
	s.open()
	return s
}

// unopened is newTalker before its remote opens.
func unopened(t *testing.T, ready, lang string) *talker {
	t.Helper()
	s := &talker{hand: newHand(t, ready), words: appWords(t, lang)}
	s.env = append(s.env, "LANGUAGE="+lang)
	rimokon, err := os.ReadFile(filepath.Join(s.home, "bin", "rimokon"))
	if err != nil {
		t.Fatal(err)
	}
	s.write("bin/rimokon", withSayingPipe(t, string(rimokon)), 0755)
	s.withLook()
	s.eyes = &controls{s.smoke, map[string]int{}}
	return s
}

func (s *talker) word(key string) string {
	s.t.Helper()
	word, _ := s.words[key].(string)
	if word == "" {
		s.t.Fatalf("no words for %s", key)
	}
	return word
}

// tip is what the microphone's key says of itself.
func (s *talker) tip() string { return s.word("remote.help.voice") + " \u2066(v)\u2069" }

// says has the pipe say how talking goes.
func (s *talker) says(how string) { s.t.Helper(); s.eyes.says("tv", `{"talk":"`+how+`"}`) }

// fails has the pipe say what went wrong, and is what the remote makes of it.
func (s *talker) fails(why string) string {
	s.t.Helper()
	s.eyes.says("why", "rimokon: pipe: voice: "+why)
	return strings.Replace(s.word("remote.talk.failed"), "%1", why, 1)
}

// talk is all that the remote shows about talking.
func (s *talker) talk(l looked) string {
	s.t.Helper()
	var all []string
	for key := range s.words {
		if !strings.HasPrefix(key, "remote.talk.") {
			continue
		}
		begins, _, more := strings.Cut(s.word(key), "%1")
		for _, text := range l.Texts {
			if text == begins || more && strings.HasPrefix(text, begins) {
				all = append(all, text)
			}
		}
	}
	return strings.Join(all, "\n")
}

// shows waits until the remote shows this, and nothing else about talking.
func (s *talker) shows(want string) looked {
	s.t.Helper()
	return s.eyes.sees("remote", fmt.Sprintf("only %q of talking", want), func(l looked) bool { return s.talk(l) == want })
}

// showsNow is shows without any waiting: what's said of talking goes by itself after a while.
func (s *talker) showsNow(when, want string) {
	s.t.Helper()
	out, err := s.ipc("testLook", "remote")
	var l looked
	if err == nil {
		err = json.Unmarshal([]byte(out), &l)
	}
	if got := s.talk(l); err != nil || got != want {
		s.t.Errorf("%s: the remote shows %q of talking, want %q (%v)", when, got, want, err)
	}
}

// hears waits until the remote has taken in all that the pipe said so far: it has, once it has this film too.
func (s *talker) hears() {
	s.t.Helper()
	s.films++
	film := "film " + strconv.Itoa(s.films)
	s.eyes.says("tv", fmt.Sprintf(`{"playing":{"app":"YouTube","title":%q,"state":"paused","position":0,"duration":60}}`, film))
	s.eyes.sees("remote", film, func(l looked) bool { return l.Plays == film })
}

func TestTheMicrophoneIsHeldToTalk(t *testing.T) {
	t.Parallel()
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			s := newTalker(t, listens, lang)
			if l := s.shows(""); !l.key(s.tip()) {
				t.Fatalf("no key for it: %+v", l.Keys)
			}
			for _, how := range [][2]string{{"press ", "lift "}, {"down ", "up "}} {
				s.does(how[0] + "VOICE")
				s.shows(s.word("remote.talk.waiting"))
				s.says("listening")
				if l := s.shows(s.word("remote.talk.listening")); !slices.Contains(l.Filled, s.tip()) {
					t.Errorf("the key isn't filled while the TV listens")
				}
				s.does(how[1] + "VOICE")
				if l := s.shows(""); slices.Contains(l.Filled, s.tip()) {
					t.Errorf("the key is filled, and the TV doesn't listen")
				}
				s.wants(how[0]+"and let go", "hold VOICE", "release VOICE")
			}
			// Only tapped: the TV's pipe has it at once, as what's said at once counts, and says that it was too short
			s.does("press VOICE;lift VOICE")
			s.says("tapped")
			s.shows(s.word("remote.talk.tapped"))
			s.wants("a tap", "hold VOICE", "release VOICE")
			s.does("down UP;up UP")
			s.wants("the next key", "key UP")
			s.showsNow("after the next key", "")
			// What goes wrong begins in the app's language
			s.does("down VOICE")
			s.shows(s.fails("the TV didn't start to listen"))
			s.does("up VOICE")
			s.quit()
		})
	}
}

// The TV stops listening while the key is still down: because it has heard enough, or because something went wrong.
func TestTheTVStopsListening(t *testing.T) {
	t.Parallel()
	s := newTalker(t, listens, "en")
	s.does("press VOICE")
	s.says("listening")
	s.shows(s.word("remote.talk.listening"))
	s.says("over")
	s.shows(s.word("remote.talk.over"))
	s.does("lift VOICE")
	s.shows(s.word("remote.talk.over")) // there's time to read it
	s.wants("the TV had heard enough", "hold VOICE", "release VOICE")

	s.does("down VOICE")
	s.shows(s.word("remote.talk.waiting"))
	s.says("over")
	refused := s.fails("the TV refused to listen. Is another remote talking to it?")
	s.shows(refused)
	s.does("up VOICE")
	s.shows(refused)
	s.wants("the TV refused", "hold VOICE", "release VOICE")

	// The reason comes on another way than that it's over, and may be there first
	s.does("down VOICE")
	s.shows(s.word("remote.talk.waiting"))
	refused = s.fails("the TV didn't start to listen")
	s.shows(refused)
	s.says("over")
	s.hears()
	s.showsNow("over after the reason", refused)
	s.does("up VOICE;send")
	s.wants("a click on the touchpad", "hold VOICE", "release VOICE", "click")
	s.showsNow("after a click on the touchpad", "")

	// A key that's stuck: after half a minute it counts as let go, and that's said as well
	s.does("down VOICE")
	s.says("listening")
	s.shows(s.word("remote.talk.listening"))
	s.does("older")
	s.shows(s.word("remote.talk.over"))
	s.does("up VOICE")
	s.wants("half a minute", "hold VOICE", "release VOICE")
	s.shows("") // by itself, once there was time to read it
	s.quit()
}

// What the pipe says of a press comes a moment later. By then the key may be up, or down again.
func TestWhatComesLateOfTalking(t *testing.T) {
	t.Parallel()
	s := newTalker(t, listens, "en")
	s.does("down VOICE;up VOICE")
	for _, how := range []string{"listening", "over"} {
		s.says(how)
		s.hears()
		s.showsNow(how+" when the key is up", "")
	}
	s.does("press VOICE;lift VOICE;press VOICE")
	s.says("tapped")
	s.hears()
	s.showsNow("tapped, and pressed again", s.word("remote.talk.waiting"))
	s.says("listening")
	s.shows(s.word("remote.talk.listening"))
	s.does("lift VOICE")
	s.wants("three presses", "hold VOICE", "release VOICE", "hold VOICE", "release VOICE", "hold VOICE", "release VOICE")
	s.quit()
}

// What a TV says of another key that it refused isn't about talking: it's at the top, as ever.
func TestAnotherKeysTroubleIsNotOfTalking(t *testing.T) {
	t.Parallel()
	s := newTalker(t, listens, "en")
	s.eyes.says("why", "rimokon: pipe: key: the TV refused that key")
	if l := s.eyes.sees("remote", "the trouble", func(l looked) bool { return l.text("the TV refused that key") }); s.talk(l) != "" {
		t.Errorf("the remote shows %q of talking", s.talk(l))
	}
	s.quit()
}

// What's said of talking is about the TV that it was to. Another TV begins with its touchpad.
func TestAnotherTVSaysNothingOfTheLastTalk(t *testing.T) {
	t.Parallel()
	s := unopened(t, listens, "en")
	for _, name := range []string{"den", "bedroom"} {
		s.write("status-"+name+".json", twoTVStatus(name), 0600)
	}
	s.write("status.json", twoTVStatus("den"), 0600)
	s.start("remote", "RIMOKON_TV=den")
	s.waitFor("den", func(state appState) bool { return state.Connected && state.Target == "den" })
	s.until("the window has the keyboard", s.active)
	s.does("down VOICE")
	s.shows(s.fails("the TV refused to listen. Is another remote talking to it?"))
	s.does("up VOICE")
	if err := os.Remove(filepath.Join(s.home, "why-0")); err != nil { // (the next TV's pipe would say it again)
		t.Fatal(err)
	}
	s.call("request", `{"v":1,"id":"other","window":"remote","device":{"type":"tv","name":"bedroom"}}`)
	s.call("testAccept", s.waitFor("the question", func(state appState) bool { return state.PendingID != "" }).PendingID)
	s.waitFor("bedroom", func(state appState) bool { return state.Target == "bedroom" })
	s.showsNow("on the other TV", "")
	s.quit()
}

// The program's own pipe, a simulated Android TV and a stand-in for what records: a remote that closes while its
// microphone key is held has the TV hear all that was said so far, and gives it a while to make that out.
func TestAClosedRemoteLetsTheTVHearItOut(t *testing.T) {
	t.Parallel()
	for how, closes := range waysToClose {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s := newHand(t, "")
			cert, key, err := remotev2.MakeIdentity("a test")
			if err != nil {
				t.Fatal(err)
			}
			b, _ := pem.Decode(cert)
			known, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				t.Fatal(err)
			}
			var tv *atvremote.Sim
			sim := contract.NewSim(t, func() (contract.Simulator, error) {
				var err error
				tv, err = atvremote.Start(atvremote.Options{Host: contract.Loopback(t), Paired: []*x509.Certificate{known}})
				return tv, err
			})
			sim.Set(map[string]any{"voice_mode": "accept"})
			h := contract.New(t)
			h.Install("pw-record")
			if err := os.Symlink(h.Path("bin/pw-record"), filepath.Join(s.home, "bin/pw-record")); err != nil {
				t.Fatal(err)
			}
			s.write("bin/rimokon", "#!/bin/sh\nexec '"+h.Path("install/bin/rimokon")+"' \"$@\"\n", 0755)
			s.write("config/rimokon/config.toml", fmt.Sprintf("default = 'living_room'\n[tv.living_room]\nkind = 'androidtv'\nhost = '%s'\napi_port = %d\npair_port = %d\n",
				sim.Host(), tv.APIPort(), tv.PairPort()), 0600)
			s.write("config/rimokon/keys/androidtv-cert.pem", string(cert), 0600)
			s.write("config/rimokon/keys/androidtv-key.pem", string(key), 0600)
			sound, records := contract.Repo("core/internal/sim/atvremote/testdata/voice-synthetic.pcm"), filepath.Join(s.home, "recorders")
			s.env = append(s.env, "MIC_STUB_SOUND="+sound, "MIC_STUB_LOG="+records)
			s.open()
			heard := func() atvremote.VoiceState {
				var st atvremote.State
				if sim.State(&st); st.Voice == nil {
					return atvremote.VoiceState{}
				}
				return *st.Voice
			}
			s.does("down VOICE")
			s.until("the TV to hear something", func() bool { return heard().Bytes > 0 })
			asked := time.Now()
			closes(s)
			s.until("the TV to be told that it's over", func() bool { return heard().Phase == "ended" })
			told := time.Now()
			s.waitExit()
			if had, took := time.Since(told), time.Since(asked); had < 500*time.Millisecond || took >= 5*time.Second {
				t.Errorf("the TV had %v to make it out, and it took %v to close", had, took)
			}
			said, err := os.ReadFile(sound)
			if err != nil {
				t.Fatal(err)
			}
			if v := heard(); v.Bytes < len(said) {
				t.Errorf("the TV heard %+v, and %d bytes were said", v, len(said))
			}
			log, err := recorder.ReadLog(records)
			if err != nil || len(log) == 0 {
				t.Fatalf("what recorded: %v, %v", log, err)
			}
			for _, e := range log {
				if syscall.Kill(e.PID, 0) == nil {
					t.Errorf("%s still records", e.Name)
				}
			}
		})
	}
}

// What's said of talking is over the touchpad, so no key moves. In the smallest window with the most in it, what
// YouTube plays gives way to it, unless the letters are so small that there's room for both.
func TestTalkingHasRoomInTheSmallestRemote(t *testing.T) {
	t.Parallel()
	s := newTalker(t, listens, "en")
	s.eyes.put("apps.json", nineApps)
	s.call("testRefreshApps")
	s.call("testSmallRemote")
	s.eyes.says("tv", `{"playing":{"app":"YouTube","title":"A ferry crosses the sea","state":"playing","position":61,"duration":300}}`)
	before := s.eyes.sees("remote", "the smallest window", func(l looked) bool {
		return len(l.Launchers) == 9 && l.Launchers["Nine"].Y > 0 && l.Pad.Width < 400 && slices.Contains(l.Bars, 300)
	})
	gaveWay := false
	for _, why := range []string{"the TV refused to listen. Is another remote talking to it?",
		"recording what you say needs pw-record (PipeWire) or arecord (ALSA). Install one: sudo pacman -S pipewire-audio"} {
		s.does("down VOICE")
		said := s.fails(why)
		l := s.shows(said)
		l.stays(t, "while it says why", before)
		at := l.Places[said]
		if !slices.Contains(l.Bars, 300) {
			gaveWay = true
		} else {
			for text, film := range l.Places {
				if strings.Contains(text, "A ferry crosses the sea") && film.Y < at.Y+at.Height {
					t.Errorf("%q at %+v is over %q at %+v", said, at, text, film)
				}
			}
		}
		if at.Height < 20 || at.X < l.Pad.X || at.X+at.Width > l.Pad.X+l.Pad.Width || at.Y < l.Pad.Y || at.Y+at.Height > l.Pad.Y+l.Pad.Height {
			t.Errorf("%q is at %+v, and the touchpad at %+v", said, at, l.Pad)
		}
		s.does("up VOICE;down UP;up UP")
		s.eyes.sees("remote", "the video again", func(l looked) bool { return slices.Contains(l.Bars, 300) })
	}
	if !gaveWay {
		t.Error("there was room for both each time: this has to say more, or nobody knows whether the video gives way")
	}
	s.quit()
}

// A TV that doesn't listen has no key for it: no button, no v, and no line in the help. The other keys are where they
// always are.
func TestTheMicrophoneIsOnlyThereWhereTheTVListens(t *testing.T) {
	t.Parallel()
	var home, voice, keys string // what the three keys at the right say of themselves
	look := func(ready string) (at looked, help bool, sent []string) {
		s := newTalker(t, ready, "en")
		home, voice, keys = s.word("remote.key.home"), s.tip(), s.word("remote.help.title")+" \u2066(?)\u2069"
		at = s.shows("")
		s.does("down VOICE;up VOICE")
		sent = s.got()
		s.does("help")
		l := s.eyes.sees("remote", "the help", func(l looked) bool { return l.text(s.word("remote.help.playPause")) })
		help = l.text(s.word("remote.help.voice"))
		if at.key(s.tip()) != help {
			t.Errorf("a button for it: %t, and a line in the help: %t", at.key(s.tip()), help)
		}
		s.quit()
		return at, help, sent
	}
	without, help, sent := look(longPresses)
	if help || len(sent) > 0 {
		t.Errorf("a TV that doesn't listen was sent %q; the help has it: %t", sent, help)
	}
	with, help, sent := look(listens)
	if !help || len(sent) != 2 {
		t.Errorf("a TV that listens was sent %q; the help has it: %t", sent, help)
	}
	with.stays(t, "with the microphone", without)
	above, key, below := with.at(home), with.at(voice), with.at(keys)
	if key.Y-above.Y < 50 || math.Abs(below.Y-key.Y-(key.Y-above.Y)) > 1 || key.X != above.X {
		t.Errorf("the key isn't in the middle between the two beside it: %+v", []lookedKey{above, key, below})
	}
}
