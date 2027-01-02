package rooms

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// Group is the rooms that a cast plays in. What the one that leads them is told counts for all.
type Group struct {
	Key string // what somebody has said yes to for it: how the groups change, and not that something stops there

	h     *House
	named []string
	names []string

	mu   sync.Mutex
	seen *seen
	lead string
}

// Names are the speakers, as they were asked for.
func (g *Group) Names() []string { return g.names }

// Leader is the speaker that leads them.
func (g *Group) Leader() device.SpeakerCaster {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.seen.at[g.lead]
}

// Leads is the address of that one.
func (g *Group) Leads() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.seen.at[g.lead].Info().Host
}

// Addresses are those of the speakers that were named: nobody else's.
func (g *Group) Addresses() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.seen.addresses()
}

// Hand gives them the cast's sound.
func (g *Group) Hand(ctx context.Context, sound device.Sound) error {
	if err := g.h.gives(begins(sound.URL), g.named); err != nil {
		return err
	}
	return g.Leader().Hand(ctx, sound)
}

// Playing is what the rooms have on, and whose that is. When the one that led them doesn't have the cast's sound any more,
// the others may: somebody has taken that one out of the group, they play on, and another one leads them.
func (g *Group) Playing(ctx context.Context) (device.SpeakerPlaying, Whose, error) {
	p, is, err := g.h.playing(ctx, g.Leader())
	if err == nil && is.whose != Ours && g.find(ctx) {
		p, is, err = g.h.playing(ctx, g.Leader())
	}
	return p, is.whose, err
}

// Along are the names of the rooms that play along now: somebody may have changed that.
func (g *Group) Along(ctx context.Context) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.seen.again(ctx); err != nil {
		return nil, err
	}
	return g.seen.called(g.seen.groups.with(g.lead)), nil
}

// Level is how loud a speaker is.
type Level struct {
	Name   string `json:"name"`
	Volume int    `json:"volume"`
}

// Volumes has each of the rooms change its volume, unless change is nil, and returns how loud they are then. Each keeps to
// its own limits. What one of them doesn't do is in the error, and the others do it all the same. A room that somebody has
// taken out of the group is left alone.
func (g *Group) Volumes(ctx context.Context, change *device.VolumeChange) ([]Level, error) {
	g.mu.Lock()
	err := g.seen.again(ctx)
	along := g.seen.groups.with(g.lead)
	var all []Level
	var speakers []device.Speaker
	for _, id := range g.named {
		if slices.Contains(along, id) {
			all, speakers = append(all, Level{Name: g.seen.names[id]}), append(speakers, g.seen.at[id])
		}
	}
	g.mu.Unlock()
	if err != nil {
		return nil, err
	}
	errs := make([]error, len(all))
	var told sync.WaitGroup
	told.Add(len(all))
	for i, sp := range speakers {
		go func() {
			defer told.Done()
			if change != nil {
				errs[i] = sp.SetVolume(ctx, *change)
			}
			if errs[i] == nil {
				var v device.Volume
				v, errs[i] = sp.Volume(ctx)
				all[i].Volume = v.Level
			}
			if errs[i] != nil && len(all) > 1 {
				errs[i] = fmt.Errorf("%s: %w", all[i].Name, errs[i])
			}
		}()
	}
	told.Wait()
	var there []Level
	for i, level := range all {
		if errs[i] == nil {
			there = append(there, level)
		}
	}
	return there, errors.Join(errs...)
}

// find looks for the cast's sound at another one of the rooms.
func (g *Group) find(ctx context.Context) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen.again(ctx) != nil {
		return false
	}
	has, _ := g.h.has(ctx, g.seen, g.named)
	for _, group := range g.seen.groups {
		if lead := group[0]; has[lead].whose == Ours {
			g.lead = lead
			return true
		}
	}
	return false
}
