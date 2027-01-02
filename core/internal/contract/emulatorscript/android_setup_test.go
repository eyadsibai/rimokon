//go:build linux || darwin

package emulatorscript

import (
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
