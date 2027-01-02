//go:build linux || darwin

package frontend

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// The Mac app reads the caster's lines by names that no compiler checks: it asked for "error", and the
// reason a cast failed is in "message" (#903). Its own test runs on a Mac; here each name it reads has
// to be in the lines that internal/caster keeps as the caster writes them.
func TestMacAppReadsWhatTheCasterWrites(t *testing.T) {
	names := map[string]bool{}
	var add func(v any)
	add = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for name, inside := range v {
				names[name] = true
				add(inside)
			}
		case []any:
			for _, inside := range v {
				add(inside)
			}
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(read(t, "core", "internal", "caster", "testdata", "watch-lines.jsonl")), "\n") {
		var state any
		if err := json.Unmarshal([]byte(line), &state); err != nil {
			t.Fatal(err)
		}
		add(state)
	}
	source := read(t, "macos", "Sources", "Beam", "CastState.swift")
	fields := regexp.MustCompile(`enum Fields: String, CodingKey \{((?:\s*case [a-z, ]+\n)+)`).FindStringSubmatch(source)
	if fields == nil {
		t.Fatal("no field names in CastState.swift")
	}
	asked := regexp.MustCompile(`[a-z]+`).FindAllString(strings.ReplaceAll(fields[1], "case ", ""), -1)
	for _, name := range asked {
		if !names[name] {
			t.Errorf("the Mac app reads %q, which the caster doesn't write", name)
		}
	}
	if !strings.Contains(fields[1], "message") {
		t.Errorf("the Mac app doesn't read the message: %q", asked)
	}
}
