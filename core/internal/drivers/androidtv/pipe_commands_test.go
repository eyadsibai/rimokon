package androidtv

import (
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
)

// A last command with no newline after it is one too (printf 'key HOME' | rimokon pipe).
func TestPipeDoesALastLineWithNoEnd(t *testing.T) {
	sim, d := aTV(t, nil)
	p := pipeTo(t, d)
	io.WriteString(p.in, "key HOME")
	p.in.Close()
	if err := p.ends(); err != nil {
		t.Error(err)
	}
	home := codes(t, "HOME")
	eventually(t, "the key", func() bool { return slices.Equal(pressed(sim), home) })
}

// A seek to before the start goes to the start, and so nowhere from a few seconds into it.
func TestPipeSeeksNoEarlierThanTheStart(t *testing.T) {
	a := withAdb(t, map[string][]adbSays{sh(androidshell.PlayingLine): {film(3)}})
	var errs text
	p := &pipe{s: &session{d: &Driver{stderr: &errs}}, out: io.Discard}
	var tasks sync.WaitGroup
	if err := (&pipeInput{p: p, tasks: &tasks, watch: p.watch(&adbTV{"127.0.0.9", 5555, adbTimeout, ""})}).seek(bg, "-500"); err != nil {
		t.Error(err)
	}
	tasks.Wait()
	if got := strings.Join(a.calls(), "\n"); strings.Contains(got, "dispatch") || errs.String() != "" {
		t.Errorf("ran %s, said %s", got, errs.String())
	}
}
