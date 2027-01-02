import QtQuick
import QtQuick.Layouts
import QtQuick.Window

// A window of the desktop's. It opens at its implicit size; its limits and the desktop size it after that.
Window {
  id: window

  property real implicitWidth: 100
  property real implicitHeight: 100
  property size minimumSize: Qt.size(0, 0)
  property size maximumSize: Qt.size(16777215, 16777215)

  minimumWidth: minimumSize.width
  minimumHeight: minimumSize.height
  maximumWidth: maximumSize.width
  maximumHeight: maximumSize.height
  onImplicitWidthChanged: if (!visible) width = implicitWidth
  onImplicitHeightChanged: if (!visible) height = implicitHeight

  // Qt 6.4 leaves an open window as it is when its limits change. Later ones bring it within them by themselves
  onMinimumWidthChanged: _fit()
  onMaximumWidthChanged: _fit()
  onMinimumHeightChanged: _fit()
  onMaximumHeightChanged: _fit()
  function _fit() {
    if (!visible) return
    width = Math.max(minimumWidth, Math.min(maximumWidth, width))
    height = Math.max(minimumHeight, Math.min(maximumHeight, height))
  }

  // A new window has layouts that Qt 6.4 isn't done with, and it passes over what changes in those later: a row that comes
  // lay on the next one, and a text that took another line was cut off. A look at each of them is the end of that. The
  // windows' lists ask for another look when they change (plain/qs/Rimokon/Repeater.qml). A topmost layout is left to Qt,
  // which does it before the next frame, and gives it up after three looks that each found something to move.
  Component.onCompleted: Qt.callLater(settle)
  function settle() {
    let look = function(item, within) {
      if (!item.visible) return
      let layout = item instanceof RowLayout || item instanceof ColumnLayout || item instanceof GridLayout
      if (layout && within && item.ensurePolished) item.ensurePolished()
      for (let i = 0; i < item.children.length; i++) look(item.children[i], layout)
    }
    look(contentItem, false)
  }

  // Closed by the person, it's only hidden: the windows decide what follows. (A closed last window would
  // end the program at once, and what it has still to send with it.) So Qt.quit(), which asks each window to
  // close first, does nothing but hide them. The windows end the program with Qt.exit(0).
  onClosing: function(close) { close.accepted = false; visible = false }
}
