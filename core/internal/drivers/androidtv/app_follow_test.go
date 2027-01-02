package androidtv

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
)

// A call pauses the app that plays, and has the same one play on: by its media session, as another app may be
// on the screen.
func TestTheAppThatPlaysIsPausedAndPlaysOn(t *testing.T) {
	a := withAdb(t, nil)
	script, pause, play := sh(androidshell.PlayingLine), sh("cmd media_session dispatch pause"), sh("cmd media_session dispatch play")
	says := map[string][]adbSays{"devices": connected["devices"], script: {film(100)}}
	a.set(says)
	link, err := adbDriver(nil).FollowApp(bg)
	if err != nil || link == nil {
		t.Fatal(link, err)
	}
	defer link.Close()
	now, err := link.Now(bg)
	if err != nil || now == nil || now.State != "paused" || now.Package != "a.film" || now.Title != "A Film" || now.Position != 100*time.Second {
		t.Fatalf("it plays %+v, %v", now, err)
	}
	a.set(says)
	for _, on := range []bool{false, true} {
		if err := link.Tell(bg, on); err != nil {
			t.Error(err)
		}
	}
	a.called(pause, play) // over the connection that there is

	// Android 9 has no media_session command
	says[pause] = []adbSays{{Out: "No shell command implementation."}}
	says[play] = says[pause]
	a.set(says)
	link.Tell(bg, false)
	link.Tell(bg, true)
	a.called(pause, sh("input keyevent KEYCODE_MEDIA_PAUSE"), play, sh("input keyevent KEYCODE_MEDIA_PLAY"))
}

// Only network debugging says what an app plays.
func TestWithoutNetworkDebuggingNothingSaysWhatPlays(t *testing.T) {
	a := withAdb(t, nil)
	d := New(device.Config{Name: "den", Kind: "androidtv", Host: "127.0.0.9"}).(*Driver)
	if link, err := d.FollowApp(bg); link != nil || err != nil {
		t.Errorf("a link %v, %v", link, err)
	}
	a.called()
}
