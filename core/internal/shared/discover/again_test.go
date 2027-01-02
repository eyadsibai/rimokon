package discover

import (
	"context"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
)

// lookFor asks the device at 127.77.0.3 as the multicast group, and one beside it that must hear nothing.
func lookFor(t *testing.T, ctx context.Context, reply string, is func(context.Context, string) bool) string {
	t.Helper()
	t.Setenv("RIMOKON_NO_DISCOVERY", "0")
	n := loopbackNet(t)
	port := device(t, "127.77.0.3", 0, func(int, []byte) []string { return []string{reply, reply} })
	device(t, "127.77.0.6", port, func(int, []byte) []string { t.Error("asked address by address"); return nil })
	s := quick(port, "ask")
	s.group = netip.AddrPortFrom(netip.MustParseAddr("127.77.0.3"), uint16(port))
	return lookAgain(ctx, []Network{n}, s, func(answer []byte) bool { return string(answer) != "noise" }, is)
}

func TestLookAgain(t *testing.T) {
	start := time.Now()
	if got := lookFor(t, context.Background(), "me",
		func(_ context.Context, host string) bool { return host == "127.77.0.3" }); got != "127.77.0.3" {
		t.Errorf("found %q", got)
	}
	if d := time.Since(start); d >= againFor {
		t.Errorf("it went on for %v after the TV was found", d)
	}
}

// Something that isn't the one is asked once, however often it answers.
func TestLookAgainForAnother(t *testing.T) {
	var mu sync.Mutex
	asked := 0
	ctx, stop := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer stop()
	is := func(context.Context, string) bool { mu.Lock(); defer mu.Unlock(); asked++; return false }
	if got := lookFor(t, ctx, "other", is); got != "" || asked != 1 {
		t.Errorf("found %q, asked %d times", got, asked)
	}
}

// One that answers the search and then doesn't say who it is doesn't hold the command up.
func TestLookAgainEnds(t *testing.T) {
	start := time.Now()
	hangs := func(ctx context.Context, _ string) bool { <-ctx.Done(); return false }
	if got := lookFor(t, context.Background(), "me", hangs); got != "" {
		t.Errorf("found %q", got)
	}
	if d := time.Since(start); d > againFor+3*time.Second {
		t.Errorf("it took %v", d)
	}
}

func TestSamsungAgainWhenOff(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "1")
	if got := SamsungAgain(context.Background(), func(context.Context, string) bool { t.Error("asked"); return true }); got != "" {
		t.Errorf("found %q", got)
	}
}

// What isn't an answer to the question isn't asked.
func TestLookAgainLeavesNoiseAlone(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer stop()
	is := func(context.Context, string) bool { t.Error("asked"); return true }
	if got := lookFor(t, ctx, "noise", is); got != "" {
		t.Errorf("found %q", got)
	}
}

func TestAgainWhenOff(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "1")
	is := func(context.Context, string) bool { t.Error("asked"); return true }
	for name, got := range map[string]string{"androidtv": AndroidTVAgain(context.Background(), is), "cast": CastAgain(context.Background(), is),
		"lg":       LGAgain(context.Background(), "LGwebOSTV.local", is),
		"speaker":  SpeakerAgain(context.Background(), "ssdp:all", is),
		"renderer": RendererAgain(context.Background(), func(ctx context.Context, host, _ string) bool { return is(ctx, host) })} {
		if got != "" {
			t.Errorf("%s: found %q", name, got)
		}
	}
}

// However many answer, only so many are asked whether they're the one.
func TestLookAgainAsksSoMany(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "0")
	var mu sync.Mutex
	asked := 0
	all := make([]string, 0, maxAgain+8)
	for i := range maxAgain + 8 {
		all = append(all, fmt.Sprintf("192.0.2.%d", i+1))
	}
	got := askThem(context.Background(), func(_ context.Context, answered func(netip.Addr, []byte)) {
		for _, a := range all {
			answered(netip.MustParseAddr(a), nil)
		}
	}, nil, func(context.Context, string, []byte) bool { mu.Lock(); defer mu.Unlock(); asked++; return false })
	if got != "" || asked != maxAgain {
		t.Errorf("found %q, asked %d", got, asked)
	}
}

