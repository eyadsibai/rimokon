//go:build linux

package linuxapp

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A status that fails is said in the app's own words, in both windows. What rimokon wrote to stderr is in neither of
// them, nor in what the app sends to the log: it may name a device. Rimokon logs its own failures.
func TestNoWindowShowsWhatAStatusWroteToStderr(t *testing.T) {
	t.Parallel()
	const private = "the den at 192.0.2.7"
	for _, code := range []string{"1", "2"} { // 2 is for settings that can't be read
		t.Run("exit "+code, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, fakeStatus)
			s.rimokonIs(`echo "fixture status refused" >&2; exit 1`, `echo "rimokon: `+private+` said no" >&2; exit `+code)
			s.rimokonIs("log*) cat >/dev/null ;;", `log*) cat >> "$HOME/logged" ;;`)
			s.opens()
			s.call("open", "cast")
			s.write("refuse-status", "", 0600)
			s.call("testAsk")
			en := appWords(t, "en")
			failed := en["service.statusFailed"].(string)
			for window, says := range map[string]string{"remote": failed, "cast": strings.Replace(en["cast.subtitle"].(string), "%1", failed, 1)} {
				l := s.sees(window, "that it failed", func(l looked) bool {
					return slices.ContainsFunc(l.Texts, func(text string) bool { return strings.HasPrefix(text, says) })
				})
				if strings.Contains(fmt.Sprintf("%+v", l), private) {
					t.Errorf("the %s window shows what rimokon wrote to stderr: %+v", window, l)
				}
			}
			var logged string
			s.until("its line in the log", func() bool {
				b, _ := os.ReadFile(filepath.Join(s.home, "logged"))
				logged = string(b)
				return strings.Contains(logged, "rimokon status --json: exit "+code)
			})
			if strings.Contains(logged, private) {
				t.Errorf("the log has what rimokon wrote to stderr: %s", logged)
			}
			s.quit()
		})
	}
}
