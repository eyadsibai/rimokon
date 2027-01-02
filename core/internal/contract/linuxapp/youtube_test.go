//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// YouTube from the windows: a video that starts, a search from here, and one on the TV itself. What the
// program says meanwhile is what the remotes go by: tests/youtube_lines.json, which the contracts of an
// LG TV hold it to. That the TV may ask who's watching is the driver's own test's.
const asksWho = "waiting for the TV's YouTube app; if it asks who's watching, pick an account"

// youtubeLines are the lines that the remotes know the program by.
func youtubeLines(t *testing.T) (lines struct{ Waking, Shown, Left, Unsure string }) {
	t.Helper()
	if err := json.Unmarshal([]byte(readSource(t, "tests", "youtube_lines.json")), &lines); err != nil {
		t.Fatal(err)
	}
	return lines
}

// saysOfYouTube waits until the window has this line with YouTube's sign.
func (s *person) saysOfYouTube(text string) looked {
	s.t.Helper()
	return s.sees(s.at, fmt.Sprintf("%q", text), func(l looked) bool { return slices.Contains(l.hints(), "󰗃  "+text) })
}

// What holds a video up is said while it starts, then that it plays, or why it doesn't.
func TestAVideoSaysHowItGetsOn(t *testing.T) {
	t.Parallel()
	lines, en := youtubeLines(t), appWords(t, "en")
	word := func(id string) string { return en[id].(string) }
	const another, failure = "https://youtu.be/aaaaaaaaaaa", "lgtv: the TV didn't wake up"
	for _, at := range []string{"remote", "cast"} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, fakeStatus)
			s.withJobs(true)
			s.at = at
			s.opens()
			if at == "remote" {
				s.types("/")
			}
			s.pastes(aVideo)
			s.types("⏎")
			first := s.job()
			s.saysOfYouTube(word("remote.yt.startingLink"))
			first.says(lines.Waking)
			s.saysOfYouTube(word("remote.yt.waking"))
			first.says(asksWho)
			s.saysOfYouTube(word("remote.yt.pickAccount"))

			// Another one meanwhile: the remote starts that in its place, and the caster has it wait in the box
			s.pastes(another)
			s.types("⏎")
			last := first
			if at == "remote" {
				if last = s.job(); last.given != another+"\n" {
					t.Errorf("after the first video it started %q", last.given)
				}
				s.saysOfYouTube(word("remote.yt.startingLink"))
			} else {
				s.saysOfYouTube(word("service.youtube.busy"))
				if s.does("a second video", deed{}); s.box() != another {
					t.Errorf("the box has %q, not the link that waits", s.box())
				}
			}
			last.ends(0, "")
			s.saysOfYouTube(word("remote.yt.playing"))

			s.pastes(aVideo)
			s.types("⏎")
			next := s.job()
			next.says(lines.Waking)
			s.saysOfYouTube(word("remote.yt.waking"))
			next.ends(1, failure)
			l := s.sees(at, "why it doesn't play", func(l looked) bool {
				return slices.ContainsFunc(l.Texts, func(text string) bool { return strings.HasSuffix(text, failure) })
			})
			if slices.Contains(l.hints(), "󰗃  "+word("remote.yt.waking")) {
				t.Errorf("it failed, and the window still says %q", l.hints())
			}
			s.quit()
		})
	}
}

// While a video from the caster starts, what the remote does goes on, and neither is said in place of the other.
func TestAVideoFromTheCasterHoldsNothingUp(t *testing.T) {
	t.Parallel()
	en := appWords(t, "en")
	s := newPerson(t, fakeStatus)
	s.withJobs(true)
	s.at = "cast"
	s.opens()
	s.pastes(aVideo)
	s.types("⏎")
	video := s.job()
	starting := en["remote.yt.startingLink"].(string)
	if state := s.waitFor("the video", func(state appState) bool { return state.YouTubeStatus == starting }); state.ActionStatus != "" {
		t.Errorf("the remote says %q of a video from the caster", state.ActionStatus)
	}
	s.call("open", "remote")
	s.waitFor("the remote", func(state appState) bool { return state.Connected })
	s.write("hold-actions", "", 0600)
	s.one("testPress", "remote", "Netflix")
	state := s.waitFor("the app that opens", func(appState) bool { return s.exists("action-started") })
	if !strings.Contains(state.ActionStatus, "Netflix") || state.YouTubeStatus != starting {
		t.Errorf("with both on their way the remote says %q and the caster %q", state.ActionStatus, state.YouTubeStatus)
	}
	s.write("release-action", "", 0600)
	s.waitFor("the app opened, and the video still starting", func(state appState) bool { return state.ActionStatus == "" && state.YouTubeStatus == starting })
	video.ends(0, "")
	s.saysOfYouTube(en["remote.yt.playing"].(string))
	s.quit()
}

