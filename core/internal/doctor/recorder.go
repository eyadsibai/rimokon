package doctor

import (
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
)

// checkRecorder is about what records a person's words, where a TV may listen to them: only the TV itself knows
// whether it does, and it isn't asked.
func (d *Doctor) checkRecorder(r *Report, h house) {
	if !slices.ContainsFunc(h.tvs, func(tv *config.Dict) bool { return device.About(tv.Value("kind")).Listens }) {
		return
	}
	for _, name := range []string{"pw-record", "arecord"} {
		if d.which(name) {
			r.add("tools", OK, name, "", "")
			return
		}
	}
	r.add("tools", Warn, "pw-record or arecord", "not installed; optional for talking to a TV that listens (rimokon voice)",
		installhint.Recorder.Hint())
}
