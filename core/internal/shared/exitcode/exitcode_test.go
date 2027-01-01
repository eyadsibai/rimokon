package exitcode

import "testing"

func TestOf(t *testing.T) {
	for msg, want := range map[string]int{
		"usage: rimokon use <tv>":                                            2,
		"unknown command 'dance'; see: rimokon tv --help":                    2,
		"unknown command or scene 'pleh' (rimokon --help, rimokon scenes)":   2,
		"the TV doesn't answer; is it on?":                                   1,
		"/home/me/scenes/film line 2: unknown command or scene 'pleh' (...)": 1, // the scene's mistake, not this command's
		"": 1,
	} {
		if got := Of(msg); got != want {
			t.Errorf("Of(%q) = %d, want %d", msg, got, want)
		}
	}
}