// That a video plays is news, and goes. Why one doesn't stays to be read.
func TestWhyALinkDoesntPlayStaysToBeRead(t *testing.T) {
	t.Parallel()
	en := appWords(t, "en")
	why, news := en["remote.link.noVideo.playlist"].(string), en["remote.yt.playing"].(string)
	opened := func() *person {
		s := newPerson(t, fakeStatus)
		s.withJobs(false)
		s.opens()
		s.types("/")
		return s
	}
	failed, plays := opened(), opened()
	failed.pastes(aPlaylist)
	failed.types("⏎")
	failed.saysOfYouTube(why)
	plays.pastes(aVideo)
	plays.types("⏎")
	plays.saysOfYouTube(news)
	plays.sees("remote", "no more of the news", func(l looked) bool { return len(l.hints()) == 0 })
	if out, err := failed.ipc("testLook", "remote"); err != nil || !strings.Contains(out, why) {
		t.Errorf("when the news is gone, so is why a link doesn't play: %s (%v)", out, err)
	}
	failed.quit()
	plays.quit()
}

// A search from here lists what it finds as it comes, in the touchpad's place. One of them plays by its id.
func TestASearchFromHere(t *testing.T) {
	t.Parallel()
	en := appWords(t, "en")
	word := func(id string) string { return en[id].(string) }
	s := newPerson(t, onKind(t, "samsung")) // which takes no search on the TV itself
	s.withJobs(true)
	s.opens()
	search := func(words, keys string) *job {
		t.Helper()
		s.types("/")
		s.pastes(words)
		s.types(keys)
		j := s.job()
		if j.command != "tv ytsearch --stdin" || j.given != words+"\n" {
			t.Errorf("%s for %q ran %q with %q", keys, words, j.command, j.given)
		}
		if l := s.sees("remote", "the search", func(l looked) bool { return l.text(word("remote.yt.searching")) }); l.Typing || !slices.ContainsFunc(l.Texts, func(x string) bool { return strings.HasSuffix(x, "  "+words) }) {
			t.Errorf("searching for %q it shows %q, and the box has the keyboard: %t", words, l.Texts, l.Typing)
		}
		s.told() // (what Enter itself sends the TV isn't looked at here)
		return j
	}
	found := func(id, title string) string {
		return fmt.Sprintf(`{"id":%q,"title":%q,"channel":"Ferries","duration":3661,"views":1234567,"live":false}`, id, title)
	}
	j := search("boats", "⏎")
	j.says(found("aaaaaaaaaaa", "Rain on a ferry"))
	s.sees("remote", "the first that's found", func(l looked) bool { return l.text("Rain on a ferry") && l.text("Ferries · 1:01:01 · 1.2M views") })
	j.says("not a line of it")
	j.says(found("bbbbbbbbbbb", "Harbour at night"))
	s.sees("remote", "the next", func(l looked) bool { return l.text("Rain on a ferry") && l.text("Harbour at night") })
	j.ends(0, "")
	s.sees("remote", "the end of it", func(l looked) bool { return !l.text(word("remote.yt.searching")) })

	s.types("↓ ⏎")
	j = s.job()
	if j.command != "tv youtube --stdin" || j.given != "bbbbbbbbbbb\n" {
		t.Errorf("the second one ran %q with %q", j.command, j.given)
	}
	s.does("the second one", deed{shows: func(l looked) bool {
		return l.text(strings.Replace(word("remote.yt.starting"), "%1", "Harbour at night", 1))
	}})
	j.ends(0, "")
	s.sees("remote", "that it plays", func(l looked) bool { return l.text(word("remote.yt.playing")) })
	s.types("Esc")
	s.does("Esc", deed{shows: func(l looked) bool { return !l.text("Harbour at night") }})

	// A new search takes the place of one that's still going, which says nothing more
	search("trains", "⏎").says(found("ccccccccccc", "Night train"))
	s.sees("remote", "a train", func(l looked) bool { return l.text("Night train") })
	j = search("planes", "⇧⏎") // here as Enter does
	if l := s.sees("remote", "the new search", func(l looked) bool { return l.text(word("remote.yt.searching")) }); l.text("Night train") {
		t.Errorf("it shows the trains under the planes: %q", l.Texts)
	}
	j.ends(0, "")
	s.sees("remote", "that there's none", func(l looked) bool { return l.text(word("remote.yt.nothingFound")) })
	search("cars", "⏎").ends(1, "beam: YouTube search needs yt-dlp")
	s.sees("remote", "why it found none", func(l looked) bool { return l.text("beam: YouTube search needs yt-dlp") })
	for _, command := range s.ran() {
		if !strings.HasSuffix(command, " --stdin") {
			t.Errorf("it ran %q: what's searched for, or played, is for its stdin", command)
		}
	}
	s.call("close")
	s.waitExit("i.ytimg.com") // the results' pictures, which no test fetches
}

