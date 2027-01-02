package web

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
)

// The simple layout (#759) is for somebody who doesn't see well: a few large keys, each with its word, in
// English or Arabic. The owner's page and a guest's both have it, from one file, simple.html, which stands
// in them at simpleHere. It uses the $, el and rebuild of the page that it's in.

//go:embed simple.html
var simpleLayout []byte

var simpleHere = []byte("<!-- simple.html -->\n")

// withSimple is the owner's page, as it's sent.
func withSimple(page []byte) []byte { return bytes.Replace(page, simpleHere, simpleLayout, 1) }

// forGuests is the guests' page, as it's sent: without the keys that only the owner has (data-owner), each of
// which has a line of its own.
func forGuests(page []byte) []byte {
	var theirs []byte
	for line := range bytes.Lines(simpleLayout) {
		if !bytes.Contains(line, []byte("data-owner")) {
			theirs = append(theirs, line...)
		}
	}
	return bytes.Replace(page, simpleHere, theirs, 1)
}

// noPage says why the page doesn't open, as when the link has ended. At the simple layout's address that's in large words, and in
// both languages: nobody has chosen one there yet, or the phone has forgotten it.
func (q *request) noPage(code int, why string) {
	if !strings.HasSuffix(q.path, "/simple") {
		q.text(code, why)
		return
	}
	q.send(code, fmt.Appendf(nil, largeWords, why, whyInArabic[why]), "text/html; charset=utf-8", "Content-Security-Policy", csp)
}

const largeWords = `<!DOCTYPE html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Rimokon</title>
<style>
:root{color-scheme:light dark}
@supports (font:-apple-system-body) and (-webkit-touch-callout:none){html{font:-apple-system-body}}
body{margin:24px;font:800 max(24px,1.5rem)/1.3 ui-rounded,system-ui,sans-serif;overflow-wrap:anywhere}
</style>
<p>%s</p>
<p lang="ar" dir="rtl">%s</p>
`

var whyInArabic = map[string]string{
	"Open the link that rimokon web printed (or scan its QR code).":                      "افتح الرابط الذي عرضه rimokon web (أو امسح رمز QR الخاص به).",
	"That link is out of date. Run rimokon web and open the new one.":                    "هذا الرابط قديم. شغّل rimokon web وافتح الرابط الجديد.",
	"This guest link has ended.":                                                         "انتهى رابط الضيف هذا.",
	"This TV's settings can't be read right now. Open the guest link again in a moment.": "تتعذّر قراءة إعدادات هذا التلفاز الآن. افتح رابط الضيف مجددًا بعد قليل.",
}
