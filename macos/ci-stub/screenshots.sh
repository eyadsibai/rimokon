#!/bin/bash
# CI: launch Rimokon.app against the stand-in rimokon, and capture the panel,
# the remote and the caster each as their own window, into shots/.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
out=${1:-shots}
mkdir -p "$out" ~/.local/bin /tmp/beamshots
cp "$here/rimokon" ~/.local/bin/
swiftc -O -o /tmp/shots "$here/shots.swift"
/tmp/shots thumbs /tmp/beamshots
defaults write -g AppleInterfaceStyle Dark   # the screenshots in dark mode

# window id of the app's window with this title (empty title: the menu-bar panel)
wid() { /tmp/shots windows | awk -F'\t' -v t="$1" '$2 == "Rimokon" && $3 == t && $4 > 100 { print $1; exit }'; }

open "$(dirname "$here")/build/Rimokon.app"
sleep 6
click_icon() { osascript -e 'tell application "System Events" to click menu bar item 1 of menu bar 2 of (first process whose bundle identifier is "tv.beam.Beam")'; }
click_icon; sleep 3
/tmp/shots windows
id=$(wid ""); [[ -n $id ]] && screencapture -x -o -l"$id" "$out/panel.png"
screencapture -x "$out/screen-panel.png"
click_icon; sleep 1

# press NAME: a button of the remote, by its name or by its tip
press() {
  osascript - "$1" <<'END'
on run {wanted}
  tell application "System Events" to tell (first process whose bundle identifier is "tv.beam.Beam")
    set seen to ""
    set trouble to ""
    -- Fetched first: a loop over "entire contents" itself found nothing on any of CI's Macs
    set everything to entire contents of window "Rimokon remote"
    repeat with part in everything
      try
        set itsRole to role of part
        -- By its role too: a plain group is described as "group", and AppleScript ignores case
        if itsRole is "AXButton" or itsRole is "AXCheckBox" then
          set itsWords to {name of part, description of part}
          try
            set end of itsWords to help of part
          end try
          if itsWords contains wanted then
            click part
            return "pressed " & wanted
          end if
          set seen to seen & linefeed & itsRole & " " & itsWords
        end if
      on error why
        set trouble to ", last error: " & why
      end try
    end repeat
    return "no " & wanted & " button, of " & (count of everything) & " parts" & trouble & ". The buttons:" & seen
  end tell
end run
END
}

# The remote, as what's on the TV and what's cast change: it asks every 5 seconds
echo none > /tmp/beamshots/cast
open rimokon://remote; sleep 4
remote() {
  id=$(wid "Rimokon remote"); [[ -n $id ]] && screencapture -x -l"$id" "$out/$1.png"
}
remote remote
echo youtube > /tmp/beamshots/on; sleep 7; remote remote-youtube
echo input > /tmp/beamshots/on; sleep 7; remote remote-input
rm /tmp/beamshots/on /tmp/beamshots/cast; sleep 7; remote remote-cast
echo elsewhere > /tmp/beamshots/cast; sleep 3; remote remote-cast-elsewhere
rm /tmp/beamshots/cast; sleep 3
press "Forward 10 seconds"; sleep 1
[[ $(cat /tmp/beamshots/sought 2>/dev/null) == +10 ]] || echo "Forward 10 seconds asked for no jump"
press Queue; sleep 5
[[ -n $(wid "Cast") ]] || { echo "Queue opened no Cast window"; open rimokon://cast; sleep 5; }
id=$(wid "Cast"); [[ -n $id ]] && screencapture -x -l"$id" "$out/cast.png"
screencapture -x "$out/screen.png"

# A home with speakers alone: its remote, and who plays along
osascript -e 'tell application id "tv.beam.Beam" to quit'; sleep 2
touch /tmp/beamshots/speakers
open "$(dirname "$here")/build/Rimokon.app"; sleep 6
open rimokon://remote; sleep 4
remote remote-speaker
press Group; sleep 2; remote remote-speaker-group
cmp -s "$out/remote-speaker.png" "$out/remote-speaker-group.png" && echo "remote-speaker-group.png shows no group"
rm /tmp/beamshots/speakers

# A TV that listens: the remote's microphone key, and what it says while v is held down
osascript -e 'tell application id "tv.beam.Beam" to quit'; sleep 2
touch /tmp/beamshots/listens
open "$(dirname "$here")/build/Rimokon.app"; sleep 6
open rimokon://remote; sleep 4
remote remote-listens
osascript -e 'tell application "System Events" to key down "v"'; sleep 2
remote remote-talk
osascript -e 'tell application "System Events" to key up "v"'
cmp -s "$out/remote-listens.png" "$out/remote-talk.png" && echo "remote-talk.png shows no talking"
rm /tmp/beamshots/listens
ls -la "$out"
