package web

import (
	"context"
	"testing"
)

// The keys are pressed without looking, so none moves under a finger when the TV goes on or off, says its level or is muted, or when
// the line under its name gets longer: on neither layout, in either language. A sentence that asks for something on the computer may
// take more room.
func TestTheKeysStayWhereTheyAre(t *testing.T) {
	_, rimokon := newFake(t)
	address := serving(t, &Server{Rimokon: rimokon, keyNow: func() string { return "key" }})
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

// The demo's page says above its keys how loud the TV and the speaker are, and that stays one line whatever they do: no key moves as they
// answer for the first time, or as the sample begins.
func TestTheDemosKeysStayWhereTheyAre(t *testing.T) {
	// They don't answer here, so the page stands as it opens until the test shows it what they say
	demo, key, err := NewDemo(func(ctx context.Context, _ []string, _ string) (bool, string) { <-ctx.Done(); return false, "" }, func() any { return nil })
	must(t, err)
	address := serving(t, demo) + "/?t=" + key
	b := startBrowser(t)
	for _, width := range []int{320, 390} {
		b.as(phone{width: width, text: 1})
		b.open(address)
		var moved []string
		b.run(`(async () => {
  await document.fonts.load("500 16px Rounded", "TV");
  const tv = { id: "demo_tv", backend: "lg", on: true, reachable: true, volume: 12, app: "com.webos.app.livetv", app_name: "Live TV" }, speaker = { id: "demo_speaker", host: "192.0.2.1", reachable: true, volume: 25 };
  const is = { power: "on", tv_volume: 12, speaker_volume: 25, app: "com.webos.app.livetv", cast_state: "STOPPED", cast_position: 0 }, player = "com.webos.app.mediadiscovery";
  const does = { nothing: {}, "the sample": { app: player, cast_state: "PLAYING", cast_position: 14 }, "the sample, paused": { app: player, cast_state: "PAUSED_PLAYBACK", cast_position: 14 }, "all it can": { tv_volume: 100, speaker_volume: 100 } };
  const where = () => Math.round($("ring").getBoundingClientRect().top + scrollY), first = where(), moved = [];
  for (const what in does) {
    render({ tv: { ...tv, app: does[what].app || tv.app }, speaker, demo_state: { ...is, ...does[what] } });
    if (where() !== first) moved.push("with " + what + " the keys are at " + where() + " px, and not at " + first + ": " + $("demo-state").textContent);
  }
  return moved;
})()`, &moved)
		for _, m := range moved {
			t.Errorf("%d px wide: %s", width, m)
		}
	}
}
