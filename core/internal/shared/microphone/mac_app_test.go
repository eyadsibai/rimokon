package microphone

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// The Mac app's Rimokon Sound takes what startApp starts it with, and gives the sound as a TV wants it. macOS asks the
// person for the microphone only if the app says what for, and may use it. (Apple: "Requesting authorization to capture
// and save media". The entitlement is one of those that need no account with Apple: TN3125, "unrestricted entitlements".)
func TestTheMacAppRecords(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../../../macos/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for file, wants := range map[string][]string{
		"Sources/Sound/Converter.swift": {fmt.Sprintf("static let voice = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: %d, channels: 1, interleaved: true)!", device.VoiceRate)},
		"Sources/Sound/Session.swift":   {`arguments[1] == "--microphone"`},
		"Sources/Sound/main.swift":      {`"--microphone"`, "Microphone()"},
		"Sources/Sound/Microphone.swift": {
			"case .authorized:", "case .notDetermined:", "AVCaptureDevice.default(for: .audio)",
			"Rimokon Sound may not use the microphone. Allow it in System Settings > Privacy & Security > Microphone, then talk again",
			"macOS asks whether Rimokon Sound may use the microphone. Allow it, then talk again",
			"this Mac has no microphone. Connect one, then talk again",
		},
		"Sound.entitlements": {"<key>com.apple.security.device.audio-input</key><true/>"},
		"build-app.sh": {
			"<key>NSMicrophoneUsageDescription</key><string>", `codesign --force --sign - --entitlements Sound.entitlements "$sound"`,
		},
	} {
		text := read(file)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("macos/%s has no %s", file, want)
			}
		}
	}
	// The person is asked before anything of the microphone is made: making its input asks too, and by then it's recorded
	source := read("Sources/Sound/Microphone.swift")
	if asks, makes := strings.Index(source, "authorizationStatus(for: .audio)"), strings.Index(source, "AVCaptureDeviceInput(device:"); asks < 0 || makes < asks {
		t.Error("the microphone's input is made before it's known whether the app may")
	}
	// What's said is never written down
	for _, file := range []string{"main", "Session", "Microphone", "Converter"} {
		if found := regexp.MustCompile(`(?i)\b(print|NSLog|os_log|Logger|debugPrint|dump)\(|\.write\(to:|FileManager|AVAudioFile|createFile`).FindString(read("Sources/Sound/" + file + ".swift")); found != "" {
			t.Errorf("%s.swift may write something down: %s", file, found)
		}
	}
}
