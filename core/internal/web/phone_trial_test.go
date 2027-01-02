//go:build trial

package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// A trial for #759, which belongs on a branch of its own: the large keys in a phone's own browser. RIMOKON_PHONE says where that
// is: "ios" is Safari in the iOS Simulator that's running, "android" is Chrome in the Android emulator that adb sees, and "chrome"
// is Chrome on this computer, to try the trial itself. PICTURES is the folder that gets the pictures.
//
// Nothing drives the phone's browser from outside. It gets the pages that rimokon web serves, with one script more: that one asks
// this test again and again what to do, and sends what came of it.

const hand = `(async () => {
  const ask = async (path, body) => { const r = await fetch(path, { method: "POST", body: JSON.stringify(body) }); return r.status === 200 ? r.json() : null; };
  const me = await ask("/trial/here", {});
  for (;;) {
    let todo = null;
    try { todo = await ask("/trial/next", { me }); } catch { await new Promise((again) => setTimeout(again, 300)); }
    if (todo === "gone") return;  // the page was opened again
    if (!todo) continue;
    let said;
    try { said = { value: await (0, eval)(todo.js) ?? null }; } catch (e) { said = { error: String(e?.stack || e) }; }
    await ask("/trial/said", { me, ...said });
  }
})();`

// tab is one of the pages, as the phone's browser has it now.
type tab struct {
	t       *testing.T
	address string // of the page with the hand in it
	mu      sync.Mutex
	loads   int // how often it was opened: the last one counts
	todo    chan string
	said    chan handSaid
}

type handSaid struct {
	Me    int
	Value json.RawMessage
	Error string
}

// withHand serves the page at address once more, with the hand in it.
func withHand(t *testing.T, address string) *tab {
	t.Helper()
	real, err := url.Parse(address)
	must(t, err)
	b := &tab{t: t, todo: make(chan string), said: make(chan handSaid, 1)}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: real.Host})
			r.Out.Host = r.In.Host // what the page sends is from its own address
			r.Out.Header.Del("Accept-Encoding")
		},
		ModifyResponse: func(r *http.Response) error {
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
				return nil
			}
			page, err := io.ReadAll(r.Body)
			if err != nil {
				return err
			}
			page = bytes.Replace(page, []byte("</body>"), []byte(`<script src="/trial/hand.js"></script></body>`), 1)
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(page)), int64(len(page))
			r.Header.Set("Content-Length", strconv.Itoa(len(page)))
			r.Header.Del("Content-Security-Policy")
			return nil
		},
	}
	answer := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	mux := http.NewServeMux()
	mux.Handle("/", proxy)
	mux.HandleFunc("/trial/hand.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, hand)
	})
	mux.HandleFunc("/trial/here", func(w http.ResponseWriter, _ *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.loads++
		answer(w, b.loads)
	})
	mux.HandleFunc("/trial/next", func(w http.ResponseWriter, r *http.Request) {
		var from handSaid
		json.NewDecoder(r.Body).Decode(&from)
		for range 20 {
			if from.Me != b.opened() {
				answer(w, "gone")
				return
			}
			select {
			case js := <-b.todo:
				answer(w, object{"js": js})
				return
			case <-time.After(time.Second):
			case <-r.Context().Done():
				return
			}
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/trial/said", func(w http.ResponseWriter, r *http.Request) {
		var from handSaid
		json.NewDecoder(r.Body).Decode(&from)
		if from.Me == b.opened() {
			b.said <- from
		}
		w.WriteHeader(204)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	b.address = s.URL + real.RequestURI()
	return b
}

func (b *tab) opened() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.loads
}

// after does what opens the page, and waits until it's there.
func (b *tab) after(opens func()) {
	b.t.Helper()
	was := b.opened()
	opens()
	for end := time.Now().Add(2 * time.Minute); b.opened() == was; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			b.t.Fatal("the phone's browser didn't open the page in two minutes")
		}
	}
}

// run runs JavaScript in the page, and puts what it promises in to.
func (b *tab) run(js string, to any) {
	b.t.Helper()
	late := time.After(time.Minute)
	select {
	case b.todo <- js:
	case <-late:
		b.t.Fatalf("the page doesn't ask any more what to do\nfor %.200s", js)
	}
	select {
	case said := <-b.said:
		if said.Error != "" {
			b.t.Fatalf("%s\nin %.300s", said.Error, js)
		}
		if to != nil {
			must(b.t, json.Unmarshal(said.Value, to))
		}
	case <-late:
		b.t.Fatalf("the page doesn't answer\nto %.200s", js)
	}
}

