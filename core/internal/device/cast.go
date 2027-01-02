package device

import (
	"context"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// CastSession stays open across videos. The address has already been chosen.
type CastSession interface {
	Do(time.Duration, *jsonv.Object) (*jsonv.Object, error)
	Gone() bool
	Close()
	// LoadScreenVideo sends the device the video at an address, with a title. What it returns is nil unless the device is
	// known to have taken the video. It may have, although there's an error: the caller gave up as it did.
	LoadScreenVideo(ctx context.Context, url, title string) (OwnedVideo, error)
}

// OwnedVideo checks that a screen test still owns the video before it stops it.
type OwnedVideo interface {
	Check(context.Context) error
	Control(context.Context, string) error
}

// CastReceiver sends video over Google Cast, including for a TV whose own
// driver uses another protocol for its keys.
type CastReceiver struct {
	Connect   func(context.Context, string) (CastSession, string, error)
	InStandby func(context.Context, string) (bool, error)
}

// GoogleCast finds the receiver registered for the protocol.
func GoogleCast() (CastReceiver, error) {
	for _, kind := range Kinds() {
		if receiver := About(kind).Receiver; receiver != nil {
			return *receiver, nil
		}
	}
	return CastReceiver{}, ErrUnsupported
}
