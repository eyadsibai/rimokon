import QtQuick

// All that a program says, for when it's done.
QtObject {
  property string text: ""
  property bool waitForEnd: true
  signal streamFinished()

  property string _held: ""
  function _take(text) { _held += text; if (!waitForEnd) this.text = _held }
  function _end() { text = _held; _held = ""; streamFinished() }
}
