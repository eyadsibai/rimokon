package installhint

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestHostHint(t *testing.T) {
	for _, tc := range []struct{ name, goos, release, want string }{
		{"Mac", "darwin", "ID=arch\n", "brew install android-platform-tools"},
		{"Arch", "linux", "ID=arch\n", "sudo pacman -S android-tools"},
		{"Omarchy", "linux", "ID=omarchy\nID_LIKE=arch\n", "sudo pacman -S android-tools"},
		{"Debian", "linux", "ID=debian\n", "sudo apt install adb"},
		{"Mint", "linux", "ID=linuxmint\nID_LIKE='ubuntu debian'\n", "sudo apt install adb"},
		{"Fedora", "linux", `ID="fedora"`, "sudo dnf install android-tools"},
		{"NixOS", "linux", "ID=nixos\nID_LIKE=debian\n", "nix profile install nixpkgs#android-tools"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := filepath.Join(t.TempDir(), "os-release")
			if err := os.WriteFile(release, []byte(tc.release), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := ADB.forSystem(hostSystem(tc.goos, release)); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnknownHostHint(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "os-release")
	got := ADB.forSystem(hostSystem("linux", missing))
	release := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(release, []byte("ID=ubuntu"), 0o600); err != nil {
		t.Fatal(err)
	}
	if host := hostSystem("linux", missing, release); host != debian {
		t.Errorf("fallback os-release: got %v, want Debian", host)
	}
	for _, release := range []string{"ID=other", "ID=rhel\nID_LIKE=fedora", "ID=centos", "ID=rocky\nID_LIKE=\"rhel centos fedora\""} {
		if hint := ADB.forSystem(linuxSystem(release)); hint != got {
			t.Errorf("%q: got %q, want the labeled list %q", release, hint, got)
		}
	}
	for _, host := range []system{macOS, arch, debian, fedora, nixos} {
		if want := ADB.forSystem(host); !strings.Contains(got, want) {
			t.Errorf("fallback %q is missing %q", got, want)
		}
	}
}

func TestMacHintsNeverSuggestPacman(t *testing.T) {
	for _, commands := range []Commands{ADB, CEC, MPV, FFmpeg, YTDLP, sunshine, Hyprland, WebOSDevManager, Qt} {
		if got := commands.forSystem(macOS); got == "" || strings.Contains(got, "pacman") {
			t.Errorf("macOS hint: %q", got)
		}
	}
}

func TestSunshineTracksHowTheSystemShipsIt(t *testing.T) {
	for host, want := range map[system]string{
		omarchy: "sudo pacman -S sunshine", arch: "yay -S sunshine", nixos: "services.sunshine.enable",
		debian: "sudo apt install ./sunshine-*.deb", fedora: "sudo dnf install Sunshine",
	} {
		if got := sunshine.forSystem(host); !strings.Contains(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestUbuntuHyprlandHintNamesTheInstallationGuide(t *testing.T) {
	host := linuxSystem("ID=ubuntu\nID_LIKE=debian\n")
	got := Hyprland.forSystem(host)
	if !strings.Contains(got, "Hyprland") || !strings.Contains(got, "https://wiki.hypr.land/Getting-Started/Installation/") {
		t.Errorf("Ubuntu hint should name the Hyprland installation guide, got %q", got)
	}
}

func TestSunshineOnOtherLinux(t *testing.T) {
	if got := sunshineHint(unknown, func() bool { return true }); got != sunshine.Mac {
		t.Errorf("with Homebrew: got %q, want %q", got, sunshine.Mac)
	}
	if got := sunshineHint(unknown, func() bool { return false }); got != sunshine.Help {
		t.Errorf("without Homebrew: got %q, want %q", got, sunshine.Help)
	}
}

func TestFedoraFFmpegNeedsRPMFusion(t *testing.T) {
	if got := FFmpeg.forSystem(fedora); !strings.Contains(got, "RPM Fusion") || !strings.Contains(got, "sudo dnf install ffmpeg") {
		t.Errorf("Fedora ffmpeg hint: %q", got)
	}
}

func TestUnknownHostHyprlandKeepsTheGuide(t *testing.T) {
	got := Hyprland.forSystem(unknown)
	if !strings.Contains(got, " | ") || !strings.Contains(got, Hyprland.Help) {
		t.Errorf("Hyprland fallback: %q", got)
	}
}

// The guide has the program's own commands for the windows, word for word, and on Debian and Ubuntu they bring
// each part of Qt that the windows use.
func TestTheGuideGetsTheWindowsTheSameWay(t *testing.T) {
	read := func(file string) string {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	guide := read("../../../../docs/install.md")
	windows, err := filepath.Glob("../../../../apps/linux/*.qml")
	if err != nil || len(windows) < 5 {
		t.Fatalf("the windows: %q, %v", windows, err)
	}
	var modules []string
	for _, file := range windows {
		for _, m := range regexp.MustCompile(`(?m)^import QtQuick\.([\w.]+)`).FindAllStringSubmatch(read(file), -1) {
			modules = append(modules, "qml6-module-qtquick-"+strings.ToLower(strings.ReplaceAll(m[1], ".", "-")))
		}
	}
	if len(modules) == 0 {
		t.Error("the windows import nothing of Qt")
	}
	for name, release := range map[string]string{
		"Arch": "ID=arch\n", "Fedora": "ID=fedora\nVERSION_ID=45\n", "Debian 13": "ID=debian\nVERSION_ID=\"13\"\n",
		"Ubuntu 24.04": "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"24.04\"\n", "Ubuntu 26.04": "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"26.04\"\n",
	} {
		hint := windowsHint(release)
		commands := regexp.MustCompile(`sudo [^&(]+`).FindAllString(hint, -1)
		if len(commands) == 0 {
			t.Errorf("%s: no command in %q", name, hint)
		}
		for _, command := range commands {
			if command = strings.TrimSpace(command); !strings.Contains(guide, command+"`") {
				t.Errorf("%s: docs/install.md doesn't have `%s`", name, command)
			}
		}
		for _, module := range modules {
			if strings.Contains(hint, "apt install") && !slices.Contains(strings.Fields(hint), module) {
				t.Errorf("%s: the windows need %s, and %q doesn't bring it", name, module, hint)
			}
		}
	}
}

// The commands for Fedora, Debian 12 and 13 and testing, and Ubuntu 22.04, 24.04 and 26.04 opened the windows in a
// clean container of that release, with these packages alone (#773, #162).
func TestWindowsHintGoesByTheRelease(t *testing.T) {
	const (
		quickshell = "install quickshell"
		qt         = "sudo apt install qml-qt6 "
		neither    = "this release has neither. Without the window, use: rimokon web "
	)
	for _, tc := range []struct{ name, release, want string }{
		{"Arch", "ID=arch\n", "sudo pacman -S quickshell"},
		{"Fedora", "ID=fedora\nVERSION_ID=45\n", "sudo dnf " + quickshell},
		{"Debian stable", "ID=debian\nVERSION_ID=\"13\"\n", qt},
		{"Debian testing", "ID=debian\nVERSION_CODENAME=forky\n", qt},
		{"the Debian before it", "ID=debian\nVERSION_ID=\"12\"\n", qt},
		{"an older Debian", "ID=debian\nVERSION_ID=\"11\"\n", neither},
		{"a Debian of one digit", "ID=debian\nVERSION_ID=\"9\"\n", neither},
		{"Ubuntu 20.04", "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"20.04\"\n", neither},
		{"Ubuntu 22.04", "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"22.04\"\n", " qt6-wayland qt6-qpa-plugins"},
		{"Ubuntu 24.04", "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"24.04\"\n", qt},
		{"Ubuntu 26.04", "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"26.04\"\n", qt},
		{"Mint", "ID=linuxmint\nID_LIKE=\"ubuntu debian\"\nVERSION_ID=\"22.3\"\n", qt},
		{"NixOS", "ID=nixos\n", "nix profile install nixpkgs#quickshell"},
		{"another system", "ID=other\n", "https://quickshell.org/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := windowsHint(tc.release); !strings.Contains(got, tc.want) || strings.Contains(got, "\n") {
				t.Errorf("got %q, want %q in it", got, tc.want)
			}
		})
	}
}

// Each list opened the windows in a clean container of that release, with these packages alone (#162).
func TestQtHintGoesByTheRelease(t *testing.T) {
	for release, want := range map[string]string{
		"ID=arch\n":                         "sudo pacman -S qt6-declarative qt6-websockets",
		"ID=fedora\nVERSION_ID=45\n":        "sudo dnf install qt6-qtdeclarative-devel qt6-qtwebsockets-devel",
		"ID=debian\nVERSION_ID=\"13\"\n":    Qt.Debian,
		"ID=ubuntu\nVERSION_ID=\"24.04\"\n": Qt.Debian,
		"ID=ubuntu\nVERSION_ID=\"22.04\"\n": Qt.Debian + " qt6-qpa-plugins",
	} {
		if got := qtHint(release); got != want {
			t.Errorf("%q: %q, not %q", release, got, want)
		}
	}
}
