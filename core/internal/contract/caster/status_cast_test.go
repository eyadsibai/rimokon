//go:build linux || darwin

package caster

import (
	"encoding/json"
	"testing"
)

// status --json says what this computer casts, for a panel that asks nothing else: the video, which TV has it, where
// it is and what's before and after it. Nothing of where it comes from, and no caster is started to find out. The windows
// and the phone page follow the caster by themselves: with the controls that they ask for it isn't said, nor asked twice.
func TestStatusSaysWhatIsCast(t *testing.T) {
	f := newFixture(t)
	cast := func(more ...string) object {
		t.Helper()
		r := f.Run("rimokon", append([]string{"status", "--json"}, more...)...)
		var said object
		if err := json.Unmarshal([]byte(r.Out), &said); err != nil || r.Code != 0 {
			t.Fatalf("status --json: exit %d, %v, %q %q", r.Code, err, r.Out, r.Err)
		}
		if v, there := said["cast"]; there {
			return obj(v)
		}
		return nil
	}
	if now := cast(); now != nil || len(f.services()) != 0 {
		t.Fatalf("with nothing cast: %v, services %v", now, f.services())
	}
	f.play(f.video("Holiday.mp4", nil, nil), f.video("Garden.mp4", nil, nil), f.video("1.mp3", nil, song("mp3", "mp3", itsTags)))
	if now := cast("--remote-controls"); now != nil {
		t.Errorf("for a remote's window: %v", now)
	}
	now := cast()
	if at := num(now["position"]); at < 0 || at > 30 {
		t.Errorf("position %v", now["position"])
	}
	delete(now, "position")
	if want := (object{"state": "playing", "title": "Holiday.mp4", "tv": "living", "duration": now["duration"], "index": 0.0, "count": 3.0, "live": false}); !jsonEqual(now, want) || num(now["duration"]) <= 0 {
		t.Errorf("playing: %v\nwant %v", now, want)
	}
	f.ok("pause")
	if now := cast(); now["state"] != "paused" {
		t.Errorf("paused: %v", now)
	}
	f.ok("next")
	f.until(object{"state": "playing", "index": 1})
	if now := cast(); now["title"] != "Garden.mp4" || num(now["index"]) != 1 {
		t.Errorf("the next one: %v", now)
	}
	f.ok("next")
	f.until(object{"state": "playing", "index": 2})
	if now := cast(); now["title"] != itsTags["title"] || now["artist"] != itsTags["artist"] {
		t.Errorf("a song: %v", now)
	}
	f.ok("stop")
	if now := cast(); now != nil {
		t.Errorf("stopped: %v", now)
	}
}
