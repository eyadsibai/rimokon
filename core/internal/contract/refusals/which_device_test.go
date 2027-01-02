package refusals

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// says are a command's words, and what it answers.
type says map[string]string

// devices are a TV or a speaker of each kind, with nothing at its address, and what it says by the command (#651):
var devices = []struct {
	name, table string
	silent      says // it doesn't answer (exit 1)
	wrong       says // the words are wrong, as it knows by itself (exit 2)
	cant        says // no device of its kind can do that; the sentence has the name (exit 2)
}{
	{"living", "[tv.living]\nkind = 'lg'\nhost = '127.0.0.20'\n", says{
		"vol": "TV not reachable ([Errno 111] Connection refused). Is it on? Try: rimokon on",
		"off": "TV not reachable ([Errno 111] Connection refused). Is it on? Try: rimokon on",
	}, says{"tv frob": noSuchCommand, "vol loud": volumes, "youtube --stdin": noVideoID}, says{
		"tv seek x": "the living (lg) can't seek",
	}},
	{"sam", "[tv.sam]\nkind = 'samsung'\nhost = '127.0.0.21'\n", says{
		"tv status": "TV not reachable. Is it on? Try: rimokon on",
		"key up":    "the TV didn't take the key press ([Errno 111] Connection refused). Is it on and paired?",
		"vol":       noDLNA,
	}, says{"tv frob": noSuchCommand, "vol loud": volumes, "youtube --stdin": noVideoID}, says{
		"gridtype x": "the sam (samsung) can't type on an app's letter grid",
	}},
	{"shield", "[tv.shield]\nkind = 'androidtv'\nhost = '127.0.0.22'\n", says{
		"vol": "not paired yet. Run: rimokon -t shield pair",
		"pair": "can't reach the Android TV (connection refused). Is it on?\n" +
			"The TV's address answers, but refuses the port to pair at.\n" +
			"Likely: the TV is in standby or still starting.\n" +
			"Try: turn it on, wait a minute, and run it again.",
	}, says{"tv frob": noSuchCommand, "vol loud": volumes, "youtube --stdin": noVideoID,
		"key nope": "unknown key 'nope'"}, says{
		"gridtype x": "the shield (androidtv) can't type on an app's letter grid",
	}},
	{"stick", "[tv.stick]\nkind = 'roku'\nhost = '127.0.0.23'\n", says{
		"vol": "the Roku didn't answer",
		"off": "the Roku didn't answer",
	}, says{"tv frob": noSuchCommand, "vol loud": volumes, "youtube --stdin": noVideoID}, says{
		"gridtype x": "the stick (roku) can't type on an app's letter grid",
	}},
	{"kitchen", "[tv.kitchen]\nkind = 'chromecast'\nhost = '127.0.0.24'\n", says{
		"vol": "can't reach the Cast device",
	}, says{"tv frob": noSuchCommand, "vol loud": volumes, "youtube --stdin": noVideoID}, says{
		"off": "the kitchen (chromecast) can't turn off",
	}},
	{"cube", "[tv.cube]\nkind = 'firetv'\nhost = '127.0.0.26'\n", says{
		"vol": "ADB debugging is off on the Fire TV (or that isn't the Fire TV any more). Turn it on there: " +
			"Settings > My Fire TV > Developer Options > ADB Debugging",
	}, says{"tv frob": noSuchCommand, "vol loud": volumes, "youtube --stdin": noVideoID}, says{
		"gridtype x": "the cube (firetv) can't type on an app's letter grid",
	}},
	{"box", "[tv.box]\nkind = 'dlna'\nhost = '127.0.0.25'\n", says{
		"vol": noDLNA,
	}, says{"tv frob": noSuchCommand, "vol loud": volumes}, says{
		"off":             "the box (dlna) can't turn off",
		"youtube --stdin": "the box (dlna) can't play a YouTube video",
	}},
	{"desk", "[tv.desk]\nkind = 'cec'\nhost = 'auto'\n", says{
		"vol": "cec-client stopped (no output)",
		"off": "cec-client failed (?)",
	}, says{"tv frob": noSuchCommand, "vol loud": volumes}, says{
		"app none":        "the desk (cec) can't open apps",
		"youtube --stdin": "the desk (cec) can't play a YouTube video",
	}},
	{"arc", "[speaker.arc]\nkind = 'sonos'\nhost = '127.0.0.40'\n", says{
		"vol":          "no answer from the Sonos (<urlopen error [Errno 111] Connection refused>)",
		"sonos volume": "no answer from the Sonos (<urlopen error [Errno 111] Connection refused>)",
	}, says{"vol loud": volumes, "vol 1 2": volumes, "speaker power on": notAReceiver}, nil},
	{"den", "[speaker.den]\nkind = 'heos'\nhost = '127.0.0.41'\n", says{
		"vol": "can't reach the HEOS speaker (port 1255): Connection refused",
	}, says{"vol loud": volumes, "vol 1 2": volumes, "speaker power on": notAReceiver}, says{
		"sound-mode":   "Rimokon can't list or set sound modes on den (HEOS speaker).",
		"sonos volume": "den is a heos speaker, not a Sonos; rimokon vol and rimokon mute work on it",
	}},
	{"study", "[speaker.study]\nkind = 'musiccast'\nhost = '127.0.0.42'\n", says{
		"vol": "can't reach the MusicCast speaker: Connection refused",
	}, says{"vol loud": volumes, "vol 1 2": volumes, "speaker power on": notAReceiver}, says{
		"speaker group": "Rimokon can't group study: it groups HEOS and Sonos speakers",
	}},
	{"avr", "[speaker.avr]\nkind = 'denon-avr'\nhost = '127.0.0.43'\n", says{
		"vol": "receiver didn't answer IP Control; enable Network/IP Control (Always On) and close other control apps " +
			"(some receivers allow only one client)",
	}, says{"vol loud": decibels, "vol 1 2": decibels}, says{
		"speaker group": "Rimokon can't group avr: it groups HEOS and Sonos speakers",
	}},
}

