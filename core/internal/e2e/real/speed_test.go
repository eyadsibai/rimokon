//go:build linux || darwin

package real

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestSpeedOnAFakeDevice(t *testing.T) {
	f := setupFake(t)
	intent := genericWithoutWake(t, f)
	if err := speed(2)(context.Background(), &runner{intent: intent}, io.Discard); err == nil || !strings.Contains(err.Error(), "RIMOKON_E2E_RUN=speed") {
		t.Errorf("a run that chose no journey: %v", err)
	}
	intent.run = regexp.MustCompile("^speed$")
	run := func() (string, error) {
		var out, diag bytes.Buffer
		err := runJourneys(context.Background(), intent, f.sources, f.parent, &out, &diag, []journey{{"speed", speed(2)}})
		return out.String() + diag.String(), err
	}

	// At the loudest: going up first would change nothing. And a TV that takes 300 ms to say what's on screen takes at
	// least that long to tell its status.
	check(t, f.tv.Set(map[string]any{"volume": 100, "foreground_delay": 0.3}))
	before := f.tv.State()
	said, err := run()
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	for _, c := range []struct {
		what  string
		least float64
	}{{"vol down or up, until the TV says its new volume", 1}, {"status", 300}, {"status --json", 300}} {
		m := regexp.MustCompile(`(?m)^e2e: rimokon ` + c.what + `: median (\d+\.\d) ms, 90th percentile (\d+\.\d) ms, of 2 runs$`).FindStringSubmatch(said)
		if m == nil {
			t.Errorf("nothing on %s:\n%s", c.what, said)
			continue
		}
		median, _ := strconv.ParseFloat(m[1], 64)
		most, _ := strconv.ParseFloat(m[2], 64)
		if median < c.least || most < median {
			t.Errorf("%s: %q, want at least %v ms", c.what, m[0], c.least)
		}
	}
	f.verify(t, before)
}

// It changes nothing on a TV that's muted or at the lowest volume, and a TV that won't go back up is put right.
func TestSpeedPutsTheVolumeBack(t *testing.T) {
	f := setupFake(t)
	intent := genericWithoutWake(t, f)
	intent.run = regexp.MustCompile("^speed$")
	for _, c := range []struct {
		name string
		tv   map[string]any
		says string
		ends bool
	}{
		{"muted", map[string]any{"muted": true}, "SKIP speed: the TV has to be on, not muted, and at a volume of 1 or more", true},
		{"at the lowest volume", map[string]any{"muted": false, "volume": 0}, "SKIP speed: the TV has to be on, not muted, and at a volume of 1 or more", true},
		{"won't go up", map[string]any{"volume": 12, "errors": map[string]string{"ssap://audio/volumeUp": "500 Application error"}}, "rimokon vol up exited 1: ", false},
	} {
		check(t, f.tv.Set(c.tv))
		before := f.tv.State()
		var out, diag bytes.Buffer
		err := runJourneys(context.Background(), intent, f.sources, f.parent, &out, &diag, []journey{{"speed", speed(2)}})
		if all := out.String() + diag.String(); (err == nil) != c.ends || !strings.Contains(all, c.says) {
			t.Errorf("%s: %v\n%s", c.name, err, all)
		}
		f.verify(t, before)
	}
}
