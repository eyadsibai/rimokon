package web

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// look is what a browser says of the simple layout: each key and each word that's in sight, and where.
type look struct {
	Root, Width, Height, Scroll float64 // the size of the phone's text, the page's screen, and how wide what's on it is
	Lang                        string
	Keys                        []struct {
		Said string
		At   box
	}
	Words []struct {
		Text, Key  string // the key it's on, if any
		Size       float64
		At, Room   box // the word's own, and its key's or the page's
		Lines      int
		State      bool   // it says how the TV is
		Ink, Paper string // the colours of the word, and behind it
	}
	Notice []box // where the page says something: with its first keys in sight, and at its end
}

type box struct{ Left, Right, Top, Bottom float64 }

func (a box) over(b box) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

// answered waits for the first answer about the TV, which takes away what the page said until then.
const answered = `for (let i = 0; i < 400 && !drawn?.name; i++) await new Promise((again) => setTimeout(again, 25));`

const lookAtIt = `(async () => {
  ` + answered + `
  for (const [font, text] of [["500 24px Rounded", "Back"], ["800 24px Rounded", "Back"], ["800 24px RoundedArabic", "رجوع"]]) await document.fonts.load(font, text);
  const box = (r) => ({ left: r.left, right: r.right, top: r.top, bottom: r.bottom });
  const colour = (e, what) => getComputedStyle(e)[what].match(/[\d.]+/g).map(Number);
  const hex = (c) => c.slice(0, 3).map((v) => v.toString(16).padStart(2, "0")).join("");
  const paper = (e) => { for (; e; e = e.parentElement) { const c = colour(e, "backgroundColor"); if (c[3] !== 0) return hex(c); } };
  const page = document.documentElement, says = document.querySelector("#toast:not([hidden]), #says.no"), notice = [];
  for (const at of says ? [0, page.scrollHeight - innerHeight] : []) {
    if (scrollY !== at) {
      scrollTo(0, at);
      await new Promise((seen) => requestAnimationFrame(() => requestAnimationFrame(seen)));  // an iPhone moves what stays in sight a moment later
    }
    notice.push(box(says.getBoundingClientRect()));
  }
  const keys = [...document.querySelectorAll("button")].filter((b) => b.checkVisibility()), words = [];
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const text = walk.currentNode, e = text.parentElement, key = e.closest("button");
    if (e.closest("script, style") || !e.checkVisibility()) continue;
    for (const m of text.data.matchAll(/\S+/g)) {
      const range = document.createRange();
      range.setStart(text, m.index);
      range.setEnd(text, m.index + m[0].length);
      const at = [...range.getClientRects()].filter((r) => r.width > 0.1).sort((a, b) => a.top - b.top);
      if (!at.length) continue;
      const lines = at.filter((r, i) => !i || r.top > at[i - 1].top + r.height / 2).length;  // (the letters of one line reach into the next)
      const whole = { left: Math.min(...at.map((r) => r.left)), right: Math.max(...at.map((r) => r.right)), top: at[0].top, bottom: Math.max(...at.map((r) => r.bottom)) };
      words.push({ text: m[0], key: key?.textContent.trim() || "", state: e.id === "s-state", size: parseFloat(getComputedStyle(e).fontSize), at: whole, lines,
        room: box((key || document.documentElement).getBoundingClientRect()), ink: hex(colour(e, "color")), paper: paper(e) });
    }
  }
  return { root: parseFloat(getComputedStyle(page).fontSize), width: page.clientWidth, height: innerHeight, scroll: page.scrollWidth, lang: page.lang,
    keys: keys.map((b) => ({ said: b.textContent.trim(), at: box(b.getBoundingClientRect()) })), words, notice };
})()`

