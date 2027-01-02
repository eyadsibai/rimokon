package caster

import (
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// What a message calls the place of a cast: its TVs, its speakers, or a Bluetooth device. The log has the message too, and no such device's name.
func TestWhereACastPlays(t *testing.T) {
	for _, c := range []struct {
		state, on string
		tvs       []string
	}{
		{`{"state": "playing", "tv": "den"}`, "den", []string{"den"}},
		{`{"state": "playing", "group": [{"name": "den"}, {"name": "attic"}]}`, "den and attic", []string{"den", "attic"}},
		{`{"state": "paused", "speakers": ["kitchen"]}`, "kitchen", nil},
		{`{"state": "playing", "speakers": ["kitchen", "bath", "den"]}`, "kitchen, bath and den", nil},
		{`{"state": "playing", "bluetooth": {"name": "JBL Go 3"}}`, "a Bluetooth device", nil},
		{`{"state": "playing", "tv": "den", "bluetooth": {"name": "den"}}`, "den", []string{"den"}},
	} {
		st, err := jsonv.LoadText([]byte(c.state))
		if err != nil {
			t.Fatal(err)
		}
		if d := doingIn(jsonv.AsObject(st)); d.On != c.on || !slices.Equal(d.TVs, c.tvs) || !d.Busy() {
			t.Errorf("%s: on %q, the TVs %q, busy %v", c.state, d.On, d.TVs, d.Busy())
		}
	}
}
