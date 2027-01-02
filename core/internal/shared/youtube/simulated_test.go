package youtube

import (
	"testing"
	"time"
)

// The simulated TV's lounge is for the tests alone: on this computer, by number, with the searches of
// the network off. Anything else leaves YouTube's own, and its waits.
func TestTheSimulatedLoungeIsForTests(t *testing.T) {
	const own = "https://www.youtube.com/api/lounge"
	for _, c := range []struct {
		at, noDiscovery string
		taken           bool
	}{
		{"http://127.0.0.1:1817/lounge", "1", true}, {"http://127.64.3.2:1817/lounge", "1", true}, {"http://[::1]:1817/lounge", "1", true},
		{"http://127.0.0.1:1817/lounge", "", false}, {"http://127.0.0.1:1817/lounge", "0", false},
		{"http://localhost:1817/lounge", "1", false}, {"http://192.0.2.7:1817/lounge", "1", false}, {"http://0.0.0.0/", "1", false},
		{"http://127.0.0.1.example.com/", "1", false}, {"http://127.0.0.1@example.com/", "1", false},
		{"https://127.0.0.1/", "1", false}, {"127.0.0.1:1817", "1", false}, {"http://%zz", "1", false}, {"", "1", false},
	} {
		t.Setenv("RIMOKON_TEST_LOUNGE_URL", c.at)
		t.Setenv("RIMOKON_NO_DISCOVERY", c.noDiscovery)
		want, wait := own, time.Minute
		if c.taken {
			want, wait = c.at, 6*time.Second
		}
		for pace, paced := range map[string]time.Duration{"0.1": wait, "": time.Minute, "0": time.Minute, "-1": time.Minute, "2": time.Minute, "nan": time.Minute, "fast": time.Minute} {
			t.Setenv("RIMOKON_TEST_YOUTUBE_PACE", pace)
			if got := Paced(time.Minute); got != paced {
				t.Errorf("%q, discovery off %q, pace %q: a minute is %v, want %v", c.at, c.noDiscovery, pace, got, paced)
			}
		}
		if got := lounge(); got != want {
			t.Errorf("%q, discovery off %q: the lounge is %s, want %s", c.at, c.noDiscovery, got, want)
		}
	}
}
