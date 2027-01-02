package samsung

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

const cableMAC = "02:00:00:00:00:33"

// The TV's token doesn't go to what takes the remote's connection but doesn't say which TV it is, when the
// neighbour table has another MAC address there (#901). It may be the TV on a cable, saved with its Wi-Fi
// address, that's still starting: so it isn't called another device.
func TestTheTokenIsntShownToWhatDoesntSay(t *testing.T) {
	for name, tc := range map[string]struct {
		neighbour string
		info      string // what 8001 says; "shut": nothing takes connections there
		remote    bool   // whether 8002 is open
		tokens    int
		want      error
	}{
		"another device, 8001 shut":             {otherMAC, "shut", true, 0, device.ErrNoAnswer},
		"another device, 8001 says nothing":     {otherMAC, "text", true, 0, device.ErrNoAnswer},
		"the TV, 8001 shut":                     {tvMAC, "shut", true, 1, nil},
		"the TV, 8001 says nothing":             {tvMAC, "text", true, 1, nil},
		"not in the neighbour table, 8001 shut": {"", "shut", true, 1, nil},
		"no address in the table, 8001 shut":    {"00:00:00:00:00:00", "shut", true, 1, nil},
		"the TV on a cable, off":                {cableMAC, "shut", false, 0, device.ErrUnreachable},
	} {
		t.Run(name, func(t *testing.T) {
			before := savedAt("127.0.0.1", tvMAC)
			fresh(t, before)
			lan(t, "", map[string]string{"127.0.0.1": tc.neighbour})
			tv := newFakeTV(t)
			token(t, "12345678")
			tv.tokens["12345678"] = true
			d := tv.at("127.0.0.1", tvMAC)
			if tc.info == "shut" {
				d.infoPort = "1"
			} else {
				tv.info = tc.info
			}
			if !tc.remote {
				d.tlsPort = "1"
			}
			err := connect(t, d).Key(context.Background(), "home")
			if !errors.Is(err, tc.want) || errors.Is(err, follow.ErrAnother) {
				t.Errorf("%v", err)
			}
			if errors.Is(err, device.ErrNoAnswer) && (!strings.Contains(err.Error(), "doesn't say which TV it is") || strings.Contains(err.Error(), "127.0.0.1")) {
				t.Errorf("it says %q", err)
			}
			if len(tv.shown) != tc.tokens || conf(t) != before {
				t.Errorf("%d tokens shown, the config %q", len(tv.shown), conf(t))
			}
		})
	}
}

