//go:build linux || darwin

package linuxapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func appQML(t *testing.T, dirs ...string) []string {
	t.Helper()
	var paths []string
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.qml"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no QML in %s: %v", dir, err)
		}
		paths = append(paths, files...)
	}
	return paths
}

// Ubuntu 24.04's Qt crashes by a list that isn't the one in apps/linux/plain/qs/Rimokon (TestTheWindowsOutlive...). A
// file has that one if it imports qs.Rimokon after QtQuick: of two types by one name QML takes the later import's.
func TestSourceEveryListIsTheMendedOne(t *testing.T) {
	app := contract.Repo("apps", "linux")
	lists := 0
	for _, path := range appQML(t, app, filepath.Join(app, "Rimokon")) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`\bRepeater \{`).Match(data) {
			continue
		}
		lists++
		if !regexp.MustCompile(`(?s)import QtQuick\n(.*\n)?import qs\.Rimokon\n`).Match(data) {
			t.Errorf("%s has a list, and doesn't import qs.Rimokon after QtQuick", path)
		}
	}
	if lists == 0 {
		t.Error("no window has a list any more: this test and the app's Repeater can go")
	}
}

func TestSourceQMLLint(t *testing.T) {
	const lint = "/usr/lib/qt6/bin/qmllint"
	const modules = "/usr/lib/qt6/qml"
	_, lintErr := os.Stat(lint)
	_, qsErr := os.Stat(filepath.Join(modules, "Quickshell"))
	if lintErr != nil || qsErr != nil {
		if os.Getenv("RIMOKON_LINUX_APP_QS_REQUIRED") == "1" {
			t.Fatalf("Linux app job requires qmllint and Quickshell modules: %v %v", lintErr, qsErr)
		}
		t.Skip("needs qmllint and Quickshell's QML modules")
	}
	app := contract.Repo("apps", "linux")
	temp := t.TempDir()
	dir := filepath.Join(temp, "qs", "Rimokon")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var lines = []string{"module qs.Rimokon"}
	entries, err := os.ReadDir(filepath.Join(app, "Rimokon"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		path := filepath.Join(app, "Rimokon", entry.Name())
		if err := os.Symlink(path, filepath.Join(dir, entry.Name())); err != nil {
			t.Fatal(err)
		}
		if filepath.Ext(path) != ".qml" {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		prefix := ""
		if strings.HasPrefix(string(body), "pragma Singleton") {
			prefix = "singleton "
		}
		lines = append(lines, prefix+strings.TrimSuffix(entry.Name(), ".qml")+" 1.0 "+entry.Name())
	}
	if err := os.WriteFile(filepath.Join(dir, "qmldir"), []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	files := appQML(t, app, dir)
	sort.Strings(files)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, lint, append([]string{"-I", temp, "-I", modules}, files...)...)
	cmd.Env = append(os.Environ(), "HOME="+temp, "RIMOKON_NO_DISCOVERY=1")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("qmllint: %v", ctx.Err())
	}
	if unexpected := lintFailures(string(out), err); len(unexpected) > 0 {
		t.Fatalf("qmllint: %v\n%s", err, strings.Join(unexpected, "\n"))
	}
}

func lintFailures(out string, err error) []string {
	var unexpected []string
	knownWarning := false
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Warning") && (strings.HasSuffix(line, "[unqualified]") || strings.HasSuffix(line, "[missing-property]")) {
			knownWarning = true
		} else if strings.HasPrefix(line, "Warning") || strings.HasPrefix(line, "Error") {
			unexpected = append(unexpected, line)
		}
	}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() < 0 || !knownWarning && len(unexpected) == 0 {
			unexpected = append(unexpected, fmt.Sprintf("qmllint failed without an accepted warning: %v", err))
		}
	}
	return unexpected
}

func TestReviewLintRejectsSilentFailure(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		failed       bool
	}{
		{"clean", "exit 0", false},
		{"silent failure", "exit 17", true},
		{"allowed warning", `printf '%s\n' 'Warning: model role [unqualified]'; exit 1`, false},
		{"unexpected error", `printf '%s\n' 'Error: unknown component'; exit 1`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("sh", "-c", tc.script)
			out, err := cmd.CombinedOutput()
			if failed := len(lintFailures(string(out), err)) > 0; failed != tc.failed {
				t.Errorf("lint failure=%v want=%v, exit %v, %q", failed, tc.failed, err, out)
			}
		})
	}
}

func TestCastPendingOffsetNamesTheControls(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		var labels struct {
			Pending string `json:"cast.offsetPending"`
			Stop    string `json:"cast.tip.stop"`
			Play    string `json:"cast.tip.resume"`
		}
		if err := json.Unmarshal([]byte(readSource(t, "apps", "linux", "i18n", lang+".json")), &labels); err != nil {
			t.Fatal(err)
		}
		pending := labels.Pending
		stop, _, _ := strings.Cut(labels.Stop, " (")
		play, _, _ := strings.Cut(labels.Play, " (")
		_, after, found := strings.Cut(pending, stop)
		if stop == "" || play == "" || !found || !strings.Contains(after, play) || strings.Contains(pending, "rimokon cast") {
			t.Errorf("%s: pending hint should name Stop then Play: %q", lang, pending)
		}
	}
}
