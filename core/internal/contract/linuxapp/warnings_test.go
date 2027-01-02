//go:build linux

package linuxapp

import (
	"slices"
	"strings"
	"testing"
)

// aTheme writes an Omarchy theme, which has a colour for what went wrong: Rimokon's own look has none.
func (s *smoke) aTheme() {
	s.t.Helper()
	s.write(".local/state/omarchy/current/theme/colors.toml", "foreground = \"#c0caf5\"\nbackground = \"#1a1b26\"\naccent = \"#7aa2f7\"\nred = \"#f7768e\"\n", 0600)
}

// A command may do its work, but not all that it was asked for: an app opens, without its startup volume (#789). The
// windows say so where they say why something failed, to the end, and not in the colour of that.
func TestWhatACommandWarnsOfIsSaidInFull(t *testing.T) {
	t.Parallel()
	// The program's own words, and the most of them that there are
	const netflix = "opened Netflix, but couldn't set its startup volume (20): the TV doesn't take a volume as a number"
	const shahid = "opened Shahid, but couldn't set its startup volume: the TV doesn't say its volume"
	const youtube = "opened YouTube, but couldn't set its startup volume (30): at zero the size of a volume step is unknown; set a level once by hand or remove the limit for this device"
	s := closedControls(t, fakeStatus, func(cast string) string { return cast })
	s.aTheme()
	s.start("remote")
	s.waitFor("connection", func(state appState) bool { return state.Connected })
	s.call("open", "cast")
	s.waitFor("caster", func(state appState) bool { return slices.Contains(state.Windows, "cast") })
	warns := func(what, button string, of ...string) {
		t.Helper()
		s.write("warns", "", 0600)
		s.one("testPress", "remote", button) // with nothing to say
		was := s.sees("remote", "what's on", func(l looked) bool { return l.text("TV on · Home") && len(l.Keys) > 0 })
		text := strings.Join(of, "\n")
		s.write("warns", text+"\n", 0600)
		s.one("testPress", "remote", button)
		l := s.sees("remote", what, func(l looked) bool { return l.text(text) })
		if len(l.Alarming) > 0 {
			t.Errorf("%s: as if it had failed: %q", what, l.Alarming)
		}
		if cut, err := s.ipc("testCut", "remote"); err != nil || strings.Contains(cut, "opened") {
			t.Errorf("%s: only its beginning can be read: %s (%v)", what, cut, err)
		}
		l.stays(t, what, was)
		if covered := l.covered(); len(covered) > 0 {
			t.Errorf("%s: %q", what, covered)
		}
	}
	warns("the longest", "Netflix", youtube)
	subtitle := strings.Replace(appWords(t, "en")["cast.subtitle"].(string), "%1", youtube, 1)
	if l := s.sees("cast", "it too", func(l looked) bool { return l.text(subtitle) }); len(l.Alarming) > 0 {
		t.Errorf("the caster's window says it as if it had failed: %q", l.Alarming)
	}
	s.write("refuse-volume", "", 0600)
	s.one("testPress", "remote", "Mute the TV (m)")
	s.sees("remote", "a refusal in its place", func(l looked) bool { return slices.Equal(l.Alarming, []string{"fixture volume refused"}) })

	warns("a scene's two", "Movie", netflix, shahid)
	s.call("testSmallRemote")
	warns("one in the smallest window", "Netflix", netflix)
	s.quit()
}
