package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMenuLeavesIncompleteBlocksAlone(t *testing.T) {
	for _, c := range []struct{ name, markers string }{
		{"missing end", menuBegin},
		{"wrong end", menuBegin + "\n" + oldMenuEnd},
		{"nested", menuBegin + "\n" + oldMenuBegin + "\n" + oldMenuEnd + "\n" + menuEnd},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "menu.jsonc")
			before := "{\n  \"one\": {\n  }\n" + c.markers + "\n  \"two\": {}\n}\n"
			for _, install := range []bool{true, false} {
				if err := os.WriteFile(path, []byte(before), 0600); err != nil {
					t.Fatal(err)
				}
				if err := writeMenu(path, install); err == nil {
					t.Errorf("install %t accepted damaged markers", install)
				}
				if after, err := os.ReadFile(path); err != nil || string(after) != before {
					t.Errorf("install %t changed the menu: %v", install, err)
				}
			}
		})
	}
}

func TestMenuKeepsMarkerTextInLabels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "menu.jsonc")
	before := "{\n  \"one\": {\"label\":\"" + oldMenuBegin + "\"},\n  \"two\": {\"label\":\"" + oldMenuEnd + "\"}\n}\n"
	if err := os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if menuState(path) != "" {
		t.Error("a label counts as an installed menu")
	}
	if err := writeMenu(path, true); err != nil {
		t.Fatal(err)
	}
	if err := writeMenu(path, false); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != before {
		t.Errorf("menu rows lost: %v", err)
	}
}
