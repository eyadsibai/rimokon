//go:build linux || darwin

package lg

// Which TV a command goes to: two LG TVs, living (current) and bedroom, each a simulator of
// its own.

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// twoTVs is newTV with a second TV, bedroom, paired too.
type twoTVs struct {
	*home
	sim2  *contract.Sim
	host2 string
}

func newTwoTVs(t *testing.T) *twoTVs {
	t.Helper()
	if contract.OneLoopback() { // This test needs two loopback addresses.
		t.Skip(contract.TwoSimulators)
	}
	h := &twoTVs{home: newTV(t)}
	h.sim2 = h.newSim()
	h.host2 = h.sim2.Host()
	h.both()
	h.pair("bedroom", h.sim2)
	return h
}

// both is the config: living (current) and bedroom.
func (h *twoTVs) both() {
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("bedroom", "lg", h.host2))
}

// reset puts bedroom back as it was.
func (h *twoTVs) reset() { h.sim2.Set(to{"volume": 12, "muted": false, "clear": true}) }

// wantVols checks living's volume and bedroom's.
func (h *twoTVs) wantVols(living, bedroom int) {
	h.t.Helper()
	if got := []int{h.state().Volume, stateOf(h.t, h.sim2).Volume}; !slices.Equal(got, []int{living, bedroom}) {
		h.t.Errorf("the volumes are %v, want [%d %d]", got, living, bedroom)
	}
}

func TestWhichTV_TheCurrentTV(t *testing.T) {
	h := newTwoTVs(t)
	h.Rimokon("vol", "20").Want(0, "", "")
	h.wantVols(20, 12)
}

func TestWhichTV_RimokonUseChangesIt(t *testing.T) {
	h := newTwoTVs(t)
	h.Rimokon("use", "bedroom").Want(0, "commands now go to bedroom\n", "")
	h.Rimokon("vol", "21").Want(0, "", "")
	h.wantVols(12, 21)
}

func TestWhichTV_TheTVNamedFirst(t *testing.T) {
	h := newTwoTVs(t)
	for _, args := range [][]string{{"bedroom", "vol", "22"}, {"bed", "vol", "22"}} {
		h.reset()
		h.Rimokon(args...).Want(0, "", "")
		h.wantVols(12, 22)
	}
	h.reset()
	h.Rimokon("bed", "tv", "on").Want(1, "", "rimokon: bedroom: "+strings.TrimPrefix(noMAC, "rimokon: "))
	h.Rimokon("bedroom", "status").Want(0, status, "")
	h.Rimokon("living", "mute").Want(0, "", "")
	if got := []bool{h.state().Muted, stateOf(t, h.sim2).Muted}; !slices.Equal(got, []bool{true, false}) {
		t.Errorf("muted: %v, want [true false]", got)
	}
}

func TestWhichTV_TAndRimokonTV(t *testing.T) {
	h := newTwoTVs(t)
	for _, c := range []struct{ args, env []string }{
		{[]string{"-t", "bedroom", "vol", "23"}, nil}, {[]string{"--tv=bed", "vol", "23"}, nil},
		{[]string{"vol", "23"}, []string{"RIMOKON_TV=bedroom"}}, {[]string{"-t", "bedroom", "vol", "23"}, []string{"RIMOKON_TV=living"}},
	} {
		h.reset()
		h.with(c.env...).Rimokon(c.args...).Want(0, "", "")
		h.wantVols(12, 23)
	}
}

func TestWhichTV_TheOnlyTV(t *testing.T) {
	h := newTwoTVs(t)
	h.tvs("", tvSettings("bedroom", "lg", h.host2))
	h.Rimokon("vol", "24").Want(0, "", "")
	h.wantVols(12, 24)
}

func TestWhichTV_StatusJSONSaysWhich(t *testing.T) {
	h := newTwoTVs(t)
	r := h.Rimokon("bed", "status", "--json")
	if r.Code != 0 {
		t.Fatalf("rimokon bed status --json: exit %d, %q", r.Code, r.Err)
	}
	var got struct {
		TV struct {
			ID string `json:"id"`
		} `json:"tv"`
		TVs []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
		} `json:"tvs"`
	}
	must(t, json.Unmarshal([]byte(r.Out), &got))
	if got.TV.ID != "bedroom" || len(got.TVs) != 2 || got.TVs[0].ID != "living" || got.TVs[0].Current ||
		got.TVs[1].ID != "bedroom" || !got.TVs[1].Current {
		t.Errorf("rimokon bed status --json says %+v", got)
	}
}

func TestWhichTV_AWordThatNamesNoTVIsAnUnknownCommand(t *testing.T) {
	// Not a name, a prefix of two (bedroom, bed2), or a kind: rimokon doesn't know the word
	h := newTwoTVs(t)
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("bedroom", "lg", h.host2), tvSettings("bed2", "lg", nowhere))
	for _, word := range []string{"kitchen", "be", "lg"} {
		h.Rimokon(word, "vol").Want(2, "", "rimokon: unknown command or scene '"+word+"' (rimokon --help, rimokon scenes)\n")
	}
	h.wantVols(12, 12)
}

