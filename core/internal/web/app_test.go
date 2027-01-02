package web

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// A TV that's off may be woken for an app, which takes longer than most commands may (#270).
func TestAnAppMayWakeItsTV(t *testing.T) {
	f, b := newFake(t)
	var given time.Duration
	b.run1 = func(argv []string, limit time.Duration, in string) (bool, string) {
		if slices.Contains(argv, "app") {
			given = limit
		}
		return f.run(argv, limit, in)
	}
	f.set("living", "", listOf("living", "netflix", true))
	shown(t, b)
	if _, err := b.app(object{"app": "netflix"}); err != nil {
		t.Fatal(err)
	}
	if given < device.AppLaunchWait {
		t.Errorf("the page gives it %v, and it may take %v", given, device.AppLaunchWait)
	}
}

// What a command warned of reaches the phone beside what it said, by whatever button it opened the app: its startup
// volume couldn't be set, say (#789). Other lines on its stderr don't.
func TestWhatAnOpenedAppWarnedOf(t *testing.T) {
	_, b := newFake(t)
	b.run1 = nil
	dir := t.TempDir()
	rimokon := filepath.Join(dir, "rimokon")
	b.Path, b.Scenes, b.apps = func() string { return rimokon }, dir, []button{{ID: "12", Label: "Netflix"}}
	const script = `#!/bin/sh
case "$*" in
tvs*) echo '[{"name": "living"}, {"name": "den"}]'; exit ;;
*move*) echo 'living plays Netflix.'; echo 'Netflix is open on den. living is paused.' ;;
evening) echo '> app netflix' ;;
esac
echo 'rimokon: Accept the pairing prompt on the TV...' >&2
`
	for warned, said := range map[string]string{
		"":                                  "",
		"echo 'rimokon: warning: a: b' >&2": "a: b",
		"echo 'rimokon: warning: a: b' >&2; echo 'rimokon: warning: c' >&2": "a: b\nc",
	} {
		for _, file := range []string{"rimokon", "evening"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(script+warned+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		var quiet any
		moved := object{"said": "Netflix is open on den. living is paused."}
		if said != "" {
			quiet, moved["said"] = said, moved["said"].(string)+"\n"+said
		}
		for name, c := range map[string]struct {
			do   func(object) (answer, error)
			body object
			data any
		}{
			"app":   {b.app, object{"app": "12"}, quiet},
			"scene": {b.scene, object{"name": "evening"}, quiet},
			"move":  {b.move, object{"from": "living", "to": "den"}, moved},
		} {
			if got, err := c.do(c.body); err != nil || !got.ok || !reflect.DeepEqual(got.data, c.data) {
				t.Errorf("%s after %q: %+v, %v, want %q", name, warned, got, err, c.data)
			}
		}
	}
}
