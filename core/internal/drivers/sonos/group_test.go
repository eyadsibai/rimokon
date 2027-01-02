//go:build linux || darwin

package sonos

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

func room(t *testing.T, name string) *sonos.Sim {
	t.Helper()
	s, err := sonos.Start(sonos.Options{Host: "127.0.0.1", Port: sonos.FreePort, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// called is the speaker that's set up as name at host, on a room's own port.
func called(name, host string, port int) *Speaker {
	return &Speaker{info: device.Info{Kind: "sonos", Name: name, Host: host}, addr: host, port: port}
}

func wantPlaces(t *testing.T, s *Speaker, others []device.Speaker, want ...device.GroupPlace) {
	t.Helper()
	if g, err := s.Group(t.Context(), others); err != nil || !reflect.DeepEqual(g.Places, want) || g.More != nil {
		t.Errorf("%+v %v, want %v", g, err, want)
	}
}

// byName has the host names of the tests lead to loopback, without asking for them.
func byName(t *testing.T) {
	t.Helper()
	before := dial
	t.Cleanup(func() { dial = before })
	dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && strings.HasSuffix(host, ".test") {
			addr = net.JoinHostPort("127.0.0.1", port)
		}
		return before(ctx, network, addr)
	}
}

// A speaker that's saved by a host name isn't at that address in the system's own list: it's asked who it is.
func TestGroupWithSpeakersSavedByName(t *testing.T) {
	defer func(wait time.Duration) { whoWait = wait }(whoWait)
	whoWait = time.Second
	byName(t)
	a, b := room(t, "Den"), room(t, "Kitchen")
	house := sonos.House(a, b)
	den, kitchen := called("den", "127.0.0.1", a.Port()), called("kitchen", "room.test", b.Port())
	gone := room(t, "Gone")
	off := called("off", "127.0.0.1", gone.Port())
	gone.Close()

	wantPlaces(t, den, []device.Speaker{kitchen, off}, device.Apart, device.Elsewhere)
	if err := kitchen.Join(t.Context(), called("den", "room.test", a.Port())); err != nil {
		t.Fatal(err)
	}
	if got := house.Groups(); got != "Den+Kitchen" {
		t.Errorf("the groups are %s", got)
	}
	wantPlaces(t, den, []device.Speaker{off, kitchen}, device.Elsewhere, device.Along)
	wantPlaces(t, kitchen, []device.Speaker{den}, device.Along)
	for _, c := range []struct {
		to   *Speaker
		want string
	}{{off, "off isn't in the same system as den, or it's off"}, {called("living", "room.test", a.Port()), "den and living are one speaker"}} {
		if err := den.Join(t.Context(), c.to); err == nil || err.Error() != c.want {
			t.Errorf("%v, want %s", err, c.want)
		}
	}
	if got := house.Groups(); got != "Den+Kitchen" {
		t.Errorf("a refusal changed the groups: %s", got)
	}
}

// A speaker that its system doesn't list isn't told to leave: nothing would say that it did.
func TestLeaveWhenTheSystemDoesntListIt(t *testing.T) {
	f := newFake(t)
	f.on("GetZoneGroupState", func(w http.ResponseWriter) {
		fmt.Fprintf(w, `<Envelope><Body><GetZoneGroupStateResponse><ZoneGroupState>%s</ZoneGroupState></GetZoneGroupStateResponse></Body></Envelope>`,
			html.EscapeString(`<ZoneGroupState><ZoneGroups><ZoneGroup Coordinator="RINCON_2"><ZoneGroupMember UUID="RINCON_2" Location="http://127.0.0.2:1400/xml/device_description.xml" ZoneName="Den"/></ZoneGroup></ZoneGroups></ZoneGroupState>`))
	})
	f.on("", func(w http.ResponseWriter) { fmt.Fprint(w, `<root><device><UDN>uuid:RINCON_1</UDN></device></root>`) })
	s := called("kitchen", "127.0.0.1", f.srv.Listener.Addr().(*net.TCPAddr).Port)
	_, err := s.Group(t.Context(), nil)
	for _, err := range []error{err, s.Leave(t.Context())} {
		if err == nil || err.Error() != "the Sonos group topology doesn't have this speaker" {
			t.Error(err)
		}
	}
	for _, r := range f.got {
		if r.action == "BecomeCoordinatorOfStandaloneGroup" {
			t.Error("it was told to leave")
		}
	}
}

// Whoever gives up while the system doesn't say yet that a group has changed hears just that, and not that the speaker
// didn't do it.
func TestGivenUpWhileAGroupChanges(t *testing.T) {
	a, b := room(t, "Den"), room(t, "Kitchen")
	house := sonos.House(a, b)
	house.Put("Den", "Kitchen")
	house.Stuck(true)
	kitchen := called("kitchen", "127.0.0.1", b.Port())
	for range 20 {
		ctx, cancel := context.WithCancel(t.Context())
		given := make(chan error, 1)
		go func() { given <- kitchen.Leave(ctx) }()
		for !strings.Contains(fmt.Sprint(b.State().Actions), "BecomeCoordinatorOfStandaloneGroup") {
			time.Sleep(time.Millisecond)
		}
		cancel()
		if err := <-given; !errors.Is(err, context.Canceled) {
			t.Fatalf("given up: %v", err)
		}
		if err := b.Set(map[string]any{"clear": true}); err != nil {
			t.Fatal(err)
		}
	}
}
