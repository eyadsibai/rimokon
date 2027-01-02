//go:build linux || darwin

package frontend

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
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
	source := read(t, "macos", "Sources", "Rimokon", "CastState.swift")
	fields := regexp.MustCompile(`enum Fields: String, CodingKey \{((?:\s*case [^\n]+\n)+)`).FindStringSubmatch(source)
	if fields == nil {
		t.Fatal("no field names in CastState.swift")
	}
	var asked []string
	for _, m := range regexp.MustCompile(`(\w+)(?: = "([^"]+)")?`).FindAllStringSubmatch(strings.ReplaceAll(fields[1], "case ", ""), -1) {
		name := cmp.Or(m[2], m[1]) // as the caster has it, where Swift has another
		asked = append(asked, name)
		if !names[name] {
			t.Errorf("the Mac app reads %q, which the caster doesn't write", name)
		}
	}
	for _, name := range []string{"message", "jump_waits"} {
		if !slices.Contains(asked, name) {
			t.Errorf("the Mac app doesn't read %q: %q", name, asked)
		}
	}
}

// A TV may take no jump while it's paused (#782). Where the video goes on from is said in the Linux windows' words, in both
// languages.
func TestMacSaysWhereAPausedVideoGoesOnFrom(t *testing.T) {
	words := fromFiles(t, "cast.", "apps", "linux", "i18n")["jumpWaits"]
	if words[0] == "" || words[1] == "" {
		t.Fatalf("the Linux windows' cast.jumpWaits is %q", words)
	}
	want := fmt.Sprintf(`localized("%s%s", "%s")`, strings.ToUpper(words[0][:1]), words[0][1:], words[1])
	want = strings.ReplaceAll(want, "%1", `\(time(position))`)
	if !strings.Contains(read(t, "macos", "Sources", "Rimokon", "Caster.swift"), want) {
		t.Errorf("Caster.swift has no %s", want)
	}
}
