package doctor

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// A TV away from home gets longer to answer than one at home (route.WithTimeout): the first packet of a connection can
// get lost on the way, and the system sends it again only after a second or more (#191).
func TestATVAwayHasLongerToAnswer(t *testing.T) {
	if !testguard.OwnNetwork(t) {
		return
	}
	for more, want := range map[string]Status{"": Warn, "remote = true\n": OK} {
		t.Run(string(want), func(t *testing.T) {
			var plain net.ListenConfig
			plain.SetMultipathTCP(false) // which can't be deafened
			tv, err := plain.Listen(t.Context(), "tcp", "127.0.0.1:3001")
			if err != nil {
				t.Fatal(err)
			}
			defer tv.Close()
			if err := simkit.Deafen(tv); err != nil {
				t.Fatal(err)
			}
			defer time.AfterFunc(knock+200*time.Millisecond, func() { simkit.Hear(tv) }).Stop()
			l := newLab(t, "[tv.box]\nkind = \"lg\"\nhost = \"127.0.0.1\"\nmac = \"aa:bb:cc:dd:ee:01\"\n"+more)
			l.probe = probePort
			if c := l.check("tv box", "answers"); c.Status != want {
				t.Errorf("with %q: %+v, want %s", more, c, want)
			}
		})
	}
}

// So does a TV that's asked whether it's in standby.
func TestATVAwayHasLongerToSayThatItsInStandby(t *testing.T) {
	for more, away := range map[string]bool{"": false, "remote = true\n": true} {
		l := newLab(t, "[tv.box]\nkind = \"samsung\"\nhost = \"192.0.2.10\"\n"+more)
		l.open["192.0.2.10:8001"] = true
		var has time.Duration
		l.InStandby = func(ctx context.Context, _ *config.Dict) bool {
			end, _ := ctx.Deadline()
			has = time.Until(end)
			return true
		}
		if c := l.check("tv box", "answers"); c.Detail == "" || has <= 0 || (has > knock) != away {
			t.Errorf("with %q: %v to answer in, and %+v", more, has, c)
		}
	}
}
