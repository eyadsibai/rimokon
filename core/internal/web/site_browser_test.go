package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
)

// The website (site/) on phones, tablets and computers, with all of it open: nothing makes the page wider than the screen, an option
// such as --simple is on one line, a heading has air above it, what a finger taps is 44 px high, and each line of the movie night has
// what it does beside it or right under it. (The test is here because this package has the browser.)
func TestTheWebsiteInABrowser(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	site := http.NewServeMux() // as .github/workflows/pages.yml puts it together
	site.Handle("/assets/", http.FileServer(http.Dir(root)))
	site.Handle("/", http.FileServer(http.Dir(filepath.Join(root, "site"))))
	server := httptest.NewServer(site)
	t.Cleanup(server.Close)
	kinds, err := filepath.Glob(filepath.Join(root, "site", "tv", "*.html"))
	if err != nil || len(kinds) < 8 {
		t.Fatalf("site/tv has %q: %v", kinds, err)
	}
	pages := map[string][]int{"/index.html": {320, 360, 390, 430, 600, 820, 1024, 1200, 1440}}
	for _, kind := range kinds {
		pages["/tv/"+filepath.Base(kind)] = []int{320, 390, 820, 1200}
	}
	b := startBrowser(t)
	for page, widths := range pages {
		for _, width := range widths {
			b.as(phone{width: width, text: 1})
			b.open(server.URL + page)
			var wrong []string
			b.run(`(async () => {
  await document.fonts.ready;
  for (const part of document.querySelectorAll("details")) part.open = true;
  for (const part of document.querySelectorAll("article[hidden], figure[hidden]")) part.hidden = false;
  const wrong = [], page = document.documentElement, seen = (e) => e.checkVisibility();
  if (page.scrollWidth > page.clientWidth) wrong.push("what's on it is " + page.scrollWidth + " px wide");
  const at = (text, from, to) => { const range = document.createRange(); range.setStart(text, from); range.setEnd(text, to); return [...range.getClientRects()].filter((r) => r.width > 0.1); };
  const texts = (e) => { const all = [], walk = document.createTreeWalker(e, NodeFilter.SHOW_TEXT); while (walk.nextNode()) all.push(walk.currentNode); return all; };
  for (const code of document.querySelectorAll("code, pre")) {
    if (!seen(code)) continue;
    for (const text of texts(code)) for (const m of text.data.matchAll(/(^|\s)(--?[a-z][\w-]*)/g)) {
      const tops = at(text, m.index + m[1].length, m.index + m[0].length).map((r) => r.top);
      if (Math.max(...tops) - Math.min(...tops) > 4) wrong.push(m[2] + " is broken over two lines, in: " + code.textContent.trim().slice(0, 60));
    }
  }
  for (const title of document.querySelectorAll("h2, h3")) {
    const before = title.previousElementSibling;
    if (!before || !seen(before) || !seen(title)) continue;
    const gap = title.getBoundingClientRect().top - before.getBoundingClientRect().bottom;
    if (gap > -2 && gap < 16) wrong.push("\"" + title.textContent.trim() + "\" stands " + Math.round(gap) + " px under what's before it");
  }
  if (page.clientWidth < 500) for (const key of document.querySelectorAll("a, button, summary, label")) {   // (a link in a sentence is as high as its line)
    if (!seen(key) || key.closest("p, li, td, dd, .skip") || key.getBoundingClientRect().width < 2) continue;
    const high = key.getBoundingClientRect().height;
    if (high < 44) wrong.push("\"" + (key.textContent.trim() || key.getAttribute("aria-label")) + "\" is " + Math.round(high * 10) / 10 + " px high, under a finger");
  }
  const scene = document.querySelector(".scene");
  if (scene) {
    const text = texts(scene.querySelector("pre"))[0], lines = [];
    for (const m of text.data.matchAll(/.+/g)) lines.push(at(text, m.index, m.index + m[0].length)[0]);
    scene.querySelectorAll("li").forEach((li, i) => {
      if (!seen(li)) return wrong.push("nobody sees what line " + (i + 1) + " of the movie night does");
      const said = at(texts(li)[0], 0, texts(li)[0].length)[0], line = lines[i], air = line.height * 0.2;   // (the letters are lower than their line)
      const middle = (said.top + said.bottom) / 2;
      if (middle < line.top || i + 1 < lines.length && middle > lines[i + 1].top + air) wrong.push("\"" + li.textContent + "\" isn't by line " + (i + 1) + " of the movie night");
      if (said.left < line.right && said.top < line.bottom - air) wrong.push("\"" + li.textContent + "\" lies on its line");
    });
  }
  return [...new Set(wrong)];
})()`, &wrong)
			slices.Sort(wrong)
			for _, w := range wrong {
				t.Errorf("%s, %d px wide: %s", page, width, w)
			}
		}
	}
}
