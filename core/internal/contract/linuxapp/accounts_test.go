//go:build linux

package linuxapp

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// A video can wait for somebody at the TV: YouTube may ask who's watching (#152). Both windows say so while it does,
// by the words of rimokon youtube itself, and so does the line of a TV in a broadcast.
func TestTheWindowsNameTheAccounts(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			s := newControls(t, "LANGUAGE="+lang)
			words := appWords(t, lang)
			// From here on rimokon tv youtube says what the test has it say, until it ends
			const takes = `  "tv youtube --stdin"|"cast play --stdin")`
			if strings.Count(fakeRimokon, takes) != 1 {
				t.Fatal("the fixture's youtube is another")
			}
			s.write("new", strings.Replace(fakeRimokon, takes, `  "tv youtube --stdin")
    cat >/dev/null; n=0
    while [ ! -e "$HOME/youtube-ends" ]; do
      if [ -e "$HOME/youtube-$n" ]; then cat "$HOME/youtube-$n"; n=$((n+1)); else sleep 0.05; fi
    done ;;
  "cast play --stdin")`, 1), 0755)
			if err := os.Rename(filepath.Join(s.home, "new"), filepath.Join(s.home, "bin/rimokon")); err != nil {
				t.Fatal(err)
			}
			shows := func(surface, key string) {
				t.Helper()
				want := words[key].(string)
				s.sees(surface, fmt.Sprintf("%q", want), func(l looked) bool {
					// (in Arabic what the program says stands apart, which a mark behind it ends)
					return slices.ContainsFunc(l.Texts, func(x string) bool { return strings.HasSuffix(strings.TrimSuffix(x, "\u2069"), want) })
				})
			}
			// What's asked of somebody stands at the end, and is there in the smallest window too
			s.call("testSmallRemote")
			s.call("testSmallCast")
			uncut := func(surface, key string) {
				t.Helper()
				shows(surface, key)
				if cut, err := s.ipc("testCut", surface); err != nil || strings.Contains(cut, words[key].(string)) {
					t.Errorf("the %s window cuts off %s (%v)", surface, cut, err)
				}
			}
			for surface, play := range map[string]string{"remote": "remote.link.play", "cast": "cast.play"} {
				s.lines["youtube"] = 0
				if _, err := s.ipc("testFill", surface, "https://youtu.be/dQw4w9WgXcQ"); err != nil {
					t.Fatal(err)
				}
				shows(surface, play) // the button
				s.one("testPress", surface, words[play].(string))
				shows(surface, "remote.yt.startingLink")
				s.says("youtube", youtube.Waking)
				shows(surface, "remote.yt.waking")
				s.says("youtube", youtube.Waiting)
				uncut(surface, "remote.yt.pickAccount")
				s.write("youtube-ends", "", 0600)
				shows(surface, "remote.yt.playing")
				for _, file := range []string{"youtube-0", "youtube-1", "youtube-ends"} {
					if err := os.Remove(filepath.Join(s.home, file)); err != nil {
						t.Fatal(err)
					}
				}
			}

			s.says("cast", `{"state":"starting","title":"a","src":"https://youtu.be/dQw4w9WgXcQ","index":0,"position":0,"duration":0,"queue":[{"title":"a"}],"group":[`+
				`{"name":"living_room","kind":"lg","state":"connecting","waits_for":"account","message":"its words"},`+
				`{"name":"den","kind":"lg","state":"connecting","waits_for":"waking","message":"its words"}]}`)
			uncut("cast", "remote.yt.pickAccount")
			l := s.sees("cast", "the broadcast's TVs", func(l looked) bool {
				return slices.ContainsFunc(l.Texts, func(x string) bool { return strings.HasPrefix(x, "den · ") })
			})
			for _, line := range []string{"living room · " + words["remote.yt.pickAccount"].(string), "den · " + words["cast.tv.connecting"].(string)} {
				if !l.text(line) {
					t.Errorf("it doesn't show %q; it has %q", line, l.Texts)
				}
			}
			s.quit()
		})
	}
}
