package config

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// A config that can't be changed, as home-manager writes it: the TV den and the speaker arc have other addresses
// now than it says.
const (
	managedOld, managedNow, managedElse = "192.0.2.5", "192.0.2.9", "192.0.2.11"

	managedTV      = "[tv.den] # ours\nkind = 'samsung'\nhost = '192.0.2.5'\nspeaker = 'arc'\n"
	managedSpeaker = "[speaker.arc]\nkind = 'heos'\nhost = '192.0.2.5'\npid = '-12'\n"
	managedOther   = "[tv.other]\nkind = 'samsung'\nhost = '192.0.2.6'\n"
	managedConf    = "default = 'other'\n" + managedOther + managedTV + managedSpeaker

	// Lines of the learned file: den's MAC address, and one that has nothing to do with these two
	managedMAC  = "RIMOKON_TV_den='samsung 192.0.2.5 mac=02:00:00:00:00:0a'\n"
	managedKept = "RIMOKON_TV_hall='lg 192.0.2.30'\n"
)

// managedHome is a home with a config that nobody may write.
func managedHome(t *testing.T, conf, learned string) {
	t.Helper()
	moveHome(t, conf, learned, 0o400)
	t.Setenv("RIMOKON_TV", "")
	cantBeChanged(t)
}

// cantBeChanged makes sure that the config is such a one. Root may write any, so the test is skipped there.
func cantBeChanged(t *testing.T) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root writes what's read-only")
	}
	if ConfigWritable() {
		t.Fatal("the config can be changed")
	}
}

// edited is the config after another tool wrote it anew: still one that nobody may write.
func edited(t *testing.T, conf string) {
	t.Helper()
	if err := os.Remove(ConfigFile()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ConfigFile(), []byte(conf), 0o400); err != nil {
		t.Fatal(err)
	}
}

// hostOf is the address that a command gets for the TV or speaker name, and the same by what the programs that a
// command starts are given.
func hostOf(t *testing.T, name string) string {
	t.Helper()
	s, err := ReadDispatchSettings()
	if err != nil {
		t.Fatal(err)
	}
	key := TVPrefix + name
	_, all := TVs(s.Values)
	if all[name] == nil {
		_, all = Speakers(s.Values)
		key = SpeakerPrefix + name
	}
	if all[name] == nil {
		return ""
	}
	host := all[name].Value("host")
	if s.Environment.Has(key) && s.Environment.Record(key).Value("host") != host {
		t.Errorf("%s is at %q, but what a command starts gets %q", name, host, s.Environment.Value(key))
	}
	return host
}

func moveTo(t *testing.T, name, from, to string) {
	t.Helper()
	move, kind := MoveTV, "samsung"
	if name == "arc" {
		move, kind = MoveSpeaker, "heos"
	}
	if moved, err := move(kind, name, from, to); !moved || err != nil {
		t.Fatalf("%s from %s to %s: %v, %v", name, from, to, moved, err)
	}
}

// The new address is kept beside a config that can't be changed: every command goes by it from then on, and nothing
// else of the TV or speaker changes.
func TestMoveBesideAReadOnlyConfig(t *testing.T) {
	for name, learned := range map[string]string{
		"nothing learned": "",
		"its MAC address": managedMAC,
	} {
		t.Run(name, func(t *testing.T) {
			managedHome(t, managedConf, learned)
			was, err := Settings()
			if err != nil {
				t.Fatal(err)
			}
			for _, device := range []string{"den", "arc"} {
				moveTo(t, device, managedOld, managedNow)
				if got := hostOf(t, device); got != managedNow {
					t.Errorf("%s is at %s", device, got)
				}
			}
			if got := read(t, ConfigFile()); got != managedConf {
				t.Errorf("the config is %q", got)
			}
			s, err := Settings()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(s.Keys(), was.Keys()) {
				t.Errorf("the settings are %q, not %q", s.Keys(), was.Keys())
			}
			for _, key := range was.Keys() {
				want := strings.Replace(was.Value(key), managedOld, managedNow, 1)
				if got := s.Value(key); got != want {
					t.Errorf("%s is %q, want %q", key, got, want)
				}
			}
			// The second of two commands at once, and the next one, find it there already
			kept := read(t, LearnedFile())
			if moved, err := MoveTV("samsung", "den", managedOld, managedNow); moved || err != nil || read(t, LearnedFile()) != kept {
				t.Errorf("saved again: %v, %v", moved, err)
			}
		})
	}
}