// What answers says of itself what it likes, also the TV's own Wi-Fi address, which the TV tells anyone. So the
// token goes only where the neighbour table has the MAC address saved for the TV, or the one it was paired at.
// Anywhere else the person is told how to confirm the TV, which isn't called another device: it may be on a
// cable since today.
func TestTheTokenIsShownOnlyAtTheTVsMACAddresses(t *testing.T) {
	const zeros = `={"device": {"PowerState": "on", "wifiMac": "00:00:00:00:00:00"}}`
	for name, tc := range map[string]struct {
		paired, now string // the TV's MAC address in the neighbour table when it was paired, and what's there now
		info        string
		tokens      int
		says        string
	}{
		"the TV on the cable it was paired on":                 {cableMAC, cableMAC, "", 1, ""},
		"the same, while it starts":                            {cableMAC, cableMAC, "shut", 1, ""},
		"paired on a cable, and on Wi-Fi now":                  {cableMAC, tvMAC, "", 1, ""},
		"not in the neighbour table":                           {cableMAC, "", "", 1, ""},
		"paired on Wi-Fi, and on a cable now":                  {tvMAC, cableMAC, "", 0, "setup"},
		"another device that gives the TV's Wi-Fi address":     {tvMAC, otherMAC, "", 0, "setup"},
		"another device that gives none":                       {tvMAC, otherMAC, "no_device", 0, "setup"},
		"another device that gives only zeros":                 {tvMAC, otherMAC, zeros, 0, "setup"},
		"paired on a cable, and another that gives the TV's":   {cableMAC, otherMAC, "", 0, "setup"},
		"paired on a cable, and another that gives none":       {cableMAC, otherMAC, "no_device", 0, "setup"},
		"paired on a cable, and another that says nothing":     {cableMAC, otherMAC, "text", 0, "doesn't say which TV it is"},
		"paired on a cable, and another that has only the key": {cableMAC, otherMAC, "shut", 0, "doesn't say which TV it is"},
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t, savedAt("127.0.0.1", tvMAC))
			macs := map[string]string{"127.0.0.1": tc.paired}
			lan(t, "", macs)
			tv := newFakeTV(t)
			if _, err := tv.at("127.0.0.1", tvMAC).Pair(context.Background(), io.Discard); err != nil {
				t.Fatal(err)
			}
			macs["127.0.0.1"] = tc.now
			d := tv.at("127.0.0.1", tvMAC) // a later command
			if tc.info == "shut" {
				d.infoPort = "1"
			} else {
				tv.set(func() { tv.info = tc.info })
			}
			err := connect(t, d).Key(context.Background(), "home")
			if (err == nil) != (tc.says == "") || errors.Is(err, follow.ErrAnother) {
				t.Errorf("%v", err)
			}
			if err != nil && (!strings.Contains(err.Error(), tc.says) || strings.Contains(err.Error(), "127.0.0.1")) {
				t.Errorf("it says %q", err)
			}
			if len(tv.shown) != tc.tokens || conf(t) != savedAt("127.0.0.1", tvMAC) {
				t.Errorf("%d tokens shown, the config %q", len(tv.shown), conf(t))
			}
		})
	}
}

// what8001Says are the answers of a TV at a MAC address that isn't known for it.
var what8001Says = map[string]string{
	"it gives the Wi-Fi's":  "",
	"it gives none":         "no_device",
	"it gives only zeros":   `={"device": {"PowerState": "on", "wifiMac": "00:00:00:00:00:00"}}`,
	"it gives nonsense too": `={"device": {"PowerState": "on", "wifiMac": "none"}}`,
}

// A TV that's on a cable since today. What needs no token goes on as before, and what does says what to do: to try
// again while the TV starts, and then to confirm it. From then on that's over, on the cable as on Wi-Fi.
func TestTheTVAtANewMACAddress(t *testing.T) {
	for name, info := range what8001Says {
		t.Run(name, func(t *testing.T) {
			before := savedAt("127.0.0.1", tvMAC)
			fresh(t, before)
			macs := map[string]string{"127.0.0.1": tvMAC}
			searches := lan(t, "", macs)
			tv := newFakeTV(t)
			tv.info = info
			token(t, "12345678")
			tv.tokens["12345678"] = true
			ctx, d := context.Background(), tv.at("127.0.0.1", tvMAC)
			key := func(when string, want error, shown int) {
				t.Helper()
				if err := connect(t, d).Key(ctx, "home"); !errors.Is(err, want) || errors.Is(err, follow.ErrAnother) {
					t.Errorf("%s: %v", when, err)
				}
				if got := len(tv.tokensShown()); got != shown {
					t.Errorf("%s: %d tokens shown, want %d", when, got, shown)
				}
				if _, err := connect(t, d).Volume(ctx); err != nil {
					t.Errorf("%s: its volume: %v", when, err)
				}
			}
			up := d.infoPort
			d.infoPort, macs["127.0.0.1"] = "1", cableMAC
			key("while it starts", errDoesntSay, 0)
			d.infoPort = up
			key("on a cable", errNewMAC, 0)
			key("again", errNewMAC, 0)
			if *searches != 1 {
				t.Errorf("%d searches", *searches)
			}
			if !d.NewMAC(cableMAC) || d.NewMAC(tvMAC) || d.NewMAC("") {
				t.Error("setup would ask about another than the cable's")
			}
			// One that gives no address of its own isn't taken for another TV, so setup asks there too
			if same, told := d.Is(ctx, "127.0.0.1"); same != (info == "") || told != same {
				t.Errorf("the TV by what it says: %v, %v", same, told)
			}
			if err := d.KeepMAC(cableMAC); err != nil {
				t.Fatal(err)
			}
			if d.NewMAC(cableMAC) {
				t.Error("setup would ask again")
			}
			key("confirmed", nil, 1)
			d.infoPort = "1"
			key("confirmed, while it starts", nil, 2)
			d.infoPort = up
			macs["127.0.0.1"] = tvMAC
			key("on Wi-Fi again", nil, 3)
			tv.set(func() { tv.tokens = map[string]bool{}; tv.next = "87654321" }) // it has forgotten Rimokon, and asks
			key("with a new token", nil, 5)                                        // the old one, and then the new one
			macs["127.0.0.1"] = cableMAC
			key("with that on the cable, where it took the old one", nil, 6)
			macs["127.0.0.1"] = tvMAC
			key("and on Wi-Fi", nil, 7)
			macs["127.0.0.1"] = otherMAC
			if info == "" {
				key("another device that gives the TV's", errNewMAC, 7)
			}
			if conf(t) != before {
				t.Errorf("the config is %q", conf(t))
			}
		})
	}
}

