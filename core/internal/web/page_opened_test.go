package web

import "testing"

// An app or a scene that did its work, but not all of it, says so, on the usual page and on the large buttons: an app's startup
// volume couldn't be set (#789). Otherwise the page stays quiet.
func TestPage_SaysWhatAnOpenedAppWarnedOf(t *testing.T) {
	runPage(t, `
const line = "opened Netflix, but its startup volume couldn't be set";
const p = await open("/", "en", { tv: { id: "den", backend: "lg", reachable: true, on: true }, scenes: [{ name: "movie" }], apps: [{ id: "12", label: "Netflix" }] });
for (const [layout, list, asks] of [["s-full", "scenes", ["scene", { name: "movie" }]], ["s-full", "apps", ["app", { app: "12" }]], ["to-simple", "s-apps", ["app", { app: "12" }]]]) {
  const says = () => p.made.toast.hidden ? "" : p.made.toast.textContent, button = p.made[list].children[0];
  await p.tap(layout);
  p.asked.length = 0;
  p.replies({ ok: true, data: line });
  const tapped = p.tap(button);
  assert(list === "scenes" || button.disabled, list + ": a second tap would open it again");
  await tapped;
  assert(!button.disabled, list);
  assert.deepEqual([p.asked[0], says()], [asks, line], list);
  await p.pass(9000);
  assert.equal(says(), line, list + ": it can't be read in that time");
  await p.pass(2000);
  assert.equal(says(), "", list);
  p.replies({ ok: true });
  await p.tap(button);
  assert.equal(says(), "", list);
}
`)
}
