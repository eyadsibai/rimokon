package config

import (
	"os"
	"path/filepath"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// Left is what an older version left that this one doesn't go by, and what to do about it.
type Left struct{ What, Do string }

// LeftBehind is the settings of an older version, where there are none that this one reads. Nil is the usual
// case. With them a command mustn't go on as if nothing were set up: it would look for a TV by itself,
// and could turn off another than theirs. Only what's there is looked at; nothing in it is read.
func LeftBehind() *Left {
	if old := OldFile(); old != "" && !naming.There(ConfigFile()) {
		return &Left{old + " is from v0.10 or older and isn't read any more", "set your TVs up again: rimokon setup"}
	}
	return nil
}

// OldFile is the plain settings file of v0.10 and older, if it's still there; "" when it isn't. Beside a
// config.toml it's the backup that its conversion left.
func OldFile() string {
	old := filepath.Join(ConfigDir(), "config")
	if st, err := os.Stat(old); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return old
}
