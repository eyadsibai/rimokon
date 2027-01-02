package pair

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWhereAKeyWasTakenIsForThatKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "living.samsung-token")
	is := func(when, key string, want ...string) {
		t.Helper()
		if got := MACs(file, key); !slices.Equal(got, want) {
			t.Errorf("%s: MACs(%q) = %q, want %q", when, key, got, want)
		}
	}
	took := func(key, mac string) {
		t.Helper()
		if err := TookAt(file, key, mac); err != nil {
			t.Fatal(err)
		}
	}
	is("at first", "k1")
	took("k1", "a")
	took("k1", "b")
	took("k1", "a") // once, and the latest
	is("two addresses", "k1", "b", "a")
	is("another key", "k2")
	is("no key", "")
	if st, err := os.Stat(macsFile(file)); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the note: %v %v", st, err)
	}
	took("k2", "c") // a new pairing: where the old key was taken is over
	is("a new key", "k2", "c")
	is("the old key", "k1")

	moved := filepath.Join(filepath.Dir(file), "den.samsung-token")
	MoveMACs(file, moved)
	is("moved", "k2")
	file = moved
	is("moved, in the new file", "k2", "c")
	MoveMACs(filepath.Join(filepath.Dir(file), "none"), file) // nothing to move: what's there stays
	is("nothing moved", "k2", "c")

	for n := range mostMACs + 2 {
		took("k2", fmt.Sprint(n))
	}
	if got := MACs(file, "k2"); len(got) != mostMACs || got[0] != "2" || got[mostMACs-1] != fmt.Sprint(mostMACs+1) {
		t.Errorf("of many: %q", got)
	}
	LetIn(file, "tv", "10.0.0.1") // the TV takes no key any more
	is("let in without a key", "k2")

	for _, text := range []string{"", " ", "nonsense", about("k2", "")} {
		if err := os.WriteFile(macsFile(file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		is(fmt.Sprintf("a note that says %q", text), "k2")
	}
}
