package androidshell

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// What plays, as `dumpsys media_session` says it, written against AOSP's own output:
// MediaSessionStack.dump, MediaSessionRecord.dump and PlaybackState.toString in
// frameworks/base (android12 to android14; up to 13 the state is a number, "state=3", and
// 14 writes "state=PLAYING(3)").

// playStates are PlaybackState's STATE_* as the remotes' playbar calls them.
var playStates = map[int64]string{1: "stopped", 2: "paused", 3: "playing", 4: "playing", 5: "playing",
	6: "buffering", 7: "error", 8: "buffering", 9: "playing", 10: "playing", 11: "playing"}

// mediaSession is one app's session, as the dump has it.
type mediaSession struct {
	pkg               string
	active            bool
	state             int64
	position, updated int64 // ms; the position is below 0 when the app doesn't say one
	speed             float64
	title, subtitle   string
	actions           device.PlaybackActions
}

// recordUser is the end of a MediaSessionRecord's first line, from Android 7 on.
var recordUser = lazy.Pattern(` \((?:userId|uid)=-?[0-9]+\)$`)

// recordPackage is the package in a MediaSessionRecord's first line, "<tag> <package>/<tag>
// (userId=N)", ok false for any other line. Android 7 ends it with "(uid=N)", and 5 and 6 end it
// with the tag. An app picks the tag, and it may hold spaces ("My Player") or slashes, so the same
// tag on both sides marks where the package is.
func recordPackage(line string) (pkg string, ok bool) {
	line = recordUser.ReplaceAllString(textfmt.RStrip(line), "")
	for i := len(line) - 1; i > 0; i-- { // the shortest tag first
		if line[i] != '/' {
			continue
		}
		left, tag := line[:i], line[i+1:]
		sp := strings.LastIndexByte(left, ' ')
		if tag == "" || sp < 0 || !wordsAndDots(left[sp+1:]) {
			continue
		}
		if before, ok := strings.CutSuffix(left[:sp], tag); ok && textfmt.Strip(before) == "" {
			return left[sp+1:], true
		}
	}
	return "", false
}

// wordsAndDots: a letter, then letters, digits, _ and dots (a package, or near one).
func wordsAndDots(s string) bool {
	for i, r := range s {
		if i == 0 && !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') || r != '.' && !textfmt.IsWordChar(r) {
			return false
		}
	}
	return s != ""
}

var (
	stateRe    = lazy.Pattern(`state=(?:[A-Z_]+\()?(-?\d+)\)?`)
	positionRe = lazy.Pattern(`(?:^|[,{]\s*)position=(-?[\d.]+)`) // (a "buffered position" is another thing)
	updatedRe  = lazy.Pattern(`(?:^|[ ,{])updated=(-?[\d.]+)`)
	speedRe    = lazy.Pattern(`(?:^|[ ,{])speed=(-?[\d.]+)`)
	actionsRe  = lazy.Pattern(`(?:^|[,{]\s*)actions=(\d+)\s*(?:[,}]|$)`)
	appTextRe  = lazy.Pattern(`[,{]\s*(?:custom actions|error)=`) // the app's own text, after Android's fields
)

// advertisedActions are the commands that an app says it takes, from the bits of PlaybackState's ACTION_*
// (https://developer.android.com/reference/android/media/session/PlaybackState). ACTION_PLAY_PAUSE is a toggle and
// ACTION_SEEK_TO a jump to a place, so they say nothing of these.
func advertisedActions(state string) device.PlaybackActions {
	takes := intIn(actionsRe, state, 0)
	return device.PlaybackActions{Stop: takes&1 != 0, Pause: takes&2 != 0, Play: takes&4 != 0, Rew: takes&8 != 0,
		Prev: takes&16 != 0, Next: takes&32 != 0, FF: takes&64 != 0}
}

func intIn(re *lazy.Regexp, s string, otherwise int64) int64 {
	if m := re.FindStringSubmatch(s); m != nil {
		if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			return n
		}
	}
	return otherwise
}

