//go:build linux || darwin

package status

import "testing"

// rimokon youtube search lists what it finds here for every kind of TV: for one that's set up for
// casting only and for a Google Cast device too.
func TestSearch_TheGoRimokonDoesItForEveryKind(t *testing.T) {
	h := newTV(t)
	h.config(others, "")
	h.Stub("yt-dlp", `cat >/dev/null; echo '{"entries": [{"id": "aaaaaaaaaaa", "title": "Rain", "channel": "C", "duration": 60}]}'`)
	for _, tv := range []string{"box", "kitchen"} {
		h.Rimokon("-t", tv, "youtube", "search", "rain").Want(0,
			`{"id": "aaaaaaaaaaa", "title": "Rain", "channel": "C", "duration": 60, "live": false, "views": null}`+"\n", "")
	}
}