// The name leads to one of them only, and the search to all. Neither holds the other up.
func TestNamedAgain(t *testing.T) {
	const searched, named = "127.77.0.3", "127.77.0.4"
	for name, tc := range map[string]struct {
		lookup string // avahi-resolve
		is     string // the one that's looked for
		soon   bool
	}{
		"the search finds it, and the name leads to another": {"echo 'a.local\t" + named + "'", searched, true},
		"the search finds it, and the lookup hangs":          {"read line < \"$HANGS\"", searched, true},
		"the name leads to it":                               {"echo 'a.local\t" + named + "'", named, true},
		"the name leads to no address":                       {"echo 'a.local\tnowhere'", named, false},
		"neither finds it, and the lookup hangs":             {"read line < \"$HANGS\"", named, false},
	} {
		t.Run(name, func(t *testing.T) {
			n := loopbackNet(t)
			t.Setenv("RIMOKON_NO_DISCOVERY", "0")
			hangs := filepath.Join(t.TempDir(), "pipe") // nobody writes to it
			if err := syscall.Mkfifo(hangs, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HANGS", hangs)
			stub(t, "avahi-resolve", tc.lookup+"\n")
			port := device(t, searched, 0, func(int, []byte) []string { return []string{"me"} })
			s := quick(port, "ask")
			s.group = netip.AddrPortFrom(netip.MustParseAddr(searched), uint16(port))
			want := ""
			if tc.soon {
				want = tc.is
			}
			start := time.Now()
			got := namedAgain(t.Context(), "a.local", []Network{n}, s, func(_ context.Context, host string) bool { return host == tc.is })
			took := time.Since(start)
			if got != want || tc.soon && took >= againFor || took > againFor+3*time.Second {
				t.Errorf("found %q after %v, want %q", got, took, want)
			}
		})
	}
}

// The name is looked up too on a computer that has no network to search.
func TestNamedAgainWithoutANetwork(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "0") // avahi-resolve is the stub below: nothing goes out
	stub(t, "avahi-resolve", "echo 'a.local\t127.77.0.4'\n")
	is := func(_ context.Context, host string) bool { return host == "127.77.0.4" }
	if got := namedAgain(t.Context(), "a.local", nil, quick(9, "ask"), is); got != "127.77.0.4" {
		t.Errorf("found %q", got)
	}
}

// A search reads all answers into the same place, and each is looked at while the next ones come.
func TestAskThemKeepsEachAnswer(t *testing.T) {
	next := make(chan struct{})
	got := askThem(t.Context(), func(_ context.Context, answered func(netip.Addr, []byte)) {
		place := []byte("the first")
		answered(netip.MustParseAddr("127.77.0.3"), place)
		copy(place, "another")
		close(next)
	}, nil, func(_ context.Context, _ string, answer []byte) bool { <-next; return string(answer) == "the first" })
	if got != "127.77.0.3" {
		t.Errorf("found %q", got)
	}
}

// An answer says where the description is. One that doesn't is passed over, and the next from that address counts.
func TestDescribedAgain(t *testing.T) {
	n := loopbackNet(t)
	t.Setenv("RIMOKON_NO_DISCOVERY", "0")
	port := device(t, "127.77.0.3", 0, func(int, []byte) []string {
		return []string{"HTTP/1.1 200 OK\r\nST: a\r\n\r\n", "HTTP/1.1 200 OK\r\nLocation: http://127.77.0.3:7676/dmr.xml\r\nST: a\r\n\r\n"}
	})
	s := quick(port, "ask")
	s.group = netip.AddrPortFrom(netip.MustParseAddr("127.77.0.3"), uint16(port))
	var at []string
	got := describedAgain(t.Context(), []Network{n}, s, func(_ context.Context, host, description string) bool {
		at = append(at, host+" "+description)
		return true
	})
	if got != "127.77.0.3" || !slices.Equal(at, []string{"127.77.0.3 http://127.77.0.3:7676/dmr.xml"}) {
		t.Errorf("found %q, asked %q", got, at)
	}
}
