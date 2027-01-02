//go:build darwin

package caster

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Rimokon Sound itself, started by macOS's own open from inside an app, as macos/build-app.sh puts it there. Only
// what it hears is made up (macos/Tests/SoundTests), as macOS would ask somebody for the Mac's sound.
// macos/test-shell.sh runs it on a Mac; elsewhere on Darwin the Swift compiler may be missing.
func TestMacSoundApp(t *testing.T) {
	if os.Getenv("RIMOKON_MAC_SWIFT_SOUND") != "1" {
		t.Skip("run through macos/test-shell.sh with the Swift toolchain")
	}
	f := newFixture(t)
	const inside = "/Contents/Helpers/Rimokon Sound.app"
	must(t, os.MkdirAll(f.Path("Applications/Rimokon.app")+inside, 0o700)) // it's looked for there
	// but it's beside the stand-ins, as the seal reads all other files for addresses, and would find some in a program
	app, program := f.Path("bin/Rimokon.app")+inside, f.Path("bin/Rimokon.app")+inside+"/Contents/MacOS/RimokonSound"
	f.Stub("open", `[ "$1 $2 $4" = "-n -g --args" ] && exec /usr/bin/open -n -g "$HOME/bin/Rimokon.app`+inside+`" --args "$5"`)
	must(t, os.MkdirAll(app+"/Contents/MacOS", 0o700))
	must(t, os.WriteFile(app+"/Contents/Info.plist", []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>Rimokon Sound</string>
  <key>CFBundleIdentifier</key><string>dev.rimokon.sound.test</string>
  <key>CFBundleExecutable</key><string>RimokonSound</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSUIElement</key><true/>
</dict></plist>
`), 0o600))
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	made := func(name string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + f.Dir, "TMPDIR=" + f.Path("tmp")}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	made("swiftc", "-o", program, contract.Repo("macos", "Sources", "Sound", "Session.swift"), contract.Repo("macos", "Sources", "Sound", "Ear.swift"),
		contract.Repo("macos", "Sources", "Sound", "Converter.swift"), contract.Repo("macos", "Tests", "SoundTests", "main.swift"))
	made("codesign", "--force", "--sign", "-", app)
	running := func() bool { return exec.Command("pgrep", "-f", program).Run() == nil }

	f.ok("play", "--audio", "desktop")
	f.until(object{"state": "playing"})
	f.hears(strings.Repeat("\x34\x12\x78\x56", 2000)) // its tone
	if !running() {
		t.Error("nothing of it runs")
	}
	f.ok("stop")
	f.until(object{"state": "stopped"})
	f.Until("Rimokon Sound to end", func() bool { return !running() })
}
