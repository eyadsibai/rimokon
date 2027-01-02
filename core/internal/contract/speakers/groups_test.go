//go:build linux || darwin

package speakers

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/sonos"
)

// Groups (#264): rimokon speaker group says which speakers play along with one, speaker join has it play
// along with another, and speaker leave has it play on its own.

// rooms are a home with Sonos rooms in one system, each at an address of its own, and no TV.
type rooms struct {
	*contract.Home
	t     *testing.T
	sim   map[string]*sonos.Sim
	house *sonos.Household
}

// newRooms sets up these rooms, but for bath, which is in the system and not in the settings.
func newRooms(t *testing.T, names ...string) *rooms {
	t.Helper()
	t.Parallel()
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	r := &rooms{t: t, sim: map[string]*sonos.Sim{}}
	var all []*sonos.Sim
	var tables string
	port := sonos.FreePort
	for _, name := range names {
		host := loopback
		if port != sonos.FreePort {
			host = contract.Loopback(t, port)
		}
		s := startSonos(t, host, port, strings.ToUpper(name[:1])+name[1:])
		port = s.Port()
		r.sim[name], all = s, append(all, s)
		if name != "bath" {
			tables += speakerTable(name, "sonos", s.Host())
		}
	}
	r.house = sonos.House(all...)
	h := contract.New(t)
	h.ConfigTOML(tables)
	r.Home = h.With(fmt.Sprintf("RIMOKON_SONOS_PORT=%d", port))
	return r
}

func (r *rooms) ok(out string, args ...string) {
	r.t.Helper()
	r.Rimokon(args...).Want(0, out, "")
}

func (r *rooms) groups(want string) {
	r.t.Helper()
	if got := r.house.Groups(); got != want {
		r.t.Errorf("the groups are %s, want %s", got, want)
	}
}

// changes are what a room was told to do, without what it was asked.
func (r *rooms) changes(name string) []string {
	sent := []string{}
	for _, a := range r.sim[name].State().Actions {
		if !strings.HasPrefix(a.Action, "Get") {
			sent = append(sent, strings.TrimSpace(a.Action+" "+a.Args.Get("CurrentURI")+a.Args.Get("CurrentURIMetaData")))
		}
	}
	must(r.t, r.sim[name].Set(to{"clear": true}))
	return sent
}

type groupJSON struct {
	Speaker, Kind string
	Speakers      []groupRow
	Others        []string
}

type groupRow struct {
	ID      string `json:"id"`
	With    bool   `json:"with"`
	CanJoin bool   `json:"can_join"`
}

func asGroup(t *testing.T, r *contract.Result) (got groupJSON) {
	t.Helper()
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("exit %d: %s", r.Code, r.Err)
	}
	must(t, json.Unmarshal([]byte(r.Out), &got))
	return got
}

func TestGroups_WhoPlaysAlong(t *testing.T) {
	r := newRooms(t, "den", "kitchen", "office", "bath")
	r.ok("  kitchen\n  office\n", "-s", "den", "speaker", "group")
	r.ok("", "-s", "kitchen", "speaker", "join", "den")
	r.ok("* kitchen\n  office\n", "-s", "den", "speaker", "group")
	r.ok("* den\n  office\n", "-s", "kitchen", "speaker", "group")
	r.ok("  den\n  kitchen\n", "-s", "office", "speaker", "group")
	want(t, "the JSON", asGroup(t, r.Rimokon("-s", "den", "speaker", "group", "--json")), groupJSON{Speaker: "den", Kind: "sonos",
		Speakers: []groupRow{{"kitchen", true, true}, {"office", false, true}}, Others: []string{}})
	for name := range r.sim { // it only asks
		if name != "kitchen" {
			want(t, "what "+name+" was told", r.changes(name), []string{})
		}
	}
}

