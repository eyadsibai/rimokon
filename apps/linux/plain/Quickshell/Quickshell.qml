pragma Singleton
import QtQuick
import Rimokon.Bridge

// What the windows use of Quickshell's own object.
QtObject {
  property bool watchFiles: false   // plain Qt never loads the windows again when their files change

  // null for one that isn't set, as Quickshell says it. A binding on it follows a change (the bridge's "env")
  function env(name) {
    let value = Bridge.env[name]
    return value === undefined ? null : value
  }
  // A program that goes on when the windows are closed
  function execDetached(command) { Bridge.send({ say: "detach", argv: Array.from(command, String) }) }
}
