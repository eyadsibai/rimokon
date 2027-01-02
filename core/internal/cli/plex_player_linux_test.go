package cli

import (
	"io"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	plexsim "github.com/eyadsibai/rimokon/core/internal/sim/plex"
)

// A TV has another address, and its driver finds it there and saves that while a command runs. Its Plex app is asked there too,
// and not where the TV was when the command began. (Nothing in a test may search the network, so the test saves the address.)
func TestPlexIsAskedWhereItsTVIsNow(t *testing.T) {
	const was, is = "127.0.0.8", "127.0.0.9"
	sandbox(t, "[tv.living]\nkind = 'lg'\nhost = '"+was+"'\nmac = '02:00:00:00:00:20'\n")
	cloud := plexsim.StartCloud(t)
	t.Setenv(naming.Variable("RIMOKON_TEST_PLEX_URL"), cloud.URL())
	cloud.LinkAtOnce(cloud.Viewer)
	said := func(do func(b *beam) error) {
		t.Helper()
		settings, err := config.Settings()
		if err == nil {
			err = do(&beam{settings: settings, stdout: io.Discard, stderr: io.Discard})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	app := plexsim.StartPlayer(t, plexsim.PlayerOptions{Host: was, Name: "Plex", Account: cloud.Viewer})
	said(func(b *beam) error { return b.plexLogin(t.Context(), nil) })
	said(func(b *beam) error { return b.plexBind(t.Context(), []string{"living", app.ID()}) })
	said(func(b *beam) error { return b.plexTitles(t.Context(), []string{"living", "on"}) })
	attic := cloud.Server(plexsim.ServerOptions{Name: "Attic", Owner: cloud.Viewer})
	attic.Add(plexsim.Item{Key: "100", Title: "Dune", Length: 3 * time.Hour})
	said(func(b *beam) error {
		c := &command{beam: b, tv: "living", kind: "lg"}
		const plexThere = "cdp-30"
		app.Plays(attic, "100", time.Hour)
		if got := c.plexShows(t.Context(), plexThere); got == nil || got.Position < time.Hour {
			t.Fatalf("before, it shows %+v", got)
		}
		app.Close()
		app = plexsim.StartPlayer(t, plexsim.PlayerOptions{Host: is, Port: app.Port(), Name: "Plex", ID: app.ID(), Account: cloud.Viewer})
		app.Plays(attic, "100", 2*time.Hour)
		if moved, err := config.MoveTV("lg", "living", was, is); !moved || err != nil {
			t.Fatal(moved, err)
		}
		if got := c.plexShows(t.Context(), plexThere); got == nil || got.Position < 2*time.Hour {
			t.Errorf("once the TV's new address was saved, it shows %+v", got)
		}
		return nil
	})
}