// A room that Rimokon has no settings for still plays along, and one of its own may not be in the system.
func TestGroups_RoomsThatArentSetUpHereOrArentThere(t *testing.T) {
	r := newRooms(t, "den", "kitchen", "bath")
	r.house = sonos.House(r.sim["den"], r.sim["bath"]) // kitchen is in another system
	sonos.House(r.sim["kitchen"])
	r.house.Put("Den", "Bath")
	r.ok("* Bath (not set up here)\n  kitchen (off, or in another system)\n", "-s", "den", "speaker", "group")
	want(t, "the JSON", asGroup(t, r.Rimokon("-s", "den", "speaker", "group", "--json")), groupJSON{Speaker: "den", Kind: "sonos",
		Speakers: []groupRow{{"kitchen", false, false}}, Others: []string{"Bath"}})
	r.Rimokon("-s", "den", "speaker", "join", "kitchen").Want(1, "", "rimokon: kitchen isn't in the same system as den, or it's off\n")
	want(t, "what den was told", r.changes("den"), []string{})
}

func TestGroups_SonosJoinsTheOnesThatLeads(t *testing.T) {
	r := newRooms(t, "den", "kitchen", "office")
	r.ok("", "-s", "kitchen", "speaker", "join", "den")
	r.groups("Den+Kitchen, Office")
	r.ok("", "-s", "office", "speaker", "join", "kitchen") // which den leads
	r.groups("Den+Kitchen+Office")
	lead := "SetAVTransportURI x-rincon:" + r.sim["den"].State().UID
	want(t, "what kitchen was told", r.changes("kitchen"), []string{lead})
	want(t, "what office was told", r.changes("office"), []string{lead})
	want(t, "what den was told", r.changes("den"), []string{})
	r.ok("", "-s", "den", "speaker", "join", "office") // they're together already
	r.ok("", "-s", "office", "speaker", "join", "den")
	for name := range r.sim {
		want(t, "what "+name+" was told", r.changes(name), []string{})
	}
}

func TestGroups_SonosLeaves(t *testing.T) {
	r := newRooms(t, "den", "kitchen", "office")
	r.house.Put("Den", "Kitchen", "Office")
	r.ok("", "-s", "kitchen", "speaker", "leave")
	r.groups("Den+Office, Kitchen")
	want(t, "what kitchen was told", r.changes("kitchen"), []string{"BecomeCoordinatorOfStandaloneGroup"})
	r.ok("", "-s", "kitchen", "speaker", "leave") // it's on its own already
	want(t, "what kitchen was told", r.changes("kitchen"), []string{})
	r.ok("", "-s", "kitchen", "speaker", "join", "den")
	r.ok("", "-s", "den", "speaker", "leave") // the others play on, whoever led them
	r.groups("Den, Office+Kitchen")
	want(t, "what office was told", r.changes("office"), []string{})
}

// One that leads others leaves them first: they play on.
func TestGroups_SonosThatLeadsOthersJoinsAnother(t *testing.T) {
	r := newRooms(t, "den", "kitchen", "office")
	r.house.Put("Kitchen", "Office")
	r.ok("", "-s", "kitchen", "speaker", "join", "den")
	r.groups("Den+Kitchen, Office")
	want(t, "what kitchen was told", r.changes("kitchen"),
		[]string{"BecomeCoordinatorOfStandaloneGroup", "SetAVTransportURI x-rincon:" + r.sim["den"].State().UID})
}

// A Sonos says yes before its system says so: the command ends once it does, and fails when it never does.
func TestGroups_SonosIsAskedWhetherItDid(t *testing.T) {
	r := newRooms(t, "den", "kitchen")
	r.house.Lag(3)
	r.ok("", "-s", "kitchen", "speaker", "join", "den")
	r.ok("* den\n", "-s", "kitchen", "speaker", "group")
	r.ok("", "-s", "kitchen", "speaker", "leave")
	r.ok("  den\n", "-s", "kitchen", "speaker", "group")
	r.house.Stuck(true)
	r.Rimokon("-s", "kitchen", "speaker", "join", "den").Want(1, "", "rimokon: kitchen said yes, and it still isn't with den\n")
	r.house.Stuck(false)
	r.ok("", "-s", "kitchen", "speaker", "join", "den")
	r.house.Stuck(true)
	r.Rimokon("-s", "kitchen", "speaker", "leave").Want(1, "", "rimokon: kitchen said yes, and it's still in the group\n")
}

