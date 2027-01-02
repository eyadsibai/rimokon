package web

import (
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
)

// What the page says is in one language at a time, in both layouts: the phone's, until another is chosen in either. What stands there
// is said again when the language changes (#759, #152, #185). Only who has to do with Arabic gets a button for it on the usual page.
func TestPage_SaysItInTheLanguageThatsShown(t *testing.T) {
	runPage(t, `
const says = {
  en: { paired: "Not paired. On the computer, run: rimokon pair", waits: "Waiting for YouTube on the TV: if it asks who's watching, pick an account",
    gone: "Can't reach the computer running rimokon web", away: "This TV is on another network, so this computer can't cast files to it. A link straight to a video plays, and so do the TV's own apps." },
  ar: { paired: "غير مقترن. شغّل على الحاسوب: rimokon pair", waits: "بانتظار YouTube على التلفاز: إن سأل عمّن يشاهد، فاختر حسابًا",
    gone: "تعذّر الوصول إلى الحاسوب الذي يشغّل rimokon web", away: "هذا التلفاز على شبكة أخرى، لذلك لا يستطيع هذا الحاسوب بث الملفات إليه. الرابط المباشر إلى فيديو يعمل، وكذلك تطبيقات التلفاز نفسه." },
};
for (const [phone, its, other] of [["en-GB", "en", "ar"], ["ar-SA", "ar", "en"], ["fr", "en", "ar"]]) {
  const unpaired = { tv: { id: "den", backend: "lg", reachable: false, paired: false, reason: "not_paired", can_link: true }, video_waits: { for: "account", tv: "bed_room" } };
  const p = await open("/simple", phone, unpaired), { made } = p;
  const large = (why) => assert.deepEqual([made.simple.hidden, made["s-state"].textContent, made.toast.textContent], why, phone);
  const usual = (why) => assert.deepEqual([made.full.hidden, made["tv-state"].textContent, made.toast.textContent, made.foot.textContent], why, phone);
  const of = (language, says2 = says[language].waits + " (bed room)") => [false, says[language].paired, says2];
  large(of(its));
  await p.tap("s-language");
  large(of(other));
  await p.answer(unpaired);
  large(of(other));
  await p.tap("s-full");
  usual([...of(other), says[other].away]);
  assert.deepEqual([p.page.lang, p.page.dir, made.language.hidden, made.language.lang], [other, other === "ar" ? "rtl" : "ltr", false, its]);
  await p.tap("language");
  usual([...of(its), says[its].away]);
  assert.deepEqual([p.page.lang, p.page.dir, made.language.hidden, made.language.lang], [its, its === "ar" ? "rtl" : "ltr", its !== "ar", other]);
  await p.tap("language");
  await p.tap("to-simple");
  large(of(other));

  // What passes is said again too, before what's held
  await p.answer(null);
  large(of(other, says[other].gone));
  await p.tap("s-language");
  large(of(its, says[its].gone));
  await p.pass(4000);
  large(of(its));
  assert.equal(made.toast.hidden, false);

  // The TV's own words stay as they came
  p.replies({ ok: false, error: "the TV said no" });
  await p.answer({ tv: { id: "den", reachable: true, on: true } });
  assert.equal(made.toast.hidden, true);
  await p.tap("s-mute");
  await p.tap("s-language");
  assert.deepEqual([made.toast.textContent, made.toast.hidden], ["the TV said no", false]);
}
`)
}

// A TV in standby says itself that it's off. The large buttons say so too, as the usual page does, and not that it doesn't answer.
func TestPage_TheLargeButtonsSayThatTheTVIsOff(t *testing.T) {
	runPage(t, `
const p = await open("/simple", "en", { tv: {} }), { made } = p;
for (const [reason, large, usual] of [["off", "Off", "Off"], ["unreachable", "Not answering", "No answer. It's off or out of reach"]]) {
  await p.answer({ tv: { id: "den", backend: "lg", on: false, reachable: false, reason } });
  assert.deepEqual([made["s-state"].textContent, made["s-power"].lastElementChild.textContent, made["tv-state"].textContent], [large, "Turn on", usual]);
}
`)
}

