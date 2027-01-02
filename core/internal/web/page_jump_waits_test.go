package web

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A TV may take no jump while it's paused, and goes there once the video plays again (#782). Until then the page says where that
// is, on the usual page and with the large keys: there for the cast that's on the TV that they're for.
func TestPage_SaysThatAJumpWaits(t *testing.T) {
	runPage(t, `
const says = { en: "Goes on from 3:20 when it plays again", ar: "سيُستكمل من \u20683:20\u2069 عند متابعة التشغيل" }, on = { en: "On", ar: "يعمل" };
const tv = { id: "den", backend: "lg", on: true, reachable: true }, cast = { state: "paused", title: "a.mp4", tv: "den", position: 200, duration: 600 };
const waits = { ...cast, jump_waits: true }, no = "The TV didn't take the subtitles";
for (const [phone, its, other] of [["en-GB", "en", "ar"], ["ar-SA", "ar", "en"]]) {
  const p = await open("/", phone, { tv, cast: waits }), { made } = p;
  const why = () => made["now-why"].hidden ? "" : made["now-why"].textContent;
  assert.deepEqual([made["now-state"].textContent, made["now-time"].textContent, why()], [{ en: "Paused", ar: "متوقف مؤقتًا" }[its], "3:20 / 10:00", says[its]]);
  for (const [now, want] of [
    [{ ...waits, message: no }, { en: no, ar: "\u2068" + no + "\u2069" }[its] + " · " + says[its]],
    [{ ...waits, state: "playing" }, ""],                                                                  // it's about to
    [cast, ""]]) {
    await p.answer({ tv, cast: now });
    assert.equal(why(), want);
  }

  await p.tap("to-simple");
  const large = async (now, want) => { await p.answer(now); assert.equal(made["s-state"].textContent, want); };
  await large({ tv, cast }, on[its]);
  assert.equal(made["s-state"].dataset.says, "");
  await large({ tv, cast: waits }, on[its] + " · " + says[its]);
  assert.equal(made["s-state"].dataset.says, "more");   // in the smaller words of a long sentence
  await p.tap("s-language");
  assert.equal(made["s-state"].textContent, on[other] + " · " + says[other]);
  await large({ tv, cast: { ...waits, state: "playing" } }, on[other]);
  await large({ tv, cast: { ...waits, tv: "bedroom" } }, on[other]);
  // Of several TVs, this one
  const all = (den, bedroom) => ({ ...waits, tv: undefined, jump_waits: den, group: [["den", den], ["bedroom", bedroom]].map(([name, jump_waits]) =>
    ({ name, state: "paused", position: 200, jump_waits })) });
  await large({ tv, cast: all(true, undefined) }, on[other] + " · " + says[other]);
  await large({ tv, cast: all(undefined, true) }, on[other]);
  await large({ tv: { ...tv, id: "office" }, cast: all(true, true) }, on[other]);
  // and not for a speaker that the keys are for, nor a TV that doesn't answer
  await large({ tv, speaker: { id: "arc", reachable: true, volume: 20 }, contextual: { route: "speaker", source: "s1", controls: [] }, cast: all(true, true) }, on[other]);
  await large({ tv: { ...tv, on: false, reachable: false }, cast: waits }, { en: "Not answering", ar: "لا يجيب" }[other]);
}
`)
}

// Of several TVs, those that it's so for say it, and not the cast as a whole.
func TestPage_SaysWhichTVsAJumpWaitsOn(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's cast card")
	}
	const exercise = `
const assert = require("assert").strict;
const several = (...rows) => {
  const [first] = rows;
  showCast({ state: first[1], title: "a.mp4", position: 200, duration: 600, jump_waits: first[2], group: rows.map(([name, state, jump_waits, message = ""]) =>
    ({ name, state, position: 200, jump_waits, message })) });
  return [card().why, ...card().tvs];
};
for (const [its, says, den, bedroom, paused, playing] of [["en", "Goes on from 3:20 when it plays again", "den", "bedroom", " paused", " playing"],
  ["ar", "سيُستكمل من \u20683:20\u2069 عند متابعة التشغيل", "\u2068den\u2069", "\u2068bedroom\u2069", " متوقف مؤقتًا", " قيد التشغيل"]]) {
  language = its;
  assert.deepEqual(several(["den", "paused", true], ["bedroom", "paused"]), ["", den + paused + ": " + says, bedroom + paused]);
  assert.deepEqual(several(["den", "paused"], ["bedroom", "paused", true, "too slow"]), ["", den + paused, bedroom + paused + (its === "ar" ? ": \u2068too slow\u2069 · " : ": too slow · ") + says]);
  assert.deepEqual(several(["den", "playing", true], ["bedroom", "paused"]), ["", den + playing + " · " + bedroom + paused]);
}
`
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "-e", inWords(t)+pageCard+pageSection(t, pageText(t), "function el(tag", "let switching")+exercise)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir, "TMPDIR=" + cmd.Dir, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
}
