package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/samsung"
	"github.com/eyadsibai/rimokon/core/internal/mqtt"
	simsamsung "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

const clip = "dQw4w9WgXcQ"

// showScenes are Home Assistant's scenes of these saved shows, each a scene with one line, on a TV of kind
// at host, reviewed once it's paired.
func showScenes(t *testing.T, kind, host string, pair func()) map[string]mqtt.Device {
	t.Helper()
	sandbox(t, fmt.Sprintf("[tv.den]\nkind='%s'\nhost='%s'\n[show.clip]\nservice='YouTube'\nid='%s'\n[show.songs]\nservice='YouTube'\nid='playlist/PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf'\n[show.film]\nservice='Plex'\nid='movie/a-film'\n", kind, host, clip))
	pair()
	exports := []mqtt.Export{{Kind: "tv", Name: "den"}}
	for _, name := range []string{"clip", "songs", "film"} {
		if err := os.WriteFile(filepath.Join(scenesDir(), name+"_scene"), []byte("show "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		exports = append(exports, mqtt.Export{Kind: "scene", Name: name + "_scene", TV: "den"})
	}
	targets, err := mqttTargets(mqtt.Profile{Export: exports})
	if err != nil {
		t.Fatal(err)
	}
	scenes := map[string]mqtt.Device{}
	for _, target := range targets[1:] {
		scenes[target.Name] = target.Device
	}
	return scenes
}

func press(t *testing.T, scenes map[string]mqtt.Device, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := scenes[name+"_scene"].Set(t.Context(), "activate", "PRESS"); err != nil {
			t.Errorf("the scene with %s: %v", name, err)
		}
	}
}

// A saved YouTube clip in a scene of Home Assistant's plays, as its button plays it. (A Roku isn't shared with
// Home Assistant, and an Android TV is asked in the same way for every title.)
func TestMQTTSceneOpensASavedClip(t *testing.T) {
	t.Run("lg", func(t *testing.T) {
		tube, tv := newTube(t), lgSim(t)
		scenes := showScenes(t, "lg", tv.Host(), func() { pairLG(t, "den", tv.Host()) })
		press(t, scenes, "clip")
		if video, _, _ := tube.is(tv.State().DIAL.Screen); video != clip {
			t.Errorf("the TV's YouTube plays %q", video)
		}
		press(t, scenes, "songs", "film")
		if sent := tv.State().Launches; len(sent) != 2 || sent[0].ID != anLG || sent[0].ContentID != "" || len(sent[0].Params) != 0 || sent[1].ID != "cdp-30" || len(sent[1].Params) != 0 {
			t.Errorf("only the apps should open: %+v", sent)
		}
	})
	t.Run("samsung", func(t *testing.T) {
		tv, err := simsamsung.Start(simsamsung.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer tv.Close()
		scenes := showScenes(t, "samsung", tv.Host(), func() {
			driver := samsung.New(device.Config{Kind: "samsung", Name: "den", Host: tv.Host()}).(*samsung.Driver)
			if _, err := driver.Pair(t.Context(), io.Discard); err != nil {
				t.Fatal(err)
			}
		})
		press(t, scenes, "clip", "songs", "film")
		sent := tv.State().Launches
		if len(sent) != 3 || sent[0].AppID != "111299001912" || sent[0].ActionType != "DEEP_LINK" || sent[0].MetaTag != "v="+clip ||
			sent[1].AppID != "111299001912" || sent[1].MetaTag != "" || sent[2].AppID != "3201512006963" || sent[2].MetaTag != "" {
			t.Errorf("launches %+v", sent)
		}
	})
}

// A press in Home Assistant never has a TV ask whether to let Rimokon in: nobody may be looking. What opens
// without a key does so, as from its button.
func TestMQTTSceneWithAShowNeverHasTheTVAsk(t *testing.T) {
	tv, err := simsamsung.Start(simsamsung.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tv.Close()
	lg := lgSim(t)
	newTube(t)
	failed := func(scenes map[string]mqtt.Device) (names []string) {
		for _, name := range []string{"clip", "songs", "film"} {
			if scenes[name+"_scene"].Set(t.Context(), "activate", "PRESS") != nil {
				names = append(names, name)
			}
		}
		return names
	}
	// (A Samsung opens an app for anybody, but takes a link only from who's paired)
	if got := failed(showScenes(t, "samsung", tv.Host(), func() {})); !slices.Equal(got, []string{"clip"}) {
		t.Errorf("Samsung: %q didn't open", got)
	}
	if s := tv.State(); s.Prompts != 0 {
		t.Errorf("the Samsung asked %d times", s.Prompts)
	}
	// (An LG opens an app only for who's paired, but takes a YouTube video from anybody)
	before := lg.State().Registrations
	if got := failed(showScenes(t, "lg", lg.Host(), func() {})); !slices.Equal(got, []string{"songs", "film"}) {
		t.Errorf("LG: %q didn't open", got)
	}
	if s := lg.State(); s.Registrations != before || len(s.Launches) != 0 {
		t.Errorf("%d registrations, want %d; launches %+v", s.Registrations, before, s.Launches)
	}
}
