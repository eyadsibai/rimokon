package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/mqtt"
	"github.com/eyadsibai/rimokon/core/internal/schedule"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
)

// What Rimokon learns by itself about a TV leaves the review as it is: its MAC address, the port its
// adb is at, and a new address once its MAC address is known. Another TV's MAC address doesn't.
func TestMQTTWhatIsLearnedNeedsNoNewReview(t *testing.T) {
	for kind, file := range map[string]string{"lg": "client-key", "samsung": "token", "androidtv": "fingerprint"} {
		t.Run(kind, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			sandbox(t, fmt.Sprintf("[tv.den]\nkind='%s'\nhost='192.0.2.10'\n", kind))
			must(config.WritePrivate(pair.Path(kind, "den", file), []byte(strings.Repeat("a", 64))))
			must(os.MkdirAll(scenesDir(), 0o700))
			must(os.WriteFile(filepath.Join(scenesDir(), "night"), []byte("off\n"), 0o600))
			p := mqtt.Profile{Broker: "tls://broker.example:8883", Export: []mqtt.Export{{Kind: "tv", Name: "den"}, {Kind: "scene", Name: "night", TV: "den"}}}
			path := filepath.Join(t.TempDir(), "review.json")
			review := func() {
				t.Helper()
				_, err := mqtt.Review(p, path, exported(t, p.Export...))
				must(err)
			}
			reviewed := func() bool {
				t.Helper()
				_, err := mqtt.Open(p, path, exported(t, p.Export...))
				return err == nil
			}
			review()
			running := exported(t, p.Export...)[0].Device.(*mqttTarget)
			tv := config.OpenedTV{Kind: kind, Name: "den", Host: "192.0.2.10"}
			must(config.LearnTV(tv, "192.0.2.10", "02:00:00:00:00:20"))
			if _, _, err := running.selected(); err != nil || !reviewed() {
				t.Error("a MAC address learned needs a new review")
			}
			_, err := config.SetOpenedTVFields(tv, "", config.Field{Key: "adbport", Value: "5555"})
			must(err)
			if kind == "androidtv" && !reviewed() {
				t.Error("an adb port found again needs a new review")
			}
			review()
			moved, err := config.MoveTV(kind, "den", "192.0.2.10", "192.0.2.11")
			if must(err); !moved || !reviewed() {
				t.Error("the same TV at a new address needs a new review")
			}
			must(config.SetTVFields(kind, "den", "", config.Field{Key: "mac", Value: "02:00:00:00:00:99"}))
			if reviewed() {
				t.Error("another TV has the first one's review")
			}
		})
	}
}

// What was approved is the TV paired then. Pairing with another one under the same name and at the
// same address asks for a new review, whatever the kind keeps of a pairing.
func TestMQTTNewPairingNeedsANewReview(t *testing.T) {
	for _, c := range []struct{ kind, file string }{{"lg", "client-key"}, {"samsung", "token"}, {"androidtv", "fingerprint"}} {
		t.Run(c.kind, func(t *testing.T) {
			sandbox(t, fmt.Sprintf("[tv.den]\nkind='%s'\nhost='127.0.0.1'\n", c.kind))
			save := func(digit string) {
				t.Helper()
				if err := config.WritePrivate(pair.Path(c.kind, "den", c.file), []byte(strings.Repeat(digit, 64))); err != nil {
					t.Fatal(err)
				}
			}
			save("a")
			d := exported(t, mqtt.Export{Kind: "tv", Name: "den"})[0].Device
			was := d.Revision()
			save("a")
			if !schedule.SameIdentity(was, d.Revision()) {
				t.Error("the same pairing counts as another")
			}
			save("b")
			if schedule.SameIdentity(was, d.Revision()) {
				t.Error("a new pairing inherited the approval")
			}
		})
	}
}

// An Android TV paired before Rimokon kept its fingerprint gets one the next time it's used. The bridge
// would do that itself, right after the review, and take it for a new pairing.
func TestMQTTAndroidTVThatIsNotKnownYetIsNotApproved(t *testing.T) {
	sandbox(t, "[tv.den]\nkind='androidtv'\nhost='127.0.0.1'\n")
	_, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{{Kind: "tv", Name: "den"}}})
	if err == nil || !strings.Contains(err.Error(), "rimokon pair") {
		t.Errorf("approved a TV that can't be told from another: %v", err)
	}
}