// What's remembered counts for the address in the config that it's in place of, and for nothing else.
func TestTheConfigWinsOverARememberedAddress(t *testing.T) {
	for name, tc := range map[string]struct{ conf, den string }{
		"corrected":                             {strings.Replace(managedConf, managedTV, strings.Replace(managedTV, managedOld, managedNow, 1), 1), managedNow},
		"another address":                       {strings.Replace(managedConf, managedTV, strings.Replace(managedTV, managedOld, "192.0.2.7", 1), 1), "192.0.2.7"},
		"another kind of TV":                    {strings.Replace(managedConf, "[tv.den] # ours\nkind = 'samsung'", "[tv.den]\nkind = 'lg'", 1), managedOld},
		"by the kind's other name":              {strings.Replace(managedConf, "[tv.den] # ours\nkind = 'samsung'", "[tv.den]\nkind = 'tizen'", 1), managedNow},
		"gone":                                  {managedOther, ""},
		"without an address":                    {managedOther + "[tv.den]\nkind = 'samsung'\n", ""},
		"another TV of its kind has it":         {managedConf + "[tv.new]\nkind = 'samsung'\nhost = '192.0.2.9'\n", managedOld},
		"what it's cast to by another name":     {managedConf + "[tv.cast]\nkind = 'chromecast'\nhost = '192.0.2.9'\n", managedNow},
		"something else changed":                {managedConf + "[log]\ndebug = true\n", managedNow},
		"away from home, at the address it had": {strings.Replace(managedConf, "host = '192.0.2.5'\nspeaker", "host = '192.0.2.5'\nremote = true\nspeaker", 1), managedNow},
	} {
		t.Run(name, func(t *testing.T) {
			managedHome(t, managedConf, "")
			moveTo(t, "den", managedOld, managedNow)
			edited(t, tc.conf)
			if got := hostOf(t, "den"); got != tc.den {
				t.Errorf("den is at %q, want %q", got, tc.den)
			}
		})
	}
}

// A TV with another name in the config is another entry: what was remembered makes no TV, nor is it used for one.
func TestARenamedTVHasNothingRemembered(t *testing.T) {
	managedHome(t, managedConf, "")
	moveTo(t, "den", managedOld, managedNow)
	moveTo(t, "arc", managedOld, managedNow)
	edited(t, strings.NewReplacer("tv.den", "tv.salon", "speaker.arc", "speaker.bar").Replace(managedConf))
	s, err := Settings()
	if err != nil {
		t.Fatal(err)
	}
	tvs, _ := TVs(s)
	speakers, _ := Speakers(s)
	if !slices.Equal(tvs, []string{"other", "salon"}) || !slices.Equal(speakers, []string{"bar"}) {
		t.Errorf("TVs %q, speakers %q", tvs, speakers)
	}
	for _, device := range []string{"salon", "bar"} {
		if got := hostOf(t, device); got != managedOld {
			t.Errorf("%s is at %s", device, got)
		}
	}
	// What no longer counts goes with the next change, so that it can't come back for a later TV of that name
	if _, err := UseTV("salon"); err == nil {
		t.Fatal("the config says which one is the default")
	}
	moveTo(t, "salon", managedOld, managedElse)
	edited(t, managedConf)
	for _, device := range []string{"den", "arc"} {
		if got := hostOf(t, device); got != managedOld {
			t.Errorf("%s is at %s again", device, got)
		}
	}
}

