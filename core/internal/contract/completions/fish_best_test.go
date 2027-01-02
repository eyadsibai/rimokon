package completions

import "testing"

// fish 4.2.1, which Ubuntu 26.04 has, answers a script (complete -C) also with what only has the typed letters in it somewhere.
// 3.7 and 4.9 give what begins with them.
func TestFishsBestMatches(t *testing.T) {
	for _, c := range []struct{ line, rows, want string }{
		{"rimokon web --s", "--expires --guest --guest-list --guest-revoke --host --simple", "--simple"},
		{"rimokon web --g", "--guest --guest-list --guest-revoke", "--guest --guest-list --guest-revoke"},
		{"rimokon web --x", "--expires --max-vol", "--expires --max-vol"}, // nothing begins with it, so a test sees what came
		{"rimokon web ", "--simple out", "--simple out"},
	} {
		exact(t, c.line, best(c.line, words(c.rows)), words(c.want))
	}
}
