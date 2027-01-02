//go:build linux || darwin

package frontend

import "testing"

// Why a command for the cast failed, for macos/Tests/AppTests/CastSaysTests.swift.
func TestMacFakesACastThatFails(t *testing.T) {
	h := macFake(t)
	for why, code := range map[string]int{"rimokon: the TV didn't take the jump\n": 1, "": 0} {
		h.File("cast-fails", why, 0o600)
		for _, args := range [][]string{{"cast", "seek", "+10"}, {"-t", "=living", "cast", "toggle"}, {"cast", "play", "--stdin"}, {"-t", "=living", "cast", "play", "--stdin"}} {
			h.Run("rimokon", args...).Want(code, "", why)
		}
	}
}

// The stand-in's libraries, a media server's pages, and what a command was given on its stdin: for the Cast window's cases
// in macos/Tests/AppTests/CastWindowTests.swift.
func TestMacFakesLibraries(t *testing.T) {
	h := macFake(t)
	h.Run("rimokon", "library", "list", "--json").Want(0, "[]\n", "")
	h.File("libraries.json", `[{"name": "nas"}]`, 0o600)
	h.Run("rimokon", "library", "list", "--json").Want(0, `[{"name": "nas"}]`, "")
	for container, page := range map[string]string{"0": "page-0-50.json", "nas:Films": "page-Films-50.json"} {
		h.File(page, container, 0o600)
		h.Run("rimokon", "library", "browse", "--json", "--library", "nas", "--container", container, "--offset", "50").Want(0, container, "")
	}
	h.Run("rimokon", "library", "recent", "--json", "--library", "films").Want(0, "[]\n", "")
	for _, c := range []struct {
		out  string
		args []string
	}{
		{"[]\n", []string{"library", "search", "--json", "--library", "films", "--stdin"}},
		{"", []string{"cast", "play", "--folder", "--stdin"}},
	} {
		given := c.args[0] + "\nFerries\n"
		h.Input(given).Run("rimokon", c.args...).Want(0, c.out, "")
		if got := written(t, h.Path("given")); got != given {
			t.Errorf("%q was given %q", c.args, got)
		}
	}
}
