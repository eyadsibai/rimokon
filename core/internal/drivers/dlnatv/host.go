package dlnatv

import (
	"context"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
)

// known has the TV followed by its renderer's own id (UDN) and its MAC address. Its player has no port that stays
// the same, so that it says its id is what tells that it's there.
func known(c device.Config) *follow.Known {
	var described sync.Map // by address: where an answer to the search has its description
	return &follow.Known{Kind: "dlna", Name: c.Name, Host: c.Host, Another: follow.ErrAnother,
		ID: func(ctx context.Context, host string) (string, bool) {
			at, _ := described.LoadAndDelete(host)
			description, _ := at.(string)
			return dlna.RendererID(ctx, host, description)
		},
		Again: func(ctx context.Context, is func(ctx context.Context, host string) bool) string {
			return discover.RendererAgain(ctx, func(ctx context.Context, host, description string) bool {
				described.Store(host, description)
				return is(ctx, host)
			})
		},
		Save: func(from, to string) bool { return follow.Remember("dlna", c.Name, from, to) }}
}

// Learn is follow.Known's (device.Learner).
func (d *Driver) Learn(ctx context.Context) {
	if d.known != nil {
		d.known.Learn(ctx)
	}
}

// Is is follow.Known's (device.Recogniser).
func (d *Driver) Is(ctx context.Context, host string) (same, told bool) {
	if d.known != nil {
		return d.known.Is(ctx, host)
	}
	return false, false
}

// SameCard is follow.Known's.
func (d *Driver) SameCard(host string) (same, told bool) {
	if d.known != nil {
		return d.known.SameCard(host)
	}
	return false, false
}

// where is the TV's address now (follow.Known.Where).
func (d *Driver) where(ctx context.Context, look bool) (string, error) {
	if d.known == nil {
		return d.host, nil
	}
	return d.known.Where(ctx, look && !d.given)
}
