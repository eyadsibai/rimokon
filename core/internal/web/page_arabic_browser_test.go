package web

import (
	"fmt"
	"testing"
	"time"
)

// What's seen on a page in one of its languages, and what's wrong with it. In what's shown to it every name is "Xyz" or "اسم", so whatever
// else is in Latin letters on the Arabic page is a word that nobody put into Arabic.
const readIt = `
const readIt = (when) => {
  const wrong = [], is = (ok, what) => ok || wrong.push(when + ", in " + language + ": " + what);
  const page = document.documentElement, arab = language === "ar", main = document.querySelector("main:not([hidden])");
  is(page.lang === language && page.dir === (arab ? "rtl" : "ltr"), "the page is in " + page.lang + ", " + page.dir);
  is(page.scrollWidth <= page.clientWidth, "what's on it is " + page.scrollWidth + " px wide");
  const names = /xyz( \d)?|اسم|YouTube|HDMI-CEC|dB|rimokon [a-z]+/gi, other = arab ? /[a-z]{2}/i : /\p{Script=Arabic}/u;
  const seen = (e) => e.checkVisibility(), runs = (e) => getComputedStyle(e).direction, switches = (e) => ["language", "s-language"].includes(e.id);
  const says = (e, words, what) => {
    if (!words?.trim() || switches(e)) return;
    is(!other.test(words.replace(names, "")), "it says \"" + words.trim() + "\"" + what);
    is(!/[\u0660-\u0669]/.test(words), "\"" + words.trim() + "\" has other digits than the rest of the page");
    // Arabic with anything else in it has to run from the right, or its words change places
    if (arab && /\p{Script=Arabic}/u.test(words) && /[^\p{Script=Arabic}\s]/u.test(words) && !what) is(runs(e) === "rtl", "\"" + words.trim() + "\" runs from the left");
  };
  for (const e of document.body.querySelectorAll("*")) {
    if (e.closest("script, style, svg") || !seen(e) && e.tagName !== "OPTION") continue;
    for (const text of e.childNodes) {
      if (text.nodeType !== 3) continue;
      says(e, text.data, "");
      const key = e.closest("button"), range = document.createRange();
      range.selectNodeContents(text);
      const at = range.getBoundingClientRect(), its = key?.getBoundingClientRect();
      if (key && at.width && getComputedStyle(e).textOverflow !== "ellipsis") is(at.left >= its.left - 1 && at.right <= its.right + 1, "\"" + text.data + "\" is wider than its key");
    }
    for (const name of ["aria-label", "title", "placeholder"]) says(e, e.getAttribute(name), " (" + name + ")");
    if (e.matches("button, input, select") && e.id !== "tvs") {
      const { width, height } = e.getBoundingClientRect();
      is(width >= 43.5 && height >= 43.5, "\"" + (e.textContent.trim() || e.ariaLabel) + "\" is " + Math.round(width) + " by " + Math.round(height) + " px");
    }
  }
  // What's read starts at the page's side, whatever it's written in
  for (const id of ["tv-name", "tv-state", "now-title", "now-why", "video-title", "tv", "until"]) {
    const e = document.getElementById(id), box = e?.closest("header, .now");
    if (!box || !seen(e) || !e.textContent) continue;
    const range = document.createRange(), style = getComputedStyle(box), its = box.getBoundingClientRect();
    range.selectNodeContents(e);
    const at = range.getBoundingClientRect();
    const gap = Math.round(arab ? its.right - parseFloat(style.paddingRight) - Math.min(at.right, e.getBoundingClientRect().right) : at.left - its.left - parseFloat(style.paddingLeft));
    is(Math.abs(gap) < 3, "\"" + e.textContent + "\" starts " + gap + " px from the side");
  }
  // A title in a list is beside its number or its picture. One of two lines has all the room, and ends in dots if it's longer. The browser
  // only draws them if the title begins where its box does
  for (const e of document.querySelectorAll(".queue b, .results b")) {
    if (!seen(e)) continue;
    const range = document.createRange(), its = e.getBoundingClientRect(), before = (e.previousElementSibling || e.parentElement.previousElementSibling).getBoundingClientRect();
    range.selectNodeContents(e);
    const at = range.getClientRects()[0], begins = its.height < 2 * parseFloat(getComputedStyle(e).fontSize) ? at : its;
    const gap = Math.round(arab ? before.left - begins.right : begins.left - before.right), late = Math.round(runs(e) === "ltr" ? at.left - its.left : its.right - at.right);
    is((runs(e) === "rtl") === /\p{Script=Arabic}/u.test(e.textContent), "\"" + e.textContent + "\" runs from the other side");
    is(gap > 0 && gap < 14, "\"" + e.textContent + "\" is " + gap + " px from what's before it");
    is(Math.abs(late) < 2, "\"" + e.textContent + "\" begins " + late + " px from its box's side");
  }
  const input = document.querySelector("#text");
  if (input && seen(input) && !input.value) is(runs(input) === page.dir, "what's in the empty box runs from the other side");
  // The keys stand where they are on a remote, in either language
  const keys = [...main.querySelectorAll("button")].filter((k) => seen(k) && k.matches("[data-key], [data-vol], [data-step], [data-media], [data-cast], [data-by], #mute"));
  const row = (k) => k.closest(".side, .pad, .row, .vol, .rocker, .transport, .jumps, .ring") || main;
  const order = keys.map((k) => [k, k.getBoundingClientRect()]).sort(([a, x], [b, y]) => row(a) === row(b) ? x.left - y.left || x.top - y.top : 0);
  return { wrong, order: order.map(([k]) => k.dataset.key || k.dataset.vol || k.dataset.step || k.dataset.media || k.dataset.cast || k.dataset.by || k.dataset.cmd || k.id).join(" ") };
};
`

