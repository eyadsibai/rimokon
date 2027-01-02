//go:build linux

package linuxapp

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

// fromTheRight says whether a line is read from the right, by its first letter, as Qt goes by. What stands apart (from U+2066, U+2067
// or U+2068 to U+2069) doesn't count, and a picture of the font's own counts as a Latin letter.
func fromTheRight(line string) bool {
	apart := 0
	for _, r := range line {
		switch {
		case r >= '\u2066' && r <= '\u2068':
			apart++
		case r == '\u2069':
			apart = max(0, apart-1)
		case apart > 0:
		case r == '\u200f' || unicode.Is(unicode.Arabic, r) && unicode.IsLetter(r):
			return true
		case unicode.IsLetter(r) || unicode.Is(unicode.Co, r):
			return false
		}
	}
	return false
}

// readsInArabic fails for a line with Arabic words that begins at the left, where its words stand in the wrong order.
func (l looked) readsInArabic(t *testing.T) {
	t.Helper()
	for _, text := range l.Texts {
		if strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Arabic, r) && unicode.IsLetter(r) }) && !fromTheRight(text) {
			t.Errorf("%q is read from the left", text)
		}
	}
}

// What stands under the box to type in says what typing does now. In Arabic it begins at the right, also when a sign comes first,
// or a key's name in Latin letters.
func TestWhatStandsUnderTheBoxInArabic(t *testing.T) {
	t.Parallel()
	words := appWords(t, "ar")
	word := func(id string) string { return words[id].(string) }
	for _, c := range []struct{ kind, hint string }{{"lg", "remote.hint.defaultLg"}, {"samsung", "remote.hint.default"}} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			s := newPerson(t, onKind(t, c.kind))
			s.opens("LANGUAGE=ar")
			under := func(what, has string) {
				t.Helper()
				l := s.sees("remote", what, func(l looked) bool {
					return slices.ContainsFunc(l.Texts, func(text string) bool { return strings.Contains(text, has) })
				})
				l.readsInArabic(t)
				if !slices.ContainsFunc(l.Rights, func(text string) bool { return strings.Contains(text, has) && fromTheRight(text) }) {
					t.Errorf("%s: %q isn't at the right", what, has)
				}
			}
			part := func(id string) string { first, _, _ := strings.Cut(word(id), "%1"); return first } // up to what's put in
			s.types("/")
			under("what Enter does", word(c.hint))
			s.says("tv", `{"keyboard":true}`)
			under("that the TV's keyboard is open", word("remote.hint.tvKeyboard"))
			s.says("tv", `{"keyboard":false,"grid":"Prime Video"}`)
			under("that typing walks the app's letters", part("remote.hint.gridTyping"))
			s.says("tv", `{"grid_left":12}`)
			under("how much is left", part("remote.hint.gridLeftFocused"))
			s.says("tv", `{"grid_left":0,"grid_error":"open its search first"}`)
			under("what the app didn't take", "open its search first")
			s.says("tv", `{"grid_error":null}`)
			s.types("a ⏎")
			under("what the keys do after Enter", word("remote.hint.keysBackspace"))
			s.types("↓")
			s.types("/")
			under("that typing walks the app's letters again", part("remote.hint.gridTyping"))
			s.says("tv", `{"keyboard":false,"grid":null}`)
			s.pastes(aPlaylist)
			under("what a link is", word("remote.link.noVideo.playlist"))
			s.types("⏎")
			s.types("Esc")
			under("why a link doesn't play", word("remote.link.noVideo.playlist"))
			s.quit()
		})
	}
}
