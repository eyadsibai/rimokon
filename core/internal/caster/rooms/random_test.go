//go:build linux || darwin

package rooms

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Casts come one after the other, to all kinds of rooms. Some are given up halfway, some services are killed, and now and
// then a room refuses everything or hangs up. In the end the groups are as they were, nobody is told otherwise, and a room
// that was never named hasn't heard anything.
func TestCastsAtRandom(t *testing.T) {
	names := []string{"den", "kitchen", "office", "bath", "hall"}
	const rounds, parts = 80, 4
	for part := range parts {
		t.Run(fmt.Sprint(part), func(t *testing.T) {
			h := newHome(t, names...)
			for seed := part; seed < rounds && !t.Failed(); seed += parts {
				h.atRandom(names, uint64(seed))
			}
		})
	}
}

func (h *home) atRandom(names []string, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 1))
	some := func(most int) (these []string) {
		for _, i := range r.Perm(len(names))[:1+r.IntN(most)] {
			these = append(these, names[i])
		}
		return these
	}
	var story, named []string
	notes := func(format string, args ...any) {
		story = append(story, fmt.Sprintf(format, args...)+" -> "+h.sonos.Groups())
	}

	title := func(name string) string { return strings.ToUpper(name[:1]) + name[1:] }
	for _, name := range names {
		h.sonos.Put(title(name))
		h.sims[name].Ends()
	}
	for range r.IntN(4) {
		var group []string
		for _, name := range some(3) {
			group = append(group, title(name))
		}
		h.sonos.Put(group...)
	}
	for _, name := range names {
		h.told(name)
	}
	before, stay, ill := h.sonos.Groups(), 0, ""
	h.open()

	heals := func() {
		if ill != "" {
			h.set(ill, "errors", map[string]any{})
			h.set(ill, "garbled", map[string]any{})
			notes("%s is well again", ill)
			ill = ""
		}
	}
	for range 3 + r.IntN(6) {
		switch what := r.IntN(10); {
		case what < 5:
			these := some(len(names))
			named = append(named, these...)
			ctx, cancel := context.WithCancel(h.t.Context())
			if r.IntN(4) == 0 {
				after := time.Duration(r.IntN(20)) * time.Millisecond
				notes("the next one is given up after %v", after)
				time.AfterFunc(after, cancel)
			}
			stay = h.house.Arrive()
			_, err := h.house.Take(ctx, stay, h.wish(these...))
			cancel()
			notes("a cast to %s, %v", strings.Join(these, ", "), err)
		case what < 7:
			back := h.house.Leave(h.t.Context(), stay)
			notes("it's over, %q, %v", back.Words, back.Err)
		case what < 8:
			h.open()
			stay = 0
			notes("another service")
		case ill != "":
			heals()
		case r.IntN(2) == 0:
			ill = names[r.IntN(len(names))]
			h.set(ill, "errors", map[string]any{"SetAVTransportURI": 800, "BecomeCoordinatorOfStandaloneGroup": 800})
			notes("%s refuses", ill)
		default:
			ill = names[r.IntN(len(names))]
			h.set(ill, "garbled", map[string]any{"SetAVTransportURI": "hangup", "BecomeCoordinatorOfStandaloneGroup": "hangup",
				"GetPositionInfo": "hangup", "GetTransportInfo": "hangup", "GetZoneGroupState": "hangup"})
			notes("%s hangs up", ill)
		}
	}
	heals()
	back := h.house.Leave(h.t.Context(), stay)
	notes("it's over, %q, %v", back.Words, back.Err)

	if got := h.sonos.Groups(); rooms(got) != rooms(before) || back.Err != nil || back.Words != nil || h.house.Names() != nil {
		h.t.Errorf("seed %d: it was %s, and in the end it isn't. %q still have to go back\n%s", seed, before, h.house.Names(), strings.Join(story, "\n"))
	}
	for _, name := range names {
		if told := h.told(name); told != "" && !slices.Contains(named, name) {
			h.t.Errorf("seed %d: %s wasn't named, and was told %s\n%s", seed, name, told, strings.Join(story, "\n"))
		}
	}
	os.Remove(h.file)
}
