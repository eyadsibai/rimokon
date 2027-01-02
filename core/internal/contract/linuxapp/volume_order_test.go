//go:build linux

package linuxapp

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Of several levels set while one is on its way, only the last goes. A mute pressed after it doesn't take its place.
func TestOnlyTheLastLevelGoes(t *testing.T) {
	t.Parallel()
	s := newSmoke(t)
	s.withProbes()
	s.write("hold-actions", "", 0600)
	s.start("remote")
	s.waitFor("connection", func(state appState) bool { return state.Connected })
	s.call("testVolume", "34")
	s.until("the first level on its way", func() bool { return s.exists("action-started") })
	for _, level := range []string{"50", "60", "35"} {
		s.call("testVolume", level)
		s.waitFor("level "+level, func(state appState) bool { return state.VolumeWaiting == "vol "+level })
	}
	s.call("testFailure", "mute")
	s.waitFor("the mute", func(state appState) bool { return state.Muted })
	s.write("release-action", "", 0600)
	s.waitFor("the volume to be done", func(state appState) bool { return !state.PendingActions && state.VolumeWaiting == "" })
	if sent := regexp.MustCompile(`(?m) (vol .*|mute)$`).FindAllString(s.calls(), -1); !slices.Equal(sent, []string{" vol 34", " vol 35", " mute"}) {
		t.Errorf("sent %q", sent)
	}
	s.quit()
}

// What's asked for while a volume command is on its way goes after it, in the order it was asked for: a level and a mute
// that wait don't take each other's place, and a step doesn't let a later mute pass.
func TestVolumeKeepsItsOrder(t *testing.T) {
	for app, c := range map[string]struct{ src, exit string }{
		"the bar":       {barService(t), barVolumeEnds},
		"the Linux app": {readSource(t, "apps", "linux", "Service.qml"), appVolumeEnds},
	} {
		t.Run(app, func(t *testing.T) { volumeKeepsItsOrder(t, c.src, c.exit) })
	}
}

func volumeKeepsItsOrder(t *testing.T, src, exit string) {
	var functions strings.Builder
	for _, name := range []string{"pressedAt", "dropped", "reason", "nudgeVolume", "nextStep", "toggleMute", "rollbackVolume", "sameVolume", "pressVolume", "runVolume"} {
		functions.WriteString("root." + name + " = " + strings.TrimSpace(qmlBlock(t, src, "  function "+name+"(", "  ")) + "\n")
	}
	finish := strings.TrimPrefix(qmlBlock(t, src[strings.Index(src, "id: volumeProcess"):], exit, "    "), "onExited: ")
	runNode(t, `
let now = 1000, sent = [], said = [], finish;
String.prototype.arg = function(x) { return this + " " + x };
const Date = { now() { return now } }, timer = { running: false, restart() {}, stop() {} };
const volumeDebounce = timer, errorHold = timer, delayedRefresh = timer, volumeErr = { text: "" }, strings = { t(id) { return id } }, command = [];
const volumeProcess = { on: false, get running() { return this.on }, set running(on) { this.on = on; if (on) sent.push(this.forTarget + " " + this.args.join(" ")) } };
const root = { canControlAudio: true, volumeLevel: false, volumeKnown: false, tv: { can_level: false }, target: "den", standaloneSpeaker: "", volumeAccepted: false,
  _muted: -1, _volume: -1, _reportedVolume: null, _waiting: [], _steps: [], _turn: 0, lastError: "", hasSonos: false, speakerBrand: "Sonos", outputName: "Sonos", get muted() { return this._muted === 1 },
  targetedFor(name, args) { return args }, lastLine(text) { return text }, logFailure() {}, holdError(why) { this.lastError = why },
  flash() {}, notify() {}, deviceIcon: "", deviceLabel: "", volumeText: "" };
with (root) {
`+functions.String()+"finish = "+finish+`
}
const end = (ms, code) => { now += ms; volumeProcess.running = false; finish(code || 0, false); said.push(root.lastError); root.lastError = "" };
const want = (what, went, says) => {
  for (let i = 0; i < 9 && volumeProcess.running; i++) end(300);
  said = said.filter((why) => why);
  if (sent.join() !== went || said.join() !== (says || "")) throw Error(what + ": sent " + sent + ", said " + said);
  if (root._waiting.length + root._steps.length) throw Error(what + ": some still wait");
  sent = []; said = []; root._muted = root._volume = -1;
};
const level = (n, tv) => root.runVolume(["vol", String(n)], tv || "den", "");
const press = (...keys) => keys.forEach((key) => { now += apart; if (key === "M") root.toggleMute(); else root.nudgeVolume(key === "+" ? 5 : -5) });
let apart = 50;

press("+", "+", "M"); want("steps, then a mute", "den vol up,den vol up,den tv key MUTE");
press("+", "M", "-"); want("a mute between steps", "den vol up,den tv key MUTE,den vol down");
press("+", "M", "+", "M"); want("two mutes of a TV that doesn't say it's muted", "den vol up,den tv key MUTE,den vol up,den tv key MUTE");
root.hasSonos = true; press("+", "M", "+", "M"); want("the last of two mutes", "den vol up,den vol up,den unmute"); root.hasSonos = false;
apart = 0; // a busy computer hands over several at once
press("+", "+", "M"); want("steps, then a mute, at once", "den vol up,den vol up,den tv key MUTE");
press("+", "M", "-"); want("a mute between steps, at once", "den vol up,den tv key MUTE,den vol down");
apart = 50;
press("+", "-", "M"); end(1200); want("a step that waited too long", "den vol up,den tv key MUTE", "service.keyLate");
root.hasSonos = true; press("+", "-", "M"); end(1200); want("a speaker's step that waited too long", "den vol up,den mute", "service.speakerNoAnswer Sonos"); root.hasSonos = false;
press("+", "-", "M"); root.canControlAudio = false; want("a TV that's gone from the settings", "den vol up,den tv key MUTE"); root.canControlAudio = true;

root.volumeLevel = true;
level(34); level(50); press("M"); want("a level, then a mute", "den vol 34,den vol 50,den mute");
level(34); level(50); press("M"); level(35); want("the last level, asked for after the mute", "den vol 34,den mute,den vol 35");
level(34); level(50); level(20, "bedroom"); want("another TV's level", "den vol 34,den vol 50,bedroom vol 20");

const stays = (what, shown) => { if (shown[0] !== root._volume || shown[1] !== root._muted) throw Error(what + ": shows " + [root._volume, root._muted]) };
root._volume = 50; level(34); press("M"); level(50); end(100, 1); stays("a newer level, when the older one failed", [50, 1]);
end(100, 1); stays("the mute failed", [50, -1]);
end(100, 1); stays("the last level failed", [-1, -1]);
`)
}
