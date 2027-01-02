import QtQuick

// What's in it is made when it's active, and goes when it no longer is.
QtObject {
  id: loader

  default property Component component
  property bool active: false
  property var item: null

  onActiveChanged: _follow()
  Component.onCompleted: _follow()

  // It belongs to the loader: Qt's garbage collector takes what belongs to nobody, and crashes when it meets
  // a window that's just being destroyed.
  function _follow() {
    if (active === (item !== null) || !component) return
    if (active) { item = component.createObject(loader); return }
    let gone = item
    item = null
    gone.destroy()
  }
}