// A TV saved without its MAC address is the first that takes the token. What's there later, and has another, is
// neither shown the token nor saved as the TV.
func TestATVSavedWithoutItsMACAddress(t *testing.T) {
	before := strings.Replace(savedAt("127.0.0.1", ""), "mac = ''\n", "", 1)
	fresh(t, before)
	macs := map[string]string{"127.0.0.1": cableMAC}
	lan(t, "", macs)
	tv := newFakeTV(t)
	tv.set(func() { tv.deny = "ms.channel.unauthorized" })
	token(t, "12345678")
	d, ctx := tv.at("127.0.0.1", ""), context.Background()
	if err := connect(t, d).Key(ctx, "home"); !errors.Is(err, errDenied) {
		t.Errorf("refused: %v", err)
	}
	macs["127.0.0.1"] = tvMAC
	tv.set(func() { tv.deny = ""; tv.tokens["12345678"] = true })
	if err := connect(t, d).Key(ctx, "home"); err != nil { // the one that refused it isn't the TV for that
		t.Errorf("the first that takes it: %v", err)
	}
	macs["127.0.0.1"] = otherMAC
	if err := connect(t, d).Key(ctx, "home"); !errors.Is(err, errNewMAC) || len(tv.tokensShown()) != 2 {
		t.Errorf("another: %v, %d tokens shown", err, len(tv.tokensShown()))
	}
	if _, err := connect(t, d).Status(ctx); err != nil || conf(t) != before {
		t.Errorf("another's status: %v, the config %q", err, conf(t))
	}
	macs["127.0.0.1"] = tvMAC
	tv.set(func() { tv.info = what8001Says["it gives only zeros"] }) // while its Wi-Fi is off
	if _, err := connect(t, d).Status(ctx); err != nil || conf(t) != before {
		t.Errorf("its status without Wi-Fi: %v, the config %q", err, conf(t))
	}
	tv.set(func() { tv.info = "" })
	if _, err := connect(t, d).Status(ctx); err != nil || conf(t) != savedAt("127.0.0.1", tvMAC) {
		t.Errorf("its own status: %v, the config %q", err, conf(t))
	}
}

