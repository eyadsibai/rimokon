//go:build linux || darwin

package lg

import (
	"errors"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// ----- What the app on screen plays, as an LG with webOS 7 or later says it -----
//
// LG doesn't document ssap://com.webos.media/getForegroundAppInfo. Home Assistant (aiowebostv) and
// homebridge-lgwebos-tv go by it, and https://community.openhab.org/t/160043 has what a C2 with webOS 7
// said while Netflix ran: a list of one app at most, and of none on the Home screen; its state was starting,
// loaded, playing, paused and playing again, with the same mediaId all along, and another film had another.
// TVs there with webOS 3.9, 4.5 and 6.4 answered "404 no such service or method", as this one does without
// Options.SaysPlaying.
//
// Not known: whether every app's state is said, and what's said behind the screen saver. Here that's an empty
// list, the harder case; play and pause end the screen saver, and reach the app.

const mediaInfo = "ssap://com.webos.media/getForegroundAppInfo"

// screenSaver is a power state that a real LG reports. One goes back to Active at the first command.
const screenSaver = "Screen Saver"

// Playing is what the app on screen plays.
type Playing struct {
	App   string `json:"app"`
	State string `json:"state"` // starting, loaded, playing or paused
	ID    string `json:"id"`    // its mediaId: of one film, for as long as the app has it
}

// mediaFrom is {"app": "netflix", "state": "playing", "id": "_1"}, or nil for nothing.
func mediaFrom(v any) (*Playing, error) {
	if v == nil {
		return nil, nil
	}
	o, p := jsonv.AsObject(v), &Playing{}
	for key, field := range map[string]*string{"app": &p.App, "state": &p.State, "id": &p.ID} {
		if *field, _ = o.Get(key).(string); *field == "" {
			return nil, errors.New(`playing is {"app": ..., "state": ..., "id": ...}, or null`)
		}
	}
	return p, nil
}

// saysPlaying is what the TV says of it, nil when it has no such call (s.mu held).
func (s *Sim) saysPlaying() []any {
	if !s.opts.SaysPlaying {
		return nil
	}
	list := []any{}
	if p := s.st.Playing; p != nil && p.App == s.st.App && s.st.Power == active {
		list = append(list, simkit.Dict("appId", p.App, "playState", p.State, "type", "media", "mediaId", p.ID, "windowId", "_Window_Id_1"))
	}
	return []any{"foregroundAppInfo", list}
}

// mediaKey is play or pause, for the app that plays: it does that "media_delay" after the TV's answer, or not
// at all (s.mu held).
func (s *Sim) mediaKey(action string) {
	if s.st.Power == screenSaver {
		s.setPower(active)
	}
	state, p := map[string]string{"play": "playing", "pause": "paused"}[action], s.st.Playing
	if p == nil || state == "" || s.more.mediaIgnored {
		return
	}
	late := s.more.mediaDelay
	go func() {
		if !s.wait(late) {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if now := s.st.Playing; now != nil && now.ID == p.ID && now.State != state {
			s.st.Playing = &Playing{App: p.App, State: state, ID: p.ID}
			s.notify(mediaInfo)
		}
	}()
}
