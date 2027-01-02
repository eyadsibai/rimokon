package lazy

import (
	"slices"
	"sync"
	"testing"
)

var number = Pattern(`([a-z]+)=([0-9]+)`)

func TestPattern(t *testing.T) {
	if !slices.Contains(Patterns(), `([a-z]+)=([0-9]+)`) || number.String() != `([a-z]+)=([0-9]+)` {
		t.Errorf("the pattern isn't among %q", Patterns())
	}
	if number.re != nil {
		t.Error("it was compiled before its first use")
	}
	var all sync.WaitGroup
	for range 8 {
		all.Add(1)
		go func() {
			defer all.Done()
			if m := number.FindStringSubmatch("a=1 b=2"); !slices.Equal(m, []string{"a=1", "a", "1"}) {
				t.Errorf("it found %q", m)
			}
		}()
	}
	all.Wait()
	if got := number.ReplaceAllString("a=1 b=2", "$2"); got != "1 2" {
		t.Errorf("it made %q", got)
	}
}
