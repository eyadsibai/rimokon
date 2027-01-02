package youtube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// Once a link has ended, nobody hears what becomes of the video any more: what it said last is no answer. Whoever
// follows the app for as long as a call lasts links again then.
func TestALinkThatHasEndedSaysNothing(t *testing.T) {
	lounge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("RID") {
		case "":
			io.WriteString(w, `{"screens": [{"screenId": "scr", "loungeToken": "tok"}]}`)
		case "1":
			const events = `[[0,["c","SID1"]],[1,["S","GS1"]],[2,["nowPlaying",{"videoId":"dQw4w9WgXcQ","state":"2","currentTime":"12.5"}]]]`
			fmt.Fprintf(w, "%d\n%s\n", len(events), events)
		} // (and a listen ends at once: the link is gone)
	}))
	defer lounge.Close()
	old := Lounge
	Lounge = lounge.URL
	t.Cleanup(func() { Lounge = old })
	f := Follow(t.Context(), func(context.Context) string { return "scr" })
	defer f.Close()
	select {
	case <-f.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the link goes on")
	}
	if now, err := f.Now(t.Context()); now != nil || !errors.Is(err, device.ErrNoAnswer) {
		t.Errorf("it's gone, and it says %+v, %v", now, err)
	}
}