const (
	noDLNA = "the TV didn't answer DLNA discovery. Is it on? If it is, the firewall is probably dropping the reply. " +
		"Fix it once with: rimokon firewall"
	noSuchCommand = "unknown command 'frob'; see: rimokon tv --help"
	volumes       = "the volume is a number from 0 to 100, up or down"
	decibels      = "receiver volume takes min, up, down or an explicit dB level (-79.5dB to +18dB in half steps, with an explicit + above 0 dB)"
	noVideoID     = "can't find a YouTube video id in the link"
	notAReceiver  = "speaker power and input need a configured denon-avr receiver"
	// A second TV and a second speaker, so that it matters which one a message is about
	another = "[tv.other]\nkind = 'roku'\nhost = '127.0.0.60'\n[speaker.other]\nkind = 'heos'\nhost = '127.0.0.61'\n"
	// What comes on the standard input, so that no other program sees it
	private = "private-link-sentinel"
)

// of is a home with these settings. HDMI-CEC's program is there, and says nothing.
func of(t *testing.T, settings string) *contract.Home {
	t.Helper()
	h := contract.New(t)
	h.Stub("cec-client", "exit 1")
	h.ConfigTOML(settings)
	return h
}

// refusesAtOnce skips a test where the devices have no address of their own. Only such an address refuses a connection.
func refusesAtOnce(t *testing.T) {
	t.Helper()
	if contract.OneLoopback() {
		t.Skip("the devices need addresses of their own")
	}
}

