//go:build linux || darwin

package firetv

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// A Fire TV away from home (#191) is turned on where it answers. (What's said of one that doesn't, contract/setup has.)
func TestAway_On(t *testing.T) {
	h := newTV(t, map[string]any{"power": "Asleep"})
	h.Away("mac = '02:00:00:00:00:0f'")
	h.Run("rimokon", "on").Want(0, "turned on the Fire TV\n", "")
	if st := h.tv.State(); st.Power != "Awake" {
		t.Errorf("it's %s", st.Power)
	}
}

// What goes straight to the TV works as at home.
func TestAway_Control(t *testing.T) {
	h := newTV(t, nil)
	h.Away()
	h.did("key", "right")
	h.did("vol", "up")
	h.keys(22, 24)
	h.Run("rimokon", "app", "netflix").Want(0, "launched Netflix\n", "")
	h.did("youtube", "dQw4w9WgXcQ")
	if st := h.tv.State(); !strings.HasSuffix(st.VideoURL, "v=dQw4w9WgXcQ") {
		t.Errorf("the TV was given %q", st.VideoURL)
	}
}

// The question is on the TV's screen, and nobody here sees it.
func TestAway_Pair(t *testing.T) {
	h := unpaired(t, map[string]any{"prompt": "allowed"})
	h.Away()
	h.Run("rimokon", "pair").Want(0, asks+"paired.\n", contract.SomebodyThere)
}

// An answer that comes too late from a TV at home is waited for from one that isn't: connecting for a status has
// 2.5 s there.
func TestAway_ALongWay(t *testing.T) {
	const late = 4 * time.Second
	contract.HomeAndAway(t, func(t *testing.T, away bool) {
		h := newTV(t, nil)
		far := contract.Far(t, h.tv.Host(), h.tv.Port())
		h.ConfigTOML(fmt.Sprintf("default = 'den'\n[tv.den]\nkind = 'firetv'\nhost = '%s'\napi_port = %d\n", far.Host, h.tv.Port()))
		if away {
			h.Away()
		}
		answer := h.Run("rimokon", "tv", "status")
		if answer.Code != 0 {
			t.Fatalf("exit %d, %q", answer.Code, answer.Err)
		}
		far.Late(late)
		if away {
			h.Run("rimokon", "tv", "status").Want(0, answer.Out, "")
			return
		}
		contract.Within(t, late, func() {
			h.Run("rimokon", "tv", "status").WantMatch(1, "", `rimokon: the Fire TV at .* didn't answer\n`)
		})
	})
}
