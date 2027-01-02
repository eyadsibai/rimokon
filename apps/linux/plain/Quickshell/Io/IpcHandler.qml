import QtQuick
import Rimokon.Bridge

// Functions that another rimokon can call.
QtObject {
  property string target: ""
  Component.onCompleted: Bridge.handlers[target] = this
}