// readable is what the simple layout promises on any phone: words of 24 px at least, that grow with the phone's text;
// keys of 72 px at least, each with its word; nothing cut off, nothing that leaves the screen or lies on something else.
func (l look) readable(t *testing.T, text float64) {
	t.Helper()
	const word, border, near = 24.0, 3.0, 0.6
	if l.Scroll > l.Width {
		t.Errorf("the page is %v px wide, and what's on it is %v", l.Width, l.Scroll)
	}
	grown := min(word*text, (l.Width-44)/4.4) // the longest word still fits across the page
	for _, w := range l.Words {
		if w.Size < word || w.Key != "" && w.Size < grown-near {
			t.Errorf("%q is %v px", w.Text, w.Size)
		}
		edge := 0.0
		if w.Key != "" {
			edge = border
		}
		broken := w.Lines > 1 && (w.State || w.Key != "" && len(w.Text) <= 16) // (an app's name may be one word that's wider than the page)
		if broken || w.At.Left < w.Room.Left+edge-near || w.At.Right > w.Room.Right-edge+near {
			t.Errorf("%q is cut off or broken: %d lines, at %.1f to %.1f of %.1f to %.1f", w.Text, w.Lines, w.At.Left, w.At.Right, w.Room.Left, w.Room.Right)
		}
		if r := contrast(t, w.Ink, w.Paper); r < 7 {
			t.Errorf("%q is %.1f:1, #%s on #%s", w.Text, r, w.Ink, w.Paper)
		}
	}
	for i, k := range l.Keys {
		if k.Said == "" {
			t.Error("a key has no word")
		}
		if at := k.At; at.Right-at.Left < 72 || at.Bottom-at.Top < 72 || at.Left < 0 || at.Right > l.Width {
			t.Errorf("%q is at %+v", k.Said, at)
		}
		for _, other := range l.Keys[:i] {
			if k.At.over(other.At) {
				t.Errorf("%q lies on %q", k.Said, other.Said)
			}
		}
		if len(l.Notice) == 2 && k.At.over(l.Notice[1]) {
			t.Errorf("what the page says lies on %q", k.Said)
		}
	}
	for _, n := range l.Notice {
		if n.Top < 0 || n.Bottom > l.Height || n.Left < 0 || n.Right > l.Width {
			t.Errorf("what the page says is at %+v, on a screen of %v by %v", n, l.Width, l.Height)
		}
	}
}

// simplePage serves the owner's page, and returns where its simple layout is.
func simplePage(t *testing.T, b *Rimokon) string {
	t.Helper()
	shown(t, b) // the apps come with the second answer
	b.forgetStatus()
	return serving(t, &Server{Rimokon: b, keyNow: func() string { return "key" }}) + "/simple?t=key"
}

// Chrome on Android gives a page the phone's text size only if the page asks for it, and then as the size of its root, which
// has to have none of its own. (An iPhone's is asked for in simple.html.)
func TestThePagesAskForThePhonesTextSize(t *testing.T) {
	sized := regexp.MustCompile(`(?m)^(?:html|:root)[^{]*\{(?:[^}]*[;\s])?font(?:-size)?:`)
	for name, text := range map[string][]byte{"web.html": withSimple(page), "guest.html": withSimple(guestPage)} {
		head, _, _ := bytes.Cut(text, []byte("</head>"))
		if !bytes.Contains(head, []byte(`<meta name="text-scale" content="scale">`)) || sized.Match(text) {
			t.Errorf("%s doesn't grow with the text of a phone with Android: %q", name, sized.Find(text))
		}
	}
}

