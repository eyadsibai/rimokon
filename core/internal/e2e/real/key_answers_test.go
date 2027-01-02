//go:build linux || darwin

package real

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"strings"
	"testing"
)

func TestKeyAnswersOnAFakeDevice(t *testing.T) {
	f := setupFake(t)
	before := f.tv.State()
	intent := genericWithoutWake(t, f)
	r := &runner{intent: intent}
	if err := keyAnswers(1)(context.Background(), r, io.Discard); err == nil || !strings.Contains(err.Error(), "RIMOKON_E2E_RUN=key_answers") {
		t.Errorf("a run that chose no journey: %v", err)
	}
	intent.run = regexp.MustCompile("^key_answers$")
	var out, diag bytes.Buffer
	if err := runJourneys(context.Background(), intent, f.sources, f.parent, &out, &diag, []journey{{"key_answers", keyAnswers(2)}}); err != nil {
		t.Fatalf("%v\n%s\n%s", err, out.String(), diag.String())
	}
	includes(t, diag.String(), "e2e: the TV answered before 4 of 4 keys: half within ")
	includes(t, strings.Join(f.tv.State().Keys, " "), "RIGHT LEFT RIGHT LEFT")
	f.verify(t, before)

	// One that's slow with each key answers a ping late, and isn't asked again so soon after: a real LG with a
	// YouTube video on was asked before 30 of 40 keys, and answered them all within 404 ms (2027-01-02).
	out.Reset()
	diag.Reset()
	check(t, f.tv.Set(map[string]any{"button_delay": 0.8}))
	if err := runJourneys(context.Background(), intent, f.sources, f.parent, &out, &diag, []journey{{"key_answers", keyAnswers(2)}}); err != nil {
		t.Errorf("a slow TV: %v\n%s\n%s", err, out.String(), diag.String())
	}
	includes(t, diag.String(), "e2e: it wasn't asked before ")
	// One that hangs for over a second loses keys, and that's a failure
	out.Reset()
	diag.Reset()
	check(t, f.tv.Set(map[string]any{"button_delay": 2.5}))
	if err := runJourneys(context.Background(), intent, f.sources, f.parent, &out, &diag, []journey{{"key_answers", keyAnswers(2)}}); err == nil || !strings.Contains(diag.String()+err.Error(), "had no answer within a second before") {
		t.Errorf("a TV that hangs: %v\n%s\n%s", err, out.String(), diag.String())
	}
}
