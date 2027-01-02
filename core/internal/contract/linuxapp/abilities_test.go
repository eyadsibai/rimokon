//go:build linux

package linuxapp

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/kindtable"
)

// What the two windows show for each kind of TV, by what `status --json` says it can do (#863), and as
// they did when they went by its brand: testdata/kinds.txt was recorded then. A kind whose name no window
// knows gets the same windows, if it can do the same. RIMOKON_GOLDEN=write records it again.
func TestTheWindowsShowWhatEachKindOfTVCanDo(t *testing.T) {
	needQuickshell(t) // or each kind is skipped, and the record is empty
	type object = map[string]any
	kinds := []string{"lg", "samsung", "androidtv", "firetv", "roku", "chromecast", "dlna", "cec"}
	table, unknown := kindtable.New(kinds...), kindtable.New(kinds...)
	for _, line := range strings.Split(strings.TrimSpace(readSource(t, "core", "internal", "cli", "testdata", "kinds", "abilities.jsonl")), "\n") {
		var says struct{ TV, Row object }
		if err := json.Unmarshal([]byte(line), &says); err != nil {
			t.Fatal(err)
		}
		kind := says.TV["backend"].(string)
		for _, name := range []string{kind, "unknown"} {
			if kind == "invented" && name != kind { // no window knows that one either
				continue
			}
			to := table
			if name != kind {
				to = unknown
			}
			t.Run(kind+", called "+name, func(t *testing.T) {
				tv := object{"id": "living_room", "reachable": true, "on": true, "volume": nil}
				maps.Copy(tv, says.TV)
				tv["backend"] = name
				row := func(id string) object {
					o := object{"id": id, "host": "127.250.250.250"}
					maps.Copy(o, says.Row)
					o["kind"] = name
					return o
				}
				status, err := json.Marshal(object{"tv": tv, "speaker": object{}, "screen": object{}, "setup": object{"configured": true}, "scenes": []any{},
					"tvs": []object{row("living_room"), row("den")}})
				if err != nil {
					t.Fatal(err)
				}
				s := controlsOn(t, string(status))
				look := func(surface string) string {
					l := s.sees(surface, "itself", func(l looked) bool { return len(l.Texts) > 4 })
					return fmt.Sprintf("%d boxes, %d sliders, %d switches, %d keys\nsays %q\nbuttons %q", l.Boxes, len(l.Bars), l.Switches, len(l.Keys), l.Texts, l.Buttons)
				}
				s.sees("remote", "its TV", func(l looked) bool { return strings.Contains(fmt.Sprint(l.Texts), "living room") })
				for _, surface := range []string{"remote", "cast"} {
					shown := look(surface)
					if kind == "invented" { // as one that takes only a cast, and no YouTube app
						continue
					}
					to.Add(kind, name, surface, shown)
				}
				for _, surface := range []string{"remote", "cast"} {
					for _, typed := range [][2]string{{"words typed", "cats"}, {"a link to a video", "https://youtu.be/dQw4w9WgXcQ"}} {
						what, words := typed[0], typed[1]
						if _, err := s.ipc("testFill", surface, words); err != nil {
							t.Fatal(err)
						}
						if shown := look(surface); kind != "invented" {
							to.Add(kind, name, surface+", with "+what, shown)
						}
					}
					if _, err := s.ipc("testFill", surface, "https://youtu.be/dQw4w9WgXcQ"); err != nil {
						t.Fatal(err)
					}
					shown := look(surface)
					if kind == "invented" && surface == "cast" && strings.Contains(shown, appWords(t, "en")["cast.link.youtubeHint"].(string)) {
						t.Errorf("a kind that no window knows: its YouTube app is offered by %s", shown)
					}
				}
				s.quit()
			})
		}
	}
	path := contract.Repo("core", "internal", "contract", "linuxapp", filepath.Join("testdata", "kinds.txt"))
	table.Hold(t, path)
	unknown.Hold(t, path)
}

// awayFrom is a TV of this kind that's away from home, where it can't be cast to from here.
func awayFrom(t *testing.T, kind string) string {
	t.Helper()
	return strings.ReplaceAll(replaceOne(t, onKind(t, kind), `"can_keys":`, `"via":"tailscale","can_link":true,"can_keys":`), `"can_cast":true`, `"can_cast":false`)
}

// A TV that's away isn't one on a cable, although neither takes a cast (#191): its apps are there, and the box for
// words and links.
func TestATVAwayIsNotOneOnACable(t *testing.T) {
	en := appWords(t, "en")
	for _, kind := range []string{"samsung", "chromecast", "dlna", "lg"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			s := controlsOn(t, awayFrom(t, kind))
			l := s.sees("remote", "its apps and its box", func(l looked) bool { return l.Boxes == 1 && slices.Contains(l.Buttons, "Netflix") })
			if l.text(en["remote.cec.hint"].(string)) || slices.Contains(l.Buttons, en["remote.cec.input"].(string)) {
				t.Errorf("it says that it's on a cable: %q", l.Texts)
			}
			if slices.Contains(l.Buttons, en["remote.tab.cast"].(string)) {
				t.Errorf("it offers to cast: %q", l.Buttons)
			}
			s.quit()
		})
	}
}
