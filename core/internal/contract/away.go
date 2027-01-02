//go:build linux || darwin

package contract

import (
	"os"
	"strings"
)

// Away says of the TV whose table is the settings' last that it's reached over a remote route (#191), with
// these lines there too.
func (h *Home) Away(more ...string) {
	h.t.Helper()
	path := h.Path("config", "beam", "config.toml")
	saved, err := os.ReadFile(path)
	h.must(err)
	h.ConfigTOML(strings.TrimSuffix(string(saved), "\n") + "\nremote = true\n" + strings.Join(append(more, ""), "\n"))
}
