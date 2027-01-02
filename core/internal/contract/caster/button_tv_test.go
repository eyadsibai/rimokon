//go:build linux || darwin

package caster

import (
	"strings"
	"testing"
)

// A button for what's cast is for the TV that has it, whichever is the default: the phone page and the
// media keys run a bare `cast next`, and rimokon passes its default TV on. What starts something from rest
// is for the TV the command means.
func TestACastsButtonsLeaveItOnItsTV(t *testing.T) {
	f := newFixture(t, "bedroom", "living") // bedroom is the default
	bedroom, living := f.tvs["bedroom"], f.tvs["living"]
	f.Rimokon("-t", "living", "cast", f.video("a.mp4", nil, nil), f.video("b.mp4", nil, nil), f.video("c.mp4", nil, nil)).Did("", "")
	f.until(object{"state": "playing", "tv": "living"})
	for _, c := range []struct {
		line string
		want object
		env  []string
	}{
		{"cast next", object{"state": "playing", "index": 1}, nil},
		{"cast toggle", object{"state": "paused", "index": 1}, nil},
		{"cast next", object{"state": "playing", "index": 2}, nil}, // from a pause
		{"cast prev", object{"state": "playing", "index": 1}, nil},
		{"cast pause", object{"state": "paused", "index": 1}, nil},
		{"cast resume", object{"state": "playing", "index": 1}, nil},
		{"cast jump 3", object{"state": "playing", "index": 2}, nil},
		{"cast restart", object{"state": "playing", "index": 2}, nil},
		{"rimokon cast prev", object{"state": "playing", "index": 1}, nil},
		{"rimokon cast toggle", object{"state": "paused", "index": 1}, nil},
		{"rimokon cast resume", object{"state": "playing", "index": 1}, nil},
		{"rimokon cast next", object{"state": "playing", "index": 2}, nil},
		// The media keys and the phone page, when they were started for the default TV by name
		{"cast prev", object{"state": "playing", "index": 1}, []string{"RIMOKON_TV=bedroom"}},
		{"cast next", object{"state": "playing", "index": 2}, []string{"RIMOKON_TV=bedroom"}},
	} {
		words := strings.Fields(c.line)
		plain := f.Home
		f.Home = plain.With(c.env...)
		f.Run(words[0], words[1:]...).Did("", "") // (plain.Run would run the service's stand-in for rimokon)
		f.Home = plain
		c.want["tv"] = "living"
		f.until(c.want)
		if got := f.actions(bedroom); len(got) != 0 {
			t.Fatalf("%s: the default TV was told %q", c.line, got)
		}
	}
	if s := living.State().State; s != "PLAYING" {
		t.Errorf("the cast's own TV is %s", s)
	}
}

// So the default TV needn't be found for them. From rest it's the one that's meant, and it has to be.
func TestACastsButtonsDontNeedTheDefaultTV(t *testing.T) {
	f := newFixture(t, "bedroom", "living")
	living := f.tvs["living"].Host()
	f.Rimokon("-t", "living", "cast", f.video("a.mp4", nil, nil), f.video("b.mp4", nil, nil)).Did("", "")
	f.until(object{"state": "playing", "tv": "living"})
	f.configure(tvConfig{"bedroom", "dlna", ""}, tvConfig{"living", "dlna", living}) // bedroom has no address
	f.rimokonCast("next").Did("", "")
	f.until(object{"state": "playing", "index": 1, "tv": "living"})
	f.rimokonCast("toggle").Did("", "")
	f.until(object{"state": "paused", "index": 1, "tv": "living"})
	f.rimokonCast("prev").Did("", "")
	f.until(object{"state": "playing", "index": 0, "tv": "living"})

	const why = "rimokon: can't find the address of the TV 'bedroom'; is it on? (`rimokon tvs` lists them)\n"
	f.rimokonCast("add", f.video("c.mp4", nil, nil)).Want(1, "", why)
	f.ok("stop")
	f.rimokonCast("resume").Want(1, "", why)
}

// Its TV is taken out of the settings while it plays: its name is refused, and the buttons work without it.
func TestACastsButtonsWhenItsTVIsGone(t *testing.T) {
	f := newFixture(t, "bedroom", "living")
	bedroom, living := f.tvs["bedroom"], f.tvs["living"]
	f.Rimokon("-t", "living", "cast", f.video("a.mp4", nil, nil)).Did("", "")
	f.until(object{"state": "playing", "tv": "living"})
	f.configure(tvConfig{"bedroom", "dlna", bedroom.Host()})
	if r := f.Rimokon("-t", "=living", "cast", "stop"); r.Code != 2 {
		t.Fatalf("the TV that's gone: %d %q", r.Code, r.Err)
	}
	f.Rimokon("-t", "=bedroom", "cast", "toggle").Did("", "")
	f.until(object{"state": "paused", "tv": "living"})
	f.With("RIMOKON_TV==living").Run("cast", "toggle").Did("", "")
	f.until(object{"state": "playing", "tv": "living"})
	f.Rimokon("-t", "=bedroom", "cast", "stop").Did("", "")
	f.until(object{"state": "stopped"})
	if s := living.State().State; s != "STOPPED" || len(f.actions(bedroom)) != 0 {
		t.Errorf("living is %s, and bedroom was told %q", s, f.actions(bedroom))
	}
}
