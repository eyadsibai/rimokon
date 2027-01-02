//go:build linux || darwin

package androidtv

import (
	"encoding/json"
	"slices"
	"testing"
)

// plays is what rimokon status --json says plays: its title, and the commands that the app takes (nil: not said).
func (h *home) plays() (title string, actions []string) {
	h.t.Helper()
	r := h.Rimokon("status", "--json")
	var got struct {
		TV struct {
			Playing struct {
				Title   string
				Actions []string
			}
		} `json:"tv"`
	}
	if err := json.Unmarshal([]byte(r.Out), &got); err != nil || r.Code != 0 {
		h.t.Fatalf("exit %d, %v, stdout %q, stderr %q", r.Code, err, r.Out, r.Err)
	}
	return got.TV.Playing.Title, got.TV.Playing.Actions
}

// The app that plays says itself which commands it takes. The status has them while that app is in front, and looks at
// what plays no more often for it (#264).
func TestStatus_WhatTheAppInFrontTakes(t *testing.T) {
	h := newTV(t)
	h.withADB(map[string]string{"dump": fixture("adb/uptime.txt") + fixture("adb/dumpsys-media_session-12.txt")})
	h.sim.Set(to{"app": "com.google.android.youtube.tv"})
	const song = "Never Gonna Give You Up"
	if title, actions := h.plays(); title != song || !slices.Equal(actions, []string{"play", "stop", "prev", "ff"}) {
		t.Errorf("YouTube in front: %q takes %q", title, actions)
	}
	h.wantADB(append(h.connectCalls(), h.shell("cat /proc/uptime; dumpsys media_session"))...)
	h.sim.Set(to{"app": "com.netflix.ninja"})
	if title, actions := h.plays(); title != song || actions != nil {
		t.Errorf("YouTube behind Netflix: %q takes %q", title, actions)
	}
}

// The remote's open connection follows an app that goes behind another one.
func TestPipe_WhatTheAppInFrontTakes(t *testing.T) {
	h := newTV(t)
	h.withADB(map[string]string{"dump": fixture("adb/uptime.txt") + fixture("adb/dumpsys-media_session-13.txt")})
	h.sim.Set(to{"app": "com.netflix.ninja"})
	p := h.pipe()
	const film = `"app": "Netflix", "package": "com.netflix.ninja", "id": "", "title": "Stranger Things, Chapter One: The Vanishing", ` +
		`"channel": "Season 1", "state": "paused", "position": 1834, "duration": 0`
	p.expect(ready, active, `{"app": "com.netflix.ninja", "grid": ""}`, `{"playing": {`+film+`, "actions": ["play", "pause", "prev", "next"]}}`)
	h.sim.Set(to{"app": launcher})
	p.expect(onLauncher, `{"playing": {`+film+`}}`)
	if e := p.finish(); e != "" {
		t.Errorf("stderr %q", e)
	}
}
