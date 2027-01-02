import QtQuick

// What a program says, line by line.
QtObject {
  property string splitMarker: "\n"
  signal read(string data)

  property string _held: ""
  function _take(text) {
    let lines = (_held + text).split(splitMarker)
    _held = lines.pop()
    for (let i = 0; i < lines.length; i++) read(lines[i])
  }
  function _end() {
    let last = _held
    _held = ""
    if (last !== "") read(last)
  }
}