// It moves again, and goes back to the address in the config: then there's nothing to remember.
func TestMoveAgainAndBack(t *testing.T) {
	for _, device := range []string{"den", "arc"} {
		t.Run(device, func(t *testing.T) {
			managedHome(t, managedConf, managedKept)
			for _, step := range [][2]string{{managedOld, managedNow}, {managedNow, managedElse}, {managedElse, managedNow}, {managedNow, managedOld}} {
				moveTo(t, device, step[0], step[1])
				if got := hostOf(t, device); got != step[1] {
					t.Errorf("at %s, want %s", got, step[1])
				}
			}
			if got := read(t, LearnedFile()); got != managedKept {
				t.Errorf("still remembered: %q", got)
			}
		})
	}
}

// Once the config can be changed, a new address is saved there. What was remembered is gone with that, and doesn't
// come back when somebody writes the old address there again.
func TestARememberedAddressGoesIntoAConfigThatCanBeChanged(t *testing.T) {
	for _, device := range []string{"den", "arc"} {
		t.Run(device, func(t *testing.T) {
			managedHome(t, managedConf, "")
			moveTo(t, device, managedOld, managedNow)
			if err := os.Chmod(ConfigFile(), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := hostOf(t, device); got != managedNow {
				t.Errorf("at %s", got)
			}
			moveTo(t, device, managedNow, managedElse)
			if got := hostOf(t, device); got != managedElse {
				t.Errorf("at %s", got)
			}
			if conf := read(t, ConfigFile()); strings.Count(conf, managedElse) != 1 || strings.Count(conf, managedOld) != 1 {
				t.Errorf("the config is %q", conf)
			}
			write(t, ConfigFile(), managedConf)
			if got := hostOf(t, device); got != managedOld {
				t.Errorf("at %s, though the config was corrected by hand", got)
			}
		})
	}
}

// What else is learned about a TV at its remembered address leaves that as it is.
func TestLearnedBesideARememberedAddress(t *testing.T) {
	managedHome(t, managedConf, "")
	moveTo(t, "den", managedOld, managedNow)
	at := OpenedTV{Kind: "samsung", Name: "den", Host: managedOld, At: managedNow}
	if err := LearnTV(at, managedNow, "02:00:00:00:00:0a"); err != nil {
		t.Fatal(err)
	}
	if err := SetTVFields("samsung", "den", "", Field{"wake_relay", "pi"}); err != nil {
		t.Fatal(err)
	}
	if name, err := AdoptTV("samsung", managedNow, ""); name != "den" || err != nil {
		t.Fatalf("adopted as %q, %v", name, err)
	}
	s, err := Settings()
	if err != nil {
		t.Fatal(err)
	}
	_, tvs := TVs(s)
	if den := tvs["den"]; den.Value("host") != managedNow || den.Value("mac") != "02:00:00:00:00:0a" || den.Value("wake_relay") != "pi" {
		t.Errorf("den is %q", FormatTV(den))
	}
	if got := hostOf(t, "den"); got != managedNow {
		t.Errorf("at %s", got)
	}
}

// A driver that learns the address with the MAC address, and setup, which the user runs because the TV isn't found:
// both take effect at once, and the address in the config too, when it's that one again.
func TestANewAddressBesideAReadOnlyConfigTakesEffect(t *testing.T) {
	for name, move := range map[string]func(to string) error{
		"learned": func(to string) error {
			return LearnTV(OpenedTV{Kind: "samsung", Name: "den", Host: hostOfDen(t)}, to, "02:00:00:00:00:0a")
		},
		"set up": func(to string) error { return testSetup.AddTV("den", "samsung", to) },
	} {
		t.Run(name, func(t *testing.T) {
			managedHome(t, managedConf, "")
			for _, to := range []string{managedNow, managedElse, managedOld} {
				if err := move(to); err != nil {
					t.Fatal(err)
				}
				if got := hostOf(t, "den"); got != to {
					t.Errorf("at %s, want %s", got, to)
				}
			}
			if got := read(t, LearnedFile()); strings.Contains(got, managedNow) || strings.Contains(got, managedElse) {
				t.Errorf("still remembered: %q", got)
			}
		})
	}
}

// An HDMI-CEC adapter has a port in place of an address. Setup knows the TV on it, whichever port the config has.
func TestSetUpAnAdapterBesideAReadOnlyConfig(t *testing.T) {
	managedHome(t, "[tv.den]\nkind = 'cec'\nhost = '/dev/ttyACM0'\n", "")
	if err := testSetup.AddTV("den", "cec", "/dev/ttyACM1"); err != nil {
		t.Error(err)
	}
	if got := hostOf(t, "den"); got != "/dev/ttyACM1" {
		t.Errorf("den is on %s", got)
	}
}

func hostOfDen(t *testing.T) string { return hostOf(t, "den") }

// A setup that's stopped leaves the address that the TV had before, remembered or not.
func TestRestoreARememberedAddress(t *testing.T) {
	for name, before := range map[string]string{"remembered": managedNow, "as in the config": managedOld} {
		for _, meanwhile := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				managedHome(t, managedConf, managedKept)
				if before != managedOld {
					moveTo(t, "den", managedOld, before)
				}
				was := read(t, LearnedFile())
				b, err := Remember("den")
				if err != nil {
					t.Fatal(err)
				}
				if err := testSetup.AddTV("den", "samsung", managedElse); err != nil {
					t.Fatal(err)
				}
				if meanwhile {
					moveTo(t, "arc", managedOld, managedNow)
				}
				if err := b.Restore(); err != nil {
					t.Fatal(err)
				}
				if got := hostOf(t, "den"); got != before {
					t.Errorf("den is at %s, want %s", got, before)
				}
				if got := read(t, LearnedFile()); !meanwhile && got != was {
					t.Errorf("learned %q, was %q", got, was)
				}
				if meanwhile && hostOf(t, "arc") != managedNow {
					t.Errorf("arc is at %s: another command's change is lost", hostOf(t, "arc"))
				}
			})
		}
	}
}

