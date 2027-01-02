package doctor

import "github.com/eyadsibai/rimokon/core/internal/shared/config"

// checkNames is about the folders and variables that still have the old name. Nothing is said of what has the new one.
// (checkOldUnits has the commands that are gone.)
func checkNames(r *Report) {
	const group = "old names"
	for _, old := range config.OldFolders() {
		status := Warn
		if old.Stops {
			status = Fail
		}
		r.add(group, status, old.Title, old.Detail, old.Fix)
	}
	if left := config.OldVariables(); left != nil {
		r.add(group, Fail, "environment", left.What, left.Do)
	}
}
