package chromecast

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
	"github.com/eyadsibai/rimokon/core/internal/shared/castv2/casttest"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// What plays on a device away from home (#191) is waited for longer, wherever that's asked: for a command, for
// the pipe of a remote, and for who follows its YouTube app.
func TestWhatPlaysFromAway(t *testing.T) {
	old := mediaWait
	mediaWait = 100 * time.Millisecond
	t.Cleanup(func() { mediaWait = old })
	ways := map[string]func(t *testing.T, d *casttest.Device, drv *Driver) error{
		"a command": func(t *testing.T, _ *casttest.Device, drv *Driver) error {
			return connect(t, drv).Media(t.Context(), "pause")
		},
		"a remote": func(t *testing.T, d *casttest.Device, _ *Driver) error {
			if got := start(t, d).ready().ask(`{"id": 1, "cmd": "pause"}`); got != `{"id": 1, "ok": true}` {
				return errors.New(got)
			}
			return nil
		},
		"YouTube": func(t *testing.T, d *casttest.Device, drv *Driver) error {
			app, err := drv.FollowYouTube(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			_, err = app.Now(t.Context())
			return err
		},
	}
	for name, asks := range ways {
		for _, away := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, away %v", name, away), func(t *testing.T) {
				d, drv := fakeDevice(t)
				if away {
					t.Setenv(route.Selected, "127.0.0.1")
				}
				d.Play("PLAYING")
				set(d, func() {
					if name == "YouTube" {
						d.App = castv2.YouTubeApp
					}
					d.BeforeHandle = func(got casttest.Got) {
						if got.NS == "media" && got.Type == "GET_STATUS" {
							time.Sleep(400 * time.Millisecond)
						}
					}
				})
				if err := asks(t, d, drv); (err == nil) != away {
					t.Errorf("%v", err)
				}
			})
		}
	}
}
