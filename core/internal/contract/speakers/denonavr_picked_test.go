package speakers

import "testing"

// A receiver that's named by its address takes its port, and all else, from the settings, as every other kind does (#192).
func TestDenonAVRPickedByItsAddress(t *testing.T) {
	h, sim, _ := newDenon(t)
	picked := "denon-avr:" + sim.Host()
	h.With("RIMOKON_SPEAKER="+picked).Rimokon("vol").Want(0, "-34.5 dB\n", "")
	h.Rimokon("-s", picked, "vol").Want(0, "-34.5 dB\n", "")
}