// system is how a phone is told something: to open a page, what it asks pages for, and to give a picture of its screen.
type system struct {
	open    func(address string)
	set     func(largest, dark, contrast bool)
	picture func() []byte
}

func tellPhone(t *testing.T, args ...string) []byte {
	t.Helper()
	var out, errs bytes.Buffer
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	t.Log(strings.Join(args, " "))
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s: %v\n%s%s", strings.Join(args, " "), err, out.String(), errs.String())
	}
	return out.Bytes()
}

func pick(yes bool, a, b string) string {
	if yes {
		return a
	}
	return b
}

func thePhone(t *testing.T) system {
	switch os.Getenv("RIMOKON_PHONE") {
	case "ios":
		simctl := func(args ...string) []byte { return tellPhone(t, append([]string{"xcrun", "simctl"}, args...)...) }
		return system{
			open: func(address string) {
				// A Mac that has just started its first Safari may say that it took too long
				for range 3 {
					if exec.Command("xcrun", "simctl", "openurl", "booted", address).Run() == nil {
						return
					}
					time.Sleep(20 * time.Second)
				}
				simctl("openurl", "booted", address)
			},
			set: func(largest, dark, contrast bool) {
				simctl("ui", "booted", "content_size", pick(largest, "accessibility-extra-extra-extra-large", "large"))
				simctl("ui", "booted", "appearance", pick(dark, "dark", "light"))
				simctl("ui", "booted", "increase_contrast", pick(contrast, "enabled", "disabled"))
			},
			picture: func() []byte {
				file := filepath.Join(t.TempDir(), "screen.png")
				simctl("io", "booted", "screenshot", file)
				png, err := os.ReadFile(file)
				must(t, err)
				return png
			},
		}
	case "android":
		adb := func(args ...string) []byte { return tellPhone(t, append([]string{"adb"}, args...)...) }
		return system{
			open: func(address string) {
				at, err := url.Parse(address)
				must(t, err)
				adb("reverse", "tcp:"+at.Port(), "tcp:"+at.Port()) // 127.0.0.1 there is this computer
				adb("shell", "am", "start", "-W", "-a", "android.intent.action.VIEW", "-d", "'"+address+"'", "com.android.chrome")
			},
			set: func(largest, dark, contrast bool) {
				adb("shell", "settings", "put", "system", "font_scale", pick(largest, "2.0", "1.0"))
				adb("shell", "cmd", "uimode", "night", pick(dark, "yes", "no"))
				adb("shell", "settings", "put", "secure", "high_text_contrast_enabled", pick(contrast, "1", "0"))
				adb("shell", "settings", "put", "secure", "contrast_level", pick(contrast, "1.0", "0.0"))
			},
			picture: func() []byte { return adb("exec-out", "screencap", "-p") },
		}
	case "chrome":
		b := startBrowser(t)
		return system{
			open: b.open,
			set: func(largest, dark, contrast bool) {
				b.as(phone{width: 390, text: map[bool]float64{false: 1, true: 3}[largest], dark: dark, contrast: contrast})
			},
			picture: func() []byte {
				var shot struct{ Data []byte } // (base64)
				b.call("Page.captureScreenshot", object{"format": "png"}, &shot)
				return shot.Data
			},
		}
	}
	t.Skip("RIMOKON_PHONE says which phone: ios, android or chrome")
	return system{}
}

// noticed is what the page says, and the keys, where the phone has them now.
type noticed struct {
	Says                                 string
	Notice                               box
	Height, Visual, Offset, Scroll, Page float64
	Keys                                 []box
}

const noticeNow = `(() => {
  const box = (e) => { const r = e.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom }; };
  const says = document.querySelector("#toast:not([hidden]), #says.no");
  return { says: says?.textContent.trim() || "", notice: says ? box(says) : {}, height: innerHeight, visual: visualViewport.height, offset: visualViewport.offsetTop,
    scroll: scrollY, page: document.documentElement.scrollHeight, keys: [...document.querySelectorAll("button")].filter((b) => b.checkVisibility()).map(box) };
})()`

