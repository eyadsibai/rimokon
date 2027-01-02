//go:build linux || darwin

package frontend

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Each remote has words of its own for every reason that rimokon status gives why a TV can't be controlled, in English and
// in Arabic (#185): a new reason needs them in all four. What they say, and that it's shown, is in each one's own tests.
func TestEveryRemoteHasWordsForEachReason(t *testing.T) {
	var reasons []string
	for _, m := range regexp.MustCompile(`(?m)^\twhy\w+ +reason = "(\w+)"`).FindAllStringSubmatch(read(t, "core", "internal", "cli", "status_reason.go"), -1) {
		reasons = append(reasons, m[1])
	}
	if len(reasons) < 7 {
		t.Fatalf("the reasons are %q", reasons)
	}
	arabic := regexp.MustCompile(`\p{Arabic}`)
	for client, words := range map[string]map[string][2]string{
		"bar": fromFiles(t, "service.why.", ".config", "omarchy", "plugins", "eyad.rimokon", "i18n"), "linux": fromFiles(t, "remote.why.", "apps", "linux", "i18n"),
		"mac": macWords(t), "phone": phoneWords(t),
	} {
		t.Run(client, func(t *testing.T) {
			if len(words) != len(reasons) {
				t.Errorf("words for %d reasons of %d", len(words), len(reasons))
			}
			said := map[string]bool{}
			for _, reason := range reasons {
				for i, line := range words[reason] {
					if line == "" || said[line] || arabic.MatchString(line) != (i == 1) {
						t.Errorf("%s: %q", reason, line)
					}
					said[line] = true
				}
			}
			for reason, command := range map[string]string{"not_paired": "rimokon pair", "pairing_refused": "rimokon pair", "another_device": "rimokon setup"} {
				for _, line := range words[reason] {
					// The bar's panel has a button for it under the line
					if client != "bar" && !strings.Contains(line, command) {
						t.Errorf("%s doesn't say what to run: %q", reason, line)
					}
				}
			}
		})
	}
}

// fromFiles has the words that start with this name in a folder's two languages.
func fromFiles(t *testing.T, name string, folder ...string) map[string][2]string {
	t.Helper()
	words := map[string][2]string{}
	for i, lang := range []string{"en.json", "ar.json"} {
		var all map[string]any // a line that goes by a number has several forms
		if err := json.Unmarshal([]byte(read(t, filepath.Join(append(folder, lang)...))), &all); err != nil {
			t.Fatal(err)
		}
		for key, line := range all {
			if reason, ok := strings.CutPrefix(key, name); ok {
				both := words[reason]
				both[i], _ = line.(string)
				words[reason] = both
			}
		}
	}
	return words
}

func phoneWords(t *testing.T) map[string][2]string {
	t.Helper()
	table := func(file, name string) string {
		_, table, found := strings.Cut(read(t, "core", "internal", "web", file), "const "+name+" = ")
		table, _, ended := strings.Cut(table, "\n};\n")
		if !found || !ended {
			t.Fatalf("the phone's page has no %s", name)
		}
		return table + "\n}"
	}
	var said struct{ English, Arabic map[string]string } // by the reason, and by the English words
	if err := json.Unmarshal(node(t, "console.log(JSON.stringify({ english: "+table("web.html", "whyNot")+", arabic: "+table("simple.html", "arabic")+" }))"), &said); err != nil {
		t.Fatal(err)
	}
	words := map[string][2]string{}
	for reason, line := range said.English {
		words[reason] = [2]string{line, said.Arabic[line]}
	}
	return words
}

func macWords(t *testing.T) map[string][2]string {
	t.Helper()
	store := read(t, "macos", "Sources", "Beam", "Store.swift")
	names := map[string]string{} // the reasons that a Swift name can't spell
	for _, m := range regexp.MustCompile(`(?m)^    case (\w+) = "(\w+)"$`).FindAllStringSubmatch(store, -1) {
		names[m[1]] = m[2]
	}
	words := map[string][2]string{}
	for _, m := range regexp.MustCompile(`(?m)^        case \.(\w+): return \("([^"]*)", "([^"]*)"\)$`).FindAllStringSubmatch(store, -1) {
		reason := m[1]
		if name, ok := names[reason]; ok {
			reason = name
		}
		words[reason] = [2]string{m[2], m[3]}
	}
	return words
}

// The Mac app says it where it would say that the TV is off (#884), in the remote's window too, whose own error says less.
// macos/Tests sees that it does; this runs on Linux as well.
func TestMacSaysWhyFirst(t *testing.T) {
	store := read(t, "macos", "Sources", "Beam", "Store.swift")
	says, off := strings.Index(store, "if let why { return why.line }"), strings.Index(store, `if !tvOn { return "Off" }`)
	if says < 0 || off < says {
		t.Error("the status line doesn't say it first")
	}
	if !strings.Contains(store, `WhyNot(rawValue: tv.str("reason")) ?? WhyNot.other`) {
		t.Error("it isn't read from the status")
	}
	if !strings.Contains(read(t, "macos", "Sources", "Beam", "RemoteSession.swift"), "if !connected, let why = store.why, why != .other || error.isEmpty { return store.statusLine }") ||
		!strings.Contains(read(t, "macos", "Sources", "Beam", "RemoteView.swift"), "Text(session.line(store))") {
		t.Error("the remote's window doesn't say it")
	}
}
