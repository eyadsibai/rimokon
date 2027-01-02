//go:build linux

package linuxapp

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const connectionSays = "rimokon: the adapter is in use" // as any command says it, in English

// remoteSaysWhy is what the remote says of a TV that can't be controlled, by the reason in status --json.
var remoteSaysWhy = []struct{ reason, en, ar string }{
	{"off", "The TV is off", "التلفاز مطفأ"},
	{"unreachable", "No answer: the TV is off or out of reach", "لا يستجيب التلفاز: إما أنه مطفأ أو يتعذّر الوصول إليه"},
	{"searching", "Looking for the TV on the network…", "جارٍ البحث عن التلفاز على الشبكة…"},
	{"another_device", "Another device has the TV's address: run rimokon setup", "جهاز آخر يستخدم عنوان التلفاز: شغّل rimokon setup"},
	{"not_paired", runPair, "غير مقترن: شغّل rimokon pair"},
	{"pairing_refused", "The TV no longer accepts this computer: run rimokon pair", "لم يعد التلفاز يقبل هذا الحاسوب: شغّل rimokon pair"},
	{"other", connectionSays, connectionSays},
	{"one of a later version", "Can't check the TV: run rimokon status", "تعذّر التحقق من التلفاز: شغّل rimokon status"},
}

// The remote has the reason in words of its own, in the person's language. The connection's are shown where they say
// more than the status does (#185). A TV that doesn't answer isn't said to be off.
func TestRemoteWindowSaysWhyTheTVCantBeControlled(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			s := newSmoke(t)
			s.withColourProbe()
			s.write("status.json", strings.Replace(unpairedStatus, `"paired":false,"reason":"not_paired"`, `"reason":"unreachable"`, 1), 0600)
			s.write("bin/rimokon", strings.Replace(fakeRimokon, `  "tv pipe")
`, `  "tv pipe") echo "`+connectionSays+`" >&2; exit 1 ;;
  "tv pipe never")
`, 1), 0755)
			s.start("remote", "LANGUAGE="+lang)
			s.waitFor("the TV", func(a appState) bool { return a.CanControlTV })
			s.write("hold-status-living_room", "", 0600) // the next status waits, so that what's set here stays
			for end := time.Now().Add(20 * time.Second); !s.exists("status-started-living_room"); time.Sleep(50 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("no other status was asked for")
				}
			}
			s.set("remote.pipe", "waking", false)
			says := func(tv map[string]any, want string) {
				t.Helper()
				s.set("remote.svc", "tv", tv)
				var texts []string
				for end := time.Now().Add(10 * time.Second); time.Now().Before(end); { // between two tries it has no error
					texts = nil
					for _, x := range s.colours().Texts {
						texts = append(texts, x.Text)
					}
					if slices.Contains(texts, want) {
						return
					}
				}
				t.Errorf("%v: it doesn't say %q: %q", tv, want, texts)
			}
			for _, c := range remoteSaysWhy {
				want := c.en
				if lang == "ar" {
					want = c.ar
				}
				says(map[string]any{"id": "living_room", "backend": "lg", "reachable": false, "reason": c.reason}, want)
			}
		})
	}
}
