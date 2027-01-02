//go:build linux || darwin

package firetv

import (
	"fmt"
	"strings"
	"time"
)

// What plays: the media session of an app, which media keys move.

var mediaKeys = map[int]string{85: "play-pause", 86: "stop", 87: "next", 88: "previous", 89: "rewind", 90: "fast-forward", 126: "play", 127: "pause"}

// at is where it has got to, in seconds.
func (p *Playing) at(now time.Time) float64 {
	if p.State == 3 {
		return p.Position + now.Sub(p.since).Seconds()
	}
	return p.Position
}

func (s *Sim) media(verb string) {
	p := s.st.Playing
	if p == nil {
		return
	}
	now := time.Now()
	p.Position, p.since = p.at(now), now
	switch verb {
	case "play":
		p.State = 3
	case "pause":
		p.State = 2
	case "play-pause":
		p.State = map[bool]int{true: 2, false: 3}[p.State == 3]
	case "stop":
		s.st.Playing = nil
	case "rewind":
		p.Position = max(0, p.Position-p.Jump)
	case "fast-forward":
		p.Position += p.Jump
	}
}

// dispatch is `media dispatch` (Android 5 to 9) and `cmd media_session dispatch` (Android 11 and later).
func (s *Sim) dispatch(key string) (r reply, known bool) {
	for _, verb := range mediaKeys {
		if verb == key {
			s.media(verb)
			return reply{}, true
		}
	}
	return fails(1, "Error: unknown dispatch code '"+key+"'"), false
}

// sessions is `dumpsys media_session`, by Android version.
func (s *Sim) sessions() reply {
	var out strings.Builder
	out.WriteString("MEDIA SESSION SERVICE (dumpsys media_session)\n\n1 sessions listeners.\n")
	n := 0
	if s.st.Playing != nil {
		n = 1
	}
	indent := "    "
	if s.st.FireOS == 5 {
		fmt.Fprintf(&out, "%d Sessions:\n", n)
		indent = "  "
	} else {
		fmt.Fprintf(&out, "Global priority session is null\nUser Records:\nRecord for full_user=0\n  Volume key long-press listener: null\n"+
			"  Last MediaButtonReceiver: null\n  Sessions Stack - have %d sessions:\n", n)
	}
	if p := s.st.Playing; p != nil {
		tag := "simulated player"
		user := map[bool]string{true: "", false: " (userId=0)"}[s.st.FireOS == 5]
		if s.st.FireOS == 6 {
			user = " (uid=10050)"
		}
		state := fmt.Sprintf("state=%d", p.State)
		if s.st.FireOS == 14 {
			state = fmt.Sprintf("state=%s(%d)", map[int]string{1: "STOPPED", 2: "PAUSED", 3: "PLAYING", 6: "BUFFERING"}[p.State], p.State)
		}
		speed := map[bool]string{true: "1.0", false: "0.0"}[p.State == 3]
		text := func(s string) string {
			if s == "" {
				return "null"
			}
			return s
		}
		lines := []string{
			tag + " " + p.Package + "/" + tag + user,
			"  ownerPid=4321, ownerUid=10050, userId=0", "  package=" + p.Package, "  launchIntent=null", "  mediaButtonReceiver=null",
			"  active=true", "  flags=3", "  rating type=0", "  controllers: 1",
			fmt.Sprintf("  state=PlaybackState {%s, position=%d, buffered position=0, speed=%s, updated=%d, actions=823, custom actions=[], "+
				"active item id=-1, error=null}", state, int64(p.Position*1000), speed, (s.uptime() - time.Since(p.since)).Milliseconds()),
			"  audioAttrs=AudioAttributes: usage=USAGE_MEDIA content=CONTENT_TYPE_UNKNOWN flags=0x0 tags= bundle=null",
			"  volumeType=1, controlType=2, max=0, current=0",
			"  metadata:size=4, description=" + text(p.Title) + ", " + text(p.Subtitle) + ", null", "  queueTitle=null, size=0",
		}
		for _, l := range lines {
			out.WriteString(indent + l + "\n")
		}
	}
	return says(out.String())
}
