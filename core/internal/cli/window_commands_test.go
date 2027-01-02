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
	var files []string
	for _, pattern := range []string{"*.qml", "Rimokon/*.qml"} {
		found, err := filepath.Glob(filepath.Join("../../../apps/linux", pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	casts := regexp.MustCompile(`\bcast(Input|Cmd)?\(.*`) // their lists are for cast: ["stop"]
	first := regexp.MustCompile(`\[ *(?:"(?:beam|rimokon)", *)?"([a-z][a-z-]*)"`)
	seen := map[string]bool{}
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range first.FindAllStringSubmatch(casts.ReplaceAllString(string(text), ""), -1) {
			word := match[1]
			if !isCommand(word) {
				continue
			}
			if seen[word] = true; !qthost.Allowed(word) {
				t.Errorf("%s runs %s, which internal/qthost/allowed.go doesn't have", filepath.Base(file), word)
			}
		}
	}
	for _, word := range []string{"tv", "vol", "status", "cast", "apps", "show", "move", "library", "log", "palette"} {
		if !seen[word] {
			t.Errorf("no %s was found in %d files: is this still how the windows run their commands?", word, len(files))
		}
	}
}