// The usual page and a guest's in Arabic, on phones of 390 and 320 px: everything that the page says by itself is in Arabic and runs from
// the right, each key stands where it stands in English, nothing is cut off, and the button for the other language changes all of it, there
// and back. Who has nothing to do with Arabic sees no such button.
func TestTheUsualPageInArabic(t *testing.T) {
	_, rimokon := newFake(t)
	owner := serving(t, &Server{Rimokon: rimokon, keyNow: func() string { return "key" }}) + "/?t=key"
	s := fixedServer(t)
	_, key := pass(t, s, 3*time.Hour, 40)
	guest := serving(t, s) + "/guest?t=" + key

	// each way the page can be, by what Rimokon says to it
	const owners = `
const kinds = { can_cast: true, can_keys: true, can_type: true, can_media: true, can_level: true, can_youtube: true, can_youtube_search: true, can_jump: true };
const tv = { id: "xyz", backend: "lg", kind_name: "Xyz", on: true, reachable: true, volume: 12, muted: false, app: "xyz", app_name: "Xyz", ...kinds };
const tvs = [{ id: "xyz", current: true, can_cast: true }, { id: "xyz_2", can_cast: true }], speakers = [{ id: "xyz", can_cast: true }, { id: "xyz_2", can_cast: true }];
const rest = { tvs, scenes: [{ name: "xyz" }], shows: [{ name: "xyz", service: "Xyz" }], apps: [{ id: "x", label: "Xyz" }], speakers,
  contextual: { instance: "i", source: "s1", sequence: 1, controls: [{ action: "inputs", enabled: true }, { action: "search_youtube", enabled: true }] } };
const at = (days) => new Date(Date.now() + days * 864e5).toISOString();
const titles = ["Xyz 1", "Xyz 2", "اسم", "xyz ".repeat(30), "اسم ".repeat(30)];
const cast = { state: "playing", title: "Xyz", position: 75, duration: 300, tv: "xyz", index: 1, queue: titles.map((title) => ({ title, src: title, duration: 60 })), subtitles: true };
const each = ["connecting", "starting", "playing", "paused", "stopped", "finished", "error", "skipped"];
const speaker = { tv: {}, tvs: [], speakers, speaker: { id: "xyz", reachable: true, volume: null, volume_db: -34.5, volume_minimum: false, muted: true },
  contextual: { instance: "i", route: "speaker", source: "s2", sequence: 1, controls: ["play", "pause", "group", "volume_up", "volume_down", "mute"].map((action) => ({ action, enabled: true })) } };
const ways = {
  "a TV": () => render({ ...rest, tv: { ...tv, sleep_in: 1500, schedule: { at: at(3), scene: "xyz" } } }),
  "a TV that goes off": () => render({ ...rest, tv: { ...tv, sleep_in: 200, schedule: { at: at(1), command: "off" } } }),
  "a link": () => { $("text").value = "https://youtu.be/dQw4w9WgXcQ"; render({ ...rest, tv }); $("do-link-speakers").click(); },
  "a cast": () => { $("text").value = ""; syncTextButtons(); render({ ...rest, tv, cast }); if ($("queue").hidden) $("now-queue").click(); },
  "this computer's sound": () => { const sound = { title: "This computer's sound", src: "desktop", kind: "desktop" }; render({ ...rest, tv, cast: { ...cast, ...sound, live: true, index: 0, queue: [sound, ...cast.queue] } }); },
  "a cast that waits": () => render({ ...rest, tv, cast: { ...cast, state: "paused", jump_waits: true, message: "Xyz" } }),
  "a cast that failed": () => render({ ...rest, tv, cast: { ...cast, state: "error", message: "xyz xyz xyz xyz xyz xyz xyz xyz xyz xyz xyz xyz" } }),
  "in rooms": () => render({ ...rest, tv, cast: { ...cast, tv: "", live: true, speakers: ["xyz", "xyz_2"] } }),
  "over Bluetooth": () => render({ ...rest, tv, cast: { ...cast, queue: [], live: true, stop_only: true, bluetooth: { id: "1", name: "Xyz" } } }),
  "on several TVs": () => render({ ...rest, tv, cast: { ...cast, queue: [], tv: undefined, group: each.map((state) => ({ name: "xyz", state })) } }),
  "on several, and they say why": () => render({ ...rest, tv, cast: { ...cast, queue: [], tv: undefined, group: each.map((state) => ({ name: "xyz", state, message: "Xyz", jump_waits: true, position: 9 })) } }),
  "a presentation": () => render({ ...rest, tv, present: { page: 2, pages: 9, tvs: ["xyz", "xyz_2"] } }),
  "a move": () => { render({ ...rest, tv }); moving = "xyz_2"; showMove(state); },
  ...Object.fromEntries(Object.keys(plays).map((how) => ["the TV's own video: " + how, () => { moving = ""; render({ ...rest, tv: { ...tv, playing: { app: "xyz", state: how, title: "Xyz", channel: "Xyz", position: 75, duration: 300 } } }); }])),
  ...Object.fromEntries(["off", "unreachable", "searching", "another_device", "not_paired", "pairing_refused", "other"].map((reason) => ["a TV that's " + reason, () => render({ ...rest, tv: { ...tv, on: false, reachable: false, reason } })])),
  "a TV elsewhere, its screen off": () => render({ ...rest, tv: { ...tv, can_link: true, screen_off: true } }),
  "a TV that takes no video": () => render({ ...rest, tv: { ...tv, can_cast: false, kind_name: "Xyz TV" } }),
  "a TV on a cable": () => render({ ...rest, tv: { ...tv, can_cast: false, can_type: false, kind_name: "HDMI-CEC" } }),
  "a TV for casting only": () => render({ ...rest, tv: { ...tv, can_keys: false, can_type: false } }),
  "a TV without typing": () => render({ ...rest, tv: { ...tv, can_type: false } }),
  "a speaker": () => { render(speaker); showGroup("s2", { speakers: [{ id: "xyz", with: true, can_join: true }], others: ["xyz", "xyz_2"] }); $("group").scrollIntoView(); },
  "a speaker that's low": () => render({ ...speaker, speaker: { ...speaker.speaker, volume_db: null, volume_minimum: true } }),
  "what it says": () => toast("Another TV was picked before that was sent"),
  "a search": async () => {
    const asks = act;
    act = async () => ({ data: titles.map((title) => ({ id: "x", title, channel: "Xyz", duration: 60 })) });
    render({ ...rest, tv });
    $("text").value = "xyz";
    await search();
    $("text").value = "";
    act = asks;
  },
};`
	const guests = `
const tv = { tv: "xyz", expires: new Date(Date.now() + 36e5).toISOString(), max_volume: 30, can_level: true, can_keys: true, can_media: true, volume: 12, muted: false, answers: true };
const ways = {
  "a guest": () => show(tv), "a guest until another day": () => show({ ...tv, expires: new Date(Date.now() + 2592e5).toISOString() }),
  "a guest of a TV that's muted": () => show({ ...tv, muted: true }), "a guest of a TV without its level": () => show({ ...tv, volume: null }),
  "a guest who can turn it down": () => show({ ...tv, can_level: false }), "what it says": () => say("The TV doesn't answer. It may be off.", true), "its end": end,
};`
	b := startBrowser(t)
	for _, page := range []struct{ name, at, ways string }{{"the owner's page", owner, owners}, {"a guest's page", guest, guests}} {
		for _, width := range []int{390, 320} {
			b.as(phone{width: width, text: 1})
			for _, phones := range []string{"ar-SA", "en-GB"} {
				b.call("Emulation.setUserAgentOverride", object{"userAgent": "a phone", "acceptLanguage": phones}, nil)
				b.call("Emulation.setLocaleOverride", object{"locale": phones}, nil)
				b.open(page.at)
				b.run("localStorage.clear()", nil)
				b.open(page.at)
				var got struct {
					Seen   int
					Button bool
					Wrong  []string
				}
				b.run(fmt.Sprintf(`(async () => {
  for (const [font, text] of [["500 16px Rounded", "On"], ["800 16px Rounded", "On"], ["800 16px RoundedArabic", "رجوع"]]) await document.fonts.load(font, text);
  %s %s
  const wrong = [], button = !$("language").hidden;
  for (const way in ways) {
    await ways[way]();
    const first = readIt(way);
    wrong.push(...first.wrong);
    if (!button) continue;
    // in English, and back: what a press opened is closed
    for (const opened of ["group", "on-speakers"]) if ($(opened)) $(opened).hidden = true;
    $("language").click();
    const other = readIt(way);
    wrong.push(...other.wrong);
    if (!way.includes("speaker") && first.order !== other.order) wrong.push(way + ": the keys are " + first.order + ", and in English " + other.order);
    $("language").click();
    wrong.push(...readIt(way + ", once more").wrong);
  }
  return { seen: Object.keys(ways).length, button, wrong: [...new Set(wrong)] };
})()`, readIt, page.ways), &got)
				if arab := phones == "ar-SA"; got.Button != arab || got.Seen < 6 {
					t.Errorf("%s on a phone in %s: a button for the other language is %v, after %d ways", page.name, phones, got.Button, got.Seen)
				}
				for _, w := range got.Wrong {
					t.Errorf("%s, %d px wide, on a phone in %s: %s", page.name, width, phones, w)
				}
			}
		}
	}
}