// An LG's own YouTube app takes a search: its results are on the TV, where the arrows pick one.
func TestASearchOnTheTVSaysHowItWent(t *testing.T) {
	t.Parallel()
	lines, en := youtubeLines(t), appWords(t, "en")
	word := func(id string) string { return en[id].(string) }
	for _, c := range []struct {
		name, press  string // a button, or Shift+Enter
		ends         string // the command's last line; why it failed, with none
		code         int
		says, failed string
	}{
		{"shown", "", lines.Shown, 0, word("remote.yt.resultsOnTv"), ""},
		{"by its button", word("remote.yt.searchOnTv"), lines.Shown, 0, word("remote.yt.resultsOnTv"), ""},
		{"YouTube was left", "", lines.Left, 0, word("remote.yt.leftYouTube"), ""},
		{"the TV doesn't say", "", lines.Unsure, 0, word("remote.yt.searchUnsure"), ""},
		{"it failed", "", "", 1, "lgtv: the TV's YouTube app didn't come on screen", "lgtv: the TV's YouTube app didn't come on screen"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, onKind(t, "lg"))
			s.withJobs(true)
			s.opens()
			s.types("/")
			s.pastes("boats at night")
			s.does("typing", deed{sends: "text boats at night"})
			if c.press == "" {
				s.types("⇧⏎")
			} else {
				s.one("testPress", "remote", c.press)
			}
			j := s.job()
			if j.command != "youtube search --on-tv --stdin" || j.given != "boats at night\n" {
				t.Errorf("it ran %q with %q", j.command, j.given)
			}
			if l := s.saysOfYouTube(word("remote.yt.searchingOnTv")); l.Typing || s.box() != "" {
				t.Errorf("the box still has %q, and the keyboard: %t", s.box(), l.Typing)
			}
			j.says(lines.Waking)
			s.saysOfYouTube(word("remote.yt.wakingForSearch"))
			if c.ends != "" {
				j.says(c.ends)
			}
			j.ends(c.code, c.failed)
			if l := s.saysOfYouTube(c.says); len(l.hints()) != 1 {
				t.Errorf("it says %q", l.hints())
			}
			s.types("↓ ⏎")
			s.does("the arrows, on the TV", deed{sends: "key DOWN, key ENTER"})
			s.quit()
		})
	}

	// A link isn't searched for, and while the TV's own keyboard is up Enter is that one's
	t.Run("a link", func(t *testing.T) {
		t.Parallel()
		s := newPerson(t, onKind(t, "lg"))
		s.withJobs(false)
		s.opens()
		s.types("/")
		s.pastes(aVideo)
		s.types("⇧⏎")
		if j := s.job(); j.command != "tv youtube --stdin" || j.given != aVideo+"\n" {
			t.Errorf("it ran %q with %q", j.command, j.given)
		}
		s.quit()
	})
	t.Run("the TV's keyboard", func(t *testing.T) {
		t.Parallel()
		s := newPerson(t, onKind(t, "lg"))
		s.withJobs(false)
		s.pipeSays(`{"ready":true,"pad":"pointer","keyboard":true}`)
		s.opens()
		s.types("/")
		s.pastes("boats")
		s.types("⇧⏎")
		s.until("Enter on the TV", func() bool { return slices.Contains(s.sent(), "enter") })
		if got := s.ran(); len(got) != s.started {
			t.Errorf("it ran %q", got[s.started:])
		}
		s.quit()
	})
}

// The remote wakes a TV that's off once, as it opens. One that's turned off later stays off, and one that
// doesn't answer isn't woken again with every try, until somebody presses the switch.
func TestTheRemoteWakesTheTVOnce(t *testing.T) {
	t.Parallel()
	t.Run("a TV that's off", func(t *testing.T) {
		t.Parallel()
		s := newPerson(t, fakeStatus)
		s.write("power-living_room", "Suspend", 0600)
		s.opens()
		s.until("the TV is woken", func() bool {
			return slices.Equal(s.ran(), []string{"tv on"}) && slices.Equal(s.sent(), []string{"wake"})
		})
		s.write("power-living_room", "Active", 0600)
		pipes := strings.Count(s.calls(), " tv pipe\n")
		s.says("tv", `{"power":"Active"}`)
		s.until("a new pipe to the TV that's on", func() bool { return strings.Count(s.calls(), " tv pipe\n") == pipes+1 })
		s.waitFor("the TV", func(state appState) bool { return state.Connected })
		s.lines, s.started = len(s.sent()), len(s.ran())
		s.types("↓")
		s.says("tv", `{"power":"Suspend"}`)
		off := strings.Replace(appWords(t, "en")["remote.status.off"].(string), "%1", "Suspend", 1)
		s.sees("remote", off, func(l looked) bool { return l.text(off) })
		s.does("a TV that somebody turned off", deed{sends: "key DOWN"})
		s.types("p")
		s.does("the switch", deed{runs: "tv on", sends: "wake"})
		s.quit()
	})
	t.Run("one that doesn't answer", func(t *testing.T) {
		t.Parallel()
		s := newPerson(t, strings.Replace(fakeStatus, `"reachable":true,"on":true`, `"reachable":false,"on":false`, 1))
		s.pipeFails("lgtv: the TV doesn't answer; is it on?")
		s.start("remote")
		s.until("a third try", func() bool { return strings.Count(s.calls(), " tv pipe\n") >= 3 })
		if got := s.ran(); !slices.Equal(got, []string{"tv on"}) {
			t.Errorf("after three tries to reach the TV it ran %q", got)
		}
		s.quit()
	})
}
