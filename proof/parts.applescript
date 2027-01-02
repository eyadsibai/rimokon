tell application "System Events" to tell (first process whose bundle identifier is "tv.beam.Beam")
  set direct to 0
  repeat with part in (entire contents of window "Rimokon remote")
    set direct to direct + 1
  end repeat
  set everything to entire contents of window "Rimokon remote"
  set fetched to 0
  repeat with part in everything
    set fetched to fetched + 1
  end repeat
  return "a loop over it directly: " & direct & ", over what was fetched first: " & fetched
end tell
