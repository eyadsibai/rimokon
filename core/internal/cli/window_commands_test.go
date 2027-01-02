package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/qthost"
)

// Without Quickshell the windows run what internal/qthost lets them, and a button for a command that isn't there would
// do nothing. So each command that stands at the start of a list in their QML is one of those.
func TestTheWindowsMayRunTheirCommands(t *testing.T) {
	// The lists of these are for cast: ["stop"]. And one that something is looked up in is no command
	others := regexp.MustCompile(`\bcast(Input|Cmd)?\(.*|\[[^][]*\]\.(indexOf|includes)\(`)
	first := regexp.MustCompile(`\[ *(?:"(?:beam|rimokon)", *)?"([a-z][a-z-]*)"`)
	seen := map[string]bool{}
	files := windowFiles(t)
	for file, text := range files {
		for _, match := range first.FindAllStringSubmatch(others.ReplaceAllString(text, ""), -1) {
			word := match[1]
			if !isCommand(word) {
				continue
			}
			if seen[word] = true; !qthost.Allowed(word) {
				t.Errorf("%s runs %s, which internal/qthost/allowed.go doesn't have", file, word)
			}
		}
	}
	for _, word := range []string{"tv", "vol", "status", "cast", "apps", "show", "move", "library", "log", "palette"} {
		if !seen[word] {
			t.Errorf("no %s was found in %d files: is this still how the windows run their commands?", word, len(files))
		}
	}
}

// The same for a variable that they set for one: with another, the command wouldn't be run.
func TestTheWindowsMaySetTheirVariables(t *testing.T) {
	set := regexp.MustCompile(`\b([A-Z]+(?:_[A-Z]+)+) *:`)
	seen := 0
	for file, text := range windowFiles(t) {
		for _, match := range set.FindAllStringSubmatch(text, -1) {
			if seen++; !qthost.MaySet(match[1]) {
				t.Errorf("%s sets %s, which internal/qthost/allowed.go doesn't have", file, match[1])
			}
		}
	}
	if seen == 0 {
		t.Error("no variable was found: is this still how the windows set them?")
	}
}

// windowFiles are the windows' QML files by their names, without what stands in for Quickshell.
func windowFiles(t *testing.T) map[string]string {
	t.Helper()
	texts := map[string]string{}
	for _, pattern := range []string{"*.qml", "Rimokon/*.qml"} {
		found, err := filepath.Glob(filepath.Join("../../../apps/linux", pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range found {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			texts[filepath.Base(file)] = string(text)
		}
	}
	return texts
}
