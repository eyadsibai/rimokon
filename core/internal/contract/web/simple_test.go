//go:build linux || darwin

package web

import (
	"regexp"
	"testing"
)

// The large, simple layout has a link of its own, with the key as the usual one (#759), and a
// home-screen app made from it starts there again.
func TestTheSimpleLayoutsOwnLink(t *testing.T) {
	w := running(t)
	for _, path := range []string{"/simple", "/simple?t=wrong", "/simple?t="} {
		r := w.req("GET", path, nil, nil)
		equals(t, r.code, 403)
		lacks(t, string(r.body), w.token)
		absentHeader(t, r.head, "Set-Cookie")
	}
	r := w.req("GET", "/simple?t="+w.token, nil, nil)
	equals(t, r.code, 303)
	equals(t, r.head.Get("Location"), "/simple")
	if r.head.Get("Set-Cookie") != "beam_web="+w.token+"; Path=/; Max-Age=31536000; HttpOnly; SameSite=Lax" {
		t.Fatal("unexpected sign-in cookie")
	}
	page, simple := w.req("GET", "/", nil, w.cookie()), w.req("GET", "/simple", nil, w.cookie())
	equals(t, simple.code, 200)
	equals(t, string(simple.body), string(page.body))
	equals(t, simple.head.Get("Content-Security-Policy"), page.head.Get("Content-Security-Policy"))

	equals(t, w.req("GET", "/manifest.webmanifest?simple", nil, nil).object(t)["start_url"], "/simple")
	if w.req("GET", "/manifest.webmanifest?simple", nil, w.cookie()).object(t)["start_url"] != "/simple?t="+w.token {
		t.Fatal("the signed-in manifest did not use the simple layout's link")
	}
}

// rimokon web --simple prints that link, also when rimokon web runs already.
func TestTheSimpleLayoutsLinkIsPrinted(t *testing.T) {
	w := running(t)
	w.restore() // (rimokon itself, and not the stand-in that the page calls)
	p := w.Rimokon("web", "--host", "127.0.0.1", "--port", w.port(), "--simple")
	equals(t, p.Code, 0)
	equals(t, p.Err, "")
	if link := regexp.MustCompile(`http://\S+`).FindString(p.Out); link != "http://"+w.address+"/simple?t="+w.token {
		t.Error("the link isn't the simple layout's")
	}
}

// A guest's link opens it with --simple, at an address of its own: the same page, with a guest's keys only.
func TestAGuestsLinkToTheSimpleLayout(t *testing.T) {
	w, sim := living(t, "")
	made := w.Rimokon("web", "--host", "127.0.0.1", "--port", w.port(), "--guest", "--tv", "living", "--expires", "3h", "--max-vol", "40", "--simple")
	equals(t, made.Code, 0)
	link := regexp.MustCompile(`http://` + regexp.QuoteMeta(w.address) + `(/guest/simple\?t=([\w-]+))\n`).FindStringSubmatch(made.Out)
	if link == nil {
		t.Fatal("no link to the simple layout")
	}
	w.tokens = append(w.tokens, link[2])
	r := w.req("GET", link[1], nil, nil)
	equals(t, r.code, 303)
	equals(t, r.head.Get("Location"), "/guest/simple")
	contains(t, r.head.Get("Set-Cookie"), "Path=/guest;")
	g := headers{"Cookie": "rimokon_guest=" + link[2]}
	page, simple := w.req("GET", "/guest", nil, g), w.req("GET", "/guest/simple", nil, g)
	equals(t, simple.code, 200)
	equals(t, string(simple.body), string(page.body))
	contains(t, string(simple.body), `<main id="simple"`)
	for _, theirs := range []string{"data-owner", `id="s-power"`, `data-key="home"`, `id="s-apps"`, w.token, link[2]} {
		lacks(t, string(simple.body), theirs)
	}
	equals(t, w.req("POST", "/guest/api/key", object{"key": "ok"}, plus(jsonHeader, g)).code, 200)
	equals(t, now(sim).Keys, []string{"ENTER"})

	for what, r := range map[string]response{
		"no key":                         w.req("GET", "/guest/simple", nil, nil),
		"a wrong key":                    w.req("GET", "/guest/simple?t=wrong", nil, nil),
		"an empty one":                   w.req("GET", "/guest/simple?t=", nil, nil),
		"the owner's":                    w.req("GET", "/guest/simple?t="+w.token, nil, nil),
		"a guest's, for the owner's own": w.req("GET", "/simple", nil, g),
		"and as a link there":            w.req("GET", "/simple?t="+link[2], nil, nil),
	} {
		if r.code != 403 {
			t.Errorf("%s: %d", what, r.code)
		}
		absentHeader(t, r.head, "Set-Cookie")
	}
}
