package androidemulator

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Within a limit Rimokon turns an Android TV up by its keys, and never above the limit, not for a moment either (#789).
// The simulator's tests show what Rimokon does. This asks Google's own remote service, and Android's log of its volume.

const volumeLimit = 6

// limited is e with settings of its own, in which the TV has that limit all day. The checked settings and the kept
// pairing stay as they are.
func (e *emulator) limited() *emulator {
	e.t.Helper()
	confs, err := filepath.Glob(filepath.Join(e.home, "config", "*", "config.toml"))
	must(e.t, err)
	if len(confs) != 1 {
		e.t.Fatalf("%d configs in the emulator's test home, want one", len(confs))
	}
	dir, err := os.MkdirTemp(e.home, "limit-")
	must(e.t, err)
	e.t.Cleanup(func() { must(e.t, os.RemoveAll(dir)) })
	from := filepath.Dir(confs[0])
	to := filepath.Join(dir, filepath.Base(from))
	must(e.t, os.MkdirAll(filepath.Join(to, "keys"), 0o700))
	for _, name := range []string{"config.toml", "keys/androidtv-cert.pem", "keys/androidtv-key.pem"} {
		data, err := os.ReadFile(filepath.Join(from, name))
		must(e.t, err)
		if name == "config.toml" {
			data = fmt.Appendf(data, "\n[volume_limits]\ntimezone = 'UTC'\n[volume_limits.tv.emulator]\n"+
				"quiet_hours = [{ from = '00:00', to = '12:00', max = %d }, { from = '12:00', to = '00:00', max = %[1]d }]\n", volumeLimit)
		}
		must(e.t, os.WriteFile(filepath.Join(to, name), data, 0o600))
	}
	l := *e
	l.rimokonEnv = append(slices.Clone(e.rimokonEnv), "XDG_CONFIG_HOME="+dir)
	return &l
}

// volumeChange is a line of Android's log of its volume. Each change has one, also one that's undone at once.
type volumeChange struct {
	at       float64 // in seconds
	from, to int
}

var volumeChanged = regexp.MustCompile(`(?m)^ *(\d+\.\d+) .*\bvolume_changed *: \[3,(\d+),(\d+),`) // 3 is the music's

// volumeChanges are the ones after this time.
func volumeChanges(log string, after float64) (all []volumeChange) {
	for _, m := range volumeChanged.FindAllStringSubmatch(log, -1) {
		at, _ := strconv.ParseFloat(m[1], 64) // all three are numbers by the pattern
		from, _ := strconv.Atoi(m[2])
		to, _ := strconv.Atoi(m[3])
		if at > after {
			all = append(all, volumeChange{at, from, to})
		}
	}
	return all
}

// steps says them in one line, each with how long it came after the one before.
func steps(changes []volumeChange) string {
	var all []string
	for i, c := range changes {
		step := fmt.Sprintf("%d to %d", c.from, c.to)
		if i > 0 {
			step += fmt.Sprintf(" %.2f s later", c.at-changes[i-1].at)
		}
		all = append(all, step)
	}
	return strings.Join(all, ", ")
}

func (e *emulator) keepsTheLimit() {
	e.t.Helper()
	limited := e.limited()
	level := func() int { return integer(e.t, e.command("vol").ok(e.t)) }
	goTo := func(to int) {
		e.t.Helper()
		e.command("vol", strconv.Itoa(to)).ok(e.t)
		e.wait(fmt.Sprintf("the volume at %d", to), 20*time.Second, func() bool { return level() == to })
	}
	changes := func(after float64) []volumeChange {
		return volumeChanges(e.shell("logcat -b events -v epoch -d | grep volume_changed || true"), after)
	}
	goTo(volumeLimit)
	top, _ := e.musicVolume() // the limit on Android's own scale
	if top < 0 {
		e.t.Fatal("Android doesn't say how loud its music is")
	}
	for _, c := range []struct {
		from    int
		do      string
		refused bool
		to      int
	}{
		{4, "vol up", false, 5},
		{5, "key VOLUMEUP", false, 6},
		{6, "vol up", true, 6},
		{6, "key VOLUMEUP", true, 6},
		{4, "vol 9", true, 4},
		{3, "vol 5", false, 5},
	} {
		for try := 1; ; try++ {
			goTo(c.from)
			before := 0.0
			if all := changes(0); len(all) > 0 {
				before = all[len(all)-1].at
			}
			r := limited.command(strings.Fields(c.do)...)
			went := changes(before)
			e.t.Logf("%s from %d within %d: %s", c.do, c.from, volumeLimit, steps(went))
			for _, change := range went {
				if change.to > top {
					e.t.Errorf("%s from %d went to %d on Android's own scale, where the limit is %d", c.do, c.from, change.to, top)
				}
			}
			late := strings.Contains(r.err, "reported in time") || strings.Contains(r.err, "couldn't confirm the return")
			if late && try < 3 { // a busy runner. The next try says whether it's ever in time
				e.t.Logf("the TV said its new volume too late: %s", r.err)
				continue
			}
			if c.refused != strings.Contains(r.err, fmt.Sprintf("volume limit is %d right now", volumeLimit)) || c.refused != (r.code == 1) {
				e.t.Errorf("%s from %d: exit %d, stdout %q, stderr %q", c.do, c.from, r.code, r.out, r.err)
			}
			if got := level(); got != c.to {
				e.t.Errorf("%s from %d got to %d, want %d", c.do, c.from, got, c.to)
			}
			break
		}
	}
	if len(changes(0)) == 0 {
		e.t.Log("Android's log has nothing of its volume, so this only saw the levels between the commands")
	}
}

func TestVolumeChanges(t *testing.T) {
	const log = "--------- beginning of events\n" +
		"         1767345362.120  1234  1250 I volume_changed: [3,4,3,15,com.google.android.tv.remote.service]\n" +
		"         1767345362.480  1234  1250 I volume_changed: [3,3,4,15,com.google.android.tv.remote.service]\r\n" +
		"         1767345362.500  1234  1250 I volume_changed: [4,6,7,7,android]\n" + // an alarm's
		"         1767345362.510  1234  1250 I stream_devices_changed: [3,2,2]\n" +
		"         1767345363.000  1234  1250 I volume_changed: [3,4,5,15,com.google.android.tv.remote.service]\n"
	all := volumeChanges(log, 0)
	if got, want := steps(all), "4 to 3, 3 to 4 0.36 s later, 4 to 5 0.52 s later"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := steps(volumeChanges(log, all[1].at)); got != "4 to 5" {
		t.Errorf("after the second one: %q", got)
	}
	if got := volumeChanges("", 0); got != nil {
		t.Errorf("of nothing: %v", got)
	}
}
