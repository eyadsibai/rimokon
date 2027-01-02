import QtQuick
import Rimokon.Bridge

// A program, run by the bridge. As in Quickshell, `running` says what is so, and writing it asks: after
// `running = false` it's true until the program has ended, and `running = true` meanwhile starts it again
// then. Nothing is heard of a program that can't be started, but that `running` is false again.
QtObject {
  id: process

  property var command: []
  property var environment: ({})
  property bool running: false
  property bool stdinEnabled: false
  property QtObject stdout: null
  property QtObject stderr: null
  property var processId: null
  signal started()
  signal exited(int exitCode, int exitStatus)

  function write(text) { if (_number) Bridge.send({ say: "write", id: _number, text: String(text) }) }

  property int _number: 0           // the program's, while there is one
  property bool _complete: false
  property bool _asked: false       // running was written since it started
  property var _ended: null         // how it ended, until that's said
  property bool _told: false        // the windows have heard that it runs. They don't hear of the value it's made with

  // While there's a program, a write to `running` is held here (the pause), and asks the bridge
  Behavior on running {
    id: wish
    enabled: process._number !== 0
    SequentialAnimation {
      ScriptAction {
        script: {
          process._asked = true
          if (!wish.targetValue) Bridge.send({ say: "stop", id: process._number })
        }
      }
      PauseAnimation { duration: 2147483647 }
      PropertyAction {}
    }
  }
  // Says that it no longer runs. An action, as writing it would undo what the windows have bound it to
  property PropertyAction _stopped: PropertyAction { target: process; property: "running"; value: false }

  // This handler comes before the windows' own: they hear how it ended first, and `running` is false by then
  onRunningChanged: {
    _told = running && _complete
    let end = _ended
    _ended = null
    if (end) exited(end.code, end.killed ? 1 : 0)
    _start()
  }
  onCommandChanged: _start()
  Component.onCompleted: { _complete = true; _start() }
  Component.onDestruction: if (_number && Bridge) Bridge.drop(_number)
  onStdinEnabledChanged: if (!stdinEnabled && _number) Bridge.send({ say: "close", id: _number })

  function _start() {
    if (!_complete || !running || _number || !command || command.length === 0) return
    _asked = false
    _number = Bridge.run(process)
  }
  function _began(pid) {
    processId = pid
    if (!_told) runningChanged()
    started()
  }
  function _over(code, killed) {
    if (stdout) stdout._end()
    if (stderr) stderr._end()
    _gone({ code: code, killed: killed })
  }
  function _missing() { _gone(null) }
  function _gone(end) {
    let again = _asked && wish.targetValue   // asked for while it was ending
    processId = null
    _number = 0   // and so a write is a write again
    _ended = end
    _stopped.start()
    if (again) running = true
  }
}
