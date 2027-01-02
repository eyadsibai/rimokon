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

// A TV is called living room in the extension too, as on the phone page and in the windows, and bed_room where it's sent.
func TestTheExtensionsNamesOfTheTVs(t *testing.T) {
	f, beam := newFake(t)
	beam.run1 = func(argv []string, limit time.Duration, input string) (bool, string) {
		if slices.Equal(argv[len(argv)-2:], []string{"tvs", "--json"}) {
			return true, `[{"name": "living_room", "kind": "lg", "current": true}, {"name": "bed_room", "kind": "samsung"}]`
		}
		return f.run(argv, limit, input)
	}
	key := strings.Repeat("k", 24)
	pages := extensionPages(t, &Server{Beam: beam, keyNow: func() string { return key }}, key)
	b := startBrowser(t)
	b.open(pages + "popup.html")
	var said string
	if b.run(`says("tv", "bed")`, &said); said != "The current TV (living room)living roombed room" {
		t.Errorf("the popup's TVs are %q", said)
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
