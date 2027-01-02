package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// Left is what an older version left that this one doesn't go by, and what to do about it. Setup: that's
// `rimokon setup`.
type Left struct {
	What, Do string
	Setup    bool
}

// LeftBehind is what an older version has saved, where this one doesn't read it: in the folders by their old name, or
// in the settings file of v0.10. Nil is the usual case. With it a command mustn't go on as if nothing were set up: it
// would look for a TV by itself, and could turn off another than theirs. Only what's there is looked at; nothing in
// it is read.
func LeftBehind() *Left {
	for _, o := range oldFolders() {
		if names := o.missed(); len(names) > 0 {
			return &Left{What: o.has(names), Do: "move it there: rimokon settings move"}
		}
	}
	if old := OldFile(); old != "" && !there(ConfigFile()) {
		return &Left{old + " is from v0.10 or older and isn't read any more", "set your TVs up again: rimokon setup", true}
	}
	return nil
}

// OldVariables is what's wrong when a variable is set by the name it had until v0.13.0. Passed over without a word,
// BEAM_TV=bedroom would have a command go to another TV. Nil when there's none.
func OldVariables() *Left {
	old := naming.OldVariables()
	if len(old) == 0 {
		return nil
	}
	var now []string
	for _, name := range old {
		now = append(now, naming.NewVariable(name))
	}
	what, do := "the variable "+old[0]+" is called "+now[0]+" now", "set that one instead"
	if len(old) > 1 {
		what = "the variables " + strings.Join(old, ", ") + " are called " + strings.Join(now, ", ") + " now"
		do = "set those instead"
	}
	return &Left{What: what, Do: do}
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
