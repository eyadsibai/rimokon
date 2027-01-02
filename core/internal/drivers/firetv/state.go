package firetv

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// How the TV is, as its own reports say it. They're long, so the TV looks for the few lines that matter.

// cut is between the answers to a line that asks several things.
const cut = "~~"

// The lines, each fixed: nothing that somebody typed, or that the TV said, is in them.
const (
	powerLine = "dumpsys power | grep -m 1 mWakefulness="
	// The first app that's resumed is the one on the TV's own screen. None is while it sleeps.
	appLine   = "dumpsys activity activities | grep -m 1 ResumedActivity"
	soundLine = "dumpsys audio | grep -E '^- |^ *(Mute count|Muted|Max|Current|Devices|streamVolume):'"

	next       = "; echo '" + cut + "'; "
	nowLine    = powerLine + next + appLine + next + androidshell.PlayingLine
	statusLine = powerLine + next + appLine + next + soundLine + next + androidshell.PlayingLine
)

// state is how the TV was when it was asked.
type state struct {
	power   string // Android's word: Awake, Dreaming (its screensaver), Dozing or Asleep. "" when it didn't say
	app     string // the package on its screen, "" for none
	sound   sound
	playing *device.Playing
}

// on says whether it shows something.
func (s state) on() bool { return s.power == "Awake" || s.power == "Dreaming" }

// word is its power in the words that the remotes know.
func (s state) word() string {
	if s.on() {
		return "Active"
	}
	return "Standby"
}

// now asks what's on the TV's screen, and what plays.
func (s *session) now(ctx context.Context, tv shellTV) (state, error) {
	out, _, err := tv.Shell(ctx, nowLine)
	if err != nil {
		return state{}, err
	}
	p := append(strings.SplitN(out, cut+"\n", 3), "", "")
	return stateFrom(p[0], p[1], "", p[2])
}

// all is now with the sound.
func (s *session) all(ctx context.Context, tv shellTV) (state, error) {
	out, _, err := tv.Shell(ctx, statusLine)
	if err != nil {
		return state{}, err
	}
	p := append(strings.SplitN(out, cut+"\n", 4), "", "", "")
	return stateFrom(p[0], p[1], p[2], p[3])
}

func stateFrom(power, app, sounds, playing string) (state, error) {
	st := state{power: powerFrom(power), app: appFrom(app), sound: soundFrom(sounds)}
	if st.power == "" {
		return st, device.Errorf(device.ErrBadReply, "the Fire TV didn't say whether it's on")
	}
	if st.on() {
		st.playing = androidshell.PlayingFrom(playing, known())
	}
	return st, nil
}

// awake asks whether the TV is on. It has as long as wait to say it.
func (s *session) awake(ctx context.Context, wait time.Duration) (state, error) {
	r, err := s.ask(ctx, powerLine, wait)
	if err != nil {
		return state{}, err
	}
	return stateFrom(textfmt.DecodeReplace(r.Out), "", "", "")
}

func powerFrom(text string) string {
	_, v, _ := strings.Cut(text, "mWakefulness=")
	if f := strings.Fields(v); len(f) > 0 {
		return f[0]
	}
	return ""
}

// activity is "u0 com.example.app/.Main" in a report's line about the app that's resumed.
var activity = lazy.Pattern(` u[0-9]+ ([^/\s]+)/`)

func appFrom(text string) string {
	if m := activity.FindStringSubmatch(text); m != nil && androidshell.Package.MatchString(m[1]) {
		return m[1]
	}
	return ""
}

// sound is the TV's volume for what plays, in its own steps: most have 15 of them.
type sound struct {
	level     int // -1 when nobody can say what's heard
	top       int // the most, 0 when it isn't known
	muted     bool
	muteKnown bool
}

// passedOn are the ways out of the TV to something else that plays the sound, at a level that the Fire TV doesn't know:
// Android gives these the sound at full level, and the volume keys are for the other device.
var passedOn = map[string]bool{"hdmi": true, "hdmi_arc": true, "hmdi_arc": true, "hdmi_earc": true, "aux_digital": true, "spdif": true, "line": true}

// current is "2 (speaker): 20", an output with its level.
var current = lazy.Pattern(`\(([a-z0-9_]+)\): ([0-9]+)`)

// soundFrom reads the lines about the stream that films and music are in. Android 5 doesn't say which output plays, so
// that its level isn't known.
func soundFrom(text string) sound {
	s := sound{level: -1}
	music := false
	levels, direct, devices := map[string]int{}, -1, ""
	for _, line := range textfmt.SplitLines(text) {
		if strings.HasPrefix(line, "- ") {
			if music {
				break
			}
			music = strings.HasPrefix(line, "- STREAM_MUSIC:") || strings.HasPrefix(line, "- STREAM_MUSIC ")
			continue
		}
		name, v, _ := strings.Cut(strings.TrimSpace(line), ":")
		if v = strings.TrimSpace(v); !music {
			continue
		}
		switch name {
		case "Muted":
			s.muted, s.muteKnown = v == "true", true
		case "Mute count":
			s.muted, s.muteKnown = number(v) > 0, true
		case "Max":
			s.top = max(0, number(v))
		case "Current":
			for _, m := range current.FindAllStringSubmatch(v, -1) {
				levels[m[1]] = number(m[2])
			}
		case "Devices":
			devices = v
		case "streamVolume":
			direct = number(v)
		}
	}
	output, _, _ := strings.Cut(devices, "(") // Android 14 says its code too: "hdmi(400)"
	if output == "" || strings.ContainsAny(devices, ", ") || passedOn[output] {
		return s
	}
	if level, ok := levels[output]; ok {
		s.level = level
	} else {
		s.level = direct
	}
	return s
}

// volume is the sound as every TV's is given.
func (s sound) volume() device.Volume {
	return device.Volume{Level: max(0, s.level), Known: s.level >= 0, Muted: s.muted}
}

// number is a whole number that the TV said, -1 when it isn't one.
func number(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return -1
	}
	return n
}

// macWith is the MAC address of the interface that has this address, in the output of `ip addr show`.
func macWith(text, host string) string {
	at, err := netip.ParseAddr(host)
	if err != nil {
		return ""
	}
	mac := ""
	for _, line := range textfmt.SplitLines(text) {
		f := strings.Fields(line)
		switch {
		case !strings.HasPrefix(line, " "): // the next interface
			mac = ""
		case len(f) > 1 && f[0] == "link/ether":
			mac = validMAC(f[1])
		case mac != "" && len(f) > 1 && (f[0] == "inet" || f[0] == "inet6"):
			if own, err := netip.ParsePrefix(f[1]); err == nil && own.Addr() == at.Unmap().WithZone("") {
				return mac
			}
		}
	}
	return ""
}

// validMAC is the MAC address of one network card, as Rimokon writes it, "" for anything else.
func validMAC(raw string) string {
	mac, err := net.ParseMAC(strings.TrimSpace(raw))
	if err != nil || len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" {
		return ""
	}
	return mac.String()
}
