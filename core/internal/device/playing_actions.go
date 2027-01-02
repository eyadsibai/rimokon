package device

import "github.com/eyadsibai/rimokon/core/internal/shared/jsonv"

// PlaybackActions are the playback commands that the app which plays says it takes. None of them says nothing: the app
// may still take the key.
type PlaybackActions struct{ Play, Pause, Stop, Prev, Next, Rew, FF bool }

// InFront is what plays, with what its app takes only when that's app, the one in front on the TV ("": nobody knows). A
// remote's keys go to the app in front first.
func (p *Playing) InFront(app string) *Playing {
	if p == nil || p.Package == app || p.Actions == (PlaybackActions{}) {
		return p
	}
	behind := *p
	behind.Actions = PlaybackActions{}
	return &behind
}

// In is o with these as its "actions", by the names of our commands, and without that when there are none.
func (a PlaybackActions) In(o *jsonv.Object) *jsonv.Object {
	var names []any
	for _, c := range []struct {
		takes bool
		name  string
	}{{a.Play, "play"}, {a.Pause, "pause"}, {a.Stop, "stop"}, {a.Prev, "prev"}, {a.Next, "next"}, {a.Rew, "rew"}, {a.FF, "ff"}} {
		if c.takes {
			names = append(names, c.name)
		}
	}
	if names != nil {
		o.Set("actions", names)
	}
	return o
}