// simplePages are the pages that a phone may have in the simple layout, each at its address.
func simplePages(t *testing.T) map[string]string {
	t.Helper()
	pages := map[string]string{}
	owner := func(name, status, apps string) {
		f, b := newFake(t)
		f.status, f.apps = status, apps
		pages[name] = simplePage(t, b)
	}
	tv := func(kind, can string) string {
		return fmt.Sprintf(`{"tv": {"id": "living_room", "backend": %q, "reachable": true, "on": true, "volume": 12, "muted": false%s}}`, kind, can)
	}
	owner("a TV", tv("lg", ""), `{"tv": "living_room", "checked": true, "apps": [{"id": "1", "label": "YouTube", "available": true},
		{"id": "2", "label": "Netflix", "available": true}, {"id": "3", "label": "Prime Video", "available": true}, {"id": "4", "label": "FootballInternationalLiveStream", "available": true}]}`)
	owner("a TV that doesn't answer", `{"tv": {"id": "den", "backend": "lg", "reachable": false, "on": false, "reason": "unreachable"}}`, "")
	owner("a TV for casting only", tv("chromecast", `, "can_keys": false, "can_media": true`), "")
	owner("a speaker", `{"speaker": {"id": "sound_bar", "reachable": true, "volume": 31, "muted": true},
		"contextual": {"mode": "speaker", "route": "speaker", "target": "sound_bar", "controls": [{"action": "play", "enabled": true}, {"action": "pause", "enabled": true},
		{"action": "mute", "enabled": true}, {"action": "volume_up", "enabled": true}, {"action": "volume_down", "enabled": true}]}}`, "")

	s := fixedServer(t)
	s.connect = func(context.Context, device.Config) (device.Session, error) {
		return &slowTV{volume: func(context.Context) (device.Volume, error) { return device.Volume{Level: 12, Known: true}, nil }}, nil
	}
	_, key := pass(t, s, 3*time.Hour, 40)
	_, days := pass(t, s, 72*time.Hour, 40)
	at := serving(t, s)
	pages["a guest"] = at + "/guest/simple?t=" + key
	pages["a guest until another day"] = at + "/guest/simple?t=" + days
	return pages
}

// speak has the page speak a language, and say something in it. (A guest's page has no toast.)
func speak(language string) string {
	return fmt.Sprintf(`(async () => {
  %s
  language === %q || $("s-language").click();
  (typeof toast === "function" ? toast : (text) => say(text, true))("The TV isn't answering", 1e6);
})()`, answered, language)
}

// The large keys on phones of 390 and 320 px, with the usual text, with text twice as large and with an iPhone's largest; in a
// browser that enlarges by making the page narrower; at night, and with "more contrast". The page says something meanwhile, which
// is as clear, and lies on no key at the end of the page.
func TestTheSimpleLayoutInABrowser(t *testing.T) {
	b := startBrowser(t)
	phones := []phone{{width: 390, text: 1}, {width: 320, text: 1}, {width: 390, text: 2}, {width: 320, text: 2}, {width: 390, text: 3}, {width: 320, text: 3},
		{width: 195, text: 1}, {width: 390, text: 1, dark: true}, {width: 390, text: 1, contrast: true}, {width: 390, text: 1, dark: true, contrast: true}}
	for name, address := range simplePages(t) {
		b.as(phones[0])
		b.open(address)
		for _, language := range []string{"en", "ar"} {
			b.run(speak(language), nil)
			for _, p := range phones {
				t.Run(strings.TrimSpace(fmt.Sprintf("%s, %s, %d px, text %v %s", name, language, p.width, p.text, p.colours())), func(t *testing.T) {
					b.t = t
					b.as(p)
					var l look
					b.run(lookAtIt, &l)
					if l.Root != 16*p.text || l.Width != float64(p.width) || l.Lang != language || len(l.Notice) != 2 {
						t.Fatalf("the page is %v px wide, with text of %v px, in %q, and says something at %d places", l.Width, l.Root, l.Lang, len(l.Notice))
					}
					l.readable(t, p.text)
				})
				b.t = t
			}
		}
	}
}

