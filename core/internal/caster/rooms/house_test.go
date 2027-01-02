//go:build linux || darwin

package rooms

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/device"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/sonos"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// home is a system of Sonos rooms, each at an address of its own, as they have one port.
type home struct {
	t     *testing.T
	house *House
	sonos *sonos.Household
	sims  map[string]*sonos.Sim
	file  string
	lines []string // the log's
}

// newHome has these rooms on their own, and nothing plays.
func newHome(t *testing.T, names ...string) *home {
	t.Helper()
	t.Parallel()
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	h := &home{t: t, sims: map[string]*sonos.Sim{}, file: filepath.Join(t.TempDir(), "rooms.json")}
	var all []*sonos.Sim
	for _, name := range names {
		s, err := sonos.Start(sonos.Options{Host: contract.Loopback(t, port), Port: port, Name: strings.ToUpper(name[:1]) + name[1:]})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		h.sims[name], all = s, append(all, s)
		h.set(name, "playback", "STOPPED")
	}
	h.sonos = sonos.House(all...)
	h.open()
	return h
}

// open is a new service, which has what the one before has left.
func (h *home) open() {
	h.house = Open(h.file, func(level, line string) { h.lines = append(h.lines, level+" "+line) })
}

// newHouseOf is another system of Sonos rooms beside it.
func newHouseOf(h *home, name string) *sonos.Household {
	h.t.Helper()
	s, err := sonos.Start(sonos.Options{Host: contract.Loopback(h.t, port), Port: port, Name: strings.ToUpper(name[:1]) + name[1:]})
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { s.Close() })
	h.sims[name] = s
	return sonos.House(s)
}

func (h *home) set(name, what string, to any) {
	h.t.Helper()
	if err := h.sims[name].Set(map[string]any{what: to}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) speaker(name string) device.SpeakerConfig {
	return device.SpeakerConfig{Name: name, Kind: "sonos", Host: h.sims[name].Host(), Given: true}
}

// wish is to play in these rooms, whatever that changes.
func (h *home) wish(names ...string) Wish {
	w := Wish{Yes: Anything}
	for _, name := range names {
		w.Named = append(w.Named, h.speaker(name))
	}
	return w
}

func (h *home) take(w Wish) (*Group, int, error) {
	stay := h.house.Arrive()
	g, err := h.house.Take(h.t.Context(), stay, w)
	return g, stay, err
}

func (h *home) takes(names ...string) (*Group, int) {
	h.t.Helper()
	g, stay, err := h.take(h.wish(names...))
	if err != nil {
		h.t.Fatal(err)
	}
	return g, stay
}

func (h *home) leaves(stay int, words ...string) {
	h.t.Helper()
	back := h.house.Leave(h.t.Context(), stay)
	if back.Err != nil || strings.Join(back.Words, "|") != strings.Join(words, "|") {
		h.t.Errorf("leaving: %q, %v, want %q", back.Words, back.Err, words)
	}
}

func (h *home) groups(want string) {
	h.t.Helper()
	if got := h.sonos.Groups(); got != want {
		h.t.Errorf("the groups are %s, want %s", got, want)
	}
}

// noRecord is for when nothing is left to put back.
func (h *home) noRecord() {
	h.t.Helper()
	if data, err := os.ReadFile(h.file); err == nil || h.house.Names() != nil {
		h.t.Errorf("there's still a record: %s, %v", data, h.house.Names())
	}
}

// told is what a room was told to do, since the last time.
func (h *home) told(name string) string {
	h.t.Helper()
	var all []string
	for _, a := range h.sims[name].State().Actions {
		if !strings.HasPrefix(a.Action, "Get") {
			all = append(all, a.Action)
		}
	}
	h.set(name, "clear", true)
	return strings.Join(all, " ")
}

// songs is the address of a song, on a server of its own.
func songs(t *testing.T) (address string) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Length", "1000")
		if r.Method == http.MethodGet {
			w.Write(make([]byte, 1000))
		}
	}))
	t.Cleanup(s.Close)
	return s.URL + "/song.mp3"
}

// plays has the group play a song, and waits until it does.
func (h *home) plays(g *Group) {
	h.t.Helper()
	ctx := h.t.Context()
	if err := g.Hand(ctx, device.Sound{URL: songs(h.t), Title: "Song", MIME: "audio/mpeg", Length: time.Hour}); err != nil {
		h.t.Fatal(err)
	}
	if err := g.Leader().Play(ctx); err != nil {
		h.t.Fatal(err)
	}
	h.until(func() bool {
		p, whose, err := g.Playing(ctx)
		return err == nil && whose == Ours && p.State == "PLAYING"
	})
}

