//go:build linux || darwin

package rimokon

import (
	"regexp"
	"strconv"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Rimokon's own packages prepare next to nothing as the program starts: what a command needs
// is made when it's first used (shared/lazy). The bar, the web page and the media player's
// service start a command every few seconds, and preparing all of it was 30,000 allocations
// and most of what a short command cost (#185).
func TestStart_PreparesLittle(t *testing.T) {
	t.Parallel()
	r := contract.New(t).With("GODEBUG=inittrace=1").Rimokon("version")
	line := regexp.MustCompile(`(?m)^init github\.com/eyadsibai/rimokon/core/internal/(\S+) @.* ([0-9]+) allocs$`)
	const most = 200 // of one package: a table or two; one pattern is about 60
	total := 0
	for _, m := range line.FindAllStringSubmatch(r.Err, -1) {
		n, _ := strconv.Atoi(m[2])
		if total += n; n > most {
			t.Errorf("internal/%s makes %d things as the program starts, over %d: use lazy.Pattern or sync.OnceValue", m[1], n, most)
		}
	}
	if total == 0 {
		t.Fatalf("Go doesn't say what the packages prepare: %q", r.Err)
	}
	if total > 2000 {
		t.Errorf("the packages make %d things as the program starts, over 2000", total)
	}
}
