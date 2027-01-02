//go:build linux || darwin

package emulatorscript

import (
	"crypto/sha1"
	"fmt"
	"strings"
	"testing"
)

// haveTools puts the emulator and adb in the script's folder, as an earlier setup left them.
func (f *shellFixture) haveTools(cache string) {
	f.t.Helper()
	f.fake(cache+"/sdk/emulator/emulator", "exit 91")
	f.fake(cache+"/sdk/platform-tools/adb", "exit 91")
}

// offline fails the test if the script builds or downloads anything.
func (f *shellFixture) offline() {
	f.t.Helper()
	for _, tool := range []string{"go", "nix", "curl"} {
		f.fake(f.bin+"/"+tool, `echo "${0##*/} $*" >>"$HOME/called"; exit 99`)
	}
	f.t.Cleanup(func() { f.absent(f.dir + "/called") })
}

// google is Google's catalogue of TV images and its downloads, which are listed in $HOME/downloads. Each zip has its
// system.img in this folder.
func (f *shellFixture) google(folder string) {
	f.t.Helper()
	packages, sum := "", fmt.Sprintf("%x", sha1.Sum([]byte("zip\n")))
	for _, image := range []string{"33 arm64-v8a", "33 x86", "36 arm64-v8a", "36 x86", "36 x86_64"} {
		api, abi, _ := strings.Cut(image, " ")
		packages += sdkPackage("system-images;android-"+api+";google-tv;"+abi, "<major>1</major>", "", sdkArchive(abi+"-"+api+".zip", sum, "4", "", ""))
	}
	f.write(f.dir+"/catalogue.xml", "<repository>"+packages+"</repository>", 0o600)
	f.fake(f.bin+"/curl", `for a; do [ "$prev" = -o ] && { echo "${*: -1}" >>"$HOME/downloads"; echo zip >"$a"; exit 0; }; prev=$a; done; cat "$HOME/catalogue.xml"`)
	f.fake(f.bin+"/unzip", `mkdir -p "$5/`+folder+`" && : >"$5/`+folder+`/system.img"`)
}

// What the script makes has Rimokon's name: its folder in the cache, and the TV in it.
func TestAndroidFolderAndTVNames(t *testing.T) {
	for _, tc := range []struct{ name, variable, folder string }{
		{"in the home", "", ".cache"},
		{"in the cache folder that's set", "XDG_CACHE_HOME", "my-cache"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, "android-tv-emulator")
			f.computer("Linux", "x86_64")
			if tc.variable != "" {
				f.env[tc.variable] = pathIn(f.dir, tc.folder)
			}
			// All it would download is there, so setup only makes the TV
			f.offline()
			cache := pathIn(f.dir, tc.folder, "rimokon-atv-emulator")
			f.haveTools(cache)
			f.write(cache+"/sdk/system-images/android-36/google-tv/x86/system.img", "", 0o600)
			r := f.run("setup")
			r.success(t)
			exact(t, r.err, "android-tv-emulator: ready in "+cache+"\n")
			contains(t, f.read(cache+"/avd/rimokon-atv.ini"), "\npath="+cache+"/avd/rimokon-atv.avd\npath.rel=avd/rimokon-atv.avd\n")
			contains(t, f.read(cache+"/avd/rimokon-atv.avd/config.ini"), "AvdId=rimokon-atv\navd.ini.displayname=Rimokon Google TV\n")
		})
	}
}

func TestAndroidStartsTheTVItMade(t *testing.T) {
	a := android(t, `echo "$*" >"$HOME/emulator-args"; exec sleep 60`, "", nil)
	a.start().success(t)
	contains(t, a.read(a.dir+"/emulator-args"), "-avd rimokon-atv -port 5584 ")
	a.read(a.cache + "/avd/rimokon-atv.avd/config.ini")
}

func TestAndroidHelpHasTodaysNames(t *testing.T) {
	r := fixture(t, "android-tv-emulator").run("--help")
	r.success(t)
	contains(t, r.out, "~/.config/rimokon/config.toml")
	contains(t, r.out, "RIMOKON_ATV_CACHE=~/.cache/rimokon-atv-emulator ")
	excludes(t, strings.ToLower(r.out), "beam")
}

// A Mac with Apple Silicon only runs Arm images, which refuse the 32-bit code that the remote service has from
// Android 14 (API 34) on (#83). Google's zip of that image calls its folder arm64, not arm64-v8a.
func TestAndroidImageForThisComputer(t *testing.T) {
	for _, tc := range []struct {
		name, system, machine, chosen string
		folder, api, abi, cpu         string
	}{
		{"Linux", "Linux", "x86_64", "", "x86", "36", "x86", "x86"},
		{"a Mac with an Intel processor", "Darwin", "x86_64", "", "x86", "36", "x86", "x86"},
		{"a Mac with Apple Silicon", "Darwin", "arm64", "", "arm64", "33", "arm64-v8a", "arm64"},
		{"the processor's other name", "Darwin", "aarch64", "", "arm64", "33", "arm64-v8a", "arm64"},
		{"another Android version", "Darwin", "arm64", "36", "arm64-v8a", "36", "arm64-v8a", "arm64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := parserFixture(t)
			f.computer(tc.system, tc.machine)
			f.google(tc.folder)
			if tc.chosen != "" {
				f.env["RIMOKON_ATV_API_LEVEL"] = tc.chosen
			}
			cache := f.env["RIMOKON_ATV_CACHE"]
			f.haveTools(cache)
			f.run("setup").success(t)
			exact(t, f.read(f.dir+"/downloads"), "https://dl.google.com/android/repository/sys-img/google-tv/"+tc.abi+"-"+tc.api+".zip\n")
			image := "system-images/android-" + tc.api + "/google-tv/" + tc.abi + "/"
			f.read(cache + "/sdk/" + image + "system.img")
			f.absent(cache + "/sdk/system-images/android-" + tc.api + "/google-tv/.unpack")
			tv := f.read(cache + "/avd/rimokon-atv.avd/config.ini")
			contains(t, tv, "\nabi.type="+tc.abi+"\nhw.cpu.arch="+tc.cpu+"\nimage.sysdir.1="+image+"\n")
			contains(t, tv, "\ntarget=android-"+tc.api+"\n")
			parserCleanup(t, f)
		})
	}
}

func TestAndroidImageZipWithoutAnImage(t *testing.T) {
	f := parserFixture(t)
	f.google("x86/inner")
	cache := f.env["RIMOKON_ATV_CACHE"]
	f.haveTools(cache)
	r := f.run("setup")
	number(t, r.code, 1)
	contains(t, r.err, "android-tv-emulator: the system image didn't unpack where expected ("+cache+"/sdk/system-images/android-36/google-tv/.unpack)\n")
	f.absent(cache + "/sdk/system-images/android-36/google-tv/x86")
	parserCleanup(t, f)
}

// Google has no emulator for Linux on Arm (#83): the script says so at once, not after a build and a download.
func TestAndroidNoEmulatorForLinuxOnArm(t *testing.T) {
	for _, machine := range []string{"aarch64", "armv7l"} {
		t.Run(machine, func(t *testing.T) {
			f := parserFixture(t)
			f.computer("Linux", machine)
			f.offline()
			for _, command := range []string{"start", "setup"} {
				r := f.run(command)
				number(t, r.code, 1)
				exact(t, r.out, "")
				exact(t, r.err, "android-tv-emulator: Google's Android SDK has no emulator for Linux on "+machine+", only on x86_64: use a computer with an Intel or AMD processor\n")
			}
			f.absent(f.env["RIMOKON_ATV_CACHE"])
			f.run("--help").success(t)
		})
	}
}
