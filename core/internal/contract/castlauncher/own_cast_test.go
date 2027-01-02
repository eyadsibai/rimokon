package castlauncher

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/ownfile"
)

// Another cast may come first on the PATH: an older Rimokon's, or another project's program of
// that name. Rimokon runs its own, and its own tv-screen too.
func TestRimokonRunsItsOwnCast(t *testing.T) {
	h := contract.New(t).Without(ownfile.OnPathVariable)
	h.ConfigTOML("[tv.living]\nkind = 'lg'\nhost = '127.0.0.1'\n")
	for _, name := range []string{"cast", "tv-screen"} {
		h.Stub(name, `echo "$0 $*" >>"$HOME/another-ran"; echo another; exit 9`)
	}
	missing := h.Path("no film.mkv")
	for _, c := range []struct {
		words []string
		code  int
		says  string
	}{
		{[]string{"cast", "--help"}, 0, "cast"},
		{[]string{"cast", "play", missing}, 1, "no such file: " + missing},
		{[]string{"tv", "cast", missing}, 1, "no such file: " + missing},
		{[]string{"cast", "status", "--json"}, 0, `"state"`},
	} {
		r := h.Beam(c.words...)
		if r.Code != c.code || !strings.Contains(r.Out+r.Err, c.says) {
			t.Errorf("rimokon %s: exit %d, %q %q, want %d and %q", strings.Join(c.words, " "), r.Code, r.Out, r.Err, c.code, c.says)
		}
	}
	h.Beam("status", "--json") // asks tv-screen too
	if ran, err := os.ReadFile(h.Path("another-ran")); err == nil {
		t.Errorf("ran another program of the same name:\n%s", ran)
	}
}
