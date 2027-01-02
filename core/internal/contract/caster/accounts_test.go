//go:build linux || darwin

package caster

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// askingLG is an LG whose YouTube asks who's watching before it plays a video (#152).
type askingLG struct {
	*fixture
	tv *contract.Sim
}

// pace is what part of their time the waits for YouTube take.
func newAskingLG(t *testing.T, pace string) askingLG {
	t.Helper()
	f := bareFixture(t)
	tv := contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true})
	})
	f.Home = f.Home.Without("BEAM_SELF").With("RIMOKON_TEST_NO_WOL=1", "RIMOKON_TEST_LOUNGE_URL="+lg.LoungeURL(tv.Host()),
		"RIMOKON_TEST_YOUTUBE_PACE="+pace)
	f.configure(tvConfig{"living", "lg", tv.Host()})
	t.Cleanup(f.end)
	if r := f.Beam("vol"); r.Code != 0 {
		t.Fatalf("to pair: %+v", r)
	}
	f.setPlan(youtubePlan())
	return askingLG{f, tv}
}

func (a askingLG) now() (s lg.State, loads int) {
	a.tv.State(&s)
	return s, count(s.DLNA.Actions, "SetAVTransportURI")
}

// broadcast has a video sent to it, among other TVs, and waits until its line says what it waits for.
func (a askingLG) broadcast() {
	a.t.Helper()
	a.tv.Set(object{"clear": true})
	a.tv.Set(object{"youtube_picker": []string{"RIGHT", "ENTER"}})
	a.ok("play", youtubeLink, "--to", "living")
	a.Until("the accounts to be named", func() bool {
		return strings.Contains(a.cast("status").Out, "if it asks who's watching, pick an account")
	})
	equal(a.t, a.groupStates(object{"living": "connecting"})["living"]["waits_for"], "account")
	if s, loads := a.now(); len(s.Lounge.Picker) == 0 || len(s.Keys) != 0 || loads != 0 {
		a.t.Errorf("YouTube is %+v; the TV got the keys %q and %q", *s.Lounge, s.Keys, s.DLNA.Actions)
	}
}

func (a askingLG) choose() { a.t.Helper(); a.tv.Set(object{"remote": []string{"RIGHT", "ENTER"}}) }

// In a broadcast too, the line of a TV that asks says so while there's time to choose an account, and no key is
// pressed. When nobody does, the video is cast to the TV.
func TestBroadcastNamesTheAccounts(t *testing.T) {
	a := newAskingLG(t, "0.1")
	a.broadcast()
	a.choose()
	row := a.groupStates(object{"living": "playing"})["living"]
	equal(t, []any{row["mode"], row["message"], row["waits_for"]}, []any{"tvapp", "In its YouTube app", nil})
	if s, loads := a.now(); s.Lounge.Video != "dQw4w9WgXcQ" || loads != 0 {
		t.Errorf("YouTube is %+v; the TV got %q", *s.Lounge, s.DLNA.Actions)
	}
	a.ok("stop")

	a.broadcast()
	row = a.groupStates(object{"living": "playing"})["living"]
	equal(t, []any{row["mode"], row["waits_for"]}, []any{"stream", nil})
	if s, loads := a.now(); loads != 1 || len(s.Keys) != 0 {
		t.Errorf("the TV got the keys %q and %q", s.Keys, s.DLNA.Actions)
	}
}
