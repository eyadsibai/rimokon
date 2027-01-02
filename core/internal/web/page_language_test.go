package web

import (
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
)

// What the page says is in one language at a time: the one chosen for the large buttons while they're shown, and the phone's on the
// usual page. What stands there is said again when the layout or the language changes (#759, #152, #185).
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
  usual([...of(its), says[its].away]);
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

// Each sentence that a page says by itself has its Arabic, as docs/using-beam.md promises of the large buttons. And no Arabic is left of a
// sentence that nobody says any more.
func TestPage_EachSentenceHasItsArabic(t *testing.T) {
	text, quoted := string(page)+string(guestPage), regexp.MustCompile(`"([^"\n]+)"`)
	arabic, said := map[string]bool{}, map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^  "([^"]+)":\s+"([^"]+)",$`).FindAllStringSubmatch(pageSection(t, string(simpleLayout), "const arabic = {\n", "\n};"), -1) {
		if arabic[m[1]] = true; !regexp.MustCompile(`\p{Arabic}`).MatchString(m[2]) {
			t.Errorf("the Arabic for %q is %q", m[1], m[2])
		}
	}
	says := func(part string) {
		for _, m := range quoted.FindAllStringSubmatch(part, -1) {
			if strings.ContainsAny(m[1], " …") || strings.ToLower(m[1][:1]) != m[1][:1] { // (the others are names in the code)
				said[m[1]] = true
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
	for _, table := range []string{"const VIDEO_WAITS = ", "const whyNot = "} {
		says(pageSection(t, text, table, "\n};"))
	}
	if len(said) < 30 {
		t.Errorf("only %d sentences", len(said))
	}
	// and what this computer says of a press that didn't go, or to a guest
	soundShare, _ := apps.ScreenName(apps.SoundShare)
	for _, sentence := range []string{silent, switched, enterLost, tookTooLong, controlsChanged, soundShare,
		guestNoTV, guestTooLoud, guestLate, guestNoLevel, guestCant, guestFailed, errUnreadable.Error()} {
		said[sentence] = true
	}
	for sentence := range said {
		if !arabic[sentence] {
			t.Errorf("no Arabic for %q", sentence)
		}
	}
	for sentence := range arabic {
		if !said[sentence] && !strings.Contains(text, `"`+sentence+`"`) {
			t.Errorf("nobody says %q", sentence)
		}
	}
}
