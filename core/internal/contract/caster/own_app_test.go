//go:build linux || darwin

package caster

import (
	"fmt"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	rokusim "github.com/eyadsibai/rimokon/core/internal/sim/roku"
)

// A broadcast of a YouTube link, on TVs that open it in their own YouTube app (#139). The program is the real
// one throughout: what the service has it do for a TV reaches that TV's simulator.

// realProgram has the service run Rimokon's own commands, not the stand-in for them.
func (f *fixture) realProgram() { f.Home = f.Home.Without("BEAM_SELF") }

// table is a TV in the settings, with these fields besides its kind and address.
func table(name, kind, host string, fields ...string) string {
	return fmt.Sprintf("[tv.%s]\nkind = '%s'\nhost = '%s'\n%s\n", name, kind, host, strings.Join(fields, "\n"))
}

func rokuTV(t *testing.T) *rokusim.Sim {
	t.Helper()
	sim, err := rokusim.Start(rokusim.Options{Host: contract.Loopback(t), Port: rokusim.FreePort, SSDPPort: rokusim.FreePort})
	must(t, err)
	t.Cleanup(func() { sim.Close() })
	return sim
}

func rokuTable(name string, sim *rokusim.Sim) string {
	return table(name, "roku", sim.Host(), fmt.Sprintf("api_port = %d", sim.Port()))
}

// A Roku takes no video from this computer, but its YouTube app takes a link: it has that one, and nothing else.
func TestBroadcastOnARoku(t *testing.T) {
	if contract.OneLoopback() {
		t.Skip(contract.TwoSimulators)
	}
	f := newFixture(t, "living")
	f.realProgram()
	den := rokuTV(t)
	f.ConfigTOML("default = 'living'\n" + table("living", "dlna", f.tv.Host()) + rokuTable("den", den))
	f.setPlan(youtubePlan())
	f.ok("play", youtubeLink, "--all")
	tvs := f.groupStates(object{"living": "playing", "den": "playing"})
	equal(t, []any{tvs["living"]["mode"], tvs["den"]["mode"]}, []any{"stream", "tvapp"})
	if on := den.State().Playing; on == nil || on.App != "837" || on.ContentID != "dQw4w9WgXcQ" {
		t.Errorf("the Roku plays %+v", on)
	}
	f.ok("stop")

	// A file, another link, and one that's converted here or only heard are nothing for it
	const skips = "cast: skipping den: Roku can't take a video\n"
	f.cast("play", "--all", f.video("a.mp4", nil, nil)).Want(0, "", skips)
	tvs = f.groupStates(object{"living": "playing", "den": "skipped"})
	equal(t, tvs["den"]["message"], "Roku can't take a video")
	for _, args := range [][]string{{"https://example.com/a.mp4"}, {"--transcode", youtubeLink}, {"--audio", youtubeLink}} {
		f.cast(append([]string{"play", "--all"}, args...)...).Want(0, "", skips)
	}
	f.ok("stop")
	if opened := den.State().Launches; len(opened) != 1 {
		t.Errorf("the Roku was told to open %+v", opened)
	}
}

// With only a Roku the link is for it all the same, however it's named, and from stdin, which only the caster
// reads. What it can't have is refused before the caster has it.
func TestBroadcastOnARokuAlone(t *testing.T) {
	f := bareFixture(t)
	f.realProgram()
	den := rokuTV(t)
	f.ConfigTOML("default = 'den'\n" + rokuTable("den", den))
	t.Cleanup(f.end)
	opens := func(n int, r *contract.Result) {
		t.Helper()
		r.Did("", "")
		f.groupStates(object{"den": "playing"})
		if opened := den.State().Launches; len(opened) != n {
			t.Fatalf("the Roku was told to open %+v", opened)
		}
	}
	opens(1, f.Run("rimokon", "cast", "--all", youtubeLink))
	opens(2, f.Run("rimokon", "cast", "--to", "den", youtubeLink))
	opens(3, f.Input(youtubeLink+"\n").Beam("cast", "--to=den", "--stdin"))
	f.ok("stop")
	for _, args := range [][]string{{"--all", "--transcode", youtubeLink}, {"--to", "den", "https://example.com/a.mp4"}, {"--all", "a.mp4"}} {
		f.Run("rimokon", append([]string{"cast"}, args...)...).Want(2, "", "rimokon: the den (roku) can't cast media\n")
	}
	f.Input("https://example.com/a.mp4\n").Beam("cast", "--all", "--stdin").
		Want(1, "", "cast: skipping den: Roku can't take a video\ncast: none of those TVs can take a video\n")
}
