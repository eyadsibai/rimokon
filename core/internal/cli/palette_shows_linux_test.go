package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/samsung"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	simsamsung "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

const clipOnDen = "[tv.den]\nkind='%s'\nhost='%s'\n[show.clip]\nservice='YouTube'\nid='" + clip + "'\n"

// choose runs the palette's row of this kind and name: its exit code, and what it said.
func choose(t *testing.T, kind, name string) (int, string) {
	t.Helper()
	s, err := config.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range paletteRows(s) {
		if row.Kind == kind && row.Name == name {
			var out bytes.Buffer
			b := &rimokon{stdout: &out, stderr: &out, logAs: "-"}
			code := b.palette(t.Context(), []string{"--run", row.ID})
			return code, out.String()
		}
	}
	t.Fatalf("no %s %s", kind, name)
	return 0, ""
}

// A YouTube video plays from the palette as from its button, in the TV's own way.
func TestPaletteOpensASavedClip(t *testing.T) {
	t.Run("lg", func(t *testing.T) {
		tube, tv := newTube(t), lgSim(t)
		sandbox(t, fmt.Sprintf(clipOnDen, "lg", tv.Host()))
		pairLG(t, "den", tv.Host())
		if code, said := choose(t, "show", "clip"); code != 0 || said != "" {
			t.Errorf("exit %d, %q", code, said)
		}
		if video, _, _ := tube.is(tv.State().DIAL.Screen); video != clip {
			t.Errorf("the TV's YouTube plays %q", video)
		}
	})
	t.Run("samsung", func(t *testing.T) {
		tv, err := simsamsung.Start(simsamsung.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer tv.Close()
		sandbox(t, fmt.Sprintf(clipOnDen, "samsung", tv.Host()))
		// Not paired yet: the palette has no terminal to say so, and nobody may be at that TV
		if code, said := choose(t, "show", "clip"); code != 1 || !strings.Contains(said, "couldn't run that action") || strings.Contains(said, tv.Host()) {
			t.Errorf("not paired: exit %d, %q", code, said)
		}
		if s := tv.State(); s.Prompts != 0 || len(s.Launches) != 0 {
			t.Errorf("not paired: %d prompts, opened %+v", s.Prompts, s.Launches)
		}
		driver := samsung.New(device.Config{Kind: "samsung", Name: "den", Host: tv.Host()}).(*samsung.Driver)
		if _, err := driver.Pair(t.Context(), io.Discard); err != nil {
			t.Fatal(err)
		}
		if code, said := choose(t, "show", "clip"); code != 0 || said != "" {
			t.Errorf("exit %d, %q", code, said)
		}
		if sent := tv.State().Launches; len(sent) != 1 || sent[0].ActionType != "DEEP_LINK" || sent[0].MetaTag != "v="+clip {
			t.Errorf("opened %+v", sent)
		}
	})
}

// What's chosen in the palette may send a wake packet, as its button may, unless the person has turned that
// off. It keeps to the TV that the row names all the same.
func TestPaletteMayWakeTheTVItNames(t *testing.T) {
	for _, c := range []struct {
		own, saved string // in the environment, and in the settings
		may        bool
	}{
		{own: "0", may: true},
		{own: "1"},
		{own: "0", saved: "false", may: true},
		{own: "0", saved: "true"},
		{own: "1", saved: "false"},
	} {
		settings := "[tv.den]\nkind='samsung'\nhost='192.0.2.20'\n"
		if c.saved != "" {
			settings += "[discovery]\ndisabled=" + c.saved + "\n"
		}
		sandbox(t, settings)
		t.Setenv("RIMOKON_SAMSUNG_HOST", "192.0.2.99")
		t.Setenv("RIMOKON_NO_DISCOVERY", c.own)
		s, err := config.Settings()
		if err != nil {
			t.Fatal(err)
		}
		_, tvs := config.TVs(s)
		restore, err := onlyScheduledEnv(s, tvs["den"], "tv")
		if err != nil {
			t.Fatal(err)
		}
		if got := discover.WakeAllowed("192.0.2.255"); got != c.may || os.Getenv("RIMOKON_SAMSUNG_HOST") != "192.0.2.20" {
			t.Errorf("%+v: a wake packet may go out: %v; the TV is at %s", c, got, os.Getenv("RIMOKON_SAMSUNG_HOST"))
		}
		restore()
		if os.Getenv("RIMOKON_NO_DISCOVERY") != c.own || os.Getenv("RIMOKON_SAMSUNG_HOST") != "192.0.2.99" {
			t.Errorf("left %q and %q behind", os.Getenv("RIMOKON_NO_DISCOVERY"), os.Getenv("RIMOKON_SAMSUNG_HOST"))
		}
	}
}

// A saved show doesn't go from the palette because the TV's list of its apps got old. What the list names
// stays, also an app that has no known ID on this kind, and what Rimokon knows may have come since.
func TestPaletteGoesByAnOldListToo(t *testing.T) {
	sandbox(t, "apps=['Netflix','Shahid']\n[tv.den]\nkind='samsung'\nhost='192.0.2.20'\n"+
		"[show.film]\nservice='Netflix'\nid='814111000001'\n[show.arabic]\nservice='Shahid'\nid='series-49924394247189'\n")
	t.Setenv("RIMOKON_SAMSUNG_HOST", "192.0.2.99") // a choice goes to the TV in the settings, so it is that one's list
	s, err := config.Settings()
	if err != nil {
		t.Fatal(err)
	}
	_, tvs := config.TVs(s)
	for ago, want := range map[time.Duration]string{
		time.Second: "room den , show arabic cached",
		time.Hour:   "room den , app Netflix stale, show film stale, show arabic stale",
	} {
		list := fmt.Sprintf(`{"kind":"samsung","host":"192.0.2.20","at":%d,"apps":[{"id":"tv.player","name":"Shahid"}]}`, time.Now().Add(-ago).Unix())
		if err := config.WritePrivate(cacheAt(tvs["den"], "192.0.2.20").file(), []byte(list)); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range paletteRows(s) {
			got = append(got, r.Kind+" "+r.Name+" "+r.State)
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("listed %v ago: %q, want %q", ago, got, want)
		}
	}
}
