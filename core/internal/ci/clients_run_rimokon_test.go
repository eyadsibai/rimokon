package ci

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The packages install one command, rimokon. The Linux windows, the bar's widget and the Mac app
// are shipped beside it and run it by name, so a command from before v0.14 in them passes the Go
// tests and fails on a computer that has only the package.

// oldCommand is an old command being run, by the client's language: first in a list that isn't
// what a function is given (that's the words after rimokon), or in a line for the shell.
var oldCommand = map[string]*regexp.Regexp{
	".qml":   regexp.MustCompile(`(?:^|[^(])\[\s*"(beam|beam-core|cast|dlna|tv-screen)"|\$\((beam|beam-core|cast|dlna|tv-screen)[\s)]`),
	".swift": regexp.MustCompile(`\b(?:run|start|fire|spawn|which)\("(beam|beam-core|cast|dlna|tv-screen)"`),
}

// runIf is what decides which words the clients' own run() is given: either list is what comes after rimokon.
var runIf = regexp.MustCompile(`\brun\([^()\[\]]*\? `)

func oldCommandsRun(clients map[string]string) (problems []string) {
	for file, text := range clients {
		for i, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if said := oldCommand[filepath.Ext(file)].FindStringSubmatch(runIf.ReplaceAllString(line, "run(")); said != nil {
				problems = append(problems, fmt.Sprintf("%s:%d runs %s, which no package installs: %s", file, i+1, strings.Join(said[1:], ""), strings.TrimSpace(line)))
			}
		}
	}
	slices.Sort(problems)
	return problems
}

func TestShippedClientsRunOnlyRimokon(t *testing.T) {
	root := packagingRoot(t)
	paths, err := noPythonPaths(root)
	if err != nil {
		t.Fatal(err)
	}
	clients := map[string]string{}
	for _, folder := range []string{"apps/linux/", ".config/omarchy/plugins/eyad.rimokon/", "macos/Sources/"} {
		found := 0
		for _, path := range paths {
			if strings.HasPrefix(path, folder) && oldCommand[filepath.Ext(path)] != nil {
				clients[path] = packagingRead(t, filepath.Join(root, path))
				found++
			}
		}
		if found == 0 {
			t.Errorf("no program in %s: has it moved?", folder)
		}
	}
	for _, problem := range oldCommandsRun(clients) {
		t.Error(problem)
	}
}

func TestOldCommandsCheckFindsAPlantedOne(t *testing.T) {
	for _, tc := range []struct {
		file, line string
		found      bool
	}{
		{"a.qml", `    command: ["cast", "watch"]`, true},
		{"a.qml", `    p.command = there ? ["rimokon", "cast"] : ["cast"].concat(args)`, true},
		{"a.qml", `    command: ["beam", "status", "--json"]`, true},
		{"a.qml", `    'if out=$(beam ${2:+-t "$2"} tv shot 2>&1); then '`, true},
		{"a.qml", `    command: ["rimokon", "cast", "watch"]`, false},
		{"a.qml", `    command: rimokon(["cast"].concat(args, ["--stdin"])),`, false},
		{"a.qml", `    if (!run(on.from === "cast" ? ["cast", "pause"] : ["pause"], label)) return`, false},
		{"a.qml", `    p.command = on ? ["cast", "pause"] : ["rimokon", "pause"]`, true},
		{"a.qml", `    // the state, from ["cast", "watch"]`, false},
		{"a.qml", `    visible: remote.tab === "cast"`, false},
		{"a.swift", `        w.start("cast", ["watch"])`, true},
		{"a.swift", `        let r = await Shell.run("cast", ["videos"], timeout: 60)`, true},
		{"a.swift", `        Shell.fire("beam", ["tv", "peek"])`, true},
		{"a.swift", `        let r = await Shell.run("rimokon", ["cast", "videos"], timeout: 60)`, false},
		{"a.swift", `        dlna = r.str("server") == "dlna"`, false},
	} {
		if found := oldCommandsRun(map[string]string{tc.file: tc.line}); (len(found) == 1) != tc.found {
			t.Errorf("%s with %s: found %q, want one: %t", tc.file, tc.line, found, tc.found)
		}
	}
}
