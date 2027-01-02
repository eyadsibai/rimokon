import QtQuick
import QtQuick.Window
import Rimokon.Bridge

// What Qt's own qml command is started with, on a desktop without Quickshell (core/internal/qthost). The last of its
// arguments is the file that says where the bridge is. This window never shows: Qt 6.4 starts with nothing but a
// window or an item.
Window {
  Component.onCompleted: Bridge.begin(Qt.application.arguments[Qt.application.arguments.length - 1])
}
