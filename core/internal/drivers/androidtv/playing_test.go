package androidtv

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
)

// session is one app's session as the dump writes it.
func session1(pkg string, active bool, state, pos, updated int, speed, desc string) string {
	return fmt.Sprintf("    My Player %s/My Player (userId=0)\n      active=%v\n      state=PlaybackState {state=%d, position=%d, "+
		"buffered position=9, speed=%s, updated=%d}\n      metadata: size=1, description=%s\n", pkg, active, state, pos, speed, updated, desc)
}

// film is what dumpsys says with the film paused at secs.
func film(secs int) adbSays {
	return adbSays{Out: "1.0 1\n" + session1("a.film", true, 2, secs*1000, 0, "0", "A Film, null, null")}
}

func TestSeek(t *testing.T) {
	a := withAdb(t, nil)
	const ff, rew = "cmd media_session dispatch fast-forward", "cmd media_session dispatch rewind"
	tv := &adbTV{"127.0.0.9", 5555, adbTimeout, ""}
	seek := func(target int, says map[string][]adbSays) (int, error) {
		a.set(says)
		return tv.player(adbTimeout).SeekTo(bg, target)
	}
	script := sh(androidshell.PlayingLine)
	// one step to learn its size (10 s), then the steps that are left
	if at, err := seek(150, map[string][]adbSays{script: {film(100), film(110), film(150)}}); at != 150 || err != nil {
		t.Errorf("%d %v", at, err)
	}
	a.called(script, sh(ff), script, sh(ff), sh(ff), sh(ff), sh(ff), script)
	if at, err := seek(70, map[string][]adbSays{script: {film(100), film(70)}}); at != 70 || err != nil {
		t.Errorf("back: %d %v", at, err)
	}
	a.called(script, sh(rew), script)
	if at, err := seek(106, map[string][]adbSays{script: {film(100)}}); at != 100 || err != nil || len(a.calls()) != 1 {
		t.Errorf("close enough: %d %v %v", at, err, a.calls())
	}
	if at, err := seek(107, map[string][]adbSays{script: {film(100), film(107)}}); at != 107 || err != nil {
		t.Errorf("just too far: %d %v", at, err)
	}
	if at, err := seek(100000, map[string][]adbSays{script: {film(0), film(10), film(410), film(810), film(1210)}}); at != 1210 || err != nil || len(a.calls()) != 5+1+3*androidshell.SeekSteps {
		t.Errorf("a long way: %d %v, %d runs", at, err, len(a.calls()))
	}
	says(t, second(seek(500, map[string][]adbSays{script: {film(100)}})), device.ErrNoAnswer, "a.film doesn't jump with fast-forward and rewind, so it can't seek")
	says(t, second(seek(500, nil)), device.ErrNoAnswer, androidshell.NotPlaying)
	// its session goes meanwhile: where it was last
	says(t, second(seek(500, map[string][]adbSays{script: {film(100), {}}})), device.ErrNoAnswer, "a.film doesn't jump with fast-forward and rewind, so it can't seek")
	// the second that passes while it plays isn't a jump; in a paused film it is
	seekSettle = 500 * time.Millisecond
	plays := func(secs int) adbSays {
		return adbSays{Out: "1.0 1\n" + session1("a.film", true, 3, secs*1000, 0, "1.0", "A Film, null, null")}
	}
	says(t, second(seek(150, map[string][]adbSays{script: {plays(100), plays(101)}})), device.ErrNoAnswer, "a.film doesn't jump with fast-forward and rewind, so it can't seek")
	if n := len(a.calls()); n != 3 {
		t.Errorf("stepped on: %d runs", n)
	}
	if at, err := seek(150, map[string][]adbSays{script: {film(100), film(101), film(150)}}); at != 150 || err != nil {
		t.Errorf("small steps: %d %v", at, err)
	}
	seekSettle = time.Millisecond
	// Android 9 has no media_session command
	a.set(map[string][]adbSays{sh(ff): {{Out: "No shell command implementation."}}, sh(rew): {{Err: "Can't find service", Code: 20}}})
	tv.mediaKeys(bg, "fast-forward", 1)
	tv.mediaKeys(bg, "rewind", 1)
	a.called(sh(ff), sh("input keyevent KEYCODE_MEDIA_FAST_FORWARD"), sh(rew), sh("input keyevent KEYCODE_MEDIA_REWIND"))
}

func TestSeekFromTheDriver(t *testing.T) {
	a := withAdb(t, nil)
	script := sh(androidshell.PlayingLine)
	with := func(says ...adbSays) map[string][]adbSays {
		return map[string][]adbSays{"devices": connected["devices"], script: says}
	}
	for _, c := range []struct {
		to       time.Duration
		relative bool
		says     []adbSays
		landed   time.Duration
		err      string
	}{
		{150 * time.Second, false, []adbSays{film(100), film(150)}, 150 * time.Second, ""},
		{30 * time.Second, true, []adbSays{film(100), film(100), film(130)}, 130 * time.Second, ""},
		{-300 * time.Second, true, []adbSays{film(100), film(100), film(0)}, 0, ""},
		{10 * time.Second, true, []adbSays{{}}, -1, androidshell.NotPlaying},
	} {
		a.set(with(c.says...))
		landed, err := adbDriver(nil).Seek(bg, c.to, c.relative)
		if landed != c.landed && !(c.landed < 0 && landed < 0) || c.err == "" && err != nil || c.err != "" && (err == nil || err.Error() != c.err) {
			t.Errorf("%v %v: %v %v", c.to, c.relative, landed, err)
		}
	}
	// it ends where the steps did, said too
	a.set(with(film(0), film(10), film(410), film(810), film(1210)))
	if landed, err := adbDriver(nil).Seek(bg, time.Hour, false); landed != 1210*time.Second || err == nil || !strings.Contains(err.Error(), "20:10") {
		t.Errorf("short: %v %v", landed, err)
	}
	a.set(with(film(100)))
	if p, err := adbDriver(nil).Playing(bg); err != nil || p == nil || p.Title != "A Film" {
		t.Errorf("playing %+v %v", p, err)
	}
	if _, err := adbDriver(map[string]string{"adb": "0"}).Playing(bg); err == nil {
		t.Error("playing without adb")
	}
}
