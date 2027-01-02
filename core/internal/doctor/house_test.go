package doctor

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
)

// A TV on a cable, saved with its Wi-Fi's MAC address, isn't another device once it took its token there.
func TestDoctorKnowsATVsOtherMACAddress(t *testing.T) {
	l := newLab(t, `[tv.den]
kind = "samsung"
host = "192.0.2.1"
mac = "02:00:00:00:00:30"
`)
	l.open["192.0.2.1:8001"], l.open["192.0.2.1:8002"] = true, true
	l.macs["192.0.2.1"] = "02:00:00:00:00:33"
	key := pair.Path("samsung", "den", "token")
	if err := config.WritePrivate(key, []byte("12345678")); err != nil {
		t.Fatal(err)
	}
	if c := l.check("tv den", "answers"); c.Status != Warn || !strings.Contains(c.Detail, "MAC differs") || !strings.Contains(c.Fix, "rimokon setup") {
		t.Errorf("before: %+v", c)
	}
	if err := pair.TookAt(key, "12345678", "020000000033"); err != nil {
		t.Fatal(err)
	}
	if c := l.check("tv den", "answers"); c.Status != OK || !strings.Contains(c.Detail, "MAC matches") {
		t.Errorf("once it took its token there: %+v", c)
	}
	l.macs["192.0.2.1"] = "02:00:00:00:00:34"
	if c := l.check("tv den", "answers"); c.Status != Warn {
		t.Errorf("at another: %+v", c)
	}
}