// ofKind skips what the kind of TV needs Linux for.
func ofKind(t *testing.T, name string) {
	t.Helper()
	if name == "desk" && runtime.GOOS != "linux" {
		t.Skip("HDMI-CEC is for Linux")
	}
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
func TestAMessageSaysNoAddress(t *testing.T) { asksEach(t, "", false) }

// With several TVs or speakers set up, a message begins with the name of the one it's about.
func TestAFailureSaysWhichDevice(t *testing.T) { asksEach(t, another, true) }

// asksEach asks each of the devices, none of which answers, with these settings beside its own: what it says begins with its
// name, or doesn't. Each command has a home of its own, as pairing that failed changes what the next one says.
func asksEach(t *testing.T, beside string, named bool) {
	refusesAtOnce(t)
	for _, d := range devices {
		name := ""
		if named {
			name = d.name + ": "
		}
		for command, want := range d.silent {
			t.Run(d.name+" "+command, func(t *testing.T) {
				ofKind(t, d.name)
				t.Parallel()
				h := of(t, d.table+beside)
				h.Run("rimokon", append(flag(d.name, d.table), strings.Fields(command)...)...).Want(1, "", "rimokon: "+name+want+"\n")
				noneOf(t, h, "127.0.0.")
			})
		}
	}
}

// noneOf is what the log mustn't have.
func noneOf(t *testing.T, h *contract.Home, words string) {
	t.Helper()
	log, err := os.ReadFile(h.Path(logFile))
	must(t, err)
	if strings.Contains(string(log), words) {
		t.Errorf("the log has %s:\n%s", words, log)
	}
}

// So does a mistake in a command's words, as it depends on the device what they may be. A sentence that has the name already
// gets no second one, and with only one TV or speaker there's none at all. Whatever came on the standard input stays private.
func TestAMistakeSaysWhichDevice(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			ofKind(t, d.name)
			t.Parallel()
			for _, c := range []struct{ settings, name string }{{d.table, ""}, {d.table + another, d.name + ": "}} {
				h := of(t, c.settings)
				asks := func(command, want string) {
					r := h.Input(private+"\n").Run("rimokon", append(flag(d.name, d.table), strings.Fields(command)...)...)
					r.Want(2, "", "rimokon: "+want+"\n")
				}
				for command, want := range d.wrong {
					asks(command, c.name+want)
				}
				for command, want := range d.cant {
					asks(command, want)
				}
				noneOf(t, h, private)
			}
		})
	}
}

// The current TV is named too, though nobody said which: that's what the message is for.
func TestTheCurrentTVIsNamed(t *testing.T) {
	t.Parallel()
	h := of(t, "default = 'stick'\n"+devices[0].table+devices[3].table)
	h.Run("rimokon", "vol", "loud").Want(2, "", "rimokon: stick: "+volumes+"\n")
}

// A command for no device, or for one that was picked by its address, has no name to say, and doesn't say the address.
func TestAMessageForNoNamedDevice(t *testing.T) {
	t.Parallel()
	h := of(t, "")
	h.Run("rimokon", "vol").Want(1, "", "rimokon: no TV is set up yet; run: rimokon setup\n")
	h.Run("rimokon", "tv", "off", "--in", "5m").Want(1, "", "rimokon: no TV set up yet; run: rimokon setup\n")
	h.Run("rimokon", "sonos", "volume").Want(1, "", "rimokon: no speaker set up (rimokon setup looks for them)\n")
	h = of(t, devices[7].table+another)
	h.Run("rimokon", "-s", "sonos:127.0.0.99", "vol", "loud").Want(2, "", "rimokon: "+volumes+"\n")
	h.Run("rimokon", "-s", "127.0.0.40", "vol", "loud").Want(2, "", "rimokon: "+volumes+"\n") // where the arc is now
}

// RIMOKON_LG_HOST and the like name an address for one command. At another one than the TV's it's another TV.
func TestAnotherAddressHasNoName(t *testing.T) {
	variables := map[string]string{"living": "LG", "sam": "SAMSUNG", "shield": "ANDROIDTV", "stick": "ROKU", "cube": "FIRETV",
		"kitchen": "CAST", "box": "CAST"}
	for _, d := range devices {
		variable, has := variables[d.name]
		if !has {
			continue
		}
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			h := of(t, d.table+another)
			_, host, _ := strings.Cut(d.table, "host = '")
			host, _, _ = strings.Cut(host, "'")
			h.With("RIMOKON_"+variable+"_HOST="+host).Run("rimokon", "-t", d.name, "tv", "frob").Want(2, "", "rimokon: "+d.name+": "+noSuchCommand+"\n")
			h.With("RIMOKON_"+variable+"_HOST=127.0.0.99").Run("rimokon", "-t", d.name, "tv", "frob").Want(2, "", "rimokon: "+noSuchCommand+"\n")
		})
	}
}
