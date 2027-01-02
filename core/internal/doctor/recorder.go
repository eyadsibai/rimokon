package doctor

import (
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/macsound"
)

// checkRecorder is about what records a person's words, where a TV may listen to them: only the TV itself knows
// whether it does, and it isn't asked.
func (d *Doctor) checkRecorder(r *Report, h house) {
	if !slices.ContainsFunc(h.tvs, func(tv *config.Dict) bool { return device.About(tv.Value("kind")).Listens }) {
		return
	}
	const optional = "; optional for talking to a TV that listens (rimokon voice)"
	if !d.linux { // a Mac has an app for it
		if macsound.Find(d.apps...) != "" {
			r.add("tools", OK, "Rimokon app", "", "")
		} else {
			r.add("tools", Warn, "Rimokon app", "not in Applications, or older than this rimokon"+optional, macsound.Install)
		}
		return
	}
	for _, name := range []string{"pw-record", "arecord"} {
		if d.which(name) {
			r.add("tools", OK, name, "", "")
			return
		}
	}
	r.add("tools", Warn, "pw-record or arecord", "not installed"+optional, installhint.Recorder.Hint())
}
