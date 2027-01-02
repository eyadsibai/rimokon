package doctor

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

// What records a person's words is only worth a line where a TV may listen to them, and where there's something to
// install (#188).
func TestWhatRecordsAVoice(t *testing.T) {
	const listens = "[tv.den]\nkind = \"androidtv\"\nhost = \"192.0.2.7\"\n"
	missing := Check{"tools", Warn, "pw-record or arecord", "not installed; optional for talking to a TV that listens (rimokon voice)",
		installhint.Recorder.Hint()}
	for _, c := range []struct {
		name, conf string
		tools      []string
		mac        bool
		want       Check
	}{
		{name: "neither", conf: listens, want: missing},
		{name: "PipeWire's", conf: listens, tools: []string{"pw-record"}, want: Check{"tools", OK, "pw-record", "", ""}},
		{name: "ALSA's", conf: listens, tools: []string{"arecord"}, want: Check{"tools", OK, "arecord", "", ""}},
		{name: "both", conf: listens, tools: []string{"arecord", "pw-record"}, want: Check{"tools", OK, "pw-record", "", ""}},
		{name: "one of two TVs", conf: "[tv.attic]\nkind = \"lg\"\nhost = \"192.0.2.8\"\n" + listens, want: missing},
		{name: "a TV that never listens", conf: "[tv.attic]\nkind = \"lg\"\nhost = \"192.0.2.8\"\n"},
		{name: "no TV"},
		{name: "a Mac", conf: listens, mac: true}, // it has neither, and none to install
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLab(t, c.conf)
			l.linux = !c.mac
			for _, tool := range c.tools {
				l.tools[tool] = true
			}
			var got Check
			for _, title := range []string{"pw-record", "arecord", "pw-record or arecord"} {
				if found := l.check("tools", title); found != (Check{}) {
					if got != (Check{}) {
						t.Errorf("more than one line: %+v and %+v", got, found)
					}
					got = found
				}
			}
			if got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
