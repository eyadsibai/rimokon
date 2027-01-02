package web

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// script is a page's JavaScript: that of its simple layout comes first, as in a browser.
func script(page []byte) string {
	var all strings.Builder
	for _, m := range regexp.MustCompile(`(?s)<script>\n"use strict";(.*?)</script>`).FindAllSubmatch(page, -1) {
		all.Write(m[1])
	}
	return all.String()
}

// inWords is the page's function of that name, for a test that has only a part of the page in it. It goes by navigator.language.
func inWords(t *testing.T) string {
	t.Helper()
	return `globalThis.navigator ??= { language: "en" };
const location = { pathname: "/" }, localStorage = { getItem: () => null }; // (Node has one of its own, and prints a warning when it is used)
` + pageSection(t, string(simpleLayout), "const said = {", "function setLayout()")
}

// runPage runs JavaScript in node, with the owner's whole page. open(path, language, status) is the page on a phone in that
// language, once it has its first answer. What it shows is in made, by id, and a list's buttons are its children. page is its own
// element. Time passes by pass alone.
func runPage(t *testing.T, exercise string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	const phone = `
const assert = require("assert").strict;
const settle = async () => { for (let i = 0; i < 80; i++) await null; };
const open = async (path, speaks, status) => {
  const made = {}, hears = {}, asked = [];
  let now = 0, last = 0, timers = [], reply = { ok: true };
  const thing = (hidden) => ({ hidden, disabled: false, textContent: "", value: "", dataset: {}, style: {}, children: [], hears: {}, isConnected: true,
    lastElementChild: { textContent: "" }, classList: { toggle() {} }, querySelector: () => thing(), querySelectorAll: () => [],
    addEventListener(what, f) { this.hears[what] = f; }, setAttribute(name, value) { this[name] = value; }, removeAttribute(name) { delete this[name]; },
    toggleAttribute(name, is) { this[name] = is; return is; }, append() {}, replaceChildren(...all) { this.children = all; }, focus() {},
    click() { this.hears.click?.(); for (const f of hears.click) f({ target: { closest: () => this } }); } });
  const document = { hidden: false, body: { dataset: {} }, documentElement: {}, getElementById: (id) => made[id] ||= id in ids ? thing(ids[id]) : null,
    createElement: thing, createElementNS: thing, querySelector: () => null, querySelectorAll: () => [], addEventListener: (what, f) => (hears[what] ||= []).push(f) };
  const window = { addEventListener() {} }, location = { pathname: path }, history = { replaceState: (a, b, to) => { location.pathname = to; } };
  const store = {}, localStorage = { getItem: (name) => store[name] ?? null, setItem: (name, value) => { store[name] = value; } };
  Object.defineProperty(globalThis, "navigator", { value: { language: speaks }, configurable: true });
  const scrollTo = () => {}, setInterval = () => {}, clearTimeout = (id) => { timers = timers.filter((t) => t.id !== id); };
  const setTimeout = (f, ms) => { timers.push({ f, at: now + ms, id: ++last }); return last; };
  const fetch = async (url, { body }) => {
    const action = url.replace("/api/", "");
    asked.push([action, JSON.parse(body)]);
    if (!status) throw new Error("the computer is gone");
    return { status: 200, headers: { get: () => null }, json: async () => action === "status" ? { ok: true, data: status } : reply };
  };
  // THE PAGE
  await settle();
  return { made, asked, page: document.documentElement,
    answer: async (s) => { status = s; await poll(); await settle(); },                                    // to the next question about the TV
    replies: (r) => { reply = r; },                                                                        // to what's pressed from now on
    tap: async (button) => { (made[button] || button).click(); await settle(); },                             // by its id, or itself
    pass: async (ms) => { for (now += ms; ; await settle()) { const due = timers.find((t) => t.at <= now); if (!due) return; clearTimeout(due.id); due.f(); } } };
};
`
	hidden := map[string]bool{}
	for _, m := range regexp.MustCompile(`<[a-z]+([^>]*) id="([^"]+)"([^>]*)>`).FindAllSubmatch(withSimple(page), -1) {
		hidden[string(m[2])] = slices.Contains(strings.Fields(string(m[1])+" "+string(m[3])), "hidden")
	}
	ids, err := json.Marshal(hidden)
	must(t, err)
	code := "const ids = " + string(ids) + ";" + strings.Replace(phone, "// THE PAGE", script(withSimple(page)), 1) +
		"(async () => {" + exercise + "})().catch((e) => { console.error(e); process.exitCode = 1; });"
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "-e", code)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir, "TMPDIR=" + cmd.Dir, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin", "TZ=UTC"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
}
