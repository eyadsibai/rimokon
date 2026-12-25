package lg

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/py"
)

func TestFollowYouTubeReportsAnAdEvenWithoutAVideoID(t *testing.T) {
	prior := followWait
	followWait = 50 * time.Millisecond
	t.Cleanup(func() { followWait = prior })
	f := &followed{changed: make(chan struct{})}
	f.heard(nil, "nowPlaying", py.NewObject().Set("state", "1081"))
	here, err := f.Now(t.Context())
	if err != nil || here == nil || here.State != "ad" || here.ID != "" {
		t.Fatalf("an ad without an ID: %+v, %v", here, err)
	}
}
