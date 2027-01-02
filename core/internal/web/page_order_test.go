package web

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// The arrows, the volume and the playback keys are pressed without looking, so what comes and goes stands
// after them: a cast, a video, a timer or another TV to move to pushes no key down (#264).
func TestPage_NothingMovesTheKeys(t *testing.T) {
	text := pageText(t)
	parts := pageParts(t, pageSection(t, text, `<main id="full">`, "</main>"))
	// The demo's card is there from the start, and its line has room for its longest text
	if want := []string{"header", "demo-card", "ring", "audio", "playback"}; len(parts) < len(want) || !slices.Equal(parts[:len(want)], want) {
		t.Errorf("the page starts with %q, want %q", parts, want)
	}
	for _, id := range []string{"inputs", "group", "video", "now", "move-card", "sleep", "next"} {
		if !slices.Contains(parts, id) {
			t.Errorf("the page has no %s of its own among %q", id, parts)
		}
	}
	if want := "#demo-state{min-height:2.8em}"; !strings.Contains(text, want) {
		t.Errorf("the demo's line can grow, and push the keys down: no %s", want)
	}
}

// pageParts are the parts that the page is made of, in their order: each one's id, or its tag.
func pageParts(t *testing.T, main string) []string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(main + "</main>"))
	d.Strict, d.AutoClose, d.Entity = false, xml.HTMLAutoClose, xml.HTMLEntity
	var parts []string
	for deep := 0; ; {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return parts
		}
		if err != nil {
			t.Fatal(err)
		}
		switch tag := token.(type) {
		case xml.StartElement:
			if deep++; deep != 2 { // 1 is main
				continue
			}
			name := tag.Name.Local
			for _, a := range tag.Attr {
				if a.Name.Local == "id" {
					name = a.Value
				}
			}
			parts = append(parts, name)
		case xml.EndElement:
			deep--
		}
	}
}