func TestGroups_SonosRefuses(t *testing.T) {
	r := newRooms(t, "den", "kitchen")
	must(t, r.sim["kitchen"].Set(to{"errors": to{"SetAVTransportURI": 800, "GetZoneGroupState": 501}}))
	r.Rimokon("-s", "kitchen", "speaker", "group").WantMatch(1, "", `rimokon: .*501.*\n`)
	must(t, r.sim["kitchen"].Set(to{"errors": to{"SetAVTransportURI": 800}}))
	r.Rimokon("-s", "kitchen", "speaker", "join", "den").WantMatch(1, "", `rimokon: .*800.*\n`)
	r.groups("Den, Kitchen")
}

// The second of a stereo pair is part of its room: it isn't for joining or leaving.
func TestGroups_HalfAPairStays(t *testing.T) {
	r := newRooms(t, "den", "kitchen")
	sonos.Pair(r.sim["den"], r.sim["kitchen"])
	r.ok("  kitchen (part of another one's room)\n", "-s", "den", "speaker", "group")
	for _, words := range [][]string{{"join", "den"}, {"leave"}} {
		r.Rimokon(append([]string{"-s", "kitchen", "speaker"}, words...)...).
			Want(1, "", "rimokon: kitchen is part of another speaker's room, as half a stereo pair is: group that one instead\n")
	}
	r.Rimokon("-s", "den", "speaker", "join", "kitchen").
		Want(1, "", "rimokon: kitchen is part of another speaker's room, as half a stereo pair is: group that one instead\n")
	want(t, "what den was told", r.changes("den"), []string{})
	want(t, "what kitchen was told", r.changes("kitchen"), []string{})
}

// HEOS: one speaker answers for every player, so den and kitchen are the simulator's two.

func newHEOSGroup(t *testing.T) *home {
	h := newSpeakers(t)
	port := fmt.Sprintf("port = %d", h.heos.Port())
	h.ConfigTOML(speakerTable("den", "heos", loopback, port) +
		speakerTable("kitchen", "heos", loopback, port, "pid = '77'") + h.speakerLines()[2] + h.speakerLines()[0])
	set(t, h.heos, to{"groups": []any{}})
	return h
}

// changed are the HEOS commands that change something, since the last time.
func (h *home) changed() []string {
	sent := []string{}
	for _, c := range calls(h.heos) {
		if !strings.Contains(c, "/get_") {
			sent = append(sent, c)
		}
	}
	set(h.t, h.heos, to{"clear": true})
	return sent
}

func TestGroups_HEOS(t *testing.T) {
	h := newHEOSGroup(t)
	h.ok("  kitchen\n", "-s", "den", "speaker", "group")
	h.ok("", "-s", "kitchen", "speaker", "join", "den") // den leads
	want(t, "den's group", h.heos.State().Groups, [][]string{{pid, "77"}})
	want(t, "what it was told", h.changed(), []string{"heos://group/set_group?pid=-1234,77"})
	h.ok("* kitchen\n", "-s", "den", "speaker", "group")
	h.ok("* den\n", "-s", "kitchen", "speaker", "group")
	h.ok("", "-s", "den", "speaker", "join", "kitchen") // they're together already
	want(t, "what it was told", h.changed(), []string{})
	h.ok("", "-s", "kitchen", "speaker", "leave")
	want(t, "the groups", len(h.heos.State().Groups), 0)
	h.ok("", "-s", "kitchen", "speaker", "leave") // it's on its own already
	want(t, "what it was told", h.changed(), []string{"heos://group/set_group?pid=-1234"})
}

