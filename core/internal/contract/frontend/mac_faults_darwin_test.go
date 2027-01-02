//go:build darwin

package frontend

import (
	"os"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

var lists = map[string][]macFault{"remote": remoteFaults, "errors": errorFaults, "cast": castFaults}

// TestMacFaultsAreCaught plants each fault of a list, one at a time. RIMOKON_MAC_FAULTS names the list. Its cases run without a
// fault first: one that fails then says nothing about the faults it is for, so those are skipped.
func TestMacFaultsAreCaught(t *testing.T) {
	name := os.Getenv("RIMOKON_MAC_FAULTS")
	if name == "" {
		t.Skip("runs on a Mac, for #792")
	}
	if len(lists[name]) == 0 {
		t.Fatalf("no list of faults is called %q", name)
	}
	var cases []string
	for _, f := range lists[name] {
		if f.caught != "" && !slices.Contains(cases, f.caught) {
			cases = append(cases, f.caught)
		}
	}
	holds := map[string]bool{}
	t.Run("nothing planted", func(t *testing.T) {
		out, errs, code := appTests(t, contract.Repo("macos", "Sources", "Beam"), cases...)
		for _, c := range cases {
			holds[c] = regexp.MustCompile(`(?m)^PASS ` + regexp.QuoteMeta(c) + `$`).MatchString(out)
			if !holds[c] {
				t.Errorf("%q fails without a fault", c)
			}
		}
		t.Logf("exit %d\n%s\n%s", code, out, errs)
	})
	for _, f := range lists[name] {
		t.Run(f.what, func(t *testing.T) {
			if f.caught != "" && !holds[f.caught] {
				t.Skipf("%q fails without this fault too", f.caught)
			}
			inTheApp(t, f, faulty(t, f))
		})
	}
}

// inTheApp runs the one case that has to catch it, and all of them for a change that does nothing.
func inTheApp(t *testing.T, f macFault, sources string) {
	var cases []string
	if f.caught != "" {
		cases = append(cases, f.caught)
	}
	out, errs, code := appTests(t, sources, cases...)
	if f.caught == "" {
		if code != 0 {
			t.Errorf("a harmless change fails: exit %d\n%s\n%s", code, out, errs)
		}
		return
	}
	line := regexp.MustCompile(`(?m)^FAIL ` + regexp.QuoteMeta(f.caught) + `: .*$`).FindString(out)
	if line == "" {
		t.Fatalf("%q didn't catch it: exit %d\n%s\n%s", f.caught, code, out, errs)
	}
	t.Log(line)
}

// appTests runs these cases of the app's tests, or all of them, with these sources.
func appTests(t *testing.T, sources string, cases ...string) (out, errs string, code int) {
	t.Helper()
	h := macFake(t)
	h.File("waiting", youtube.Waiting+"\n", 0o600)
	h.File("kinds", read(t, "core", "internal", "cli", "testdata", "kinds", "abilities.jsonl"), 0o600)
	macAppTests(t, h, sources)
	p := h.Program("app-tests", cases...)
	h.Within(300*time.Second, "the Mac app's tests", p.Ended)
	r := p.Wait()
	return r.Out, r.Err, r.Code
}

// TestMacProbe says what a test can see of a window's own parts, and asks for nothing. Its cases are in proof/Probe.swift,
// which the workflow puts beside the others.
func TestMacProbe(t *testing.T) {
	if os.Getenv("RIMOKON_MAC_PROBE") == "" {
		t.Skip("runs on a Mac, for #792")
	}
	out, errs, code := appTests(t, contract.Repo("macos", "Sources", "Beam"), "what the remote's parts say", "what the Cast window's parts say")
	t.Logf("exit %d\n%s\n%s", code, out, errs)
}
