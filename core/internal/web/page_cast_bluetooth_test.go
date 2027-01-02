package web

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A computer's sound over Bluetooth is named by its device. What the caster says goes only with stop, as that sound
// does, has no other button here. One that failed can be tried again (#716).
func TestPage_SoundOverBluetoothIsOnlyEnded(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page's cast card")
	}
	const exercise = `
const sound = { title: "This computer's sound", live: true, index: 0, queue: [{ title: "This computer's sound" }] };
const say = (c, here) => { showCast({ ...sound, ...c }, here); console.log(card().state + "; " + card().time + "; " + card().buttons); };
const speaker = { stop_only: true, bluetooth: { name: "JBL <Go> 3" } }, tv = { stop_only: true, bluetooth: { name: "living_room" }, tv: "living_room" };
say({ state: "playing", ...speaker }, "living_room");
say({ state: "playing", ...tv }, "living_room");
say({ state: "playing", ...tv }, "bedroom");
say({ state: "error", ...speaker, message: "JBL <Go> 3 doesn't answer" }, "living_room");
say({ state: "playing" }, "living_room");
say({ state: "playing", stop_only: true }, "living_room");
`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", inWords(t)+pageCard+pageSection(t, pageText(t), "function el(tag", "let switching")+exercise)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	const want = `Casting on JBL <Go> 3 over Bluetooth; Live; stop
Casting over Bluetooth; Live; stop
Casting on living room over Bluetooth; Live; stop
Couldn't play on JBL <Go> 3 over Bluetooth; ; toggle stop
Casting; Live; toggle stop
Casting; Live; stop
`
	if err != nil || string(out) != want {
		t.Errorf("%v: %s, want\n%s", err, out, want)
	}
}
