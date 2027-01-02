package mpris

import (
	"context"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// onScreen is what the media keys go to (device.AppLink): what's cast, and the TV's own app when nothing is.
type onScreen struct {
	cast device.AppLink
	open func(context.Context) (device.AppLink, error) // a link to the TV's app; none for a TV that never says what that does
	tv   device.AppLink                                // that link, once there is one
	last device.AppLink                                // the one that Now last went by
}

func (o *onScreen) Now(ctx context.Context) (*device.Playing, error) {
	o.last = o.cast
	if now, err := o.cast.Now(ctx); now != nil || err != nil {
		return now, err
	}
	if o.tv == nil {
		link, err := o.open(ctx)
		if link == nil || err != nil {
			return nil, err
		}
		o.tv = link
	}
	o.last = o.tv
	now, err := o.tv.Now(ctx)
	if err != nil { // the next look links again
		o.Close()
		return nil, err
	}
	if now == nil || !isMediaApp(now.App) || !isMediaApp(now.Package) { // it may play what this computer does: the call itself, say
		return nil, nil
	}
	return now, nil
}

func (o *onScreen) Tell(ctx context.Context, play bool) error { return o.last.Tell(ctx, play) }

func (o *onScreen) Close() error {
	if o.tv == nil {
		return nil
	}
	err := o.tv.Close()
	o.tv = nil
	return err
}
