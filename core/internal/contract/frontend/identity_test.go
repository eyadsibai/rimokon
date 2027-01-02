//go:build linux || darwin

package frontend

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestTheAppsIdentity(t *testing.T) {
	build := read(t, "macos", "build-app.sh")
	for _, text := range []string{
		"app=build/Rimokon.app", "<key>CFBundleName</key><string>Rimokon</string>",
		"<key>CFBundleDisplayName</key><string>Rimokon</string>",
		"<key>CFBundleIdentifier</key><string>tv.beam.Beam</string>", // or its settings and permissions would be lost
		"<key>CFBundleURLSchemes</key><array><string>rimokon</string></array>",
	} {
		if !strings.Contains(build, text) {
			t.Errorf("Mac build lacks %q", text)
		}
	}
	data, err := os.ReadFile(contract.Repo(".config", "omarchy", "plugins", "eyad.rimokon", "manifest.json"))
	if err != nil {
		t.Error(err)
	} else {
		var manifest struct{ ID, Name string }
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatal(err)
		}
		if manifest.ID != "eyad.rimokon" || manifest.Name != "Rimokon" {
			t.Errorf("plugin identity: %+v", manifest)
		}
	}
	for _, tc := range []struct{ lang, brand string }{{"en", "Rimokon"}, {"ar", "ريموكون"}} {
		var translations struct {
			Install      string `json:"panel.install"`
			NotInstalled string `json:"panel.notInstalled"`
		}
		decode(t, []byte(read(t, ".config", "omarchy", "plugins", "eyad.rimokon", "i18n", tc.lang+".json")), &translations)
		if !strings.Contains(translations.Install, tc.brand) || !strings.Contains(translations.NotInstalled, tc.brand) {
			t.Errorf("%s plugin text does not use %q", tc.lang, tc.brand)
		}
	}
	if panel := read(t, ".config", "omarchy", "plugins", "eyad.rimokon", "Panel.qml"); !strings.Contains(panel, `ipcTarget: "eyad.rimokon"`) {
		t.Error("renamed plugin has an inconsistent IPC target")
	}
	if mirror := read(t, ".github", "workflows", "plugin-mirror.yml"); !strings.Contains(mirror, "eyadsibai/omarchy-rimokon-plugin.git") || !strings.Contains(mirror, "plugin=.config/omarchy/plugins/eyad.rimokon") {
		t.Error("mirror does not use the renamed repository and plugin directory")
	}
	if skills, err := os.ReadDir(contract.Repo("skills")); err != nil || len(skills) != 1 {
		t.Errorf("one skill, under one name: %v (%v)", skills, err)
	}
	if text, err := os.ReadFile(contract.Repo("skills", "rimokon", "SKILL.md")); err != nil || !strings.Contains(string(text), "name: rimokon\n") {
		t.Errorf("new skill missing identity: %v", err)
	}
}
