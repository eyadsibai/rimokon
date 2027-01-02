package caster

import (
	"context"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// The daemon outlives the command that started it. Read the current
// choice for this exact member. Don't let its predecessor's environment
// select a route for another receiver, or trust a reused name at a new host.
func preference(name, host string) string {
	if host == "" {
		return ""
	}
	return savedRoute(tvLine(name), host)
}

// savedRoute is what a TV's settings say of the route to the receiver at host, if it's that TV.
func savedRoute(tv *config.Dict, host string) string {
	if tv != nil {
		setting := tv.Value("remote")
		if setting == "1" || tv.Value("host") == host {
			return setting
		}
	}
	return ""
}

func remoteReceiver(name, host string) bool {
	return host != "" && route.To(host, preference(name, host)).Remote()
}

// notServed is route.ErrMedia for a TV that can't fetch from this computer. A command that shows something of its
// own asks before it makes anything for the TV. host is as it's saved: a name is looked up when nobody says how
// it's reached.
func notServed(ctx context.Context, host string) error {
	if route.Remote(host) || route.Said(host) == "" && slices.ContainsFunc(dlna.Addresses(ctx, host), route.Remote) {
		return route.ErrMedia
	}
	return nil
}
