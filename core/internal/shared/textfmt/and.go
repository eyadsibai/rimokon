package textfmt

import "strings"

// And is some names in a sentence: "den, kitchen and bath".
func And(names []string) string {
	if last := len(names) - 1; last > 0 {
		return strings.Join(names[:last], ", ") + " and " + names[last]
	}
	return strings.Join(names, "")
}
