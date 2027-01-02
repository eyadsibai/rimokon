import QtQuick

// What's in it is made when it's active, and goes when it no longer is.
QtObject {
  default property Component component
  property bool active: false
  property var item: null

  onActiveChanged: _follow()
  Component.onCompleted: _follow()

  function _follow() {
    if (active === (item !== null) || !component) return
    if (active) { item = component.createObject(null); return }
    let gone = item
    item = null
    gone.destroy()
  }
}