// A TV saved by a name is whatever that name leads to: what counts is where the connection goes. With remote = true,
// that's the router in front of the TV, whose MAC address says nothing of it.
func TestTheTokenOfATVSavedByAName(t *testing.T) {
	fresh(t, savedAt("localhost", tvMAC))
	lan(t, "", map[string]string{"localhost": tvMAC, "127.0.0.1": otherMAC, "::1": otherMAC})
	tv := newFakeTV(t)
	token(t, "12345678")
	tv.tokens["12345678"] = true
	if err := connect(t, tv.at("localhost", tvMAC)).Key(context.Background(), "home"); !errors.Is(err, errNewMAC) || len(tv.tokensShown()) != 0 {
		t.Errorf("%v, %d tokens shown", err, len(tv.tokensShown()))
	}
	t.Setenv(route.Selected, "localhost")
	if err := connect(t, tv.at("localhost", tvMAC)).Key(context.Background(), "home"); err != nil || len(tv.tokensShown()) != 1 {
		t.Errorf("with a remote route: %v, %d tokens shown", err, len(tv.tokensShown()))
	}
}

// A TV that's known on its cable is found at another address there too, when it also says that it's the TV: a
// repeater's MAC address, where the TV took its token as well, is every TV's behind it.
func TestFollowsToAKnownMACAddress(t *testing.T) {
	const another = `={"device": {"PowerState": "on", "wifiMac": "` + otherMAC + `"}}`
	for name, tc := range map[string]struct {
		took, info string
		follows    bool
	}{
		"the TV on its cable":             {cableMAC, "", true},
		"another TV behind the repeater":  {cableMAC, another, false},
		"one behind it that doesn't say":  {cableMAC, "no_device", false},
		"one that says it's the TV":       {otherMAC, "", false},
		"where no token was taken before": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t, savedAt(emptied, tvMAC))
			lan(t, "127.0.0.1", map[string]string{"127.0.0.1": cableMAC})
			tv := newFakeTV(t)
			tv.info = tc.info
			token(t, "12345678")
			tv.tokens["12345678"] = true
			d, want := tv.at(emptied, tvMAC), emptied
			if tc.follows {
				want = "127.0.0.1"
			}
			took(t, "12345678", tc.took)
			if h, err := d.Host(context.Background()); h != want || err != nil {
				t.Errorf("the TV is at %q, %v", h, err)
			}
			if tc.follows {
				if err := connect(t, d).Key(context.Background(), "home"); err != nil || len(tv.tokensShown()) != 1 {
					t.Errorf("a key: %v, %d tokens shown", err, len(tv.tokensShown()))
				}
			}
			if conf(t) != savedAt(want, tvMAC) {
				t.Errorf("the config is %q", conf(t))
			}
		})
	}
}

// What is known at a MAC address where the TV took its token, and says it's another, is another behind the same repeater.
func TestAnotherTVBehindTheSameRepeater(t *testing.T) {
	fresh(t, savedAt("127.0.0.1", tvMAC))
	lan(t, "", map[string]string{"127.0.0.1": cableMAC})
	tv := newFakeTV(t)
	tv.info = `={"device": {"PowerState": "on", "wifiMac": "` + otherMAC + `"}}`
	token(t, "12345678")
	took(t, "12345678", cableMAC)
	d, ctx := tv.at("127.0.0.1", tvMAC), context.Background()
	if err := connect(t, d).Key(ctx, "home"); !errors.Is(err, follow.ErrAnother) || len(tv.tokensShown()) != 0 {
		t.Errorf("%v, %d tokens shown", err, len(tv.tokensShown()))
	}
	if d.Inventory(ctx, device.Config{Host: "127.0.0.1", Fields: map[string]string{"mac": tvMAC}}).Reachable {
		t.Error("tvs shows it as the TV")
	}
	if same, told := d.Is(ctx, "127.0.0.1"); same || !told {
		t.Errorf("setup takes it for the TV: %v, %v", same, told)
	}
}

