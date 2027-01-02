#!/bin/sh
# shot.sh TITLE [=TV]: saves a screenshot of the TV to ~/Pictures, copies it, and says where it went, or why it failed.
if out=$(rimokon ${2:+-t "$2"} tv shot 2>&1); then
  file=$(printf '%s\n' "$out" | tail -n 1)
  wl-copy --type image/png < "$file" 2>/dev/null
  notify-send -i "$file" "$1" "$file"
else
  notify-send -u critical "$1" "$(printf '%s\n' "$out" | tail -n 1)"
fi
