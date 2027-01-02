//go:build linux || darwin

package firetv

import (
	"fmt"
	"strconv"
	"strings"
)

// The sound. A set plays it itself. A stick gives it to the TV it's plugged into, at a level that never changes:
// its volume keys go on to that TV over HDMI-CEC.

func (s *Sim) ownSpeaker() bool { return s.st.Kind == "set" }

func (s *Sim) louder(by int) {
	if s.ownSpeaker() {
		s.st.Volume = min(max(0, s.st.Volume+by), s.st.MaxLoud)
		if by > 0 || s.st.FireOS > 5 { // from Android 7, a set's volume down turns the sound on as well
			s.st.Muted = false
		}
		return
	}
	s.st.OtherLoud = min(max(0, s.st.OtherLoud+by), 100)
}

// sound is `dumpsys audio`, by Android version: each stream, of which music's is the one that counts.
func (s *Sim) sound() reply {
	var out strings.Builder
	out.WriteString("MediaFocusControl dump time: 3:14:15 PM\n\nStream volumes (device: index)\n")
	device, other := "speaker", "hdmi"
	code, otherCode := "2", "400"
	level := s.st.Volume
	if !s.ownSpeaker() {
		device, other, code, otherCode, level = other, device, otherCode, code, s.st.MaxLoud
	}
	stream := func(name string, muted bool, top, level int) {
		header := "- " + name + ":\n"
		if s.st.FireOS == 14 && name == "STREAM_RING" {
			header = "- " + name + " (aliased to: STREAM_MUSIC):\n"
		}
		out.WriteString(header)
		if s.st.FireOS == 5 {
			fmt.Fprintf(&out, "   Mute count: %d\n   Max: %d\n", map[bool]int{true: 1}[muted], top)
		} else {
			fmt.Fprintf(&out, "   Muted: %t\n", muted)
			if s.st.FireOS >= 8 {
				out.WriteString("   Muted Internally: false\n")
			}
			fmt.Fprintf(&out, "   Min: 0\n   Max: %d\n", top)
			if s.st.FireOS >= 8 {
				fmt.Fprintf(&out, "   streamVolume:%d\n", level)
			}
		}
		fmt.Fprintf(&out, "   Current: %s (%s): %d, %s (%s): 3, 40000000 (default): 5", code, device, level, otherCode, other)
		switch { // Android 5 doesn't say which device plays, and 14 says its code too
		case s.st.FireOS == 14:
			fmt.Fprintf(&out, "\n   Devices: %s(%s)", device, code)
		case s.st.FireOS > 5:
			out.WriteString("\n   Devices: " + device)
		}
		out.WriteString("\n")
	}
	stream("STREAM_VOICE_CALL", false, 5, 4)
	stream("STREAM_RING", true, 7, 0)
	stream("STREAM_MUSIC", s.st.Muted, s.st.MaxLoud, level)
	stream("STREAM_ALARM", false, 7, 6)
	if s.st.FireOS >= 8 {
		fmt.Fprintf(&out, "\nVolume Groups (device: index)\n- VOLUME GROUP AUDIO_STREAM_MUSIC:\n   Min: 0\n   Max: %d\n   Current: 2 (speaker): 1\n   Devices: %s\n", s.st.MaxLoud, device)
	}
	return says(out.String())
}

// setSound is `media volume` and `cmd media_session volume`, which are the same command in two places. Android 14's says
// what the older ones say, and does nothing for a shell: it asks for the sound in the name of a package that isn't installed.
func (s *Sim) setSound(args []string) (r reply, known bool) {
	f, rest := flags(args, "--stream", "--set")
	n, err := strconv.Atoi(f["--set"])
	if f["--stream"] != "3" || err != nil || strings.Trim(strings.Join(rest, " "), " ") != "" && strings.Join(rest, " ") != "--show" {
		return fails(1, "Error: unknown option"), false
	}
	said := fmt.Sprintf("[v] will control stream=3 (STREAM_MUSIC)\n[v] will set volume to index=%d\n[v] Connecting to AudioService\n", n)
	if n < 0 || n > s.st.MaxLoud {
		return reply{out: said, err: fmt.Sprintf("Error: invalid volume index %d for stream 3 (should be in [0..%d])\n", n, s.st.MaxLoud), code: 1}, true
	}
	if s.ownSpeaker() && s.st.FireOS < 14 {
		s.st.Volume, s.st.Muted = n, n == 0
	}
	return says(said), true
}
