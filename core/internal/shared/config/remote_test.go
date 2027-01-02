package config

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// The drivers know a device only by its address, so each reading of the settings tells the route package
// which ones are away: of the TVs, and of the speakers.
func TestTheSettingsSayWhatIsAway(t *testing.T) {
	sandbox(t)
	t.Cleanup(func() { route.Saved(nil) })
	read := func(text string) {
		t.Helper()
		write(t, ConfigFile(), text)
		if _, err := Settings(); err != nil {
			t.Fatal(err)
		}
	}
	read(`[tv.den]
kind = "lg"
host = "192.0.2.10"
remote = true
[tv.loft]
kind = "lg"
host = "loft.example"
remote = false
[tv.bed]
kind = "lg"
host = "192.0.2.12"
[tv.bedcast]
kind = "chromecast"
host = "192.0.2.10"
remote = false
[speaker.arc]
kind = "sonos"
host = "192.0.2.20"
remote = true
[speaker.one]
kind = "sonos"
host = "192.0.2.21"
`)
	for host, want := range map[string]bool{"192.0.2.10": true, "loft.example": false, "192.0.2.12": false, "192.0.2.20": true, "192.0.2.21": false} {
		if got := route.Marked(host); got != want {
			t.Errorf("%s: away %v, want %v", host, got, want)
		}
	}
	if route.Remote("loft.example") {
		t.Error("remote = false is for a TV at home")
	}
	read("[tv.den]\nkind = \"lg\"\nhost = \"192.0.2.10\"\n")
	if route.Marked("192.0.2.10") || route.Marked("192.0.2.20") {
		t.Error("what the settings said before counts still")
	}
}
