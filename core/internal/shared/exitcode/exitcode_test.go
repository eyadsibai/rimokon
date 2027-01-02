package exitcode

import (
	"errors"
	"fmt"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestOf(t *testing.T) {
	for msg, want := range map[string]int{
		"usage: rimokon use <tv>":                                            2,
		"unknown command 'dance'; see: rimokon tv --help":                    2,
		"unknown command or scene 'pleh' (rimokon --help, rimokon scenes)":   2,
		"the TV doesn't answer; is it on?":                                   1,
		"/home/me/scenes/film line 2: unknown command or scene 'pleh' (...)": 1, // the scene's mistake, not this command's
		"": 1,
	} {
		if got := OfText(msg); got != want {
			t.Errorf("OfText(%q) = %d, want %d", msg, got, want)
		}
		if got := Of(errors.New(msg)); got != want {
			t.Errorf("Of(%q) = %d, want %d", msg, got, want)
		}
	}
	wrong := Wrong("%s has no value", "--folder")
	if wrong.Error() != "--folder has no value" || Of(wrong) != 2 || Of(fmt.Errorf("reading the command: %w", wrong)) != 2 {
		t.Errorf("Of(%q) = %d, want 2, and the same once it's wrapped", wrong, Of(wrong))
	}
}
