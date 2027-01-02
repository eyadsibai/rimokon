package web

import (
	"os/exec"
	"testing"
)

// A link's sound on speakers from the page (#139): which of them, what's asked before anything changes there, and the
// cast card's word of where it plays, with a volume of its own.
func TestPage_PlaysALinkOnSpeakers(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	text := pageText(t)
	code := inWords(t) + pageCard + pageSection(t, text, "function el(tag", "let switching") + pageSection(t, text, "// ---- pasted links:", "// ---- end of what the TV can do") +
		pageSection(t, text, "function clearText(", `$("do-link").addEventListener`) +
		pageSection(t, text, "// ---- a link's sound on speakers", "// ---- end of speakers")
	const setup = `
Object.defineProperty(globalThis, "navigator", { value: { language: process.argv[1] }, configurable: true });
const demo = false, asked = [], answers = [], toast = () => {};
let state = null;
const act = async (...a) => { asked.push(JSON.stringify(a)); return answers.shift() ?? { ok: true }; };
`
	const exercise = `
E.prototype.scrollIntoView = () => {};
const tick = () => new Promise((done) => setTimeout(done));
const say = (what, ...words) => console.log(what + ": " + words.join(", "));
const type = (words) => { $("text").value = words; syncTextButtons(); };
const shows = () => ["type-card", "do-link", "do-link-speakers", "on-speakers", "speakers-ask"].filter((id) => !$(id).hidden).join(" ") || "nothing";
const chips = () => $("rooms").kids.map((b) => b.textContent + (b.attrs["aria-pressed"] === "true" ? "+" : "")).join(" | ") + ($("rooms-play").disabled ? "" : " | play");
const chip = (i) => $("rooms").kids[i].click();
const sent = () => asked.splice(0).join(" ") || "nothing";
for (const id of ["on-speakers", "speakers-ask", "do-link-speakers"]) $(id).hidden = true;
const url = "https://radio.example/a.mp3", speakers = [{ id: "kitchen", can_cast: true }, { id: "guest_bath", can_cast: true }, { id: "office", can_cast: false }];
const show = (s, only = false) => { state = s; showAbilities(s, only, []); showSpeakers(s, only); };
const home = { tv: { id: "den", can_type: true }, tvs: [{ id: "den" }], speakers };
(async () => {
  show(home); type("boats"); say("words", shows());
  type(url); say("a link", shows(), $("do-link-speakers").textContent);
  $("do-link-speakers").click(); say("which", shows(), chips());
  chip(2); say("all of them", chips()); chip(0); say("but one", chips()); show(home); say("once more", chips()); chip(0);
  const question = { ok: true, data: { asks: { key: "k1", rooms: ["kitchen", "guest_bath"], groups: true, leaves: [{ rooms: ["guest_bath"], from: ["office"] }], stops: ["kitchen"] } } };
  answers.push(question); $("rooms-play").click(); await tick();
  say("asks", shows(), $("speakers-ask-text").textContent); say("sent", sent());
  $("speakers-no").click(); await tick(); say("no", shows(), $("text").value, sent());
  answers.push(question); $("rooms-play").click(); await tick(); $("speakers-yes").click(); await tick();
  say("yes", shows(), $("text").value, sent());

  const cast = { title: "Radio", state: "playing", index: 0, queue: [{ title: "Radio", src: "r" }], tv: "" };
  showCast({ ...cast, speakers: ["kitchen", "guest_bath"] }, "den"); say("the card", card().state, !$("now-volume").hidden);
  answers.push(question); castAct({ cmd: "toggle" }); await tick(); say("asks", shows(), sent());
  castAct({ cmd: "louder" }); await tick(); say("another command", shows(), sent());
  showCast({ ...cast, tv: "den" }, "den"); castAct({ cmd: "toggle" }); await tick(); say("on the TV", card().state, !$("now-volume").hidden, sent());

  const alone = { tv: {}, tvs: [], speakers, speaker: { id: "guest_bath" } };
  show(alone, true); type(url); say("only speakers", shows(), $("text").placeholder, chips());
  show({ ...alone, speakers: speakers.slice(0, 1), speaker: { id: "kitchen" } }, true); say("only one", shows(), $("do-link-speakers").textContent);
  $("do-link-speakers").click(); await tick(); say("sent", sent());
  show({ ...home, pinned: true }); type(url); say("a pinned page", shows());
  show({ ...home, speakers: speakers.slice(2) }); say("none that can", shows());
})();
`
	out, err := exec.Command(node, "-e", setup+code+exercise, "--", "en").CombinedOutput()
	want := `words: type-card
a link: type-card do-link do-link-speakers, On speakers
which: type-card do-link do-link-speakers on-speakers, kitchen | guest bath | All speakers
all of them: kitchen+ | guest bath+ | All speakers+ | play
but one: kitchen | guest bath+ | All speakers | play
once more: kitchen | guest bath+ | All speakers | play
asks: type-card do-link do-link-speakers on-speakers speakers-ask, kitchen, guest bath play together until this is over. guest bath leaves the group with office until this is over. Something else plays in kitchen now, and that stops.
sent: ["speakers",{"url":"https://radio.example/a.mp3","speakers":["kitchen","guest_bath"]}]
no: type-card do-link do-link-speakers on-speakers, https://radio.example/a.mp3, nothing
yes: type-card, , ["speakers",{"url":"https://radio.example/a.mp3","speakers":["kitchen","guest_bath"]}] ["speakers",{"url":"https://radio.example/a.mp3","speakers":["kitchen","guest_bath"],"yes":"k1"}]
the card: Casting on kitchen, guest bath, true
asks: type-card speakers-ask, ["cast",{"cmd":"toggle","speakers":true}]
another command: type-card, ["cast",{"cmd":"louder","speakers":true}]
on the TV: Casting, false, ["cast",{"cmd":"toggle"}]
only speakers: type-card do-link-speakers, Paste a link to hear its sound, kitchen | guest bath+ | All speakers | play
only one: type-card do-link-speakers, On kitchen
sent: ["speakers",{"url":"https://radio.example/a.mp3","speakers":["kitchen"]}]
a pinned page: type-card do-link
none that can: type-card do-link
`
	if err != nil || string(out) != want {
		t.Errorf("%v: the page shows\n%s, want\n%s", err, out, want)
	}

	out, err = exec.Command(node, "-e", setup+code+`
E.prototype.scrollIntoView = () => {};
state = {}; showSpeakers({ speakers: [{ id: "kitchen", can_cast: true }] }, true);
console.log([$("do-link-speakers").textContent, $("text").placeholder, $("speakers-yes").textContent, $("speakers-no").textContent].join(" / "));
answers.push({ data: { asks: { key: "k", rooms: ["kitchen", "bath"], groups: true, leaves: [], stops: ["bath"] } } });
withSpeakers("speakers", {}).then(() => {});
setTimeout(() => console.log($("speakers-ask-text").textContent));
`, "--", "ar-SA").CombinedOutput()
	want = "على kitchen / الصق رابطًا لسماع صوته / متابعة / اترك كل شيء كما هو\n" +
		"تعمل \u2068kitchen\u2069، \u2068bath\u2069 معًا حتى ينتهي هذا. يُشغَّل شيء آخر في \u2068bath\u2069 الآن، وسيتوقف.\n"
	if err != nil || string(out) != want {
		t.Errorf("%v: in Arabic it says\n%s, want\n%s", err, out, want)
	}
}
