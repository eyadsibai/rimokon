package web

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A computer's sound over Bluetooth is named by its device, and it's only ended here: the caster refuses to
// pause it. One that failed can be tried again (#716).
func TestPage_SoundOverBluetoothIsOnlyEnded(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's cast card")
	}
	const exercise = `
const sound = { title: "This computer's sound", live: true, index: 0, queue: [{ title: "This computer's sound" }] };
const say = (c, here) => { showCast({ ...sound, ...c }, here); console.log(card().state + "; " + card().time + "; " + card().buttons); };
const speaker = { name: "JBL <Go> 3" }, tv = { name: "living_room" };
say({ state: "playing", bluetooth: speaker }, "living_room");
say({ state: "playing", bluetooth: tv, tv: "living_room" }, "living_room");
say({ state: "playing", bluetooth: tv, tv: "living_room" }, "bedroom");
say({ state: "error", bluetooth: speaker, message: "JBL <Go> 3 doesn't answer" }, "living_room");
say({ state: "playing" }, "living_room");
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", pageCard+pageSection(t, pageText(t), "function el(tag", "let switching")+exercise)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	const want = `Casting on JBL <Go> 3 over Bluetooth; Live; stop
Casting over Bluetooth; Live; stop
Casting on living room over Bluetooth; Live; stop
Couldn't play on JBL <Go> 3 over Bluetooth; ; toggle stop
Casting; Live; prev toggle next stop
`
	if err != nil || string(out) != want {
		t.Errorf("%v: %s, want\n%s", err, out, want)
	}
}
