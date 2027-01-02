//go:build linux || darwin

package plugin

import (
	"slices"
	"testing"
)

// A TV that can't be controlled: what the panel and the tooltip say of it, by the reason that status --json gives (#185).
// One that isn't paired needs no command beside it, as the panel has a button for that.
func TestPanelSaysWhyTheTVCantBeControlled(t *testing.T) {
	reasons := []struct {
		name, tv, en, ar string
		pairs            bool // the panel offers to pair it
	}{
		{"off", `"reachable":false,"reason":"off"`, "Off", "مطفأ", false},
		{"unreachable", `"reachable":false,"reason":"unreachable"`, "Off or away", "مطفأ أو بعيد", false},
		{"searching", `"reachable":false,"reason":"searching"`, "Looking for the TV…", "جارٍ البحث عن التلفاز…", false},
		{"another", `"reachable":false,"reason":"another_device"`, "Another device has its address", "جهاز آخر يستخدم عنوانه", false},
		{"unpaired", `"reachable":false,"paired":false,"reason":"not_paired"`, "Not paired", "غير مقترن", true},
		{"refused", `"reachable":true,"paired":false,"reason":"pairing_refused"`, "No longer paired", "لم يعد مقترنًا", true},
		{"other", `"reachable":false,"reason":"other"`, "Can't check the TV: run rimokon status", "تعذّر التحقق من التلفاز: شغّل rimokon status", false},
		{"later", `"reachable":false,"reason":"one of a later version"`, "Can't check the TV: run rimokon status", "تعذّر التحقق من التلفاز: شغّل rimokon status", false},
	}
	for _, language := range []string{"en", "ar"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			statuses, steps := map[string]string{"": home(denOn, denOnly, noSpeaker), "-language": language}, []string{}
			for _, first := range []string{"rest", "open"} { // what the bar alone says, and then the panel
				steps = append(steps, first)
				for _, r := range reasons {
					statuses["-"+r.name] = home(`"tv":{"id":"den","backend":"lg","on":false,`+can+r.tv+`},`, denOnly, noSpeaker)
					steps = append(steps, "home "+r.name)
				}
			}
			looks, _ := useDesk(t, statuses, steps, "")
			for i, r := range reasons {
				bar, l, line, tip := looks[2+i], looks[3+len(reasons)+i], "LG webOS · "+r.en, "den · "+r.en
				if language == "ar" {
					line, tip = "\u200f\u2068LG webOS\u2069 · \u2068"+r.ar+"\u2069", "\u200f\u2068den\u2069 · \u2068"+r.ar+"\u2069"
				}
				if !l.has(line) || bar.Tip != tip || l.can("needs") != r.pairs {
					t.Errorf("%s: it says %q and %q, want %q and %q; can press %q", r.name, l.Texts, bar.Tip, line, tip, l.Stops)
				}
				if len(l.Cut) > 0 || len(l.Ragged) > 0 {
					t.Errorf("%s: no room for %q, and %q aren't read from where reading begins", r.name, l.Cut, l.Ragged)
				}
			}
		})
	}
}

// Another TV that one just picked wasn't asked yet: that isn't one that's off.
func TestPanelAsksTheTVJustPicked(t *testing.T) {
	looks, _ := useDesk(t, map[string]string{"": home(denOn, denBedroom, noSpeaker), "-tv-bedroom": with(home(denOn, denBedroom, noSpeaker), `"id":"den","backend"`, `"id":"bedroom","backend"`)},
		[]string{"open", "see LG webOS · On · YouTube", "idle", "press device", "press device:tv:bedroom", "see Checking…", "see LG webOS · On · YouTube"}, "")
	if l := looks[5]; !l.has("bedroom") || slices.Contains(l.Texts, "Off or away") {
		t.Errorf("right after it was picked: %q", l.Texts)
	}
}
