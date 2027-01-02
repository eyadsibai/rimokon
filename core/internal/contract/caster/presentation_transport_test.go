//go:build linux || darwin

package caster

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	dlnasim "github.com/eyadsibai/rimokon/core/internal/sim/dlna"
)

type photoPage struct {
	path string
}

func photoPages(t *testing.T) []photoPage {
	t.Helper()
	dir := t.TempDir()
	pages := []photoPage{{filepath.Join(dir, "01.png")}, {filepath.Join(dir, "02.jpg")}}
	for i, page := range pages {
		img := image.NewRGBA(image.Rect(0, 0, 160, 120))
		draw.Draw(img, img.Bounds(), image.NewUniform([]color.RGBA{{R: 255, A: 255}, {B: 255, A: 255}}[i]), image.Point{}, draw.Src)
		file, err := os.Create(page.path)
		must(t, err)
		var encodeErr error
		if i == 0 {
			encodeErr = png.Encode(file, img)
		} else {
			encodeErr = jpeg.Encode(file, img, nil)
		}
		closeErr := file.Close()
		must(t, encodeErr)
		must(t, closeErr)
	}
	return pages
}

// photoReceiver is another sender's hold on a TV, for what a presentation does when somebody else
// plays on it. Cast's simulator records and acknowledges LOAD; unlike DLNA's, it doesn't download
// the media.
type photoReceiver struct {
	host    string
	load    func(link, mime string, size int64)
	pause   func()
	stop    func()
	observe func() photoObservation
}

// Test-only simulator observations. The presentation command itself obtains
// fresh URI and session identity from the receiver protocol instead of using
// this simulator state.
type photoObservation struct {
	link, state string
}

func (o photoObservation) paused() bool {
	return o.state == "PAUSED" || o.state == "PAUSED_PLAYBACK"
}

func photoDLNA(t *testing.T, f *fixture) photoReceiver { return photoDLNAOn(t, f, f.tv) }

func photoDLNAOn(t *testing.T, f *fixture, tv *dlnasim.Sim) photoReceiver {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	player, err := dlna.FindPlayer(ctx, tv.Host(), 0)
	must(t, err)
	return photoReceiver{
		host: tv.Host(),
		observe: func() photoObservation {
			state := tv.State()
			return photoObservation{state.URI, state.State}
		},
		pause: func() { must(t, player.Pause(ctx)) },
		load: func(link, mime string, size int64) {
			t.Helper()
			before := len(tv.State().Fetches)
			must(t, player.Load(ctx, dlna.Video{URL: link, MIME: mime, Title: "Page", Seekable: true}))
			must(t, player.Play(ctx, 5*time.Second))
			f.Within(5*time.Second, "DLNA simulator's complete page fetch", func() bool {
				fetches := tv.State().Fetches
				return len(fetches) > before && fetches[before].Done
			})
			fetch := tv.State().Fetches[before]
			if fetch.Status != 200 && fetch.Status != 206 {
				t.Errorf("DLNA page fetch status: %d", fetch.Status)
			}
			mediaEqual(t, fetch.Bytes, size)
			mediaEqual(t, tv.State().State, "PLAYING")
			if tv.State().URI != link {
				t.Error("DLNA loaded a different page")
			}
			if !strings.Contains(f.metadata(), "http-get:*:"+mime+":") {
				t.Error("DLNA protocolInfo did not name the media type")
			}
		},
		stop: func() {
			t.Helper()
			must(t, player.Stop(ctx))
			mediaEqual(t, tv.State().State, "STOPPED")
		},
	}
}

func photoCast(t *testing.T, device *contract.Sim) photoReceiver {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	conn, err := castv2.Dial(ctx, device.Host())
	must(t, err)
	t.Cleanup(func() { must(t, conn.Close()) })
	app, err := conn.Launch(ctx, castv2.MediaReceiver)
	must(t, err)
	return photoReceiver{
		host: device.Host(),
		observe: func() photoObservation {
			media := obj(deviceState(device)["media"])
			return photoObservation{text(media["content"]), text(media["state"])}
		},
		pause: func() {
			_, err := conn.MediaCommand(ctx, app.TransportID, "PAUSE", nil)
			must(t, err)
		},
		load: func(link, mime string, _ int64) {
			t.Helper()
			_, err := conn.Load(ctx, app, castv2.Video{URL: link, Mime: mime, Title: "Page"})
			must(t, err)
			loads := deviceLoads(device)
			media := obj(obj(loads[len(loads)-1])["media"])
			mediaEqual(t, media["contentType"], mime)
			if media["contentId"] != link {
				t.Error("Cast loaded a different page")
			}
			status, err := conn.MediaStatus(ctx, app.TransportID)
			must(t, err)
			mediaEqual(t, status.PlayerState, "PLAYING")
		},
		stop: func() {
			t.Helper()
			_, err := conn.MediaCommand(ctx, app.TransportID, "STOP", nil)
			must(t, err)
			mediaEqual(t, deviceState(device)["media"], nil)
		},
	}
}

func photoFetch(t *testing.T, host, link string) (int, string, []byte, error) {
	t.Helper()
	transport := mediaTransport(host)
	transport.DisableKeepAlives = true
	defer transport.CloseIdleConnections()
	client := mediaClient(transport)
	client.Timeout = 5 * time.Second
	response, err := client.Get(link)
	if err != nil {
		// The generated media URL contains a private token. Client errors
		// wrap the URL even when only the network error caused failure.
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			err = requestErr.Err
		}
		return 0, "", nil, fmt.Errorf("page fetch: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, response.Header.Get("Content-Type"), body, err
}
