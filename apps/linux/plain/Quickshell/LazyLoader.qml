import QtQuick

// What's in it is made when it's active, and goes when it no longer is. It has this as its parent: without one the
// garbage collector takes it as well once it's asked to go, and by both at a time Qt 6.4 crashed.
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