// A browser from before 2023, such as an iPhone's whose last iOS is 15, can't tell how wide the layout is. Its words stay small enough
// for three keys side by side, and nothing is cut off on the narrowest phone.
func TestTheSimpleLayoutInAnOlderBrowser(t *testing.T) {
	// What it makes of the styles: it leaves out the rules that go by the layout's width, and takes those for a browser without them
	const older = `(() => {
  let left = 0, taken = 0;
  for (const sheet of document.styleSheets) {
    for (let i = sheet.cssRules.length; i--;) {
      const rule = sheet.cssRules[i];
      if (rule instanceof CSSContainerRule) { sheet.deleteRule(i); left++; }
      if (!(rule instanceof CSSSupportsRule) || !rule.conditionText.startsWith("not (container-type")) continue;
      const inside = [...rule.cssRules].map((r) => r.cssText);
      sheet.deleteRule(i);
      for (const text of inside.reverse()) { sheet.insertRule(text, i); taken++; }
    }
  }
  return left && taken;
})()`
	b := startBrowser(t)
	for name, address := range simplePages(t) {
		b.as(phone{width: 320, text: 1})
		b.open(address)
		var changed int
		if b.run(older, &changed); changed == 0 {
			t.Fatal("the styles have nothing for an older browser")
		}
		for _, language := range []string{"en", "ar"} {
			b.run(speak(language), nil)
			for _, p := range []phone{{width: 320, text: 1}, {width: 360, text: 1}, {width: 375, text: 1}, {width: 320, text: 3}, {width: 414, text: 3}} {
				t.Run(fmt.Sprintf("%s, %s, %d px, text %v", name, language, p.width, p.text), func(t *testing.T) {
					b.t = t
					b.as(p)
					var l look
					b.run(lookAtIt, &l)
					l.readable(t, 1) // (the words grow less than the phone's text)
				})
				b.t = t
			}
		}
	}
}

// tap is a finger on the key that says it, and off again.
func (b *browser) tap(key string) {
	b.t.Helper()
	var at struct{ X, Y float64 }
	b.run(fmt.Sprintf(`(() => {
  const key = [...document.querySelectorAll("button")].find((b) => b.checkVisibility() && b.textContent.trim() === %q);
  key.scrollIntoView({ block: "center" });
  const r = key.getBoundingClientRect();
  return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
})()`, key), &at)
	b.send("Input.dispatchTouchEvent", object{"type": "touchStart", "touchPoints": []object{{"x": at.X, "y": at.Y}}}) // (a finger that waits holds the key)
	b.call("Input.dispatchTouchEvent", object{"type": "touchEnd", "touchPoints": []object{}}, nil)
}

// A finger on a large key runs its command, once.
func TestAFingerOnALargeKey(t *testing.T) {
	f, rimokon := newFake(t)
	f.status = `{"tv": {"id": "den", "backend": "lg", "reachable": true, "on": true, "volume": 12, "muted": false}}`
	f.apps = listOf("den", "netflix", true)
	rimokon.About = func(string) Kind { return Kind{Apps: true} } // and no pipe, so that each press is a command of its own
	b := startBrowser(t)
	b.as(phone{width: 320, text: 2})
	b.call("Emulation.setTouchEmulationEnabled", object{"enabled": true}, nil)
	b.open(simplePage(t, rimokon))
	b.run(lookAtIt, new(look)) // (once the TV has answered)
	ran := func() (commands []string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, c := range f.ran {
			if !strings.Contains(c, " --json") {
				commands = append(commands, c)
			}
		}
		return commands
	}
	var want []string
	for _, c := range [][2]string{{"Louder", "vol up"}, {"Quieter", "vol down"}, {"Mute", "mute"}, {"Up", "tv key UP"}, {"Left", "tv key LEFT"}, {"OK", "tv key ENTER"},
		{"Back", "tv key BACK"}, {"Home", "tv key HOME"}, {"Play", "tv play"}, {"Pause", "tv pause"}, {"The netflix", "tv app netflix"}, {"Turn off", "tv off"}} {
		want = append(want, "rimokon "+c[1])
		b.tap(c[0])
		for end := time.Now().Add(10 * time.Second); len(ran()) < len(want) && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		if got := ran(); !slices.Equal(got, want) {
			t.Fatalf("after %s: %q ran, want %q", c[0], got, want)
		}
	}
}
