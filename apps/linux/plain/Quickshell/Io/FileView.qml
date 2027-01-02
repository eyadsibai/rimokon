import QtQuick
import Rimokon.Bridge

// A small file's text. It's always read at once, here, so blockLoading and blockAllReads change nothing. The bridge
// says when it has changed, and writes it.
QtObject {
  id: file

  property string path: ""
  property bool preload: true
  property bool watchChanges: false
  property bool printErrors: true
  property bool blockLoading: false
  property bool blockAllReads: false
  signal loaded()
  signal loadFailed(int error)
  signal fileChanged()

  // A binding on it follows the text
  function text() {
    if (_read.path !== path) reload()
    return _text
  }
  function reload() {
    let request = new XMLHttpRequest(), from = path, there = false
    _read.path = from
    if (from !== "") {
      request.open("GET", "file://" + from.split("/").map(encodeURIComponent).join("/"), false)
      request.send()
      there = request.status === 200   // an empty file looks like a missing one, and is one to the windows
    }
    _text = there ? request.responseText : ""
    if (there) loaded()
    else loadFailed(0)
  }
  function setText(text) {
    _read.path = path
    _text = text
    Bridge.send({ say: "save", path: path, text: text })
  }

  property string _text: ""
  property var _read: ({ path: null })   // what _text is of: no property, which a binding on text() would follow
  property string _watching: ""
  function _follow() {
    if (preload) reload()
    let now = watchChanges ? path : ""
    if (now === _watching) return
    if (_watching !== "") Bridge.unwatch(_watching, file)
    _watching = now
    if (now !== "") Bridge.watch(now, file)
  }
  property bool _complete: false
  onPathChanged: if (_complete) _follow()
  Component.onCompleted: { _complete = true; _follow() }
  Component.onDestruction: if (_watching !== "" && Bridge) Bridge.unwatch(_watching, file)
}
