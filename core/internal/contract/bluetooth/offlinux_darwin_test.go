package bluetooth

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

// Only Linux has BlueZ. On a Mac the command says what works there instead, and starts no service.
func TestOnAMac(t *testing.T) {
	h := contract.New(t)
	h.Rimokon("cast", "--audio", "desktop", "--bluetooth", "JBL Go 3").Want(1, "", "rimokon: sound over Bluetooth works on Linux only. "+
		"On a Mac, connect the speaker in System Settings, under Bluetooth. For an LG TV, open its screen for that first: rimokon app \"Sound Share\"\n")
	h.Rimokon("cast", "status").Want(0, "nothing queued\n", "")
}
