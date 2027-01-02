package web

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// A video can be minutes on its way: an LG that's off is turned on first, and then its YouTube may ask who's
// watching (#152). The status says meanwhile what it waits for, so that every page does: whoever is near the
// TV may choose the account.

// starting is a video that was sent to a TV and doesn't play there yet, or a scene, which may send one.
type starting struct {
	tv    string // "" when the page's wasn't known yet, and for a scene: any of its lines may name another
	scene bool
	waits string // for what (youtube.WaitsFor): "" until its command says so
}

// startVideo runs a command that ends once its video plays on tv, or can't.
func (b *Rimokon) startVideo(tv string, timeout time.Duration, input string, argv ...string) (ok bool, out string) {
	return b.start(&starting{tv: tv}, timeout, input, argv)
}

func (b *Rimokon) startScene(name string) (ok bool, out string) {
	return b.start(&starting{scene: true}, sceneTimeout, "", b.argv(b.TV, name))
}

func (b *Rimokon) start(s *starting, timeout time.Duration, input string, argv []string) (ok bool, out string) {
	appOpens := sync.OnceFunc(b.beginChange())
	b.mu.Lock()
	b.starts = append(b.starts, s)
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.starts = slices.DeleteFunc(b.starts, func(other *starting) bool { return other == s })
		b.mu.Unlock()
		appOpens()
		b.forgetStatus()
	}()
	return b.follow(nil, argv, timeout, input, func(line string) {
		b.mu.Lock()
		news := s.hears(line)
		waits := s.waits
		b.mu.Unlock()
		switch {
		case !news || waits == youtube.ForTV:
		case waits == youtube.ForAccount: // the app is on the screen by now: what the page shows of the TV counts again
			appOpens()
		default: // a scene goes on, and may open something else
			appOpens = sync.OnceFunc(b.beginChange())
		}
	})
}

// hears takes in a line of its command, and says whether that changes what it waits for. A scene is past that with
// its next line, and may turn a TV on for something else than a video.
func (s *starting) hears(line string) bool {
	waits := youtube.WaitsFor(line)
	goesOn := s.scene && s.waits != "" && strings.HasPrefix(line, "> ")
	if !goesOn && (waits == "" || s.scene && waits == youtube.ForTV) {
		return false
	}
	s.waits = waits
	return true
}

// withStarting adds to a status what the last video that was sent waits for, if any.
func (b *Rimokon) withStarting(state object) object {
	waits := b.videoWaits()
	if waits == nil {
		waits = broadcastWaits(state)
	}
	if waits != nil {
		state = maps.Clone(state) // it may be the one that's kept
		state["video_waits"] = waits
	}
	return state
}

func (b *Rimokon) videoWaits() object {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range slices.Backward(b.starts) {
		if s.waits != "" {
			return object{"for": s.waits, "tv": s.tv}
		}
	}
	return nil
}

// broadcastWaits is the TV of a broadcast where somebody may have to choose an account, nil for none: each TV
// plays the video in its own YouTube app. (One that's being turned on needs nobody. The list of TVs says it.)
func broadcastWaits(state object) object {
	cast, _ := state["cast"].(object)
	group, _ := cast["group"].([]any)
	for _, row := range group {
		if tv, _ := row.(object); word(tv, "waits_for") == youtube.ForAccount {
			return object{"for": youtube.ForAccount, "tv": word(tv, "name")}
		}
	}
	return nil
}

// tvNow is the TV that the page's commands go to, "" while that isn't known.
func (b *Rimokon) tvNow() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.id
}
