//go:build linux || darwin

package plugin

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// The Linux remote's pipe is a TV's: in a home with only speakers it never starts, and it ends when the last TV goes.
// Its own bindings run here, with doubles for the remote and the service.
func TestTheRemotesPipeIsOnlyForATV(t *testing.T) {
	pipe := suffix(t, appQML(t, "RemotePipe"), "// ---- the child ----")
	binding := func(name string) string {
		return strings.TrimSpace(strings.SplitN(lineWith(t, pipe, name), name, 2)[1])
	}
	source := "Object.defineProperty(globalThis, 'live', {get: () => (" + binding("readonly property bool live: ") + ")});\n" +
		"function pipeRuns() { return " + binding("running:") + "; }\n" + `
var canControlTV = false, visible = true, held = false;
var svc = {get canControlTV() {return canControlTV;}, pickedSpeaker: "arc", get speakerMode() {return this.pickedSpeaker !== "";}, canControlAudio: true};
var remote = {visible: true, held: false, svc, get onTv() {return canControlTV;}};
if (pipeRuns()) throw new Error("it runs for a speaker");
canControlTV = true; svc.pickedSpeaker = "";
if (!pipeRuns()) throw new Error("it doesn't run for a TV");
canControlTV = false;
if (pipeRuns()) throw new Error("it goes on once the last TV is gone");
`
	node, err := exec.LookPath("node")
	contract.Need(t, err == nil, "needs node")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, node, "-e", source)
	cmd.Dir, cmd.Env = home, privateEnv(home, filepath.Dir(node))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
