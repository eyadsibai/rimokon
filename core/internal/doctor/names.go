package doctor

import (
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// checkNames is about the folders and variables that still have the old name: each works for now, and is said with
// what to change. Nothing is said of what has the new name. (checkOldUnits has the commands that are gone.)
func checkNames(r *Report, used []string) {
	const group = "old names"
	for _, said := range config.OldFolders() {
		r.add(group, Warn, said[0], "", said[1])
	}
	var old, now []string
	for _, name := range used {
		if config.IsUsersVariable(name) {
			old, now = append(old, name), append(now, naming.NewVariable(name))
		}
	}
	if len(old) > 0 {
		r.add(group, Warn, "variables", strings.Join(old, ", ")+": set by the old name", "set "+strings.Join(now, ", "))
	}
}
