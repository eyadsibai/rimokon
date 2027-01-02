package doctor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/macsound"
)

// What records a person's words is only worth a line where a TV may listen to them (#188).
func TestWhatRecordsAVoice(t *testing.T) {
	const listens, deaf = "[tv.den]\nkind = \"androidtv\"\nhost = \"192.0.2.7\"\n", "[tv.attic]\nkind = \"lg\"\nhost = \"192.0.2.8\"\n"
	missing := Check{"tools", Warn, "pw-record or arecord", "not installed; optional for talking to a TV that listens (rimokon voice)",
		installhint.Recorder.Hint()}
	noApp := Check{"tools", Warn, "Rimokon app", "not in Applications, or older than this rimokon; optional for talking to a TV that listens (rimokon voice)",
		"brew install --cask eyadsibai/tap/rimokon"}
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
		{name: "one of two TVs", conf: deaf + listens, want: missing},
		{name: "a TV that never listens", conf: deaf},
		{name: "no TV"},
		{name: "a Mac without the app", conf: listens, tools: []string{"pw-record"}, mac: true, want: noApp},
		{name: "a Mac with an older one", conf: listens, tools: []string{"Rimokon.app/Contents/MacOS"}, mac: true, want: noApp},
		{name: "a Mac with the app", conf: listens, tools: []string{macsound.App}, mac: true, want: Check{"tools", OK, "Rimokon app", "", ""}},
		{name: "a Mac, and a TV that never listens", conf: deaf, mac: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLab(t, c.conf)
			l.linux = !c.mac
			for _, tool := range c.tools {
				l.tools[tool] = true
				if err := os.MkdirAll(filepath.Join(l.apps[0], tool), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			var got Check
			for _, title := range []string{"pw-record", "arecord", "pw-record or arecord", "Rimokon app"} {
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