func TestTheSimpleLayoutOnAPhone(t *testing.T) {
	its := thePhone(t)
	folder := os.Getenv("PICTURES")
	must(t, os.MkdirAll(folder, 0o755))
	its.set(false, false, false)
	usual := map[string]float64{} // how much of the page's width a word's size is, with the usual text
	for name, address := range simplePages(t) {
		b := withHand(t, address)
		b.after(func() { its.open(b.address) })
		for _, c := range []struct{ largest, dark, contrast bool }{{}, {dark: true}, {largest: true, contrast: true}, {largest: true, dark: true, contrast: true}} {
			its.set(c.largest, c.dark, c.contrast)
			b.after(func() { b.run(`setTimeout(() => location.reload(), 100), 1`, nil) })
			for _, language := range []string{"en", "ar"} {
				what := strings.Join([]string{name, language, pick(c.dark, "night", "day"), pick(c.largest, "largest text", "usual text"), pick(c.contrast, "more contrast", "usual contrast")}, ", ")
				t.Run(what, func(t *testing.T) {
					b.t = t
					b.run(speak(language), nil)
					var l look
					b.run(lookAtIt, &l)
					var asks struct {
						Dark, Contrast bool
						Word           float64
					}
					b.run(`({ dark: matchMedia("(prefers-color-scheme:dark)").matches, contrast: matchMedia("(prefers-contrast:more)").matches,
						word: parseFloat(getComputedStyle($("s-full")).fontSize) })`, &asks)
					t.Logf("the page is %v by %v px, its text %v px, a word %v px", l.Width, l.Height, l.Root, asks.Word)
					if asks.Dark != c.dark || asks.Contrast != c.contrast {
						t.Errorf("night: %v, want %v; more contrast: %v, want %v", asks.Dark, c.dark, asks.Contrast, c.contrast)
					}
					file := strings.NewReplacer(", ", "-", " ", "-").Replace(what)
					// The notice again, once the phone has put it in its place: a second after each scroll, and in a picture
					if len(l.Notice) == 2 {
						for i, to := range []string{"0", "document.documentElement.scrollHeight"} {
							b.run("scrollTo(0, "+to+"), 1", nil)
							time.Sleep(time.Second)
							must(t, os.WriteFile(filepath.Join(folder, fmt.Sprintf("%s-says-%d.png", file, i+1)), its.picture(), 0o644))
							var now noticed
							b.run(noticeNow, &now)
							t.Logf("a second later what the page says (%q) is at %+v, on a screen of %v (visual: %v at %v), scrolled to %v of %v", now.Says, now.Notice, now.Height, now.Visual, now.Offset, now.Scroll, now.Page)
							if now.Says == "" {
								t.Error("it says nothing any more")
								continue
							}
							l.Notice[i], l.Height = now.Notice, now.Height
							for k := range l.Keys {
								l.Keys[k].At = now.Keys[k]
							}
							if n := now.Notice; n.Top < 0 || n.Bottom > now.Height {
								t.Errorf("what the page says is at %+v, on a screen of %v", n, now.Height)
							}
						}
						l.Notice = []box{l.Notice[1], l.Notice[1]}
					}
					l.readable(t, 1)
					if !c.largest {
						usual[name] = asks.Word / l.Width
					} else if grown := asks.Word / l.Width / usual[name]; grown < 1.5 {
						t.Errorf("with the largest text the words are only %.2f times as large", grown)
					}
					// The screen, one after another down the page, without the notice and then with it
					b.run(`(typeof toast === "function" ? $("toast").hidden = true : say("")), scrollTo(0, 0), 1`, nil)
					for n := 1; n <= 6; n++ {
						time.Sleep(700 * time.Millisecond) // (a phone draws it a little later)
						must(t, os.WriteFile(filepath.Join(folder, fmt.Sprintf("%s-%d.png", file, n)), its.picture(), 0o644))
						var more bool
						b.run(`(() => { const was = scrollY; scrollBy(0, innerHeight * 0.85); return scrollY > was + 2; })()`, &more)
						if !more {
							break
						}
					}
				})
				b.t = t
			}
		}
		its.set(false, false, false)
	}
}
