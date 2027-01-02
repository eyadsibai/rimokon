//go:build linux

package linuxapp

import "testing"

// Enter in the remote's box ends what's typed there, and isn't OK on the TV too.
func TestEnterInTheBoxIsForTheBox(t *testing.T) {
	t.Parallel()
	s := newPerson(t, fakeStatus)
	s.pipeSays(`{"ready":true,"pad":"pointer","keyboard":true}`) // a text field is open on the TV
	s.opens()
	s.types("/ a b")
	s.does("typing", deed{sends: "text a, text b", shows: func(l looked) bool { return l.Typing }})
	s.types("⏎")
	s.does("Enter", deed{sends: "enter", shows: func(l looked) bool { return l.Typing }})
	if s.box() != "" {
		t.Errorf("after Enter the box still has %q", s.box())
	}
	s.types("Esc ⏎")
	s.does("Enter, out of the box", deed{sends: "key ENTER"})
}

// On a TV whose search Rimokon types into letter by letter, Enter only leaves the box.
func TestEnterAfterASearchLeavesTheBox(t *testing.T) {
	t.Parallel()
	s := newPerson(t, fakeStatus)
	s.pipeSays(`{"ready":true,"pad":"pointer","grid":"Prime Video"}`)
	s.opens()
	s.types("/ a ⏎")
	s.does("a letter, then Enter", deed{sends: "text a", shows: func(l looked) bool { return !l.Typing }})
}