// A TV that's saved with its cable's MAC address, typed in, and is on Wi-Fi since today: it gives an address that
// isn't saved, as another TV does. Once it's confirmed it's the TV everywhere.
func TestATVSavedWithItsCablesAddress(t *testing.T) {
	before := savedAt("127.0.0.1", cableMAC)
	fresh(t, before)
	lan(t, "", map[string]string{"127.0.0.1": tvMAC})
	tv := newFakeTV(t)
	token(t, "12345678")
	tv.tokens["12345678"] = true
	d, ctx := tv.at("127.0.0.1", cableMAC), context.Background()
	shown := func() bool {
		return d.Inventory(ctx, device.Config{Host: "127.0.0.1", Fields: map[string]string{"mac": cableMAC}}).Reachable
	}
	if err := connect(t, d).Key(ctx, "home"); !errors.Is(err, follow.ErrAnother) || shown() {
		t.Errorf("before: %v, in tvs: %v", err, shown())
	}
	if !d.NewMAC(tvMAC) {
		t.Error("setup wouldn't ask")
	}
	if err := d.KeepMAC(tvMAC); err != nil {
		t.Fatal(err)
	}
	if err := connect(t, d).Key(ctx, "home"); err != nil || !shown() {
		t.Errorf("confirmed: %v, in tvs: %v", err, shown())
	}
	if _, err := connect(t, d).Status(ctx); err != nil || conf(t) != before {
		t.Errorf("its status: %v, the config %q", err, conf(t))
	}
}