// Clean is text an app set, minus control characters: it ends up in terminals and the bar,
// so an escape sequence in a title mustn't reach them.
func Clean(s string) string {
	return textfmt.Strip(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

func cleanTitle(s string) string {
	if s = Clean(s); s == "null" {
		return ""
	}
	return s
}

// parseDescription is MediaDescription.toString(): "title, subtitle, description", "null"
// for none. A title may hold commas itself, so the last two parts come off the end.
func parseDescription(text string) (title, subtitle string) {
	parts := strings.Split(text, ", ")
	if n := len(parts); n >= 3 {
		return cleanTitle(strings.Join(parts[:n-2], ", ")), cleanTitle(parts[n-2])
	}
	return cleanTitle(text), ""
}

// parseMediaSessions is the sessions in the dump, in its priority order.
func parseMediaSessions(text string) []*mediaSession {
	var out []*mediaSession
	var cur *mediaSession
	for _, line := range textfmt.SplitLines(text) {
		if pkg, ok := recordPackage(line); ok {
			cur = nil
			if Package.MatchString(pkg) {
				cur = &mediaSession{pkg: pkg}
				out = append(out, cur)
			}
			continue
		}
		if cur == nil {
			continue
		}
		s := textfmt.Strip(line)
		switch {
		case strings.HasPrefix(s, "active="):
			cur.active = s == "active=true"
		case strings.HasPrefix(s, "state=") && strings.Contains(s, "PlaybackState {"):
			if own := appTextRe.FindStringIndex(s); own != nil {
				s = s[:own[0]]
			}
			cur.state, cur.position, cur.updated = intIn(stateRe, s, 0), intIn(positionRe, s, -1), intIn(updatedRe, s, 0)
			cur.speed = 0
			if m := speedRe.FindStringSubmatch(s); m != nil {
				cur.speed, _ = strconv.ParseFloat(m[1], 64)
			}
			cur.actions = advertisedActions(s)
		case strings.HasPrefix(s, "metadata:"):
			if _, d, ok := strings.Cut(s, "description="); ok {
				cur.title, cur.subtitle = parseDescription(d)
			}
		case strings.HasPrefix(s, "Sessions Stack"), strings.HasPrefix(s, "Media button session"),
			strings.HasPrefix(s, "Record for"), strings.HasPrefix(s, "Audio playback"):
			cur = nil
		}
	}
	return out
}

// parseUptime is /proc/uptime's first number in ms (Android's elapsedRealtime, which a
// session's updated counts in), 0 when it isn't one.
func parseUptime(line string) int64 {
	f := textfmt.Fields(line)
	if len(f) == 0 {
		return 0
	}
	n, err := strconv.ParseFloat(f[0], 64)
	if err != nil || !(n > 0 && n < 1e12) {
		return 0
	}
	return int64(n * 1000)
}

// PlayingFrom is what plays, from the output of PlayingLine: the first active session
// that plays, else the first active one that's paused or buffering; nil when none is.
func PlayingFrom(text string, known map[string]string) *device.Playing {
	first, _, _ := strings.Cut(text, "\n")
	now := parseUptime(first)
	var pick, waiting *mediaSession
	for _, s := range parseMediaSessions(text) {
		if !s.active {
			continue
		}
		switch playStates[s.state] {
		case "playing":
			if pick == nil {
				pick = s
			}
		case "paused", "buffering":
			if waiting == nil {
				waiting = s
			}
		}
	}
	if pick == nil {
		pick = waiting
	}
	if pick == nil {
		return nil
	}
	p := &device.Playing{App: Label(pick.pkg, known), Package: pick.pkg, Title: pick.title, Channel: pick.subtitle,
		State: playStates[pick.state], Position: device.NoPlace, Actions: pick.actions}
	if pick.position >= 0 {
		pos := float64(pick.position)
		if p.State == "playing" && pick.updated != 0 { // (with no uptime told, now is 0, and nothing is added)
			pos += float64(max(0, now-pick.updated)) * pick.speed
		}
		p.Position = time.Duration(min(max(0, math.Floor(pos/1000)), 1e9)) * time.Second // (no film is 30 years long)
	}
	return p
}

// PlayingLine is what PlayingFrom reads. It's fixed: nothing from the TV or the user is in it.
const PlayingLine = "cat /proc/uptime; dumpsys media_session"

// Player is what plays on a TV.
type Player struct {
	TV    TV
	Known map[string]string // the apps' names, by package
	// Step presses a key ("fast-forward" or "rewind") this many times, for the app that plays.
	Step   func(ctx context.Context, key string, times int) error
	Settle time.Duration // how long it takes until the TV says where a step got to (SeekSettle)
}

// Playing is what plays now, nil for nothing.
func (p Player) Playing(ctx context.Context) (*device.Playing, error) {
	out, _, err := p.TV.Shell(ctx, PlayingLine)
	if err != nil {
		return nil, err
	}
	return PlayingFrom(out, p.Known), nil
}

// Seeking: Android has no seek command, so it steps with fast-forward and rewind and looks
// where it landed, at most seekRounds rounds of at most SeekSteps presses. It's close
// enough within seekTolerance.
const (
	seekTolerance = 6 // seconds
	seekRounds    = 4
	SeekSteps     = 40
	SeekSettle    = 600 * time.Millisecond
)

// NotPlaying is said when there's nothing to seek in.
const NotPlaying = "nothing is playing that says where it is"

// Seek goes to a place in what plays, or as far from where it is (relative), and says where it got to, below 0
// when that isn't known.
func (p Player) Seek(ctx context.Context, to time.Duration, relative bool) (time.Duration, error) {
	target := int(to / time.Second)
	if relative {
		now, err := p.Playing(ctx)
		if err != nil {
			return -1, err
		}
		if now == nil || now.Position <= device.NoPlace {
			return -1, device.Errorf(device.ErrCantDo, NotPlaying)
		}
		target = max(0, int(now.Position/time.Second)+target)
	}
	at, err := p.SeekTo(ctx, target)
	if err != nil {
		return -1, err
	}
	landed := time.Duration(at) * time.Second
	if off := at - target; max(off, -off) > seekTolerance {
		// Stepping is bounded, so a long way can fall short
		return landed, device.Errorf(device.ErrCantDo, fmt.Sprintf("got to %s, not %s: the app jumps too little for that "+
			"distance; seek again, or seek in the app", device.Clock(landed), device.Clock(time.Duration(target)*time.Second)))
	}
	return landed, nil
}

// SeekTo steps the app that plays toward target seconds (apps jump 10 to 30 a step), and
// returns where it ended: a long way with small steps can end short.
func (p Player) SeekTo(ctx context.Context, target int) (int, error) {
	now, err := p.Playing(ctx)
	if err != nil {
		return 0, err
	}
	if now == nil || now.Position <= device.NoPlace {
		return 0, failed(NotPlaying)
	}
	step := 0.0
	for range seekRounds {
		at := int(now.Position / time.Second)
		delta := target - at
		if max(delta, -delta) <= seekTolerance {
			break
		}
		key := "fast-forward"
		if delta < 0 {
			key = "rewind"
		}
		n := 1
		if step > 0 {
			n = int(max(1, min(SeekSteps, math.RoundToEven(math.Abs(float64(delta))/step))))
		}
		start := time.Now()
		if err := p.Step(ctx, key, n); err != nil {
			return 0, err
		}
		sleep(ctx, p.Settle)
		next, err := p.Playing(ctx)
		if err != nil {
			return 0, err
		}
		if next != nil && next.Position > device.NoPlace {
			now = next
		}
		played := 0.0
		if now.State == "playing" {
			played = time.Since(start).Seconds()
		}
		moved := math.Abs(float64(int(now.Position/time.Second)-at) - played)
		if moved < 1 {
			return 0, failed(fmt.Sprintf("%s doesn't jump with fast-forward and rewind, so it can't seek", now.Package))
		}
		step = max(1, moved/float64(n))
	}
	return int(now.Position / time.Second), nil
}
