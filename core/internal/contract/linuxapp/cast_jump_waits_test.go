//go:build linux

package linuxapp

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A TV that takes no jump while it's paused goes there once it plays again (#782). Both windows say so until then, in
// the app's language. Of several TVs the Cast window says which ones it is; the remote has one line for all of them.
func TestTheWindowsShowAJumpThatWaits(t *testing.T) {
	for lang, goesOn := range map[string]string{
		"en": "goes on from 3:20 when it plays again",
		"ar": "سيُستكمل من 3:20 عند متابعة التشغيل",
	} {
		t.Run(lang, func(t *testing.T) {
			words := appWords(t, lang)
			word := func(key string) string { return words[key].(string) }
			s := newControls(t, "LANGUAGE="+lang)
			s.one("testPress", "remote", word("remote.tab.cast"))
			paused, tvPaused := word("cast.state.paused"), word("cast.tv.paused")
			if paused != word("remote.cast.paused") {
				t.Fatal("the windows don't say the same of a paused cast")
			}
			// Two TVs in one state, of which the first has the jump to make or not
			two := func(state, waits string) string {
				return fmt.Sprintf(`%[2]s,"group":[{"name":"den","kind":"lg","state":%[1]q,"message":"","position":200%[2]s},`+
					`{"name":"guest_room","kind":"dlna","state":%[1]q,"message":"","position":200}]`, state, waits)
			}
			const waits = `,"jump_waits":true`
			for _, c := range []struct {
				title, state, more string
				cast, remote       []string // what they say
			}{
				{"waits", "paused", waits, []string{paused + " · " + goesOn}, []string{paused + " · " + goesOn, "3:20"}},
				{"is about to jump", "playing", waits, []string{word("cast.state.playing")}, []string{word("remote.cast.playing")}},
				{"has jumped", "paused", "", []string{paused}, []string{paused}},
				{"one of two", "paused", two("paused", waits),
					[]string{paused, "den · " + tvPaused + " · " + goesOn, "guest room · " + tvPaused}, []string{paused + " · " + goesOn}},
				{"one of two, about to", "playing", two("playing", waits),
					[]string{"den · " + word("cast.tv.playing"), "guest room · " + word("cast.tv.playing")}, []string{word("remote.cast.playing")}},
			} {
				s.says("cast", fmt.Sprintf(`{"state":%q,"message":"","title":%q,"src":"/v/a.mp4","index":0,"position":200,"duration":600,"queue":[{"title":"a","src":"/v/a.mp4"}]%s}`,
					c.state, c.title, c.more))
				for surface, want := range map[string][]string{"cast": c.cast, "remote": c.remote} {
					l := s.sees(surface, fmt.Sprintf("%q of the cast that %q", want, c.title), func(l looked) bool {
						for _, text := range want {
							if !l.text(text) {
								return false
							}
						}
						return l.text(c.title)
					})
					for _, text := range l.Texts {
						if strings.Contains(text, goesOn) && !slices.Contains(want, text) {
							t.Errorf("%s: the %s window says %q too", c.title, surface, text)
						}
					}
				}
			}
			s.quit()
		})
	}
}
