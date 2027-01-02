package cli

import (
	"fmt"
	"strings"
	"testing"
	"unicode"

	simlg "github.com/eyadsibai/rimokon/core/internal/sim/lg"
	simsamsung "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// The names that a TV gives its apps can be anything: none reaches the terminal, or a program that asks,
// with an escape or a second line in it.
func TestAppNamesFromATVArePrintable(t *testing.T) {
	const title = "Bad\x1b]0;owned\x07 \x1b[2Japp\nliving is paused."
	lg, err := simlg.Start(simlg.Options{ExtraApp: [2]string{"com.example.titled\x1b[2J", title}})
	if err != nil {
		t.Fatal(err)
	}
	defer lg.Close()
	samsung, err := simsamsung.Start(simsamsung.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer samsung.Close()
	if err := samsung.Set(map[string]any{"apps": []any{[]any{"3201606009684", title, 2}}}); err != nil {
		t.Fatal(err)
	}
	sandbox(t, fmt.Sprintf("[tv.living]\nkind = 'lg'\nhost = '%s'\n[tv.bed]\nkind = 'samsung'\nhost = '%s'\n", lg.Host(), samsung.Host()))
	clean := func(s string) bool {
		return !strings.Contains(s, `\u001b[2Japp`) && !strings.ContainsFunc(s, func(r rune) bool { return r != '\n' && unicode.IsControl(r) })
	}
	for _, tv := range []string{"living", "bed"} {
		if code, _, errs, _ := runRimokon(t, "-t", tv, "tv", "pair"); code != 0 {
			t.Fatalf("pair %s: %s", tv, errs)
		}
		for _, args := range [][]string{{"app"}, {"apps", "--all"}, {"apps", "--all", "--json"}, {"app", "Bad"}} {
			code, out, errs, _ := runRimokon(t, append([]string{"-t", tv}, args...)...)
			all := out + errs
			if code != 0 || !strings.Contains(all, "app living is paused.") || !clean(all) {
				t.Errorf("%s, %v: exit %d, %q", tv, args, code, all)
			}
		}
	}
	if err := lg.Set(map[string]any{"app": title}); err != nil {
		t.Fatal(err)
	}
	if code, out, errs, _ := runRimokon(t, "-t", "living", "tv", "foreground"); code != 0 || !clean(out+errs) || strings.Count(out, "\n") != 1 {
		t.Errorf("foreground: exit %d, %q, %q", code, out, errs)
	}
}
