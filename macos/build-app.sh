#!/usr/bin/env bash
# Builds Rimokon.app (the menu-bar app), for a Mac with an M1 or newer, from this folder:
# ./build-app.sh [--install]
# --install copies it to ~/Applications. Needs Xcode's command-line tools (swift).
set -euo pipefail
cd "$(dirname "$0")"

version=$(git describe --tags --always 2>/dev/null || echo 0.1)
swift build -c release --arch arm64
bin=$(swift build -c release --arch arm64 --show-bin-path)
for name in Rimokon RimokonSound; do
  [[ -x $bin/$name ]] || { echo "build-app: no $name binary in $bin" >&2; exit 1; }
done

app=build/Rimokon.app
sound="$app/Contents/Helpers/Rimokon Sound.app" # core/internal/shared/macsound starts it
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$sound/Contents/MacOS" "$sound/Contents/Resources"
cp "$bin/Rimokon" "$app/Contents/MacOS/Rimokon"
cp "$bin/RimokonSound" "$sound/Contents/MacOS/RimokonSound"

# The icon, from the logo
iconset=$(mktemp -d)/AppIcon.iconset
mkdir -p "$iconset"
for s in 16 32 128 256 512; do
  sips -z $s $s AppIcon.png --out "$iconset/icon_${s}x${s}.png" >/dev/null
  sips -z $((s * 2)) $((s * 2)) AppIcon.png --out "$iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$iconset" -o "$app/Contents/Resources/AppIcon.icns"
cp "$app/Contents/Resources/AppIcon.icns" "$sound/Contents/Resources/AppIcon.icns"

cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Rimokon</string>
  <key>CFBundleDisplayName</key><string>Rimokon</string>
  <key>CFBundleIdentifier</key><string>tv.beam.Beam</string>
  <key>CFBundleExecutable</key><string>Rimokon</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version#v}</string>
  <key>CFBundleVersion</key><string>${version#v}</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
  <key>CFBundleURLTypes</key>
  <array><dict>
    <key>CFBundleURLName</key><string>tv.beam.Beam</string>
    <key>CFBundleURLSchemes</key><array><string>rimokon</string></array>
  </dict></array>
  <key>NSAppleEventsUsageDescription</key><string>Rimokon opens Terminal to run setup.</string>
  <key>NSLocalNetworkUsageDescription</key><string>Rimokon looks for compatible TVs and speakers on your network, and controls those you set up.</string>
</dict>
</plist>
PLIST

# What hears this Mac: what it plays, for `rimokon cast --audio desktop` (the caster looks itself whether macOS is new
# enough for that), and its microphone, for `rimokon voice`. macOS asks whether it may with the last two of these lines.
cat > "$sound/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Rimokon Sound</string>
  <key>CFBundleDisplayName</key><string>Rimokon Sound</string>
  <key>CFBundleIdentifier</key><string>dev.rimokon.sound</string>
  <key>CFBundleExecutable</key><string>RimokonSound</string>
  <key>CFBundleIconFile</key><string>AppIcon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version#v}</string>
  <key>CFBundleVersion</key><string>${version#v}</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSAudioCaptureUsageDescription</key><string>With rimokon cast --audio desktop, your TV plays what this Mac plays. Rimokon records nothing to a file.</string>
  <key>NSMicrophoneUsageDescription</key><string>While you hold the microphone key, or run rimokon voice, your TV hears what you say. Rimokon records nothing to a file.</string>
</dict>
</plist>
PLIST

# Ad-hoc signed, so it runs on this Mac (others: right-click > Open the first time). What's inside goes
# first, as the signature of the whole covers it. It says that it uses the microphone (its entitlement), as Apple
# wants it. That takes no account with Apple
codesign --force --sign - --entitlements Sound.entitlements "$sound"
codesign --force --sign - "$app" >/dev/null 2>&1 || true
echo "built $app"

if [[ ${1:-} == --install ]]; then
  mkdir -p ~/Applications
  installed=~/Applications/Rimokon.app
  if [[ -e $installed || -L $installed ]]; then
    if [[ -L $installed ]] ||
       [[ $(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' "$installed/Contents/Info.plist" 2>/dev/null || true) != tv.beam.Beam ]]; then
      echo "build-app: $installed is not the Rimokon bundle; move it before installing" >&2
      exit 1
    fi
  fi
  # Copy completely before replacing the installed bundle.
  stage=$(mktemp -d "$HOME/Applications/.rimokon.XXXXXXXX")
  trap 'rm -rf "$stage"' EXIT
  cp -R "$app" "$stage/Rimokon.app"
  rm -rf "$installed"
  mv "$stage/Rimokon.app" "$installed"
  echo "installed ~/Applications/Rimokon.app"
fi
