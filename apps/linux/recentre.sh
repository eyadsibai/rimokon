#!/bin/sh
# recentre.sh X Y: moves the cursor by that much, which puts it back in the touchpad's middle (RemotePad.qml). Hyprland only.
at=$(hyprctl cursorpos) && x=${at%,*} && y=${at#*, } &&
  hyprctl eval "hl.dispatch(hl.dsp.cursor.move({ x = $((x + $1)), y = $((y + $2)) }))"
