package cli

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// Only an LG TV is looked for, and HDMI-CEC has no address: any other TV without one can't be
// asked, unless its kind's variable gives one.
func TestWhatHasNoAddress(t *testing.T) {
	variables := config.AddressVariables()
	for kind, itsOwn := range map[string]string{"samsung": "RIMOKON_SAMSUNG_HOST", "androidtv": "RIMOKON_ANDROIDTV_HOST",
		"firetv": "RIMOKON_FIRETV_HOST", "roku": "RIMOKON_ROKU_HOST", "chromecast": "RIMOKON_CAST_HOST", "dlna": "RIMOKON_CAST_HOST", "lg": "", "cec": ""} {
		t.Run(kind, func(t *testing.T) {
			sandbox(t, "[tv.den]\nkind = '"+kind+"'\n[tv.attic]\nkind = '"+kind+"'\nhost = '127.250.250.250'\n")
			for _, v := range variables {
				t.Setenv(v, "")
			}
			b := &rimokon{}
			always := itsOwn == ""
			if got := b.hasAddress("den"); got != always {
				t.Errorf("with no address: %v", got)
			}
			if !b.hasAddress("attic") || !b.hasAddress("gone") {
				t.Error("one with an address, or one that isn't set up, has none")
			}
			for _, v := range variables {
				t.Setenv(v, "127.250.250.251")
				if got, want := b.hasAddress("den"), always || v == itsOwn; got != want {
					t.Errorf("with %s: %v, want %v", v, got, want)
				}
				t.Setenv(v, "")
			}
		})
	}
}
