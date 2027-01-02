package ci

import (
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
)

// The signs on the Linux windows' buttons are characters that only a few fonts have. The app brings a font with those
// it uses, so that nobody has to install one (#162).
func TestTheLinuxWindowsBringTheirSigns(t *testing.T) {
	app := filepath.Join(packagingRoot(t), "apps/linux")
	has := signsIn(t, filepath.Join(app, "fonts/signs.ttf"))
	escaped := regexp.MustCompile(`\\u(?:\{([0-9A-Fa-f]+)\}|([0-9A-Fa-f]{4}))`)
	seen := map[rune]bool{}
	use := func(where string, sign rune) {
		private := sign >= 0xE000 && sign <= 0xF8FF || sign >= 0xF0000
		if !private || seen[sign] {
			return
		}
		if seen[sign] = true; !has[sign] {
			t.Errorf("%s shows the sign U+%X, which apps/linux/fonts/signs.ttf doesn't have: run scripts/linux-signs", where, sign)
		}
	}
	err := filepath.WalkDir(app, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(file) != ".qml" && filepath.Ext(file) != ".js" && filepath.Ext(file) != ".json" {
			return err
		}
		text, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		for _, sign := range string(text) {
			use(filepath.Base(file), sign)
		}
		for _, match := range escaped.FindAllStringSubmatch(string(text), -1) {
			sign, err := strconv.ParseUint(match[1]+match[2], 16, 32)
			if err != nil {
				return err
			}
			use(filepath.Base(file), rune(sign))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range apps.Catalog {
		for _, sign := range a.Icon {
			if sign >= 0xF0000 { // the windows show another only where a Nerd Font is installed (Style.appSign)
				use("the button for "+a.Label, sign)
			}
		}
	}
	if len(seen) < 40 {
		t.Errorf("only %d signs were found", len(seen))
	}
}

// signsIn are the characters that a font has shapes for: the groups in its cmap table of format 12.
func signsIn(t *testing.T, file string) map[rune]bool {
	t.Helper()
	font, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	short := func(at uint32) uint32 { return uint32(binary.BigEndian.Uint16(font[at:])) }
	long := func(at uint32) uint32 { return binary.BigEndian.Uint32(font[at:]) }
	all := map[rune]bool{}
	for i := range short(4) {
		if entry := 12 + 16*i; string(font[entry:entry+4]) == "cmap" {
			cmap := long(entry + 8)
			for j := range short(cmap + 2) {
				table := cmap + long(cmap+4+8*j+4)
				if short(table) != 12 {
					continue
				}
				for k := range long(table + 12) {
					group := table + 16 + 12*k
					for sign := long(group); sign <= long(group+4); sign++ {
						all[rune(sign)] = true
					}
				}
			}
		}
	}
	if len(all) == 0 {
		t.Fatalf("%s has no cmap of format 12", file)
	}
	return all
}
