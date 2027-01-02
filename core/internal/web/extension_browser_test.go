package web

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// extensionPages serves the pages of the browser extension as if the browser had it installed, was paired with s by this
// key, and its button was clicked on a page with a video. What they ask of rimokon web is asked of s.
func extensionPages(t *testing.T, s *Server, key string) string {
	t.Helper()
	files := "../../../extension"
	behind, err := url.Parse(serving(t, s))
	must(t, err)
	all := http.NewServeMux()
	all.Handle("/", httputil.NewSingleHostReverseProxy(behind))
	all.Handle("/extension/", http.StripPrefix("/extension/", http.FileServer(http.Dir(files))))
	for _, name := range []string{"popup.html", "options.html"} {
		page, err := os.ReadFile(filepath.Join(files, name))
		must(t, err)
		all.HandleFunc("/extension/"+name, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, strings.Replace(string(page), "<head>", fmt.Sprintf(`<head><script>
const kept = { base: location.origin, token: %q };
globalThis.chrome = {
  storage: { local: {
    get: async (names) => Object.fromEntries([names].flat().filter((n) => n in kept).map((n) => [n, kept[n]])),
    set: async (more) => { Object.assign(kept, more); },
  } },
  tabs: { query: async () => [{ id: 1, title: "The Last Crossing", url: "https://example.com/crossing" }] },
};
// says waits until what has this id says what's wanted, and returns all of it
async function says(id, wanted) {
  const began = Date.now(), text = () => document.getElementById(id).textContent;
  while (!text().includes(wanted)) {
    if (Date.now() - began > 30000) throw new Error(id + " says " + JSON.stringify(text()));
    await new Promise((r) => setTimeout(r, 20));
  }
  return text();
}
</script>`, key), 1))
		})
	}
	srv := httptest.NewServer(all)
	t.Cleanup(srv.Close)
	return srv.URL + "/extension/"
}

// twoTVs is rimokon web in a home with two of them, and the key to it.
func twoTVs(t *testing.T) (*fake, *Server, string) {
	t.Helper()
	f, rimokon := newFake(t)
	rimokon.run1 = func(argv []string, limit time.Duration, input string) (bool, string) {
		if slices.Equal(argv[len(argv)-2:], []string{"tvs", "--json"}) {
			return true, `[{"name": "living_room", "kind": "lg", "current": true}, {"name": "bed_room", "kind": "samsung"}]`
		}
		return f.run(argv, limit, input)
	}
	key := strings.Repeat("k", 24)
	return f, &Server{Rimokon: rimokon, keyNow: func() string { return key }}, key
}

// A TV is called living room in the extension too, as on the phone page and in the windows, and bed_room where it's sent.
func TestTheExtensionsNamesOfTheTVs(t *testing.T) {
	f, s, key := twoTVs(t)
	pages := extensionPages(t, s, key)
	b := startBrowser(t)
	b.open(pages + "popup.html")
	var said string
	if b.run(`says("tv", "bed")`, &said); said != "The current TV (living room)living roombed room" {
		t.Errorf("the popup's TVs are %q", said)
	}
	b.run(`(() => {
  const title = document.getElementById("title"), to = () => title.textContent + " " + getComputedStyle(title).direction, was = to();
  title.textContent = "العبور الأخير";
  return was + ", " + to();
})()`, &said)
	if said != "The Last Crossing ltr, العبور الأخير rtl" {
		t.Errorf("the page's title stands as %q", said)
	}
	b.run(`(() => {
  const tv = document.getElementById("tv");
  tv.selectedIndex = 2;
  document.getElementById("now").click();
  return says("msg", "TV");
})()`, &said)
	f.mu.Lock()
	if ran := strings.Join(f.ran, "\n"); said != "On its way to the TV." || !strings.Contains(ran, "-t bed_room cast play") {
		t.Errorf("sent to the bedroom: %q, and it ran %q", said, ran)
	}
	f.mu.Unlock()
	// The bookmarklet's page, for a browser without the extension
	b.open(strings.TrimSuffix(pages, "extension/") + "?t=" + key)
	b.open(strings.TrimSuffix(pages, "extension/") + "send#u=https%3A%2F%2Fexample.com%2Fcrossing")
	b.run(`new Promise((there) => setInterval(() => { const tv = document.getElementById("tv"); if (tv.options.length) there(tv.textContent); }, 20))`, &said)
	if said != "living room (current)bed room" {
		t.Errorf("the bookmarklet's page has %q", said)
	}
	b.open(pages + "options.html")
	b.run(fmt.Sprintf(`(() => {
  document.getElementById("link").value = location.origin + "/?t=%s";
  document.getElementById("pair").click();
  return says("pairMsg", "TVs:");
})()`, key), &said)
	if !strings.HasSuffix(said, " TVs: living room, bed room.") {
		t.Errorf("the options say %q", said)
	}
}

