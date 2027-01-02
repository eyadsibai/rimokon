//go:build linux || darwin

package plugin

import (
	"regexp"
	"strings"
	"testing"
)

func TestTranslation_ToggleHeadlessDecidesBeforeChangingState(t *testing.T) {
	body := qmlFunction(t, qml(t, "Service"), "toggleHeadless")
	after := suffix(t, body, "_screenActive =")
	excludes(t, strings.ReplaceAll(after, "_screenActive", ""), "screenActive ?")
}

func TestTranslation_TheTVsTitleCarriesNoMarkup(t *testing.T) {
	contains(t, lineWith(t, qml(t, "Service"), "property string nowTitle"), `.replace(/</g, "‹").replace(/>/g, "›")`)
}

func TestTranslation_OptimisticStateWaitsForTheActionToStart(t *testing.T) {
	call := regexp.MustCompile(`if \(!?run\(`)
	for _, folder := range folders() {
		t.Run(folder.name, func(t *testing.T) {
			service := folder.qml(t, "Service")
			contains(t, qmlFunction(t, service, "run"), "return false", "return true")
			names := []string{"setTvPower"}
			if folder.name == "bar" {
				names = append(names, "setScreen", "setScreenLayout", "toggleHeadless", "cancelSleep")
			}
			for _, name := range names {
				t.Run(name, func(t *testing.T) {
					body := qmlFunction(t, service, name)
					at := call.FindStringIndex(body)
					if at == nil {
						t.Fatal("run() must be checked")
					}
					for _, state := range []string{"_screenActive =", "_tvPower =", "sleepEnd =", "Settle.restart()"} {
						if i := strings.Index(body, state); i >= 0 && i <= at[0] {
							t.Errorf("%s changes before run() is checked", state)
						}
					}
				})
			}
		})
	}
}
