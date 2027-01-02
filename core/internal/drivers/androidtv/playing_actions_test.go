package androidtv

import (
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// saying is the dump of an app's session with this for its playback state.
func saying(state string) string {
	s := session1("app.player", true, 3, 1000, 0, "0", "Title, null, null")
	before, rest, _ := strings.Cut(s, "{")
	_, after, _ := strings.Cut(rest, "}")
	return "100.5 1\n" + before + "{" + state + "}" + after
}

// Android writes its own fields first. What comes after them, the names of an app's own buttons and its error, is the
// app's text, and whatever that says isn't the state.
func TestAnAppsOwnTextIsntItsState(t *testing.T) {
	for _, text := range []string{"custom actions=[Action:mName='label, state=3, position=5000, more', mIcon=1]", "custom actions=[], active item id=-1, error=no, state=3, position=5000"} {
		if p := playingFrom(saying("state=unknown, buffered position=0, speed=0.0, updated=0, actions=126, "+text), nil); p != nil {
			t.Errorf("%s: it has this playing: %+v", text, p)
		}
		p := playingFrom(saying("state=3, buffered position=9000, speed=0.0, updated=0, actions=0, "+text), nil)
		if p == nil || p.Position > device.NoPlace {
			t.Errorf("%s: it has a place from the app's text: %+v", text, p)
		}
	}
	// (in another order the fields are still Android's own)
	if p := playingFrom(saying("state=3, buffered position=9000, position=1000, speed=0.0, updated=0"), nil); p == nil || p.Position != time.Second {
		t.Errorf("the place after the buffered one: %+v", p)
	}
}
