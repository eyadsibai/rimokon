package doctor

import (
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// A TV's youtube_account: what it does, that it does nothing on a TV which can't, and that there is one, once YouTube
// was seen asking who's watching.
func TestYouTubeAccount(t *testing.T) {
	const asks, lg = "when YouTube asks who's watching, ", "kind = 'lg'"
	for name, c := range map[string]struct {
		tv    string
		asked bool
		want  Check // without a status it isn't spoken of
	}{
		"a number":              {lg + "\nyoutube_account = 2", false, Check{Status: OK, Detail: asks + "Rimokon chooses account 2"}},
		"a guest":               {lg + "\nyoutube_account = 'guest'", true, Check{Status: OK, Detail: asks + `Rimokon chooses "Watch as guest"`}},
		"not set":               {lg, false, Check{}},
		"not set, and it asked": {lg, true, Check{Status: Skip, Detail: asks + "somebody chooses an account on the TV"}},
		"a TV that can't":       {"kind = 'samsung'\nyoutube_account = 2", false, Check{Status: Warn, Detail: "youtube_account does nothing on this TV (kind = samsung)"}},
		"without one":           {"kind = 'samsung'", true, Check{}},
		"an unknown kind":       {"kind = 'toaster'\nyoutube_account = 2", true, Check{}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLab(t, "[tv.den]\nhost = '192.0.2.7'\n"+c.tv+"\n")
			l.DevMode = nil
			l.AskedWho = func(tv *config.Dict) bool { return c.asked && tv.Value("name") == "den" }
			var got []Check
			for _, check := range l.Run(t.Context()).Checks {
				if strings.Contains(check.Detail, "youtube_account") || strings.HasPrefix(check.Detail, asks) {
					got = append(got, check)
				}
			}
			switch c.want.Status {
			case "":
				if len(got) != 0 {
					t.Errorf("says %+v", got)
				}
				return
			case Warn:
				c.want.Fix = "remove youtube_account from [tv.den] in " + config.ConfigFile()
			case Skip:
				c.want.Fix = "youtube_account = 1 under [tv.den] in config.toml has Rimokon choose the first one"
			}
			c.want.Group, c.want.Title = "config", "den"
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("says %+v, want %+v", got, c.want)
			}
		})
	}
}