func (h *home) until(done func() bool) {
	h.t.Helper()
	for end := time.Now().Add(10 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			h.t.Fatal("it didn't come to that")
		}
	}
}

func TestRoomsPlayTogetherForACastAndGoBack(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before        [][]string
		named         []string
		then, told    string // what a room that wasn't named hears: nothing, ever
		changesNobody bool
	}{
		{name: "one", named: []string{"kitchen"}, then: "Bath, Den, Kitchen, Office", changesNobody: true},
		{name: "two", named: []string{"kitchen", "bath"}, then: "Den, Kitchen+Bath, Office"},
		{name: "out of a group", before: [][]string{{"Den", "Kitchen"}}, named: []string{"kitchen"}, then: "Bath, Den, Kitchen, Office"},
		{name: "out of two groups", before: [][]string{{"Den", "Kitchen"}, {"Office", "Bath"}}, named: []string{"kitchen", "bath"}, then: "Den, Kitchen+Bath, Office"},
		{name: "the one that leads others", before: [][]string{{"Kitchen", "Den", "Office"}}, named: []string{"kitchen", "bath"}, then: "Bath+Kitchen, Den+Office"},
		{name: "already together", before: [][]string{{"Kitchen", "Bath"}}, named: []string{"bath", "kitchen"}, then: "Den, Kitchen+Bath, Office", changesNobody: true},
		{name: "one more to them", before: [][]string{{"Kitchen", "Bath"}}, named: []string{"den", "bath", "kitchen"}, then: "Kitchen+Bath+Den, Office"},
		{name: "two groups become one", before: [][]string{{"Den", "Kitchen"}, {"Office", "Bath"}}, named: []string{"den", "bath", "kitchen", "office"}, then: "Den+Kitchen+Bath+Office"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHome(t, "den", "kitchen", "office", "bath")
			for _, group := range tc.before {
				h.sonos.Put(group...)
			}
			before := h.sonos.Groups()
			g, stay := h.takes(tc.named...)
			h.groups(tc.then)
			if got := g.Names(); !reflect.DeepEqual(got, tc.named) {
				t.Errorf("the names are %q", got)
			}
			if tc.changesNobody {
				h.noRecord()
			}
			along, err := g.Along(t.Context())
			if err != nil || len(along) != len(tc.named) {
				t.Errorf("%v play along, %v", along, err)
			}
			h.plays(g)
			h.leaves(stay)
			if got, want := rooms(h.sonos.Groups()), rooms(before); got != want {
				t.Errorf("the groups are %s, were %s", got, want)
			}
			h.noRecord()
			for name := range h.sims {
				if !strings.Contains(strings.Join(tc.named, " "), name) && h.told(name) != "" {
					t.Errorf("%s was told something, and wasn't named", name)
				}
			}
			if len(h.lines) > 0 {
				t.Errorf("the log has %q", h.lines)
			}
		})
	}
}

// rooms is who plays with whom, whoever leads them.
func rooms(text string) string {
	var g groups
	for _, group := range strings.Split(text, ", ") {
		g = append(g, strings.Split(group, "+"))
	}
	return g.asSets()
}

