package contract

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// RimokonSound has Rimokon Sound itself in the home, which macOS's own open starts from inside an app, as
// macos/build-app.sh puts it there. Only what it hears is made up (macos/Tests/SoundTests), as macOS would ask somebody
// for the real thing. files are for that, by name. It gives whether it runs. This takes the Swift compiler.
func (h *Home) RimokonSound(files map[string][]byte) (running func() bool) {
	h.t.Helper()
	const inside = "Rimokon.app/Contents/Helpers/Rimokon Sound.app"
	h.must(os.MkdirAll(h.Path("Applications", inside), 0o700)) // it's looked for there
	// but it's beside the stand-ins, as the seal reads all other files for addresses, and would find some in a program
	app := h.Path("bin", inside)
	program := filepath.Join(app, "Contents/MacOS/RimokonSound")
	h.Stub("open", `[ "$1 $2 $4" = "-n -g --args" ] && shift 4 && exec /usr/bin/open -n -g "$HOME/bin/`+inside+`" --args "$@"`)
	h.must(os.MkdirAll(filepath.Dir(program), 0o700))
	h.must(os.MkdirAll(filepath.Join(app, "Contents/Resources"), 0o700))
	h.must(os.WriteFile(filepath.Join(app, "Contents/Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>Rimokon Sound</string>
  <key>CFBundleIdentifier</key><string>dev.rimokon.sound.test</string>
  <key>CFBundleExecutable</key><string>RimokonSound</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSUIElement</key><true/>
</dict></plist>
`), 0o600))
	for name, content := range files {
		h.must(os.WriteFile(filepath.Join(app, "Contents/Resources", name), content, 0o600))
	}
	ctx, cancel := context.WithTimeout(h.t.Context(), 4*time.Minute)
	defer cancel()
	made := func(name string, args ...string) {
		h.t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + h.Dir, "TMPDIR=" + h.Path("tmp")}
		if out, err := cmd.CombinedOutput(); err != nil {
			h.t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	args := []string{"-o", program}
	for _, source := range []string{"Session", "Ear", "Converter"} {
		args = append(args, Repo("macos", "Sources", "Sound", source+".swift"))
	}
	made("swiftc", append(args, Repo("macos", "Tests", "SoundTests", "main.swift"))...)
	made("codesign", "--force", "--sign", "-", app)
	return func() bool { return exec.Command("pgrep", "-f", program).Run() == nil }
}