// A TV paired at an address that RIMOKON_SAMSUNG_HOST gave has a token of its own, which goes nowhere else either. Set up
// since, it's known where it was paired.
func TestTheTokenOfATVGivenByItsAddress(t *testing.T) {
	fresh(t, savedAt(emptied, otherMAC))
	macs := map[string]string{"127.0.0.1": cableMAC}
	lan(t, "", macs)
	tv, ctx := newFakeTV(t), context.Background()
	d := tv.at(emptied, otherMAC)
	t.Setenv("RIMOKON_SAMSUNG_HOST", "127.0.0.1")
	if _, err := d.Pair(ctx, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := connect(t, d).Key(ctx, "home"); err != nil || len(tv.tokensShown()) != 1 {
		t.Errorf("where it was paired: %v, %d tokens shown", err, len(tv.tokensShown()))
	}
	for _, mac := range []string{tvMAC, otherMAC} { // also where the one that's set up is, as it's not that one's token
		macs["127.0.0.1"] = mac
		err := connect(t, d).Key(ctx, "home")
		if !errors.Is(err, errNewMACGiven) || !strings.Contains(err.Error(), "rimokon pair") || len(tv.tokensShown()) != 1 {
			t.Errorf("at %s: %v, %d tokens shown", mac, err, len(tv.tokensShown()))
		}
	}
	t.Setenv("RIMOKON_SAMSUNG_HOST", "")
	macs["127.0.0.1"] = cableMAC
	if err := os.WriteFile(config.ConfigFile(), []byte(savedAt("127.0.0.1", tvMAC)), 0o600); err != nil {
		t.Fatal(err)
	}
	d = tv.at("127.0.0.1", tvMAC)
	if d.NewMAC(cableMAC) || !d.NewMAC(otherMAC) {
		t.Error("setup doesn't know where it was paired")
	}
	if err := connect(t, d).Key(ctx, "home"); err != nil || len(tv.tokensShown()) != 2 {
		t.Errorf("set up since: %v, %d tokens shown", err, len(tv.tokensShown()))
	}
	if left, _ := filepath.Glob(filepath.Join(config.KeysDir(), "override-*")); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}

// Where a token was taken is noted for that token, and only while the TV has it: not when another command has paired
// with something else meanwhile, or the TV is gone from the settings. That it can't be noted keeps no key back.
func TestNotingWhereTheTokenWasTaken(t *testing.T) {
	fresh(t, savedAt("127.0.0.1", tvMAC))
	lan(t, "", map[string]string{"127.0.0.1": cableMAC})
	tv := newFakeTV(t)
	d := tv.at("127.0.0.1", tvMAC)
	file := pair.Path("samsung", "living", "token")
	noted := func(token string) bool { return len(pair.MACs(file, token)) != 0 }
	token(t, "87654321")
	if err := d.noteMAC(file, "12345678", cableMAC); err != nil || noted("12345678") || noted("87654321") {
		t.Errorf("paired again meanwhile: %v, %v, %v", err, noted("12345678"), noted("87654321"))
	}
	for _, mac := range []string{"", "00:00:00:00:00:00", "nonsense"} {
		if err := d.noteMAC(file, "87654321", mac); err != nil || noted("87654321") {
			t.Errorf("%q was noted: %v", mac, err)
		}
	}
	if err := os.WriteFile(config.ConfigFile(), []byte(savedAt("127.0.0.9", otherMAC)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.noteMAC(file, "87654321", cableMAC); err != nil || noted("87654321") {
		t.Errorf("the settings have another TV: %v", err)
	}

	fresh(t, savedAt("127.0.0.1", ""))
	token(t, "12345678")
	tv.set(func() { tv.tokens["12345678"] = true })
	if err := os.MkdirAll(filepath.Join(file+".macs", "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := connect(t, tv.at("127.0.0.1", "")).Key(context.Background(), "home"); err != nil || noted("12345678") {
		t.Errorf("a note that can't be written: %v", err)
	}
}

// Two commands at once may see the TV at two of its MAC addresses: neither loses the other's. Once an address is
// noted, a key doesn't lock the settings for it.
func TestTwoCommandsNoteAtOnce(t *testing.T) {
	fresh(t, savedAt("127.0.0.1", tvMAC))
	lan(t, "", map[string]string{"127.0.0.1": tvMAC})
	tv := newFakeTV(t)
	token(t, "12345678")
	tv.set(func() { tv.tokens["12345678"] = true })
	file := pair.Path("samsung", "living", "token")
	var wg sync.WaitGroup
	for _, mac := range []string{tvMAC, otherMAC, cableMAC} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := tv.at("127.0.0.1", tvMAC).noteMAC(file, "12345678", mac); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if macs := pair.MACs(file, "12345678"); len(macs) != 3 {
		t.Errorf("noted %q", macs)
	}
	lock := filepath.Join(config.StateDir(), "settings.lock")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := connect(t, tv.at("127.0.0.1", tvMAC)).Key(context.Background(), "home"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lock); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a key locked the settings (%v)", err)
	}
}

// took notes that living took token at this MAC address.
func took(t *testing.T, token, mac string) {
	t.Helper()
	if mac == "" {
		return
	}
	if err := pair.TookAt(pair.Path("samsung", "living", "token"), token, config.NormMAC(mac)); err != nil {
		t.Fatal(err)
	}
}

// tokensShown are the tokens that the TV's remote control was sent.
func (tv *fakeTV) tokensShown() []string {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return slices.Clone(tv.shown)
}

// A TV on a cable wakes by the cable's MAC address, and the one saved is its Wi-Fi's.
func TestWhereAWakePacketGoes(t *testing.T) {
	fresh(t, savedAt("127.0.0.1", tvMAC))
	tv := newFakeTV(t)
	at := func(saved string, want ...string) {
		t.Helper()
		if got := tv.at("127.0.0.1", saved).wakeAt(); !slices.Equal(got, want) {
			t.Errorf("saved as %q: %q, want %q", saved, got, want)
		}
	}
	token(t, "12345678")
	at("")
	at(tvMAC, tvMAC)
	took(t, "12345678", tvMAC)
	took(t, "12345678", cableMAC)
	at(tvMAC, tvMAC, "020000000033")
	at("02-00-00-00-00-30", "02-00-00-00-00-30", "020000000033")
	at("", "020000000030", "020000000033")
	token(t, "87654321") // paired anew: what took the old one may be another
	at(tvMAC, tvMAC)
}
