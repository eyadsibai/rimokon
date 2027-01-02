package config

import "time"

// Lowest returns the lowest maximum in effect now for any TV or speaker: for one that isn't in the
// settings, as a Bluetooth speaker, what's asked of the others at this hour holds too.
func (p *VolumeLimits) Lowest(when time.Time) (int, bool) {
	if p == nil {
		return 0, false
	}
	lowest, active := 0, false
	for output, names := range p.outputs {
		for name := range names {
			if limit, limited := p.Cap(output, name, when); limited && (!active || limit < lowest) {
				lowest, active = limit, true
			}
		}
	}
	return lowest, active
}
