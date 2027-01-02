//go:build linux || darwin

package plugin

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPanelInAHomeWithOnlySpeakers(t *testing.T) {
	here, away := home(noTV, kitchen, bothSpeakers), home(noTV, office, bothSpeakers)
	looks, calls := useDesk(t, map[string]string{"": here, "-kitchen": here, "-office": away}, []string{"open", "press play", "idle", "press device", "press device:speaker:office"}, "HEOS · Not answering")
	if l := looks[1]; !l.has("kitchen", "Sonos · Playing", "25") || !l.can("device", "play", "volume", "remote") || l.can("power") || l.can("cast") {
		t.Errorf("a Sonos that plays: %+v", l)
	}
	if l := looks[4]; !l.has("kitchen", "office") || !l.can("device:speaker:kitchen", "device:speaker:office") {
		t.Errorf("what there is to pick from: %+v", l)
	}
	if l := looks[5]; !l.has("office") || l.can("play") || l.can("volume") {
		t.Errorf("a HEOS that doesn't answer: %+v", l)
	}
	if got, want := asked(calls), []string{"-s =kitchen sonos pause"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
	contains(t, calls, "-s =office status --json\n")
}

// A speaker beside a TV: what's pressed is for the speaker, and the TV is as it was when it's picked again.
func TestPanelPicksASpeakerBesideATV(t *testing.T) {
	looks, calls := useDesk(t, map[string]string{"": home(denOn, denOnly, noSpeaker, bothSpeakers), "-kitchen": home(denOn, denOnly, kitchen, bothSpeakers)},
		[]string{"open", "see den", "press device", "press device:speaker:kitchen", "press play", "idle", "press remote", "idle", "open", "press device", "press device:tv:den"}, "LG webOS · On · YouTube")
	if l := looks[4]; !l.has("kitchen", "Sonos · Playing") || l.can("power") || l.can("cast") || l.can("display") {
		t.Errorf("the speaker: %+v", l)
	}
	if l := looks[11]; !l.has("den") || !l.can("power", "cast", "display") || l.can("play") {
		t.Errorf("the TV again: %+v", l)
	}
	if got, want := asked(calls), []string{"-s =kitchen sonos pause", "-s =kitchen remote --window"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
}

// A receiver goes by its own name, with the level that it says: in dB, which no slider can set, so it goes up and
// down by steps. It's switched on and off here too.
func TestPanelOfAReceiver(t *testing.T) {
	quiet, louder := home(noTV, receiver), home(noTV, with(receiver, "-34.5", "-34"))
	looks, calls := useDesk(t, map[string]string{"": quiet, "-after": louder}, []string{"open", "see -34.5 dB", "key +", "see -34.0 dB", "idle", "press power", "idle", "gone -34.5 dB"}, "")
	if l := looks[2]; l.has("0") || !l.can("power", "volume", "remote") {
		t.Errorf("a receiver at -34.5 dB: %+v", l)
	}
	if got, want := asked(calls), []string{"-s =hall vol up", "-s =hall speaker power off"}; !slices.Equal(got, want) {
		t.Errorf("rimokon was asked %q, want %q", got, want)
	}
}

// A speaker that others could play along with has a row for who does, and they join and leave there (#264).
func TestPanelGroupsSpeakers(t *testing.T) {
	group := func(others string, mates ...string) string {
		var rows []string
		for _, m := range mates {
			name, is, _ := strings.Cut(m, " ")
			rows = append(rows, fmt.Sprintf(`{"id":%q,"with":%t,"can_join":%t}`, name, is == "along", is != "off"))
		}
		return `{"speaker":"kitchen","kind":"sonos","speakers":[` + strings.Join(rows, ",") + `],"others":[` + others + `]}`
	}
	status := home(noTV, with(kitchen, `"can_level":true`, `"can_level":true,"can_group":true`), bothSpeakers)
	statuses := map[string]string{"": status, "-kitchen": status, "-group": group("", "den along", "guest_room apart", "attic off"),
		"-groupx": group(`"Bath","Hall"`, "den along", "guest_room along"), "-groupxx": group("", "den off")}
	const leave, others, nobody = "Take kitchen out of the group", "Also playing along: Bath, Hall", "No other speaker is there to play along"
	asks := func(calls string) []string {
		return slices.DeleteFunc(asked(calls), func(call string) bool { return !strings.Contains(call, " speaker ") })
	}

	looks, calls := useDesk(t, statuses, []string{"open", "press group", "see guest room", "press group:guest_room", "see " + others, "press leave"}, nobody)
	if l := looks[1]; l.has("Play along with kitchen") || l.can("group:den") || l.can("leave") {
		t.Errorf("nobody asked, and it shows the group: %+v", l)
	}
	if l := looks[3]; !l.has("Play along with kitchen", "den", "guest room", leave) || l.has("attic") || l.has(others) || !l.can("group:den", "group:guest_room", "leave") {
		t.Errorf("den plays along: %+v", l)
	}
	if l := looks[6]; l.can("group:den") || l.has("Play along with kitchen") || !l.can("group") {
		t.Errorf("nobody's there, and it shows a group: %+v", l)
	}
	const ask = "-s =kitchen speaker group --json"
	if got, want := asks(calls), []string{ask, "-s =guest_room speaker join =kitchen", ask, "-s =kitchen speaker leave", ask}; !slices.Equal(got, want) {
		t.Errorf("it asked %q, want %q", got, want)
	}

	// By the keys: down to the row, in, and out again with Escape
	looks, calls = useDesk(t, statuses, []string{"open", "see kitchen", "key Down Down Down Return", "see den", "key Down Return", "see " + others, "key Escape", "rest"}, "")
	if l := looks[len(looks)-1]; !l.Open || l.can("group:den") || l.At != "group" {
		t.Errorf("after Escape: %+v", l)
	}
	if got, want := asks(calls), []string{ask, "-s =den speaker leave", ask}; !slices.Equal(got, want) {
		t.Errorf("it asked %q, want %q", got, want)
	}

	// One that fails has its own words shown, with what the speakers say of it after that
	const refusal = "den said yes, and it's still in the group"
	statuses["-says"] = "rimokon: " + refusal + "\n"
	looks, calls = useDesk(t, statuses, []string{"open", "press group", "press group:den", "see " + others}, refusal)
	if l := looks[4]; !l.has(refusal, "den", "guest room", leave) {
		t.Errorf("den didn't leave: %+v", l)
	}
	if got, want := asks(calls), []string{ask, "-s =den speaker leave", ask}; !slices.Equal(got, want) {
		t.Errorf("it asked %q, want %q", got, want)
	}
}

// With no other speaker to play along, there's no row for it.
func TestPanelWithoutAGroup(t *testing.T) {
	status := home(noTV, with(kitchen, `"can_level":true`, `"can_level":true,"can_group":false`), bothSpeakers)
	if looks, _ := useDesk(t, map[string]string{"": status, "-kitchen": status}, []string{"open"}, "Sonos · Playing"); looks[1].can("group") {
		t.Errorf("a group of one: %+v", looks[1])
	}
}
