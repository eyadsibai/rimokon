//go:build linux || darwin

package contract

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// PlaysTheirs has another sender than Rimokon play a video of its own on the DLNA TV at host, and returns
// its address.
func PlaysTheirs(t testing.TB, host string) string {
	t.Helper()
	file := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "another sender's video")
	}))
	t.Cleanup(file.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	player, err := dlna.FindPlayer(ctx, host, 0)
	if err != nil {
		t.Fatal(err)
	}
	url := file.URL + "/theirs.mp4"
	if err := player.Load(ctx, dlna.Video{Title: "theirs", URL: url, MIME: "video/mp4", Seekable: true}); err != nil {
		t.Fatal(err)
	}
	if err := player.Play(ctx, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	return url
}
