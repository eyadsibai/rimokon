#!/usr/bin/env bash
# Only a proof. What macOS wants before it asks somebody whether Rimokon Sound may use the microphone: a text for the question,
# the entitlement, and a signature that holds. Started without anybody who waits for what it hears, the app ends before it
# asks macOS for anything.
set -euo pipefail
app=macos/build/Rimokon.app
sound="$app/Contents/Helpers/Rimokon Sound.app"
codesign --verify --deep --strict --verbose=2 "$app"
codesign --display --verbose=2 "$sound"
codesign --display --entitlements - --xml "$sound" > entitlements.plist
cat entitlements.plist; echo
[ "$(/usr/libexec/PlistBuddy -c 'Print :com.apple.security.device.audio-input' entitlements.plist)" = true ]
/usr/libexec/PlistBuddy -c 'Print :NSMicrophoneUsageDescription' "$sound/Contents/Info.plist"
/usr/libexec/PlistBuddy -c 'Print :LSMinimumSystemVersion' "$sound/Contents/Info.plist"
ends() { # CODE ARGS...: how it ends
  local want=$1 code=0; shift
  "$sound/Contents/MacOS/RimokonSound" "$@" || code=$?
  echo "RimokonSound $*: exit $code"
  [ "$code" = "$want" ]
}
ends 2
ends 2 a b
ends 1 --microphone /nowhere/s