// Forgetting a TV forgets where it was, so a new one of that name at the old address isn't looked for there.
func TestForgetARememberedAddress(t *testing.T) {
	managedHome(t, managedConf, "")
	moveTo(t, "den", managedOld, managedNow)
	if _, err := ForgetTV("den"); err == nil {
		t.Fatal("a TV in a config that can't be changed was forgotten")
	}
	if got := hostOf(t, "den"); got != managedNow {
		t.Errorf("at %s after a forget that was refused", got)
	}
	if err := os.Chmod(ConfigFile(), 0o600); err != nil {
		t.Fatal(err)
	}
	if name, err := ForgetTV("den"); name != "den" || err != nil {
		t.Fatalf("%q, %v", name, err)
	}
	if got := read(t, LearnedFile()); strings.Contains(got, "den") {
		t.Errorf("still remembered: %q", got)
	}
	if err := testSetup.AddTV("den", "samsung", managedOld); err != nil {
		t.Fatal(err)
	}
	if got := hostOf(t, "den"); got != managedOld {
		t.Errorf("the new one is at %s", got)
	}
}

// Where the config gives that address to another TV of the kind, nothing is remembered: an address that wouldn't be
// used must not be said to be saved. The error is for the log, so it has no address and no name.
func TestMoveToAnotherTVsAddressInAReadOnlyConfig(t *testing.T) {
	managedHome(t, managedConf, "")
	moved, err := MoveTV("samsung", "den", managedOld, "192.0.2.6")
	if moved || err == nil || strings.Contains(err.Error(), "192.0.2") || strings.Contains(err.Error(), "den") {
		t.Errorf("%v, %v", moved, err)
	}
	if got := hostOf(t, "den"); got != managedOld {
		t.Errorf("at %s", got)
	}
}

// The permission to turn a receiver on with the TV, given in a config that can't be changed, neither keeps a TV's
// new address from being remembered nor goes away.
func TestMoveWithAReceiverInAReadOnlyConfig(t *testing.T) {
	const receiver = "speaker_power = true\nspeaker_input = 'TV'\n"
	managedHome(t, strings.Replace(managedConf, managedTV, managedTV+receiver, 1), "")
	moveTo(t, "den", managedOld, managedNow)
	if got := hostOf(t, "den"); got != managedNow {
		t.Errorf("at %s", got)
	}
	s, _ := Settings()
	if _, tvs := TVs(s); tvs["den"].Value("speaker_power") != "1" {
		t.Error("the receiver isn't turned on any more")
	}
}

