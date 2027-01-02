package cec

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// cec-client prints a prompt when it opens the adapter in interactive mode. Most commands consume
// their whole input line and get no further prompt. Follow each command with `self` to mark the end of
// its reply. libcec answers that locally with the line matched by selfRE even when the TV is silent.
// openFailed accepts both forms of the startup error, with and without -s.
//
// See https://github.com/Pulse-Eight/libcec/blob/master/src/cec-client/cec-client.cpp.
const prompt = "waiting for input"

var (
	openFailed = lazy.Pattern(`unable to open the device|autodetect.*FAILED|Cannot load libcec|Failed to reconnect`)
	// ProcessCommandGAS: "Audio Status: %02x" (libcec 7.1.1 and newer: older ones don't
	// know `gas` and print nothing, which reads as no level to report); VOLUP, VOLDOWN and
	// MUTE: "volume up: %2X", "volume down: %2X", "mute: %2X". The byte is the audio
	// system's Report Audio Status: bit 7 muted, bits 0-6 the volume, 0x7F when there's
	// no audio system.
	audioRE = lazy.Pattern(`^(?:Audio Status|volume up|volume down|mute):\s*([0-9A-Fa-f]{1,2})\s*$`)
	// ProcessCommandSELF: "Addresses controlled by libCEC: 4*, 8" (* the active source)
	selfRE = lazy.Pattern(`^Addresses controlled by libCEC:\s*(\d+)`)
	// ProcessCommandNAME: "OSD name of device %d is '%s'"
	nameRE = lazy.Pattern(`^OSD name of device \d+ is '(.*)'\s*$`)
	// A port cec-client takes as its last argument: /dev/ttyACM0, /dev/cec0, RPI, Linux,
	// ... never anything starting with "-", which it would read as an option.
	adapterRE = lazy.Pattern(`^[A-Za-z0-9_./:][A-Za-z0-9_./:-]{0,63}$`)
)

const audioUnknown = 0x7F

// powers maps libcec's power status strings to the values shown to the user.
var powers = map[string]string{"on": "on", "standby": "standby", "in transition from standby to on": "turning on",
	"in transition from on to standby": "turning off", "unknown": "unknown"}

// parsePower is on, standby, turning on, turning off or unknown, from `pow`'s answer.
func parsePower(lines []string) string {
	for _, line := range lines {
		k, v, found := strings.Cut(textfmt.Strip(line), "power status:")
		if found && k == "" {
			if p, ok := powers[textfmt.Strip(v)]; ok {
				return p
			}
			return "unknown"
		}
	}
	return "unknown"
}

// audio is an audio system's level (0-100) and whether it's muted.
type audio struct {
	level int
	muted bool
}

// parseAudio is the audio status in an answer; ok is false when no audio system reports it.
func parseAudio(lines []string) (a audio, ok bool) {
	for _, line := range lines {
		m := audioRE.FindStringSubmatch(textfmt.Strip(line))
		if m == nil {
			continue
		}
		b, _ := strconv.ParseUint(m[1], 16, 8)
		if b&0x7F == audioUnknown {
			return a, false
		}
		return audio{level: min(int(b&0x7F), 100), muted: b&0x80 != 0}, true
	}
	return a, false
}

// parseName is the TV's OSD name in `name`'s answer, "" when it didn't say.
func parseName(lines []string) string {
	for _, line := range lines {
		if m := nameRE.FindStringSubmatch(textfmt.Strip(line)); m != nil {
			return textfmt.Printable(m[1])
		}
	}
	return ""
}

// selfAddress is our logical address from `self`'s answer line.
func selfAddress(line string) (int, bool) {
	m := selfRE.FindStringSubmatch(textfmt.Strip(line))
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// scanLines accepts LF, CRLF or a lone CR as a line ending.
func scanLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	i := bytes.IndexAny(data, "\r\n")
	switch {
	case i < 0:
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	case data[i] == '\n':
		return i + 1, data[:i], nil
	case i+1 < len(data):
		if data[i+1] == '\n' {
			return i + 2, data[:i], nil
		}
		return i + 1, data[:i], nil
	case atEOF:
		return i + 1, data[:i], nil
	}
	return 0, nil, nil // a \r last: is a \n next?
}
