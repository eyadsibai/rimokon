import QtQuick
import Quickshell.Io

// The remote's `rimokon tv pipe`: the child that holds the connection to the TV while the remote is
// shown. It starts and ends here, comes back when it's lost, and moves to another TV. What it says
// of the TV is kept here too: whether it's there, on, and what it can do.
Process {
  id: pipe

  required property var remote   // the RemoteWindow it's for
  readonly property var svc: remote.svc
  readonly property var strings: remote.strings

  property bool connected: false
  onConnectedChanged: if (!connected) remote.endHold()
  property bool everConnected: false
  // What it said last on stderr while it went on (a key the TV refused), for a while
  property string keyError: ""
  property string pipeErrors: ""   // all it said there, for when it ends
  // Long enough to read it
  readonly property Timer keyErrorClear: Timer { interval: Math.max(5000, 70 * pipe.keyError.length); onTriggered: pipe.keyError = "" }
  property string error: ""

  // The TV-specific Info command is available on i only if the pipe reports support.
  // The on-screen Info button opens keyboard shortcuts for every TV.
  property bool tvInfo: true
  // "pointer": the touchpad moves the TV's pointer (LG). "dpad": the TV has none (Android
  // TV), so the pipe turns the same gestures into arrow keys, OK and rows; it says which.
  property string padKind: "pointer"
  property var holdKeys: []        // the keys this TV takes a long press of
  readonly property bool listens: connected && holdKeys.indexOf("VOICE") >= 0   // to what's said here

  // The TV's power state, from the pipe. With Quick Start+ an off TV still
  // answers ("Active Standby", or "Suspend") but ignores the remote, so opening the
  // remote wakes it. In "Screen Off" the TV is on, the sound playing with the panel
  // dark (#131): it stays so, with a button that turns the screen back on.
  property string power: ""
  readonly property bool screenOff: power === "Screen Off"
  readonly property bool tvOff: power !== "" && power !== "Active" && !screenOff
  property bool waking: false     // a wake was sent since the remote opened
  // Whether to wake the TV is decided once per opening, on the first thing the TV says
  // (or the first failure to reach it). After that only the power switch wakes it, so
  // turning it off with the remote open keeps it off, and an unplugged TV isn't woken
  // again every time the remote retries.
  property bool wakeDecided: false
  function autoWake(needed) {
    if (wakeDecided) return
    wakeDecided = true
    if (needed && !waking && remote.visible) wakeTv()
  }
  function wakeTv() {
    if (!remote.onTv) return
    waking = true
    wakeGiveUp.restart()
    remote.run(svc.rimokon(["tv", "on"]))
    remote.send("wake")
  }
  // If it isn't up in 40 s (Wake-on-LAN off in the TV's settings, say), stop
  // claiming it's coming and offer the switch again.
  readonly property Timer wakeGiveUp: Timer { interval: 40000; onTriggered: pipe.waking = false }

  readonly property bool tvUp: connected && !tvOff
  function togglePower() { if (tvUp) svc.setTvPower(false); else wakeTv() }

  // ---- the child ----
  property string forTarget: "" // the actual child, even while its command binding changes
  readonly property bool live: remote.visible && !remote.held && remote.onTv
  property bool restarting: false
  onLiveChanged: {
    if (!live) { reconnect.stop(); pipe.running = false }
    else if (!restarting) { retrying = false; pipe.running = true }
  }
  // Opening the remote has a TV that isn't paired ask whether to pair, once: these tries don't
  property bool retrying: false
  readonly property var pipeEnvironment: retrying ? ({ RIMOKON_NO_PAIRING: "1" }) : ({})
  // Why the TV can't be controlled: what `rimokon status` says of it, or that it doesn't answer. "" while it's connected
  readonly property string why: connected ? "" : String(svc.tv.reason || (power === "off" ? "unreachable" : ""))
  readonly property bool notPaired: why === "not_paired" || why === "pairing_refused"
  readonly property Timer reconnect: Timer { interval: 3000; onTriggered: { pipe.retrying = true; if (pipe.live) pipe.running = true } }

  command: remote.svc.rimokon(["tv", "pipe"])
  environment: pipeEnvironment
  running: live
  stdinEnabled: true
  stdout: SplitParser {
    onRead: function(line) {
      if (pipe.forTarget !== svc.target || !live || !pipe.running) return
      try {
        let m = JSON.parse(line)
        if (m.ready) { rebinding = false; connected = true; everConnected = true; error = ""; padKind = m.pad || "pointer"; holdKeys = m.hold_keys || []; tvInfo = m.info !== false; remote.typing.syncText(remote.typing.box.text) }
        if (m.power !== undefined) {
          let wasDark = tvOff || screenOff
          power = m.power
          autoWake(tvOff)
          // Back on: a pointer socket opened in standby (or Screen Off) is dead, so start afresh
          if (wasDark && !tvOff && !screenOff) { waking = false; wakeGiveUp.stop(); restarting = true; pipe.running = false }
        }
        // Another app is in front. Its name comes with a look at the TV, and the next one may be seconds away
        if (m.grid !== undefined && (m.grid || "") !== remote.typing.tvGrid) svc.refresh()
        remote.typing.hear(m)
        // The TV's own volume, changed on the TV: never a linked speaker's
        if (m.volume !== undefined && connected && !rebinding) svc.applyTvVolume(m.volume, m.muted === true)
        if (m.playing !== undefined) remote.hearPlaying(m.playing)
        if (m.talk !== undefined) remote.hearTalk(m.talk, "")
      } catch (e) {}
    }
  }
  stderr: SplitParser {
    onRead: function(line) {
      if (pipe.forTarget !== svc.target) return
      pipeErrors = (pipeErrors + line + "\n").slice(-4000)
      // A command the TV refused, said as the pipe goes on: "rimokon: pipe: key: <why>", with the TV's name before
      // "pipe" when several are set up
      let said = /^rimokon: (?:\S+: )?pipe: (\S+): (.*)$/.exec(line)
      if (said && said[1] === "voice") remote.hearTalk("failed", said[2])
      else if (said) { keyError = said[2]; keyErrorClear.restart() }
    }
  }
  onRunningChanged: {
    if (running) { pipe.forTarget = svc.target; error = ""; pipeErrors = "" }
    else { connected = false; remote.typing.invalidateTyping(); svc.clearBarVolume() }
  }
  onExited: function(code) {
    if (!remote.visible) return   // closed, and it was asked to end
    if (pipe.forTarget !== svc.target || remote.speakerMode) {
      restarting = false
      if (live) pipe.running = true
      return
    }
    if (code !== 0) svc.logFailure(command, code, pipeErrors)
    connected = false
    remote.typing.pipeEnded()
    svc.clearBarVolume()
    tvInfo = true
    keyError = ""
    remote.playing = null
    if (!svc.canControlTV) {
      restarting = false
      reconnect.stop()
      return
    }
    if (restarting) { restarting = false; retrying = true; if (live) pipe.running = true; return }
    if (code !== 0) {
      let lines = String(pipeErrors || "").trim().split("\n")
      error = lines[lines.length - 1] || strings.t("remote.lostTv")
      // Unreachable from the start: most likely off, so wake it (once)
      if (!everConnected && !notPaired) autoWake(true)
    }
    if (live) reconnect.restart()
  }

  // The app moved to another TV (a switch accepted): close the pipe to the old one, and take keys
  // again once the new pipe says it is ready. The new TV isn't woken: its power stays as it is.
  property bool rebinding: false
  function startOver() {
    rebinding = true
    retrying = false
    reconnect.stop()
    wakeGiveUp.stop()
    waking = false
    wakeDecided = true
    connected = false
    everConnected = false
    power = ""
    keyError = ""
    error = ""
    if (pipe.running) { restarting = true; pipe.running = false }
    else if (live) pipe.running = true
  }
  // Opened by a request for another TV: nothing goes out until it's answered, and no wake either way
  function waitForAnswer() { wakeDecided = true; rebinding = true }
}
