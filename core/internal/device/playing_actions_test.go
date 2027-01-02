package device

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// What plays says which commands its app takes while that's the app in front. A remote's keys go to the app in front
// first, so what an app behind it takes isn't said.
func TestWhatTheAppInFrontTakes(t *testing.T) {
	film := Playing{App: "Film", Package: "a.film", Position: NoPlace, Duration: NoPlace,
		Actions: PlaybackActions{Play: true, Pause: true, Stop: true, Prev: true, Next: true, Rew: true, FF: true}}
	const said = `{"app": "Film", "package": "a.film", "id": "", "title": "", "channel": "", "state": "", "position": null, "duration": null`
	for app, want := range map[string]string{
		"a.film":  said + `, "actions": ["play", "pause", "stop", "prev", "next", "rew", "ff"]}`,
		"another": said + `}`,
		"":        said + `}`,
	} {
		if got := jsonv.Dumps(PlayingJSON(film.InFront(app)), false); got != want {
			t.Errorf("%q in front: %s, want %s", app, got, want)
		}
	}
	if film.Actions == (PlaybackActions{}) {
		t.Error("it changed what was given to it")
	}
	if got := (*Playing)(nil).InFront("a.film"); got != nil {
		t.Errorf("nothing plays, and %+v is in front", got)
	}
}
