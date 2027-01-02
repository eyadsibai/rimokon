#!/bin/bash
# CI: pictures of Rimokon.app's windows, each by itself, in shots/ (or in the folder that's named). In place of rimokon
# the app has the stand-in beside this script.
# shots/assets has those that the README, the guide and the website show, by their names there: to renew them, download
# the run's Rimokon-macOS-screenshots, look at them, and copy its assets/ over ours.
set -uo pipefail
[[ ${CI:-} ]] || { echo "screenshots.sh puts a stand-in in the place of ~/.local/bin/rimokon: it's for CI's Macs" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
app=$(dirname "$here")/build/Rimokon.app
out=${1:-shots}
going=${SHOTS:-/tmp/rimokon-shots}   # what the stand-in goes by, and the films' pictures
mkdir -p "$out/assets" ~/.local/bin "$going"
cp "$here/rimokon" ~/.local/bin/
cp "$here"/films/*.jpg "$going/"
swiftc -O -o "$going/windows" "$here/windows.swift"
osascript -e 'tell application "System Events" to tell appearance preferences to set dark mode to false'

# wid TITLE: the number of the app's window with this title (none: the menu bar's panel)
wid() { "$going/windows" | awk -F'\t' -v t="$1" '$2 == "Rimokon" && $3 == t && $4 > 100 { print $1; exit }'; }

# picture NAME TITLE: that window alone (the panel without its shadow)
picture() {
  local id
  id=$(wid "$2")
  [[ $id ]] || { echo "no $1.png: there's no window called '$2'"; return; }
  if [[ $2 ]]; then screencapture -x -l"$id" "$out/$1.png"; else screencapture -x -o -l"$id" "$out/$1.png"; fi
}

click_icon() { osascript -e 'tell application "System Events" to click menu bar item 1 of menu bar 2 of (first process whose bundle identifier is "tv.beam.Beam")'; }
open "$app"; sleep 6
click_icon; sleep 3
"$going/windows"
picture panel ""
screencapture -x "$out/screen-panel.png"
click_icon; sleep 1

# press NAME: a button of the remote, by its name, by its tip or by the words on it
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
          try
            set itsWords to itsWords & (value of every static text of part)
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
remote() { picture "$1" "Rimokon remote"; }
echo none > "$going/cast"
open rimokon://remote; sleep 7; remote remote
echo youtube > "$going/on"; sleep 7; remote remote-youtube
echo input > "$going/on"; sleep 7; remote remote-input
rm "$going/on" "$going/cast"; sleep 7; remote remote-cast
echo elsewhere > "$going/cast"; sleep 7; remote remote-cast-elsewhere
rm "$going/cast"; sleep 7
press "Forward 10 seconds"; sleep 1
[[ $(cat "$going/sought" 2>/dev/null) == +10 ]] || echo "Forward 10 seconds asked for no jump"
press Queue; sleep 5
[[ $(wid Cast) ]] || { echo "Queue opened no Cast window"; open rimokon://cast; sleep 5; }
picture cast Cast
screencapture -x "$out/screen.png"

# A home with speakers alone: its remote, and who plays along
osascript -e 'tell application id "tv.beam.Beam" to quit'; sleep 2
touch "$going/speakers"
open "$app"; sleep 6
open rimokon://remote; sleep 4; remote remote-speaker
press Group; sleep 2; remote remote-speaker-group
cmp -s "$out/remote-speaker.png" "$out/remote-speaker-group.png" && echo "remote-speaker-group.png shows no group"
rm "$going/speakers"

# A TV that listens: the remote's microphone key, and what it says while v is held down
osascript -e 'tell application id "tv.beam.Beam" to quit'; sleep 2
echo none > "$going/cast"; touch "$going/listens"
open "$app"; sleep 6
open rimokon://remote; sleep 4; remote remote-listens
osascript -e 'tell application "System Events" to key down "v"'; sleep 2
remote remote-talk
osascript -e 'tell application "System Events" to key up "v"'
cmp -s "$out/remote-listens.png" "$out/remote-talk.png" && echo "remote-talk.png shows no talking"
rm "$going/listens" "$going/cast"

for name in panel remote cast; do cp "$out/$name.png" "$out/assets/mac-$name.png"; done
ls -la "$out" "$out/assets"
