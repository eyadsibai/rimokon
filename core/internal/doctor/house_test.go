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

// What's used at another address than in a config that Rimokon couldn't change works, and is said, with what to put
// there. Once it's there, nothing is.
func TestDoctorSaysTheAddressToPutIntoAConfigThatCantBeChanged(t *testing.T) {
	const conf = "[tv.den]\nkind = \"lg\"\nhost = \"192.0.2.1\"\n[speaker.bar]\nkind = \"sonos\"\nhost = \"192.0.2.2\"\n"
	l := newLab(t, conf)
	l.write(config.LearnedFile(), "RIMOKON_MOVED_TV_den='lg 192.0.2.1 192.0.2.3'\nRIMOKON_MOVED_SPEAKER_bar='sonos 192.0.2.2 192.0.2.4'\n")
	l.open["192.0.2.3:3001"] = true
	for title, want := range map[string][2]string{"den": {"192.0.2.3", "[tv.den]"}, "speaker bar": {"192.0.2.4", "[speaker.bar]"}} {
		c := l.check("config", title)
		if c.Status != Warn || !strings.Contains(c.Detail, want[0]) || c.Fix != "set host = \""+want[0]+"\" in "+want[1]+" in "+config.ConfigFile() {
			t.Errorf("%s: %+v", title, c)
		}
	}
	if c := l.check("tv den", "answers"); c.Status == Fail {
		t.Errorf("it was looked for at the config's address: %+v", c)
	}
	l.write(config.ConfigFile(), strings.NewReplacer("192.0.2.1", "192.0.2.3", "192.0.2.2", "192.0.2.4").Replace(conf))
	for _, title := range []string{"den", "speaker bar"} {
		if c := l.check("config", title); c != (Check{}) {
			t.Errorf("with the config corrected: %+v", c)
		}
	}
}
