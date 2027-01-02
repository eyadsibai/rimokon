package web

import (
	"os/exec"
	"testing"
)

// What a saved show's button says can be two or three sentences. They stay as long as an error does.
func TestPage_AShowsAnswerCanBeRead(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's button")
	}
	const around = `
const buttons = [], toasts = [], tv = { id: "den" }, shows = [{ name: "family", service: "Netflix", app_only: true }];
const el = (tag, props) => ({ ...props, addEventListener(what, f) { this[what] = f; } });
const rebuild = (id, list, key, make) => buttons.push(...list.map(make));
const startVideo = async () => ({ ok: true, data: "Opening Netflix." }), toast = (...args) => toasts.push(args);
`
	code := around + pageSection(t, pageText(t), `rebuild("shows"`, `rebuild("apps"`) +
		`buttons[0].click().then(() => console.log(JSON.stringify(toasts)));`
	out, err := exec.Command(node, "-e", code).CombinedOutput()
	if want := `[["Opening Netflix.",10000]]` + "\n"; err != nil || string(out) != want {
		t.Errorf("%v: %s, want %s", err, out, want)
	}
}
