package web

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// What a video waits for stands on the page for as long as it waits, under what's said meanwhile, and goes
// with it. One that a newer video took the place of says nothing of its end. What was typed meanwhile stays.
func TestPage_SaysWhatAVideoWaitsFor(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's code")
	}
	text := pageText(t)
	const fakes = `
let now = 0, timers = [];
globalThis.setTimeout = (f, ms) => { const t = { f, at: now + ms }; timers.push(t); return t; };
globalThis.clearTimeout = (t) => { timers = timers.filter((u) => u !== t); };
const document = { body: { dataset: {} } }, all = {}, asked = [];
const $ = (id) => all[id] ??= { hidden: true, value: "", textContent: "" };
const onlySpeakers = false, playsLinks = true, poll = () => {}, heardAt = () => {}, syncTextButtons = () => {}, refreshControls = () => {};
const plain = (name) => name.replace(/_/g, " "), linkKind = () => "youtube", opensApp = () => true, isLink = (t) => t.startsWith("https:");
globalThis.fetch = (url, { body }) => new Promise((done) => asked.push((ok, error) =>
  done({ status: 200, headers: { get: () => "" }, json: async () => ({ ok, error }) })));
Object.defineProperty(globalThis, "navigator", { value: { language: LANGUAGE }, configurable: true });
`
	code := inWords(t) + pageSection(t, text, "let state = null", "// An error stays") + pageSection(t, text, "// An error stays", "// An error in this page goes") +
		pageSection(t, text, "async function act(", "function el(") + pageSection(t, text, "async function castLink()", `$("do-link").addEventListener`) +
		pageSection(t, text, "async function castLinkAll()", `$("do-link-all").addEventListener`) +
		pageSection(t, text, "async function searchOnTv()", `$("do-tvsearch").addEventListener`)
	const exercise = `
const out = [], says = () => out.push($("toast").hidden ? "" : $("toast").textContent);
const settle = async () => { for (let i = 0; i < 50; i++) await null; };
const pass = async (s) => {
  for (const end = now + 1000 * s; now < end; await settle()) {
    now += 100;
    for (const t of timers.filter((t) => t.at <= now)) { clearTimeout(t); t.f(); }
  }
};
const send = (link) => { $("text").value = link; castLink(); };
(async () => {
  send("https://youtu.be/one"); says();
  await pass(4); says();                                            // nothing yet: it has just been sent
  showWait({ for: "waking", tv: "living" }, "living"); says();
  showWait({ for: "account", tv: "living" }, "living"); says();
  toast("The TV isn't answering", 10000); says();
  await pass(5); showWait({ for: "account", tv: "living" }, "living"); says();
  await pass(6); says();
  $("text").value = "cats";
  const before = view;
  asked[0](true); await settle(); says();
  out.push($("text").value, String(view > before));                 // (a status that's on its way is an old one)
  await pass(4); says();

  send("https://youtu.be/two"); await pass(4);
  showWait({ for: "account", tv: "living" }, "living");
  send("https://youtu.be/three"); await pass(4); says();            // the first one's wait is still the last word
  asked[1](false, "YouTube on the TV was asked for something else meanwhile"); await settle(); says();
  asked[2](false, "YouTube was closed on the TV"); await settle(); says();
  out.push($("text").value);
  await pass(11); says();

  showWait({ for: "account", tv: "bed_room" }, "living"); says();   // moving there
  showWait(undefined, "living"); says();
  showWait({ for: "something new", tv: "living" }, "living"); says();

  for (const instead of [searchOnTv, castLinkAll]) {                // these take its place too
    const first = asked.length;
    send("https://youtu.be/four"); await pass(4);
    $("text").value = instead === searchOnTv ? "cats" : "https://youtu.be/five";
    instead();
    asked[first](false, "YouTube on the TV was asked for something else meanwhile"); await settle(); says();
    asked[first + 1](true); await pass(11);
  }
  console.log(JSON.stringify(out));
})();`
	run := func(language string) (said []string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		home := t.TempDir()
		cmd := exec.CommandContext(ctx, node, "-e", `const LANGUAGE = "`+language+`";`+fakes+code+exercise)
		cmd.Dir = home
		cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
		raw, err := cmd.CombinedOutput()
		if err != nil || json.Unmarshal(raw, &said) != nil {
			t.Fatalf("%v: %s", err, raw)
		}
		return said
	}
	for language, words := range map[string][7]string{
		"en-GB": {"The TV is off: turning it on, then starting the video…", "Waiting for YouTube on the TV: if it asks who's watching, pick an account",
			"Starting it on the TV…", "Playing on the TV", "The TV isn't answering", "Searching on the TV…", "Casting to every TV…"},
		"ar-SA": {"التلفاز مطفأ: جارٍ تشغيله ثم تشغيل الفيديو…", "بانتظار YouTube على التلفاز: إن سأل عمّن يشاهد، فاختر حسابًا",
			"جارٍ تشغيله على التلفاز…", "يُعرض على التلفاز", "التلفاز لا يجيب", "جارٍ البحث على التلفاز…", "جارٍ البث إلى كل أجهزة التلفاز…"},
	} {
		waking, account, sending, plays, silent, searching, everywhere := words[0], words[1], words[2], words[3], words[4], words[5], words[6]
		want := []string{sending, "", waking, account, silent, silent, account, plays, "cats", "true", "",
			account, account, "YouTube was closed on the TV", "https://youtu.be/three", "",
			account + " (bed room)", "", "", searching, everywhere}
		if got := run(language); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", language, got, want)
		}
	}
}
