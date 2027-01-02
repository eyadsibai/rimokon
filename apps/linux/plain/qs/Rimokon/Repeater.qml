import QtQuick as Qt6

// The windows' Repeater where there's only Qt. Qt before 6.5.3 keeps what a list no longer has in the layout around it
// until the window is drawn again, and crashes when the window gets another size just before that, as a desktop may do
// with one that has just opened. So the layout takes the new list at once.
Qt6.Repeater {
  onModelChanged: if (parent) parent.ensurePolished()
}
