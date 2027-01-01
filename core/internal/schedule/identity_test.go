package schedule

import "testing"

func TestSameIdentity(t *testing.T) {
	is := func(settings, host, mac string) string {
		return Identity{settings, []Target{{Type: "tv", Name: "den", Revision: host, MACRevision: mac}}}.String()
	}
	for _, c := range []struct {
		name, was, now string
		same, macs     bool
	}{
		{"nothing changed", is("s", "a", "m"), is("s", "a", "m"), true, true},
		{"nor with no MAC address", is("s", "a", ""), is("s", "a", ""), true, false},
		{"a MAC address learned", is("s", "a", ""), is("s", "a", "m"), true, false},
		{"a new address", is("s", "a", "m"), is("s", "b", "m"), true, true},
		{"a new address, and no MAC address before", is("s", "a", ""), is("s", "b", "m"), false, false},
		{"nor after", is("s", "a", "m"), is("s", "b", ""), false, false},
		{"another TV at the address", is("s", "a", "m"), is("s", "a", "n"), false, false},
		{"other settings", is("s", "a", "m"), is("r", "a", "m"), false, false},
		{"one device more", is("s", "a", "m"), Identity{"s", nil}.String(), false, false},
		{"unknown", "", "", false, false},
		{"unknown now", is("s", "a", "m"), "", false, false},
		{"not one", "x", "y", false, false},
	} {
		if same, macs := SameIdentity(c.was, c.now), SameMACs(c.was, c.now); same != c.same || macs != c.macs {
			t.Errorf("%s: the same %v, by MAC address %v", c.name, same, macs)
		}
	}
}
