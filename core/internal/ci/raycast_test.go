package ci

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// A command from Raycast goes to the TV that was picked there, so the extension takes every variable that gives
// a TV another address out of what it hands on. One that a new kind of TV brings has to be in its list too.
func TestRaycastTakesOutEveryAddressVariable(t *testing.T) {
	file := filepath.Join(packagingRoot(t), "raycast", "src", "rimokon.ts")
	list := regexp.MustCompile(`(?s)export const addressVariables = \[(.*?)\];`).FindStringSubmatch(packagingRead(t, file))
	if list == nil {
		t.Fatalf("%s has no list addressVariables", file)
	}
	var names []string
	// (one on each line, and none of a comment's)
	for _, quoted := range regexp.MustCompile(`(?m)^\s*"([^"]+)",$`).FindAllStringSubmatch(list[1], -1) {
		names = append(names, quoted[1])
	}
	slices.Sort(names)
	want := config.AddressVariables()
	for i, name := range want {
		want[i] = naming.NewVariable(name)
	}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("%s takes out %q, and the program goes by %q", file, names, want)
	}
}

// Raycast stops a program that doesn't end in time, and a scene with it. Opening an app may wake the TV first
// (#270), so its limit isn't shorter than that.
func TestRaycastWaitsForAnAppToOpen(t *testing.T) {
	file := filepath.Join(packagingRoot(t), "raycast", "src", "rimokon.ts")
	limit := regexp.MustCompile(`(?m)^const longest = ([0-9_]+);`).FindStringSubmatch(packagingRead(t, file))
	if limit == nil {
		t.Fatalf("%s has no limit named longest", file)
	}
	ms, err := strconv.Atoi(strings.ReplaceAll(limit[1], "_", ""))
	if err != nil {
		t.Fatal(err)
	}
	if got := time.Duration(ms) * time.Millisecond; got < device.AppLaunchWait {
		t.Errorf("%s stops a program after %v, and an app may take %v", file, got, device.AppLaunchWait)
	}
}
