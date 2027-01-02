package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var (
	casterTestFunc = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Example)\w*)\(`)
	casterTimeRow  = regexp.MustCompile(`(?m)^\t\{"(\w+)", (\d+), (\d+)\},[\t ]*(?:// (\S.*))?$`)
)

// casterTimingProblems is what's wrong with the list of times, as it's written, for these tests: more than one in
// twenty without a time, which all weigh the same and so divide the parts by guesses; the time of a test that's
// gone; and a slow one that doesn't say why, as somebody waits for it in every run.
func casterTimingProblems(tests []string, list string) (problems []string) {
	var last string
	timed := map[string]bool{}
	for _, row := range casterTimeRow.FindAllStringSubmatch(list, -1) {
		name, why := row[1], row[4]
		timed[name] = true
		if !slices.Contains(tests, name) {
			problems = append(problems, name+" is gone: take it off the list")
		}
		if seconds, _ := strconv.Atoi(row[2]); seconds > 10 && why == "" {
			problems = append(problems, fmt.Sprintf("%s takes %d s: say why", name, seconds))
		}
		if name <= last {
			problems = append(problems, name+" isn't in its place: the list goes by name")
		}
		last = name
	}
	var missing []string
	for _, name := range tests {
		if !timed[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > len(tests)/20 {
		problems = append(problems, fmt.Sprintf("%d of %d tests have no time, and weigh %d s each: %s", len(missing), len(tests), newCasterTestSeconds, strings.Join(missing, " ")))
	}
	return problems
}

func TestCasterTimesAreMeasured(t *testing.T) {
	files, err := filepath.Glob("../../internal/contract/caster/*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("the caster's tests: %q, %v", files, err)
	}
	var tests []string
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range casterTestFunc.FindAllStringSubmatch(string(text), -1) {
			if m[1] != "TestMain" {
				tests = append(tests, m[1])
			}
		}
	}
	list, err := os.ReadFile("caster_timings.go")
	if err != nil {
		t.Fatal(err)
	}
	if rows := len(casterTimeRow.FindAllString(string(list), -1)); rows != len(casterTimings) {
		t.Errorf("%d of the list's %d rows were read", rows, len(casterTimings))
	}
	for _, problem := range casterTimingProblems(tests, string(list)) {
		t.Errorf("caster_timings.go: %s", problem)
	}
}

func TestCasterTimingProblemsAreFound(t *testing.T) {
	tests := make([]string, 40)
	var list strings.Builder
	for i := range tests {
		tests[i] = fmt.Sprintf("TestA%02d", i)
		fmt.Fprintf(&list, "\t{%q, %d, 1},\n", tests[i], 1+i%10)
	}
	for _, tc := range []struct {
		name, from, to string
		tests          []string
		want           string
	}{
		{"all is well", "", "", tests, ""},
		{"two new tests", "", "", append(slices.Clone(tests), "TestB", "TestC"), ""},
		{"three new tests", "", "", append(slices.Clone(tests), "TestB", "TestC", "TestD"), fmt.Sprintf("3 of 43 tests have no time, and weigh %d s each: TestB TestC TestD", newCasterTestSeconds)},
		{"a slow one", "\"TestA09\", 10, 1},", "\"TestA09\", 11, 1},", tests, "TestA09 takes 11 s: say why"},
		{"a slow one with its reason", "\"TestA09\", 10, 1},", "\"TestA09\", 11, 1}, // a TV takes that long", tests, ""},
		{"a test that's gone", "", "", tests[1:], "TestA00 is gone: take it off the list"},
		{"out of its place", "\t{\"TestA00\", 1, 1},\n\t{\"TestA01\", 2, 1},\n", "\t{\"TestA01\", 2, 1},\n\t{\"TestA00\", 1, 1},\n", tests, "TestA00 isn't in its place: the list goes by name"},
	} {
		changed := strings.Replace(list.String(), tc.from, tc.to, 1)
		if tc.from != "" && changed == list.String() {
			t.Fatalf("%s: the list wasn't changed", tc.name)
		}
		if got := strings.Join(casterTimingProblems(tc.tests, changed), "; "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