// In Arabic the large buttons' page says by itself nothing in English: why the TV can't be used, whatever the reason.
func TestPage_TheLargeButtonsSayEachStateInArabic(t *testing.T) {
	runPage(t, `
const p = await open("/simple", "en", { tv: {} }), { made } = p;
await p.tap("s-language");
for (const tv of [{ on: true, reachable: true }, { on: false, reachable: true }, { reachable: false }, { on: true, reachable: true, screen_off: true },
  ...["off", "unreachable", "searching", "another_device", "other"].map((reason) => ({ reachable: false, reason })),
  ...["not_paired", "pairing_refused"].map((reason) => ({ reachable: false, paired: false, reason }))]) {
  await p.answer({ tv: { id: "den", backend: "lg", ...tv } });
  assert.match(made["s-state"].textContent, /^\p{Script=Arabic}/u, JSON.stringify(tv));
}
`)
}

// Each sentence that a page says by itself has its Arabic, as docs/using-beam.md promises, and so has each word that stands on the usual
// page or on a guest's. And no Arabic is left of a sentence that nobody says any more.
func TestPage_EachSentenceHasItsArabic(t *testing.T) {
	text, quoted := string(page)+string(guestPage), regexp.MustCompile(`"([^"\n]+)"`)
	arabic, said, keys := map[string]bool{}, map[string]bool{}, map[string]bool{} // (keys are the large buttons' own words)
	for _, m := range regexp.MustCompile(`(?m)^  "([^"]+)":\s+"([^"]+)",$`).FindAllStringSubmatch(pageSection(t, string(simpleLayout), "const arabic = {\n", "\n};"), -1) {
		if arabic[m[1]] = true; !regexp.MustCompile(`\p{Arabic}`).MatchString(m[2]) {
			t.Errorf("the Arabic for %q is %q", m[1], m[2])
		}
	}
	for _, m := range quoted.FindAllStringSubmatch(pageSection(t, string(simpleLayout), "  en: {", "  ar: {"), -1) {
		keys[m[1]] = true
	}
	says := func(part string) {
		for _, m := range quoted.FindAllStringSubmatch(part, -1) {
			if words := strings.TrimSpace(m[1]); words != "" && (strings.ContainsAny(words, " …") || strings.ToLower(words[:1]) != words[:1]) { // (the others are names in the code)
				said[words] = true
			}
		}
	}
	// What's given to these functions, but for what something is compared with
	for _, call := range regexp.MustCompile(`\b(toast|inWords|say)\(`).FindAllStringIndex(text, -1) {
		end, open := call[1], 1
		for ; open > 0; end++ {
			open += strings.Count(text[end:end+1], "(") - strings.Count(text[end:end+1], ")")
		}
		says(regexp.MustCompile(`=== "[^"]*"`).ReplaceAllString(text[call[1]:end], ""))
	}
	for _, table := range []string{"const VIDEO_WAITS = ", "const whyNot = ", "const plays = ", "const labels = "} {
		says(pageSection(t, text, table, "};"))
	}
	if len(said) < 70 {
		t.Errorf("only %d sentences", len(said))
	}
	// and what this computer says of a press that didn't go, or to a guest, and how each TV of several is (caster's broadcast.go)
	soundShare, _ := apps.ScreenName(apps.SoundShare)
	for _, sentence := range []string{silent, switched, enterLost, tookTooLong, controlsChanged, soundShare,
		guestNoTV, guestTooLoud, guestLate, guestNoLevel, guestCant, guestFailed, errUnreadable.Error(),
		"connecting", "starting", "playing", "paused", "stopped", "finished", "error", "skipped"} {
		said[sentence] = true
	}
	// What stands on the page is put in the page's language by the same words
	stands := regexp.MustCompile(`>([^<>]*[A-Za-z]{2}[^<>]*)<|(?:aria-label|placeholder|title)="([^"]+)"`)
	for _, its := range [][]byte{page, guestPage} {
		found := stands.FindAllStringSubmatch(pageSection(t, string(its), `<main id="full">`, "</main>"), -1)
		if len(found) < 20 {
			t.Errorf("only %d words stand on a page", len(found))
		}
		for _, m := range found {
			said[m[1]+m[2]] = true
		}
	}
	delete(said, "Rimokon") // its name, until the TV's is known
	for sentence := range said {
		if !arabic[sentence] && !keys[sentence] {
			t.Errorf("no Arabic for %q", sentence)
		}
	}
	for sentence := range arabic {
		if !said[sentence] && !strings.Contains(text, `"`+sentence+`"`) {
			t.Errorf("nobody says %q", sentence)
		}
		if keys[sentence] {
			t.Errorf("%q has its Arabic twice", sentence)
		}
	}
}
