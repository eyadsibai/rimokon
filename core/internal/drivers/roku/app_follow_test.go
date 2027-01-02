package roku

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// A call pauses the channel on the screen with the one key that there is for both, and only as the Roku says that
// it plays.
func TestTheChannelIsPausedAndPlaysOn(t *testing.T) {
	var mu sync.Mutex
	state, pressed := "play", []string{}
	is := func(s string) { mu.Lock(); defer mu.Unlock(); state = s }
	d := testDriver(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/query/device-info":
			io.WriteString(w, identifiedTVInfo("aa:bb:cc:dd:ee:ff"))
		case r.URL.Path == "/query/media-player" && strings.HasPrefix(state, "<"):
			io.WriteString(w, state)
		case r.URL.Path == "/query/media-player":
			fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8" ?><player error="false" state="%s">
	<plugin bandwidth="20000000 bps" id="12" name="Netflix"/><position>12345 ms</position></player>`, state)
		case r.Method == http.MethodPost:
			pressed = append(pressed, r.URL.Path)
			state = map[string]string{"play": "pause", "pause": "play"}[state]
		}
	}, nil)
	link, err := d.FollowApp(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	for _, play := range []bool{false, true} {
		if err := link.Tell(t.Context(), play); err != nil {
			t.Error(err)
		}
		if now, err := link.Now(t.Context()); err != nil || *now != (device.Playing{App: "Netflix", Package: "12", State: map[bool]string{false: "paused", true: "playing"}[play], Position: 12345 * time.Millisecond}) {
			t.Errorf("told to play on: %t, and it's %+v, %v", play, now, err)
		}
	}
	link.Tell(t.Context(), true) // it does
	if !slices.Equal(pressed, []string{"/keypress/Play", "/keypress/Play"}) {
		t.Errorf("pressed %v", pressed)
	}
	for said, want := range map[string]string{"buffer": "buffering", "startup": "starting", "close": "", "none": "", "stop": "", "": "",
		`<player error="true" state="play"/>`: "", `<player state="pause"/>`: "paused"} {
		is(said)
		now, err := link.Now(t.Context())
		if err != nil || (now == nil) != (want == "") || now != nil && now.State != want {
			t.Errorf("the Roku says %q: %+v, %v", said, now, err)
		}
		if strings.HasPrefix(said, "<") && now != nil && now.Position >= 0 {
			t.Errorf("it doesn't say where it is, and it's at %s", now.Position)
		}
	}
}
