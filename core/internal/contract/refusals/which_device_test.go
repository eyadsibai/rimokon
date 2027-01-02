package refusals

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// didntAnswer is a TV or a speaker of each kind with nothing at its address, the commands that find that out, and what
// they say of it (#651).
var didntAnswer = []struct {
	name, table string
	says        map[string]string // by the command
}{
	{"living", "[tv.living]\nkind = 'lg'\nhost = '127.0.0.20'\n", map[string]string{
		"vol": "TV not reachable ([Errno 111] Connection refused). Is it on? Try: rimokon on",
		"off": "TV not reachable ([Errno 111] Connection refused). Is it on? Try: rimokon on",
	}},
	{"sam", "[tv.sam]\nkind = 'samsung'\nhost = '127.0.0.21'\n", map[string]string{
		"tv status": "TV not reachable. Is it on? Try: rimokon on",
		"key up":    "the TV didn't take the key press ([Errno 111] Connection refused). Is it on and paired?",
		"vol":       noDLNA,
	}},
	{"shield", "[tv.shield]\nkind = 'androidtv'\nhost = '127.0.0.22'\n", map[string]string{
		"vol": "not paired yet. Run: rimokon -t shield pair",
		"pair": "can't reach the Android TV (connection refused). Is it on?\n" +
			"The TV's address answers, but refuses the port to pair at.\n" +
			"Likely: the TV is in standby or still starting.\n" +
			"Try: turn it on, wait a minute, and run it again.",
	}},
	{"stick", "[tv.stick]\nkind = 'roku'\nhost = '127.0.0.23'\n", map[string]string{
		"vol": "the Roku didn't answer",
		"off": "the Roku didn't answer",
	}},
	{"kitchen", "[tv.kitchen]\nkind = 'chromecast'\nhost = '127.0.0.24'\n", map[string]string{
		"vol": "can't reach the Cast device",
	}},
	{"cube", "[tv.cube]\nkind = 'firetv'\nhost = '127.0.0.26'\n", map[string]string{
		"vol": "ADB debugging is off on the Fire TV (or that isn't the Fire TV any more). Turn it on there: " +
			"Settings > My Fire TV > Developer Options > ADB Debugging",
	}},
	{"box", "[tv.box]\nkind = 'dlna'\nhost = '127.0.0.25'\n", map[string]string{
		"vol": noDLNA,
	}},
	{"desk", "[tv.desk]\nkind = 'cec'\nhost = 'auto'\n", map[string]string{
		"vol": "cec-client stopped (no output)",
		"off": "cec-client failed (?)",
	}},
	{"arc", "[speaker.arc]\nkind = 'sonos'\nhost = '127.0.0.40'\n", map[string]string{
		"vol":          "no answer from the Sonos (<urlopen error [Errno 111] Connection refused>)",
		"sonos volume": "no answer from the Sonos (<urlopen error [Errno 111] Connection refused>)",
	}},
	{"den", "[speaker.den]\nkind = 'heos'\nhost = '127.0.0.41'\n", map[string]string{
		"vol": "can't reach the HEOS speaker (port 1255): Connection refused",
	}},
	{"study", "[speaker.study]\nkind = 'musiccast'\nhost = '127.0.0.42'\n", map[string]string{
		"vol": "can't reach the MusicCast speaker: Connection refused",
	}},
	{"avr", "[speaker.avr]\nkind = 'denon-avr'\nhost = '127.0.0.43'\n", map[string]string{
		"vol": "receiver didn't answer IP Control; enable Network/IP Control (Always On) and close other control apps " +
			"(some receivers allow only one client)",
	}},
}

const noDLNA = "the TV didn't answer DLNA discovery. Is it on? If it is, the firewall is probably dropping the reply. " +
	"Fix it once with: rimokon firewall"

// of is a home with these settings. HDMI-CEC's program is there, and says nothing.
func of(t *testing.T, settings string) *contract.Home {
	t.Helper()
	if contract.OneLoopback() {
		t.Skip("only a loopback address of its own refuses a connection at once")
	}
	t.Parallel()
	h := contract.New(t)
	h.Stub("cec-client", "exit 1")
	h.ConfigTOML(settings)
	return h
}

// flag picks the TV or the speaker of this name.
func flag(name, table string) []string {
	if strings.HasPrefix(table, "[speaker.") {
		return []string{"-s", name}
	}
	return []string{"-t", name}
}

// What goes wrong is said without the device's address: people put these messages in a bug report, or on a picture of their
// screen. The log has none either.
func TestAMessageSaysNoAddress(t *testing.T) {
	for _, d := range didntAnswer {
		for command, says := range d.says { // each in a home of its own: pairing that failed changes what the next one says
			t.Run(d.name+" "+command, func(t *testing.T) {
				if d.name == "desk" && runtime.GOOS != "linux" {
					t.Skip("HDMI-CEC is for Linux")
				}
				h := of(t, d.table)
				h.Run("rimokon", append(flag(d.name, d.table), strings.Fields(command)...)...).Want(1, "", "rimokon: "+says+"\n")
				log, err := os.ReadFile(h.Path(logFile))
				must(t, err)
				if strings.Contains(string(log), "127.0.0.") {
					t.Errorf("the log has the address:\n%s", log)
				}
			})
		}
	}
}
