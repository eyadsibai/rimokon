package androidtv

import (
	"context"
	"errors"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/shows"
)

// A link is made only from an ID that it was made for. Anything else would be a link that nobody meant.
func TestNoLinkIsMadeFromAnotherID(t *testing.T) {
	d := New(device.Config{Kind: "androidtv", Host: "127.0.0.1:1"}).(*Driver)
	for _, title := range []shows.Title{
		{Service: "YouTube", ID: "playlist/PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf"}, {Service: "YouTube", ID: "short"}, {Service: "Netflix", ID: "1&x=2"},
		{Service: "Plex", ID: "movie/the-film"}, {Service: "Disney+", ID: "play/8e06a8b7-d667-4e31-939d-f40a6dd78a88"},
	} {
		err := d.OpenShowPrepared(context.Background(), title, func(context.Context, device.Session, device.App, func(context.Context) error) error {
			t.Errorf("%+v was asked for", title)
			return nil
		})
		if !errors.Is(err, device.ErrUnsupported) {
			t.Errorf("%+v: %v", title, err)
		}
	}
}