// More players than two, some of which Rimokon has no settings for.
func TestGroups_HEOSOthersStay(t *testing.T) {
	h := newHEOSGroup(t)
	set(t, h.heos, to{"players": []any{to{"pid": -1234, "name": "Den", "ip": loopback}, to{"pid": 77, "name": "Kitchen", "ip": "192.0.2.77"},
		to{"pid": 5, "name": "Bath & Hall", "ip": "192.0.2.5"}, to{"pid": 6, "name": "Attic", "ip": "192.0.2.6"}}})
	set(t, h.heos, to{"groups": []any{[]any{"5", "-1234"}}})
	h.ok("", "-s", "kitchen", "speaker", "join", "den") // which Bath & Hall leads
	want(t, "the groups", h.heos.State().Groups, [][]string{{"5", pid, "77"}})
	h.ok("* kitchen\n* Bath & Hall (not set up here)\n", "-s", "den", "speaker", "group")
	h.ok("", "-s", "den", "speaker", "leave")
	want(t, "the groups", h.heos.State().Groups, [][]string{{"5", "77"}})
	want(t, "what it was told", h.changed(), []string{"heos://group/set_group?pid=5,-1234,77", "heos://group/set_group?pid=5,77"})
	// one in another group leaves that first
	set(t, h.heos, to{"groups": []any{[]any{"5", "77"}, []any{"6", "-1234"}}})
	h.ok("", "-s", "kitchen", "speaker", "join", "den")
	want(t, "the groups", h.heos.State().Groups, [][]string{{"6", pid, "77"}})
	want(t, "what it was told", h.changed(), []string{"heos://group/set_group?pid=5", "heos://group/set_group?pid=6,-1234,77"})
	// the document has no way to hand a group on, so it ends when its leader leaves
	set(t, h.heos, to{"groups": []any{[]any{"77", "5", "6"}}})
	h.ok("", "-s", "kitchen", "speaker", "join", "den")
	want(t, "the groups", h.heos.State().Groups, [][]string{{pid, "77"}})
	want(t, "what it was told", h.changed(), []string{"heos://group/set_group?pid=77", "heos://group/set_group?pid=-1234,77"})
}

// Both ways a HEOS speaker may name its answer: as it was asked, and as the document's own examples do.
func TestGroups_HEOSAnswersByEitherName(t *testing.T) {
	h := newHEOSGroup(t)
	for _, mode := range []string{"terse", "ok"} {
		set(t, h.heos, to{"mode": mode})
		h.ok("", "-s", "kitchen", "speaker", "join", "den")
		h.ok("* den\n", "-s", "kitchen", "speaker", "group")
		h.ok("", "-s", "kitchen", "speaker", "leave")
	}
}

func TestGroups_HEOSSaysNo(t *testing.T) {
	h := newHEOSGroup(t)
	set(t, h.heos, to{"group_stuck": true})
	h.fails("rimokon: kitchen said yes, and it still isn't with den\n", "-s", "kitchen", "speaker", "join", "den")
	set(t, h.heos, to{"group_stuck": false, "refuse": to{"eid": 13, "text": "Processing Previous Command"}})
	h.fails("rimokon: kitchen: the HEOS speaker refused group/get_groups: Processing Previous Command\n", "-s", "kitchen", "speaker", "join", "den")
}

func TestGroups_WhatCantBe(t *testing.T) {
	h := newHEOSGroup(t) // den and kitchen (HEOS), study (MusicCast), arc (Sonos)
	usage := "rimokon: usage: rimokon speaker group [--json] | join SPEAKER | leave\n"
	for _, c := range []struct {
		code int
		err  string
		args []string
	}{
		{2, usage, []string{"-s", "den", "speaker", "join"}},
		{2, usage, []string{"-s", "den", "speaker", "join", "kitchen", "study"}},
		{2, usage, []string{"-s", "den", "speaker", "join", "--json"}},
		{2, usage, []string{"-s", "den", "speaker", "leave", "kitchen"}},
		{2, usage, []string{"-s", "den", "speaker", "group", "kitchen"}},
		{2, "rimokon: pick the speaker with -s <name>\n", []string{"speaker", "group"}},
		{2, "rimokon: no speaker called 'nosuch' (known: den, kitchen, study, arc)\n", []string{"-s", "den", "speaker", "join", "nosuch"}},
		{2, "rimokon: den can't join itself\n", []string{"-s", "den", "speaker", "join", "den"}},
		{2, "rimokon: study is another kind of speaker than den: only speakers of one kind play together\n", []string{"-s", "den", "speaker", "join", "study"}},
		{2, "rimokon: study is another kind of speaker than arc: only speakers of one kind play together\n", []string{"-s", "arc", "speaker", "join", "study"}},
		{2, "rimokon: Rimokon can't group study: it groups HEOS and Sonos speakers\n", []string{"-s", "study", "speaker", "group"}},
		{2, "rimokon: Rimokon can't group study: it groups HEOS and Sonos speakers\n", []string{"-s", "study", "speaker", "join", "den"}},
		{2, "rimokon: Rimokon can't group study: it groups HEOS and Sonos speakers\n", []string{"-s", "study", "speaker", "leave"}},
	} {
		h.Rimokon(c.args...).Want(c.code, "", c.err)
	}
	want(t, "what HEOS was asked", calls(h.heos), []string{})
	want(t, "what the Sonos was asked", actions(h.sonos), []string{})
	want(t, "what the MusicCast was asked", paths(h.mc), []string{})
}

