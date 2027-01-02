//go:build linux || darwin

package web

import (
	"fmt"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/heos"
)

// In a home with speakers and no TV, the phone has who plays along with the speaker it's on (#264).
func TestGroup_OnThePhone(t *testing.T) {
	w := newRemote(t)
	sim, err := heos.Start(heos.Options{Host: "127.0.0.1", Port: heos.FreePort, ControlPort: heos.FreePort})
	must(t, err)
	t.Cleanup(func() { sim.Close() })
	must(t, sim.Set(map[string]any{"groups": []any{}}))
	table := func(name, pid string) string {
		return fmt.Sprintf("[speaker.%s]\nkind='heos'\nhost='127.0.0.1'\nport=%d\npid='%s'\n", name, sim.Port(), pid)
	}
	w.ConfigTOML(table("den", "-1234") + table("kitchen", "77"))
	w.ownPrograms()
	w.start(startWeb{})
	strip := w.accepted("status", nil)["data"].(object)["contextual"].(object)
	var offered []string
	for _, c := range strip["controls"].([]any) {
		offered = append(offered, c.(object)["action"].(string))
	}
	jsonEqual(t, offered, []string{"volume_up", "volume_down", "mute", "group"})

	kitchen := func(along bool) object {
		return object{"speakers": []object{{"id": "kitchen", "with": along, "can_join": true}}, "others": []any{}}
	}
	source := strip["source"]
	jsonEqual(t, w.accepted("group", object{"source": source})["data"], kitchen(false))
	jsonEqual(t, w.accepted("group", object{"source": source, "id": "kitchen", "with": true})["data"], kitchen(true))
	jsonEqual(t, sim.State().Groups, [][]string{{"-1234", "77"}}) // den leads: kitchen plays what den plays
	jsonEqual(t, w.accepted("group", object{"source": source, "leave": true})["data"], kitchen(false))
	equals(t, len(sim.State().Groups), 0)
	w.refused("group", object{"source": source, "id": "kitchen"})
	w.refused("group", object{"source": "another", "id": "kitchen", "with": true})
	equals(t, len(sim.State().Groups), 0)
}
