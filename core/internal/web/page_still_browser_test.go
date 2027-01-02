package web

import "testing"

// The keys are pressed without looking, so none moves under a finger when the TV goes on or off, says its level or is muted, or when
// the line under its name gets longer: on neither layout, in either language. A sentence that asks for something on the computer may
// take more room.
func TestTheKeysStayWhereTheyAre(t *testing.T) {
	_, beam := newFake(t)
	address := serving(t, &Server{Beam: beam, keyNow: func() string { return "key" }})
	b := startBrowser(t)
	for _, layout := range []struct{ name, at string }{{"the usual page", "/"}, {"the large buttons", "/simple"}} {
		for _, language := range []string{"en", "ar"} {
			for _, p := range []phone{{width: 320, text: 1}, {width: 360, text: 1}, {width: 390, text: 1}, {width: 390, text: 1.25}, {width: 430, text: 1.5}} {
				b.as(p)
				b.call("Emulation.setUserAgentOverride", object{"userAgent": "a phone", "acceptLanguage": language}, nil)
				b.open(address + layout.at + "?t=key")
				var moved []string
				b.run(`(async () => {
  for (const [font, text] of [["500 16px Rounded", "On"], ["800 24px Rounded", "Back"], ["800 24px RoundedArabic", "رجوع"]]) await document.fonts.load(font, text);
  const tv = { id: "living_room", backend: "lg", on: true, reachable: true, can_level: true, volume: 12, app: "a", app_name: "Netflix" }, off = { on: false, reachable: false, volume: null, app_name: "" };
  const says = { on: {}, "without its level": { volume: null }, muted: { muted: true }, "with a long app": { app_name: "Sound Share (Bluetooth speaker)" }, "screen off": { screen_off: true },
    "in standby": { ...off, reason: "off" }, "not there": { ...off, reason: "unreachable" }, "searched for": { ...off, reason: "searching" }, "on again": {} };
  if (simple && language === "ar") delete says["screen off"];   // it may take three lines there
  const where = () => [...document.querySelectorAll("[data-key], [data-vol], [data-media], #mute, #s-mute")].filter((key) => key.checkVisibility()).map((key) => {
    const at = key.getBoundingClientRect();
    return [key.id || key.dataset.key || key.dataset.vol || key.dataset.media, "at", Math.round(at.top + scrollY), "and", Math.round(at.height), "high"].join(" ");
  });
  const moved = [];
  let first;
  for (const state in says) {
    render({ tv: { ...tv, ...says[state] } });
    const now = where();
    first ??= now;
    const other = now.findIndex((at, i) => at !== first[i]);
    if (other >= 0) moved.push(state + ": " + now[other] + ", and not " + first[other]);
  }
  return first.length > 10 ? moved : ["only " + first.length + " keys"];
})()`, &moved)
				for _, m := range moved {
					t.Errorf("%s in %s, %d px wide, text %.2f: %s", layout.name, language, p.width, p.text, m)
				}
			}
		}
	}
}