// A speaker that has no address in the settings: that is said, whichever of the two it is.
func TestGroups_NoAddress(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	h.ConfigTOML(speakerTable("den", "heos", loopback) + speakerTable("bare", "heos", ""))
	for _, words := range [][]string{{"-s", "bare", "speaker", "group"}, {"-s", "bare", "speaker", "join", "den"},
		{"-s", "bare", "speaker", "leave"}, {"-s", "den", "speaker", "join", "bare"}, {"-s", "bare", "sound-mode"},
		{"-s", "bare", "speaker", "power", "on"}} {
		h.Rimokon(words...).Want(1, "", "rimokon: speaker 'bare' has no address; set host in its [speaker.bare] table\n")
	}
}

// A speaker on its own in the settings has nobody to play along with.
func TestGroups_NobodyElse(t *testing.T) {
	h := newHEOSGroup(t)
	h.ok("", "-s", "arc", "speaker", "group")
	want(t, "the JSON", asGroup(t, h.Rimokon("-s", "arc", "speaker", "group", "--json")),
		groupJSON{Speaker: "arc", Kind: "sonos", Speakers: []groupRow{}, Others: []string{}})
}

// The remotes offer a group where there's somebody to play along with, by status's word.
func TestGroups_StatusSaysWhereThereAreAny(t *testing.T) {
	h := newHEOSGroup(t)
	for name, can := range map[string]bool{"den": true, "kitchen": true, "study": false, "arc": false} {
		var got struct {
			Speaker struct {
				CanGroup *bool `json:"can_group"`
			}
		}
		must(t, json.Unmarshal([]byte(h.Rimokon("-s", name, "status", "--json").Out), &got))
		if got.Speaker.CanGroup == nil || *got.Speaker.CanGroup != can {
			t.Errorf("%s: can_group is %v, want %t", name, got.Speaker.CanGroup, can)
		}
	}
	set(t, h.heos, to{"clear": true})
	h.Rimokon("-s", "den", "status", "--json")
	for _, c := range calls(h.heos) {
		if strings.Contains(c, "group") {
			t.Errorf("status asked for the group: %s", c)
		}
	}
}

func TestGroups_Explained(t *testing.T) {
	h := newHEOSGroup(t)
	for _, c := range []struct {
		name string
		args []string
		can  string
	}{
		{"den", []string{"group"}, "supported"}, {"den", []string{"join", "kitchen"}, "supported"}, {"den", []string{"leave"}, "supported"},
		{"den", []string{"join"}, "unsupported"}, {"study", []string{"group"}, "unsupported"}, {"study", []string{"join", "den"}, "unsupported"},
	} {
		r := h.Rimokon(append([]string{"explain", "--json", "-s", c.name, "speaker"}, c.args...)...)
		var got struct {
			Targets []struct{ Name, Capability string }
		}
		must(t, json.Unmarshal([]byte(r.Out), &got))
		if len(got.Targets) != 1 || got.Targets[0].Name != c.name || got.Targets[0].Capability != c.can {
			t.Errorf("%s %v: %s%s", c.name, c.args, r.Out, r.Err)
		}
	}
	want(t, "what HEOS was asked", calls(h.heos), []string{})
}