func TestNothingChangesWithoutAYes(t *testing.T) {
	h := newHome(t, "den", "kitchen", "office", "bath")
	h.sonos.Put("Den", "Kitchen")
	h.set("office", "playback", "PLAYING")
	for _, tc := range []struct {
		name  string
		named []string
		want  Preview
		lines string
	}{
		{"one on its own", []string{"bath"}, Preview{Rooms: []string{"bath"}}, ""},
		{"one out of a group", []string{"kitchen"},
			Preview{Rooms: []string{"kitchen"}, Groups: true, Leaves: []Leaving{{[]string{"kitchen"}, []string{"Den"}}}},
			"kitchen leaves Den, which goes on without it."},
		{"two that are on their own", []string{"kitchen", "den"}, Preview{Rooms: []string{"kitchen", "den"}}, ""},
		{"one that plays", []string{"office"}, Preview{Rooms: []string{"office"}, Stops: []string{"office"}},
			"Something else plays in office now, and that stops."},
		{"all of that", []string{"bath", "den", "office"},
			Preview{Rooms: []string{"bath", "den", "office"}, Groups: true, Leaves: []Leaving{{[]string{"den"}, []string{"Kitchen"}}}, Stops: []string{"office"}},
			"bath, den and office play together until this is over.|den leaves Kitchen, which goes on without it.|Something else plays in office now, and that stops."},
	} {
		w := h.wish(tc.named...)
		w.Yes = ""
		p, err := h.house.Preview(t.Context(), w)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if got := strings.Join(p.Lines(), "|"); got != tc.lines || (p.Key == "") != (tc.lines == "") {
			t.Errorf("%s: %q with the key %q, want %q", tc.name, got, p.Key, tc.lines)
		}
		tc.want.Key, tc.want.Leads, tc.want.Addresses, tc.want.groups = p.Key, p.Leads, p.Addresses, p.groups
		for _, list := range []*[]string{&tc.want.Stops, &tc.want.Without} {
			*list = append([]string{}, *list...)
		}
		tc.want.Leaves = append([]Leaving{}, tc.want.Leaves...)
		if !reflect.DeepEqual(*p, tc.want) {
			t.Errorf("%s: %+v, want %+v", tc.name, *p, tc.want)
		}
		for _, yes := range []string{"", "another"} {
			w.Yes = yes
			_, stay, err := h.take(w)
			var asks *Asks
			if errors.As(err, &asks) != (p.Key != "") || asks == nil && err != nil {
				t.Errorf("%s, with the yes %q: %v", tc.name, yes, err)
			}
			if asks != nil && (asks.Key != p.Key || !strings.HasSuffix(asks.Error(), "To go on, add --yes")) {
				t.Errorf("%s: %q, %q", tc.name, asks.Key, asks.Error())
			}
			h.leaves(stay)
		}
		h.groups("Bath, Den+Kitchen, Office")
		for name := range h.sims {
			if told := h.told(name); told != "" {
				t.Errorf("%s: %s was told to %s", tc.name, name, told)
			}
		}
		w.Yes = p.Key
		g, stay, err := h.take(w)
		if err != nil {
			t.Fatalf("%s, with a yes to just that: %v", tc.name, err)
		}
		if again := len(tc.want.Stops) == 0; (g.Key == p.Key) != again { // what stops has to be asked each time
			t.Errorf("%s: the yes is %q the next time, and was %q", tc.name, g.Key, p.Key)
		}
		h.leaves(stay)
		for name := range h.sims {
			h.told(name)
		}
		if got := rooms(h.sonos.Groups()); got != rooms("Bath, Den+Kitchen, Office") {
			t.Errorf("%s: then the groups are %s", tc.name, got)
		}
	}
	h.noRecord()
}

func TestAYesIsToOneChangeOnly(t *testing.T) {
	h := newHome(t, "den", "kitchen", "office")
	w := h.wish("kitchen", "office")
	p, err := h.house.Preview(t.Context(), w)
	if err != nil {
		t.Fatal(err)
	}
	h.sonos.Put("Den", "Kitchen") // somebody does that in the Sonos app meanwhile
	w.Yes = p.Key
	_, stay, err := h.take(w)
	var asks *Asks
	if !errors.As(err, &asks) || len(asks.Leaves) != 1 {
		t.Errorf("with a yes to something else: %v", err)
	}
	h.groups("Den+Kitchen, Office")
	h.leaves(stay)
}

func TestSpeakersThatCantPlayAlong(t *testing.T) {
	h := newHome(t, "den", "kitchen", "office", "bath")
	h.sims["bath"].Close()
	for _, tc := range []struct{ named, err string }{
		{"kitchen bath", "bath: no answer from the Sonos at "},
		{"bath", "no answer from the Sonos at "},
	} {
		if _, err := h.house.Preview(t.Context(), h.wish(strings.Fields(tc.named)...)); err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%s: %v, want %q", tc.named, err, tc.err)
		}
	}
	w := h.wish("bath", "kitchen", "office")
	w.All = true
	p, err := h.house.Preview(t.Context(), w)
	if err != nil || !reflect.DeepEqual(p.Rooms, []string{"kitchen", "office"}) || !reflect.DeepEqual(p.Without, []string{"bath"}) {
		t.Errorf("all that there are: %+v, %v", p, err)
	}
	other := newHouseOf(h, "garage")
	if _, err := h.house.Preview(t.Context(), h.wish("kitchen", "garage")); err == nil || err.Error() != "garage isn't in the same system as kitchen, or it's off" {
		t.Errorf("in two systems: %v", err)
	}
	if got := other.Groups(); got != "Garage" {
		t.Errorf("the other system is %s", got)
	}
	h.sonos.Pair("Den", "Office")
	if _, err := h.house.Preview(t.Context(), h.wish("office")); err == nil || !strings.Contains(err.Error(), "office is part of another speaker's room") {
		t.Errorf("half a pair: %v", err)
	}
	if p, err := h.house.Preview(t.Context(), h.wish("kitchen", "kitchen")); err != nil || len(p.Rooms) != 1 || p.Key != "" {
		t.Errorf("one room that was named twice: %+v, %v", p, err)
	}
}