// The pages that send something to the TV have the remote's look, by day and at night: each word stands out from what's behind
// it, each key is large enough, nothing is wider than the page, and the fonts are there.
func TestThePagesThatSendCanBeRead(t *testing.T) {
	_, s, key := twoTVs(t)
	pages := extensionPages(t, s, key)
	_, s, _ = twoTVs(t)
	refused := extensionPages(t, s, strings.Repeat("old", 8))
	_, s, _ = twoTVs(t)
	unpaired := extensionPages(t, s, "")
	root := strings.TrimSuffix(pages, "extension/")
	b := startBrowser(t)
	b.open(root + "?t=" + key) // the bookmarklet's page goes by the cookie
	for _, page := range []struct {
		name, address, ready string
		width, keys          int
	}{
		{"the popup", pages + "popup.html", `says("tv", "living")`, 340, 3},
		{"the popup when the key is out of date", refused + "popup.html", `says("msg", "pair again")`, 340, 2},
		{"the popup before it's paired", unpaired + "popup.html", `says("unpaired", "Pair")`, 340, 1},
		{"the options", pages + "options.html", `says("pairMsg", "Paired")`, 720, 6},
		{"the options on a phone", pages + "options.html", `says("pairMsg", "Paired")`, 360, 6},
		{"the bookmarklet's page", root + "send#s=62&u=" + url.QueryEscape("https://www.youtube.com/watch?v="+strings.Repeat("crossing", 20)),
			`new Promise((there) => setInterval(() => document.getElementById("now").disabled || there(0), 20))`, 460, 3},
	} {
		for _, dark := range []bool{false, true} {
			as := phone{width: page.width, text: 1, dark: dark}
			t.Run(strings.TrimSpace(page.name+" "+as.colours()), func(t *testing.T) {
				b.t = t
				b.as(as)
				b.open("about:blank") // (to the same address again would only move on the page)
				b.open(page.address)
				b.run(page.ready, nil)
				var said struct {
					Width, Scroll, Fonts float64
					Words                []struct{ Said, Ink, Paper string }
					Keys                 []struct {
						Said   string
						Height float64
					}
				}
				b.run(`(async () => {
  await document.fonts.ready;
  const colour = (e, what) => getComputedStyle(e)[what].match(/[\d.]+/g).map(Number);
  const hex = (c) => c.slice(0, 3).map((v) => v.toString(16).padStart(2, "0")).join("");
  const paper = (e) => { for (; e; e = e.parentElement) { const c = colour(e, "backgroundColor"); if (c[3] !== 0) return hex(c); } };
  const seen = (what) => [...document.querySelectorAll(what)].filter((e) => e.checkVisibility() && !e.closest("script, style"));
  const own = (e) => (e.type === "checkbox" ? "" : e.value) ?? [...e.childNodes].filter((n) => n.nodeType === Node.TEXT_NODE).map((n) => n.data).join("").trim();
  return {
    width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth,
    fonts: [...document.fonts].filter((font) => font.status === "loaded").length,
    words: seen("body *").filter((e) => own(e) && !e.matches(":disabled, option")).map((e) => ({ said: own(e), ink: hex(colour(e, "color")), paper: paper(e) })),
    keys: seen("button, select, textarea, .key, input:not([type=checkbox])").map((e) => ({ said: e.id, height: e.getBoundingClientRect().height })),
  };
})()`, &said)
				if said.Width != float64(page.width) || said.Scroll > said.Width || said.Fonts != 2 || len(said.Words) < 3 || len(said.Keys) != page.keys {
					t.Errorf("%v px wide, what's on it %v; %v fonts, %d words, %d keys", said.Width, said.Scroll, said.Fonts, len(said.Words), len(said.Keys))
				}
				for _, w := range said.Words {
					if r := contrast(t, w.Ink, w.Paper); r < 4.5 {
						t.Errorf("%q is %.1f:1, #%s on #%s", w.Said, r, w.Ink, w.Paper)
					}
				}
				for _, k := range said.Keys {
					if k.Height < 44 {
						t.Errorf("%s is %v px high", k.Said, k.Height)
					}
				}
			})
			b.t = t
		}
	}
}
