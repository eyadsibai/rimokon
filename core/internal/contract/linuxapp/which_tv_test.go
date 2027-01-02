//go:build linux

package linuxapp

import (
	"slices"
	"strings"
	"testing"
)

// A window is headed with the name of the TV that it's for, and the app's own name is the window's
// title, in both languages.
func TestTheWindowsSayWhatTheyreFor(t *testing.T) {
	for lang, brand := range map[string]string{"en": "Rimokon", "ar": "ريموكون"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			s := newControls(t, "LANGUAGE="+lang) // with one TV, no list has its name
			state := s.waitFor("both windows", func(state appState) bool { return len(state.Titles) == 2 })
			for i, title := range state.Titles {
				if !strings.Contains(title, brand) {
					t.Errorf("the title of %s is %q, without %s", state.Windows[i], title, brand)
				}
			}
			for _, window := range []string{"remote", "cast"} {
				s.sees(window, "its TV's name", func(l looked) bool { return l.text("living room") })
			}
			s.quit()
		})
	}
}

// A TV that nothing can be cast to isn't among those to play on, also when others can.
func TestOnlyTVsThatCanBeCastToAreOffered(t *testing.T) {
	t.Parallel()
	status := strings.Replace(fakeStatus, `"tvs":[{"id":"living_room","kind":"lg","can_cast":true,"host":"127.250.250.250"}]`, `"tvs":[{"id":"living_room","kind":"lg","host":"127.250.250.250","can_cast":true},
		{"id":"den","kind":"lg","host":"127.250.250.251","can_cast":true},{"id":"attic","kind":"roku","host":"127.250.250.252","can_cast":false}]`, 1)
	s := controlsOn(t, status)
	l := s.sees("cast", "the TVs to play on", func(l looked) bool { return slices.Contains(l.Buttons, "den") })
	if want := []string{"This TV", "living room", "den", "All TVs"}; !slices.Equal(l.Buttons, want) {
		t.Errorf("it offers %q, want %q", l.Buttons, want)
	}
	s.quit()
}