// A line that says nothing of use is no mistake of the user's, who didn't write it: it's as if it weren't there.
func TestARememberedAddressThatMakesNoSense(t *testing.T) {
	for _, value := range []string{"", "samsung", "'samsung 192.0.2.5'", "'samsung 192.0.2.5 192.0.2.9 more'", "'samsung 192.0.2.5 a=b'", "'samsung 192.0.2.5 -x'"} {
		t.Run(value, func(t *testing.T) {
			managedHome(t, managedConf, "RIMOKON_MOVED_TV_den="+value+"\n")
			if got := hostOf(t, "den"); got != managedOld {
				t.Errorf("at %s", got)
			}
		})
	}
}

// A TV that the config says no kind of is an LG, in what's remembered too.
func TestMoveWithoutAKindInAReadOnlyConfig(t *testing.T) {
	managedHome(t, "[tv.den]\nhost = '192.0.2.5'\n[speaker.arc]\nhost = '192.0.2.5'\n", "")
	for name, move := range map[string]func() (bool, error){
		"den": func() (bool, error) { return MoveTV("lg", "den", managedOld, managedNow) },
		"arc": func() (bool, error) { return MoveSpeaker("sonos", "arc", managedOld, managedNow) },
	} {
		if moved, err := move(); !moved || err != nil || hostOf(t, name) != managedNow {
			t.Errorf("%s: %v, %v, at %s", name, moved, err, hostOf(t, name))
		}
	}
	s, _ := Settings()
	if _, tvs := TVs(s); !tvs["den"].KindTaken() {
		t.Error("the TV's kind isn't taken to be an LG's any more, but said")
	}
}

// A table that can't be edited without the risk of breaking the config is one that can't be changed: what moves is
// remembered beside it. Setup, which the user runs to change the address, says so instead.
func TestMoveInATableThatCantBeEdited(t *testing.T) {
	const conf = "tv.den = { kind = 'samsung', host = '192.0.2.5' }\nspeaker.arc = { kind = 'heos', host = '192.0.2.5' }\n"
	for _, device := range []string{"den", "arc"} {
		t.Run(device, func(t *testing.T) {
			moveHome(t, conf, "", 0o600)
			for _, step := range [][2]string{{managedOld, managedNow}, {managedNow, managedElse}, {managedElse, managedOld}} {
				moveTo(t, device, step[0], step[1])
				if got := hostOf(t, device); got != step[1] {
					t.Errorf("at %s, want %s", got, step[1])
				}
				if got := read(t, ConfigFile()); got != conf {
					t.Errorf("the config is %q", got)
				}
			}
			if got := read(t, LearnedFile()); strings.TrimSpace(got) != "" {
				t.Errorf("still remembered: %q", got)
			}
		})
	}
}

// Whoever writes a config that Rimokon can't change is told the addresses too. Once they're in it, there's nothing
// more to say about them.
func TestToAddHasTheRememberedAddress(t *testing.T) {
	managedHome(t, managedConf, managedMAC)
	moveTo(t, "den", managedOld, managedNow)
	moveTo(t, "arc", managedOld, managedNow)
	told := func() string {
		t.Helper()
		learned, err := ToAdd()
		if err != nil {
			t.Fatal(err)
		}
		text, err := EncodeSettings(learned)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if got, want := told(), "[tv.den]\nmac = '02:00:00:00:00:0a'\nkind = 'samsung'\nhost = '192.0.2.9'\n[speaker.arc]\nhost = '192.0.2.9'\n"; got != want {
		t.Errorf("told %q, want %q", got, want)
	}
	edited(t, strings.ReplaceAll(managedConf, managedOld, managedNow))
	if got := told(); strings.Contains(got, "arc") {
		t.Errorf("told %q once it's there", got)
	}
}