// In a home with two systems, a cast on all the speakers goes to the same one each time: that of the first speaker that's there.
func TestAllTheSpeakersOfTwoSystems(t *testing.T) {
	h := newHome(t, "den", "kitchen")
	newHouseOf(h, "garage")
	w := h.wish("garage", "den", "kitchen")
	w.All = true
	all := func(rooms, without string) {
		t.Helper()
		p, err := h.house.Preview(t.Context(), w)
		if err != nil || strings.Join(p.Rooms, " ") != rooms || strings.Join(p.Without, " ") != without {
			t.Fatalf("%+v, %v, want %s", p, err, rooms)
		}
	}
	for range 10 {
		all("garage", "den kitchen")
	}
	h.set("garage", "silent", []any{"*"})
	all("den kitchen", "garage")
}

// A room that doesn't join leaves the others as they were, and so does one that says yes and doesn't do it.
func TestACastThatCantStartPutsTheGroupsBack(t *testing.T) {
	for _, tc := range []struct {
		name   string
		breaks func(h *home)
		mends  func(h *home)
	}{
		{"refuses", func(h *home) { h.set("bath", "errors", map[string]any{"SetAVTransportURI": 800}) }, func(*home) {}},
		{"only says so", func(h *home) { h.sonos.Stuck(true) }, func(h *home) { h.sonos.Stuck(false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHome(t, "den", "kitchen", "office", "bath")
			h.sonos.Put("Den", "Kitchen")
			if tc.name == "only says so" {
				h.sonos.Put("Kitchen")
				h.sonos.Put("Den", "Office")
			}
			before := h.sonos.Groups()
			tc.breaks(h)
			_, stay, err := h.take(h.wish("kitchen", "office", "bath"))
			if err == nil {
				t.Fatal("it says that they play together")
			}
			if h.house.Names() == nil {
				t.Error("there's no record of what was changed")
			}
			tc.mends(h)
			h.leaves(stay)
			if got := h.sonos.Groups(); rooms(got) != rooms(before) {
				t.Errorf("the groups are %s, were %s", got, before)
			}
			h.noRecord()
		})
	}
}

func TestWhatSomebodyDidMeanwhileStays(t *testing.T) {
	for _, tc := range []struct {
		name  string
		does  func(h *home, g *Group)
		then  string
		words []string
	}{
		{"took a room out", func(h *home, g *Group) { h.plays(g); h.sonos.Put("Kitchen") }, "Bath, Den+Kitchen, Office",
			[]string{"bath stays as it is, as somebody has changed its group since."}},
		{"took them apart before anything played", func(h *home, g *Group) { h.sonos.Put("Kitchen") }, "Bath, Den, Kitchen, Office",
			[]string{"kitchen and bath stay as they are, as somebody has changed their groups since."}},
		{"put another one with them", func(h *home, g *Group) { h.sonos.Put("Kitchen", "Bath", "Den") }, "Kitchen+Bath+Den, Office",
			[]string{"kitchen and bath stay as they are, as somebody has changed their groups since."}},
		{"changed the group that one came from", func(h *home, g *Group) { h.sonos.Put("Office", "Den") }, "Bath, Kitchen, Office+Den",
			[]string{"kitchen and bath play on their own now, as the groups that they were in have changed."}},
		{"plays something else there", func(h *home, g *Group) {
			h.plays(g)
			h.sonos.Queue("Kitchen")
		}, "Den, Kitchen+Bath, Office", []string{"kitchen and bath stay together, as something else plays there now."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHome(t, "den", "kitchen", "office", "bath")
			h.sonos.Put("Den", "Kitchen")
			h.sonos.Put("Office", "Bath")
			g, stay := h.takes("kitchen", "bath")
			tc.does(h, g)
			h.leaves(stay, tc.words...)
			h.groups(tc.then)
			h.noRecord()
		})
	}
}

func TestAnotherOneLeadsWhenTheFirstIsTakenOut(t *testing.T) {
	h := newHome(t, "den", "kitchen", "office")
	g, stay := h.takes("den", "kitchen", "office")
	h.plays(g)
	den, err := device.OpenSpeaker(h.speaker("den"))
	if err != nil {
		t.Fatal(err)
	}
	if err := den.(device.SpeakerGrouper).Leave(t.Context()); err != nil { // as from the Sonos app
		t.Fatal(err)
	}
	h.groups("Den, Kitchen+Office")
	h.until(func() bool {
		p, whose, err := g.Playing(t.Context())
		return err == nil && whose == Ours && p.State == "PLAYING"
	})
	along, err := g.Along(t.Context())
	if err != nil || !reflect.DeepEqual(along, []string{"kitchen", "office"}) {
		t.Errorf("%v play along, %v", along, err)
	}
	h.told("den")
	if err := g.Leader().Stop(t.Context()); err != nil {
		t.Error(err)
	}
	if told := h.told("den"); told != "" {
		t.Errorf("den was told to %s", told)
	}
	h.leaves(stay) // (den is on its own, as it was)
	h.groups("Den, Kitchen, Office")
}

// A service that's killed leaves the rooms as they are. The next one puts them back, and stops what still plays of it.
func TestTheNextServicePutsThemBack(t *testing.T) {
	h := newHome(t, "den", "kitchen", "bath")
	h.sonos.Put("Den", "Kitchen")
	g, _ := h.takes("kitchen", "bath")
	h.plays(g)
	if got := Left(h.file); !reflect.DeepEqual(got, []string{"kitchen", "bath"}) {
		t.Errorf("the record has %q", got)
	}
	h.open()
	if h.house.Due(time.Now()) {
		t.Error("it's due at once: the command that started the service may be for the same rooms")
	}
	if !h.house.Due(time.Now().Add(startsAgain)) {
		t.Error("it isn't due")
	}
	if back := h.house.Return(t.Context()); back.Err != nil || back.Words != nil {
		t.Errorf("putting them back: %+v", back)
	}
	h.groups("Bath, Den+Kitchen")
	if s := h.sims["kitchen"].State(); s.Playback != "STOPPED" {
		t.Errorf("kitchen is %s", s.Playback)
	}
	h.noRecord()
	if h.house.Due(time.Now().Add(time.Hour)) {
		t.Error("it's still due")
	}
	// Somebody else's sound isn't this cast's
	g, _ = h.takes("kitchen", "bath")
	h.plays(g)
	h.sonos.Queue("Kitchen")
	h.open()
	if back := h.house.Return(t.Context()); back.Err != nil || len(back.Words) != 1 || !strings.Contains(back.Words[0], "something else plays there") {
		t.Errorf("with something else on: %+v", back)
	}
	if s := h.sims["kitchen"].State(); s.Playback != "PLAYING" {
		t.Errorf("kitchen is %s, and played something else", s.Playback)
	}
	h.noRecord()
}

// While no speaker answers, the record stays, and it's tried again.
func TestItsTriedAgainWhenNobodyAnswers(t *testing.T) {
	h := newHome(t, "den", "kitchen")
	_, stay := h.takes("den", "kitchen")
	for _, name := range []string{"den", "kitchen"} {
		h.set(name, "silent", []any{"*"})
	}
	if back := h.house.Leave(t.Context(), stay); back.Err == nil {
		t.Errorf("leaving: %+v", back)
	}
	if h.house.Names() == nil || h.house.Due(time.Now()) || !h.house.Due(time.Now().Add(triesAgain)) {
		t.Error("it isn't to be tried again in a minute")
	}
	for _, name := range []string{"den", "kitchen"} {
		h.set(name, "silent", []any{})
	}
	if back := h.house.Return(t.Context()); back.Err != nil {
		t.Error(back.Err)
	}
	h.groups("Den, Kitchen")
	h.noRecord()
}

// A room that refuses to go back is said, and those that belong with it wait for it: it's tried again for all of them.
func TestARoomThatRefusesKeepsItsGroupWaiting(t *testing.T) {
	h := newHome(t, "den", "kitchen", "office", "bath", "hall")
	h.sonos.Put("Den", "Kitchen", "Office")
	h.sonos.Put("Bath", "Hall")
	_, stay := h.takes("den", "kitchen", "office", "bath", "hall")
	h.groups("Den+Kitchen+Office+Hall+Bath")
	h.set("bath", "errors", map[string]any{"BecomeCoordinatorOfStandaloneGroup": 800})
	if back := h.house.Leave(t.Context(), stay); back.Err == nil || !strings.Contains(back.Err.Error(), "800") {
		t.Errorf("leaving: %+v", back)
	}
	h.set("bath", "errors", map[string]any{})
	h.leaves(stay)
	if got := rooms(h.sonos.Groups()); got != rooms("Den+Kitchen+Office, Bath+Hall") {
		t.Errorf("in the end: %s", got)
	}
	h.noRecord()
}

// What a speaker that didn't answer has kept of one cast isn't forgotten when the next one comes: it goes back after that one.
func TestWhatOneCastHasLeftGoesBackAfterTheNext(t *testing.T) {
	for _, next := range []string{"den", "kitchen", "kitchen den", "office den", "office"} {
		t.Run(next, func(t *testing.T) {
			h := newHome(t, "den", "kitchen", "office", "bath")
			h.sonos.Put("Office", "Bath")
			_, stay := h.takes("kitchen", "bath")
			h.groups("Den, Kitchen+Bath, Office")
			refuses := map[string]any{"SetAVTransportURI": 800, "BecomeCoordinatorOfStandaloneGroup": 800}
			h.set("bath", "errors", refuses)
			if back := h.house.Leave(t.Context(), stay); back.Err == nil {
				t.Fatalf("leaving: %+v", back)
			}
			_, stay = h.takes(strings.Fields(next)...)
			if got := h.house.Names(); !within([]string{"kitchen", "bath"}, got) {
				t.Errorf("the speakers whose groups are changed are %q", got)
			}
			h.set("bath", "errors", map[string]any{})
			h.leaves(stay)
			if got := rooms(h.sonos.Groups()); got != rooms("Den, Kitchen, Office+Bath") {
				t.Errorf("in the end: %s", got)
			}
			h.noRecord()
		})
	}
}

// A room that doesn't go back waits for the next try, which may come half an hour later. What somebody does until then stays
// as well, also when another cast has come in between.
func TestWhatSomebodyDidWhileARoomWaits(t *testing.T) {
	const join, leave = "SetAVTransportURI", "BecomeCoordinatorOfStandaloneGroup"
	const stays = "bath stays as it is, as somebody has changed its group since."
	for _, tc := range []struct {
		name, before string
		casts        []string // one in the place of the other
		refuses      string   // the bath, from the first one's end on
		then         string   // what somebody puts together
		want, words  string
	}{
		{"takes it out", "Office Bath", []string{"kitchen bath"}, join, "Bath", "Bath, Den, Hall, Kitchen, Office", stays},
		{"takes it out after another cast", "Office Bath", []string{"kitchen bath", "den hall"}, join, "Bath", "Bath, Den, Hall, Kitchen, Office", stays},
		{"takes it out after one that it refused", "Office Bath", []string{"kitchen bath", "den bath"}, join, "Bath", "Bath, Den, Hall, Kitchen, Office", stays},
		{"puts it with a room of the first cast", "", []string{"kitchen office bath", "den bath"}, leave, "Office Bath", "Den, Hall, Kitchen, Office+Bath", stays},
		{"splits the group that waits for it", "Hall Den Bath", []string{"kitchen den bath"}, join, "Hall", "Bath, Den, Hall, Kitchen, Office",
			"bath plays on its own now, as the group that it was in has changed."},
	} {
		for how, fault := range map[string]any{"errors": 800, "garbled": "hangup"} {
			t.Run(tc.name+", "+how, func(t *testing.T) {
				h := newHome(t, "den", "hall", "kitchen", "office", "bath")
				if tc.before != "" {
					h.sonos.Put(strings.Fields(tc.before)...)
				}
				_, stay := h.takes(strings.Fields(tc.casts[0])...)
				h.set("bath", how, map[string]any{tc.refuses: fault})
				for _, next := range tc.casts[1:] {
					_, stay, _ = h.take(h.wish(strings.Fields(next)...))
				}
				if back := h.house.Leave(t.Context(), stay); back.Err == nil {
					t.Fatalf("leaving: %+v", back)
				}
				h.set("bath", how, map[string]any{})
				h.sonos.Put(strings.Fields(tc.then)...)
				h.leaves(stay, tc.words)
				h.groups(tc.want)
				h.noRecord()
			})
		}
	}
}

func TestACastThatTakesThePlaceOfAnother(t *testing.T) {
	h := newHome(t, "den", "kitchen", "office", "bath")
	h.sonos.Put("Den", "Kitchen")
	g, first := h.takes("kitchen", "bath")
	h.plays(g)
	for name := range h.sims {
		h.told(name)
	}
	// The same rooms again: nothing changes, and there's nothing to ask
	p, err := h.house.Preview(t.Context(), h.wish("bath", "kitchen"))
	if err != nil || p.Key != "" {
		t.Errorf("the same rooms: %+v, %v", p, err)
	}
	_, second := h.takes("bath", "kitchen")
	for _, name := range []string{"kitchen", "bath"} {
		if told := h.told(name); told != "" {
			t.Errorf("for the same rooms, %s was told to %s", name, told)
		}
	}
	h.leaves(first) // it's over, but the other one isn't
	h.groups("Bath+Kitchen, Den, Office")
	// Other rooms: these go back before those are put together, and that's what is asked
	p, err = h.house.Preview(t.Context(), h.wish("kitchen", "office"))
	if err != nil || !reflect.DeepEqual(p.Leaves, []Leaving{{[]string{"kitchen"}, []string{"Den"}}}) || len(p.Stops) > 0 {
		t.Errorf("other rooms: %+v, %v", p, err)
	}
	h.groups("Bath+Kitchen, Den, Office")
	w := h.wish("kitchen", "office")
	w.Yes = p.Key
	_, third, err := h.take(w)
	if err != nil {
		t.Fatal(err)
	}
	h.groups("Bath, Den, Office+Kitchen")
	h.leaves(second)
	h.groups("Bath, Den, Office+Kitchen")
	h.leaves(third)
	h.groups("Bath, Den+Kitchen, Office")
	h.noRecord()
}

// A yes to what a cast changes that takes the place of another one counts, whatever the group plays that a room came from.
func TestAYesToACastThatTakesThePlaceOfAnother(t *testing.T) {
	h := newHome(t, "den", "kitchen", "office", "bath")
	h.sonos.Put("Den", "Kitchen")
	h.sonos.Queue("Den")
	g, _ := h.takes("kitchen", "bath")
	h.plays(g)
	w := h.wish("kitchen", "office")
	p, err := h.house.Preview(t.Context(), w)
	if err != nil || p.Key == "" {
		t.Fatalf("%+v, %v", p, err)
	}
	w.Yes = p.Key
	_, stay, err := h.take(w)
	if err != nil {
		t.Errorf("with a yes to %q: %v", p.Lines(), err)
	}
	h.leaves(stay)
	h.groups("Bath, Den+Kitchen, Office")
}

// One that's given up while it changes the groups has them put back by whoever comes next, or when it's over.
func TestACastThatsGivenUpHalfway(t *testing.T) {
	for _, next := range []string{"nobody", "the same rooms", "other rooms"} {
		t.Run(next, func(t *testing.T) {
			h := newHome(t, "den", "kitchen", "office", "bath")
			h.sonos.Put("Den", "Kitchen")
			h.sonos.Put("Office", "Bath")
			ctx, cancel := context.WithCancel(t.Context())
			h.set("bath", "silent", []any{"SetAVTransportURI"})
			stay := h.house.Arrive()
			given := make(chan error, 1)
			go func() {
				_, err := h.house.Take(ctx, stay, h.wish("kitchen", "bath"))
				given <- err
			}()
			h.until(func() bool { return strings.HasPrefix(h.sonos.Groups(), "Den, Kitchen") })
			cancel()
			if err := <-given; !errors.Is(err, context.Canceled) {
				t.Errorf("given up: %v", err)
			}
			h.set("bath", "silent", []any{})
			switch next {
			case "nobody":
				h.leaves(stay)
				h.groups("Den+Kitchen, Office+Bath")
				h.noRecord()
				return
			case "the same rooms":
				_, stay = h.takes("kitchen", "bath")
				h.groups("Den, Kitchen+Bath, Office")
			case "other rooms":
				_, stay = h.takes("office")
				h.groups("Bath, Den+Kitchen, Office")
			}
			h.leaves(stay)
			if got := rooms(h.sonos.Groups()); got != rooms("Den+Kitchen, Office+Bath") {
				t.Errorf("in the end: %s", got)
			}
			h.noRecord()
		})
	}
}

// Each speaker knows of a change at another moment, and none of them at once.
func TestSpeakersThatKnowLater(t *testing.T) {
	h := newHome(t, "kitchen", "office", "bath", "den", "hall")
	h.sonos.Put("Office", "Bath")
	h.sonos.Put("Den", "Hall")
	h.sonos.Lag(2)
	_, stay := h.takes("kitchen", "bath", "den", "hall")
	h.groups("Den+Hall+Kitchen+Bath, Office")
	h.leaves(stay)
	h.groups("Den+Hall, Kitchen, Office+Bath")
	h.noRecord()

	_, stay = h.takes("office")
	h.groups("Bath, Den+Hall, Kitchen, Office")
	h.leaves(stay)
	h.groups("Bath+Office, Den+Hall, Kitchen") // the bath wasn't named and is told nothing, so the office joins it
	h.noRecord()
}

// A speaker that was away for a while goes on saying how the groups were then. The others know better, whoever was named
// first, or alone.
func TestASpeakerThatWasAwayKnowsLater(t *testing.T) {
	for _, next := range [][]string{{"bath", "office"}, {"bath"}} {
		t.Run(strings.Join(next, " and "), func(t *testing.T) {
			h := newHome(t, "kitchen", "office", "bath")
			h.sonos.Lag(2)
			_, stay := h.takes("bath", "kitchen")
			h.set("bath", "garbled", map[string]any{"GetZoneGroupState": "hangup"})
			h.leaves(stay)
			h.groups("Bath, Kitchen, Office")
			h.set("bath", "garbled", map[string]any{})
			_, stay = h.takes(next...)
			h.leaves(stay)
			h.groups("Bath, Kitchen, Office")
			h.noRecord()
		})
	}
}

// The speakers say yes to a change before their system says that it was made. A cast that's given up, or a service that's
// killed, just then doesn't take the system at its word: the room goes back all the same.
func TestGivenUpBeforeTheSystemSaysSo(t *testing.T) {
	for _, next := range []string{"the same service", "another service", "another cast"} {
		t.Run(next, func(t *testing.T) {
			h := newHome(t, "kitchen", "office", "bath")
			h.sonos.Put("Office", "Bath")
			h.sonos.Lag(2)
			ctx, cancel := context.WithCancel(t.Context())
			stay := h.house.Arrive()
			given := make(chan error, 1)
			go func() {
				_, err := h.house.Take(ctx, stay, h.wish("kitchen", "bath"))
				given <- err
			}()
			h.until(func() bool { return h.sonos.Groups() == "Kitchen+Bath, Office" })
			cancel()
			if err := <-given; !errors.Is(err, context.Canceled) {
				t.Errorf("given up: %v", err)
			}
			back := "Kitchen, Office+Bath"
			switch next {
			case "another service":
				h.open()
				stay = 0
			case "another cast":
				_, stay = h.takes("office")
				h.groups("Bath, Kitchen, Office")
				back = "Bath+Office, Kitchen"
			}
			h.leaves(stay)
			h.groups(back)
			h.noRecord()
		})
	}
}

// A room that plays something goes on with it, alone, when the cast that somebody said yes to didn't come to its sound.
func TestACastThatNeverGaveThemAnything(t *testing.T) {
	h := newHome(t, "den", "kitchen", "bath")
	h.sonos.Queue("Kitchen")
	_, stay := h.takes("kitchen", "bath")
	h.groups("Den, Kitchen+Bath")
	h.leaves(stay)
	h.groups("Bath, Den, Kitchen")
	if k, b := h.sims["kitchen"].State().Playback, h.sims["bath"].State().Playback; k != "PLAYING" || b != "STOPPED" {
		t.Errorf("kitchen is %s, and bath is %s", k, b)
	}
}

// Nothing is changed when it can't be written down.
func TestNothingChangesThatCantBeWrittenDown(t *testing.T) {
	h := newHome(t, "den", "kitchen")
	h.house.file = filepath.Join(h.file, "no", "rooms.json")
	if err := os.WriteFile(h.file, nil, 0o600); err != nil { // a file, where the folder should be
		t.Fatal(err)
	}
	_, stay, err := h.take(h.wish("den", "kitchen"))
	if err == nil || !strings.Contains(err.Error(), "can't write down which speakers play together") {
		t.Errorf("taking them: %v", err)
	}
	h.groups("Den, Kitchen")
	h.leaves(stay)
}

func TestARecordThatCantBeRead(t *testing.T) {
	for _, text := range []string{"", "{", "[]", `{"rooms": []}`, `{"rooms": [{"id": "A"}], "moved": ["A"]}`} {
		file := filepath.Join(t.TempDir(), "rooms.json")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		var lines []string
		h := Open(file, func(level, line string) { lines = append(lines, level+" "+line) })
		if _, err := os.Stat(file); err == nil || h.Names() != nil || len(lines) != 1 {
			t.Errorf("%q: %v, %q, the file %v", text, h.Names(), lines, err)
		}
	}
}

func TestAPreviewAsJSON(t *testing.T) {
	p := &Preview{Key: "12ab", Rooms: []string{"kitchen"}, Groups: true, Leaves: []Leaving{{[]string{"kitchen"}, []string{"Den"}}},
		Stops: []string{}, Without: []string{}, Leads: "192.0.2.4", Addresses: []string{"192.0.2.4"}}
	data, err := json.Marshal(p)
	const want = `{"key":"12ab","rooms":["kitchen"],"groups":true,"leaves":[{"rooms":["kitchen"],"from":["Den"]}],"stops":[],"without":[]}`
	if err != nil || string(data) != want {
		t.Errorf("%s, %v, want %s", data, err, want)
	}
}
