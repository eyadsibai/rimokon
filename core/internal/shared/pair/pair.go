// Package pair keeps the keys TVs hand out when they're paired: one file per TV and kind
// of key, in ~/.config/rimokon/keys, readable only by you.
package pair

import (
	"os"
	"path/filepath"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Path names the saved key as keys/<tv>.<kind>-<what>. If the TV has no name yet,
// use its kind in place of <tv>.
func Path(kind, tv, what string) string {
	if tv == "" {
		tv = kind
	}
	return filepath.Join(config.KeysDir(), tv+"."+kind+"-"+what)
}

// Load is the key in path, without surrounding white space; false when there's none.
func Load(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return textfmt.Strip(string(data)), true
}

// Save keeps a key, private to this user.
func Save(path, key string) error { return config.WritePrivate(path, []byte(key)) }
