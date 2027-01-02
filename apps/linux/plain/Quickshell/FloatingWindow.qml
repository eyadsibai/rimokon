import QtQuick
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

  // Closed by the person, it's only hidden: the windows decide what follows. (A closed last window would
  // end the program at once, and what it has still to send with it.) So Qt.quit(), which asks each window to
  // close first, does nothing but hide them. The windows end the program with Qt.exit(0).
  onClosing: function(close) { close.accepted = false; visible = false }
}