func TestWhichTV_ACommandWinsOverATVNamedLikeIt(t *testing.T) {
	// A TV called status: rimokon status is the current TV's; -t, RIMOKON_TV and rimokon use reach it
	h := newTwoTVs(t)
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("status", "lg", h.host2))
	h.sim.Set(to{"volume": 30})
	h.Rimokon("status").Want(0, "power:   Active\napp:     "+liveTV+"\nvolume:  30\n", "")
	for _, c := range []struct {
		args, env []string
		err       string
	}{{[]string{"-t", "status", "vol", "25"}, nil, prompt}, // a new name: its own key
		{[]string{"vol", "25"}, []string{"RIMOKON_TV=status"}, ""}} {
		h.reset()
		h.with(c.env...).Rimokon(c.args...).Want(0, "", c.err)
		h.wantVols(30, 25)
	}
	h.Rimokon("use", "status").Want(0, "commands now go to status\n", "")
	h.Rimokon("vol", "26").Want(0, "", "")
	h.wantVols(30, 26)
}

func TestWhichTV_ATVThatsNotSetUp(t *testing.T) {
	h := newTwoTVs(t)
	h.Rimokon("-t", "kitchen", "vol").Want(2, "", "rimokon: no TV called 'kitchen' (known: living, bedroom)\n")
}

func TestWhichTV_RimokonUseRefusesATVThatsNotSetUp(t *testing.T) {
	// as -t does: the TVs there are, exit 2, and the current TV stays
	h := newTwoTVs(t)
	h.Rimokon("use", "kitchen").Want(2, "", "rimokon: no TV called 'kitchen' (known: living, bedroom)\n")
	h.tvs("living", tvSettings("living", "lg", h.host), tvSettings("bedroom", "lg", h.host2), tvSettings("bed2", "lg", nowhere))
	h.Rimokon("use", "be").Want(2, "", "rimokon: no TV called 'be' (several match: bedroom, bed2)\n")
	h.Rimokon("vol", "27").Want(0, "", "")
	h.wantVols(27, 12)
}

func TestWhichTV_RimokonUsePutsRightACurrentTVThatsGone(t *testing.T) {
	h := newTwoTVs(t)
	h.tvs("attic", tvSettings("living", "lg", h.host), tvSettings("bedroom", "lg", h.host2))
	h.Rimokon("vol", "28").Want(2, "", "rimokon: no TV called 'attic' (known: living, bedroom)\n")
	h.Rimokon("use", "bedroom").Want(0, "commands now go to bedroom\n", "")
	h.Rimokon("vol", "28").Want(0, "", "")
	h.wantVols(12, 28)
}

// The bar's picker controls one TV while another stays the saved default: status says
// which TV is the default apart from which one it reports on, whatever -t or RIMOKON_TV say.
func TestWhichTV_StatusJSONSaysTheSavedDefault(t *testing.T) {
	h := newTwoTVs(t)
	defaults := func(env []string, args ...string) map[string]bool {
		t.Helper()
		r := h.with(env...).Rimokon(args...)
		if r.Code != 0 {
			t.Fatalf("rimokon %v: exit %d, %q", args, r.Code, r.Err)
		}
		var got struct {
			TVs []struct {
				ID      string `json:"id"`
				Default *bool  `json:"default"`
			} `json:"tvs"`
		}
		must(t, json.Unmarshal([]byte(r.Out), &got))
		out := map[string]bool{}
		for _, tv := range got.TVs {
			if tv.Default == nil {
				t.Fatalf("rimokon %v: %s has no default field", args, tv.ID)
			}
			out[tv.ID] = *tv.Default
		}
		return out
	}
	want := map[string]bool{"living": true, "bedroom": false}
	for _, c := range []struct{ env, args []string }{
		{nil, []string{"status", "--json"}},
		{nil, []string{"-t", "bedroom", "status", "--json"}},
		{[]string{"RIMOKON_TV=bedroom"}, []string{"status", "--json"}},
	} {
		if got := defaults(c.env, c.args...); !maps.Equal(got, want) {
			t.Errorf("%v rimokon %v: defaults %v, want %v", c.env, c.args, got, want)
		}
	}
	h.Rimokon("use", "bedroom").Want(0, "commands now go to bedroom\n", "")
	if got := defaults(nil, "-t", "living", "status", "--json"); !maps.Equal(got, map[string]bool{"living": false, "bedroom": true}) {
		t.Errorf("after rimokon use bedroom: defaults %v", got)
	}
	// A saved default that names no TV set up: none is the default, as plain rimokon refuses
	h.tvs("attic", tvSettings("living", "lg", h.host), tvSettings("bedroom", "lg", h.host2))
	if got := defaults(nil, "-t", "living", "status", "--json"); !maps.Equal(got, map[string]bool{"living": false, "bedroom": false}) {
		t.Errorf("default = attic: defaults %v", got)
	}
}
