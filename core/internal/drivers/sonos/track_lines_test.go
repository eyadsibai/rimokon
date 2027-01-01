package sonos

import (
	"strings"
	"testing"
)

// A radio station words its own titles: one with a line break in it isn't two lines of the track's.
func TestATitleIsOneLine(t *testing.T) {
	position := map[string]string{"TrackURI": "x-sonosapi-stream:a", "Track": "1", "TrackDuration": "0:00:00", "RelTime": "0:00:01"}
	var metadata trackMetadata
	metadata.Item.Stream = "Artist\r\n   Album: x - Title\nPlayback is stopped"
	out, err := formatTrack("PLAYING", position, metadata, "Radio\nOne", "")
	if err != nil || strings.Count(strings.TrimSpace(out), "\n") != 4 {
		t.Errorf("%q, %v", out, err)
	}
}
