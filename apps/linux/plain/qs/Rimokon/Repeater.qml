import QtQuick as Qt6

// The windows' Repeater where there's only Qt. Qt 6.4 keeps what a list no longer has in the layout around it until the
// window is drawn again, and crashes when the window gets another size just before that, as a desktop may do with one
// that has just opened (Qt 6.5.3 mended it). So the layout takes the new list at once. It has to be this layout itself:
// one around it passes over those that don't show. Qt 6.2 has neither the fault nor this call.
//
// It gets three looks, as many as Qt itself takes for a frame: some things are moved by the first, and others follow them
// with the next. After only one, a few changes in a row made Qt give a topmost layout up, and the last row lay too high.
//
// Those looks come in the middle of a change, and leave layouts that Qt 6.4 isn't done with. So the window looks at all of
// them once the change is over.
Qt6.Repeater {
  onModelChanged: {
    for (let i = 0; i < 3 && parent && parent.ensurePolished; i++) parent.ensurePolished()
    let window = Qt6.Window.window
    if (window && window.settle) Qt.callLater(window.settle)
  }
}
