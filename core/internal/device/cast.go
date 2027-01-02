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
	LoadScreenVideo(context.Context, string, string) (OwnedVideo, error)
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
