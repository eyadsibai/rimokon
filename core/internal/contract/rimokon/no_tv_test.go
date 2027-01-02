package rimokon

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Before setup, every command that needs a TV says so in rimokon's own words, whatever it is:
// not that an LG at some name can't be found (#784).
func TestBeforeSetup_CommandsSayThereIsNoTV(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"on"}, {"off"}, {"vol"}, {"vol", "20"}, {"mute"}, {"remote"}, {"key", "up"},
		{"input"}, {"app", "netflix"}, {"notify", "hello"}, {"play"}, {"shot", "-"}, {"tv", "vol"}, {"tv", "host"}} {
		contract.New(t).Rimokon(args...).Want(1, "", "rimokon: no TV is set up yet; run: rimokon setup\n")
	}
	contract.New(t).Rimokon("status").Want(0, "", "rimokon: no TV is set up yet; run: rimokon setup\n") // what a linked speaker says comes too
	contract.New(t).Rimokon("-t", "attic", "off").Want(1, "", "rimokon: no TV called attic: no TV is set up yet; run: rimokon setup\n")
}

func TestBeforeSetup_ListsSayTheyAreEmpty(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	h.Rimokon("tvs").Want(0, "", "rimokon: no TV is set up yet; run: rimokon setup\n")
	h.Rimokon("speakers").Want(0, "", "rimokon: no speaker is set up yet; run: rimokon setup\n")
	h.Rimokon("tvs", "--json").Want(0, "[]\n", "")
	h.Rimokon("speakers", "--json").Want(0, "[]\n", "")
}
