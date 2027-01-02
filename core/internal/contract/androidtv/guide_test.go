//go:build linux || darwin

package androidtv

import (
	"crypto/sha256"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
)

// guideCommands are the commands in a section of a guide, as written and in order: those in its tables, and its
// code blocks. What stands in <> is for the reader to fill in.
func guideCommands(t *testing.T, file, heading string) []string {
	t.Helper()
	text, err := os.ReadFile(contract.Repo(file))
	must(t, err)
	_, section, ok := strings.Cut(string(text), "\n### "+heading+"\n")
	if !ok {
		t.Fatalf("%s has no section %q", file, heading)
	}
	section, _, _ = strings.Cut(section, "\n### ")
	span := regexp.MustCompile("`((?:rimokon|for) [^`]+)`")
	var out []string
	block, in := "", false
	for line := range strings.Lines(section) {
		switch {
		case strings.HasPrefix(line, "```"):
			if in {
				out = append(out, strings.TrimSpace(block))
			}
			block, in = "", !in
		case in:
			block += line
		case strings.HasPrefix(line, "|"):
			for _, m := range span.FindAllStringSubmatch(line, -1) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// guideCheck is what a command in the guide does with the simulator, as the guide says.
type guideCheck struct {
	code     int
	out, err string // patterns
	tv       to     // what the TV is like before
	after    func(*home)

	typed func(*home, *contract.Terminal) // for one that's used in a terminal, and nothing else counts: what's done there
}

// pressed is a check of the keys that the TV got.
func pressed(keys ...string) guideCheck {
	return guideCheck{after: func(h *home) { h.wantKeys(keys...) }}
}

func power(want string) func(*home) {
	return func(h *home) {
		h.t.Helper()
		if p := h.state().Power; p != want {
			h.t.Errorf("the TV is %s, want %s", p, want)
		}
	}
}

// The checks that volunteers do by hand on a real TV (#82).
var guideChecks = map[string]guideCheck{
	"rimokon tv off": {after: power("standby")},
	"rimokon status": {tv: to{"power": "standby"}, out: `(?s).*\npower:   Standby\n.*`},
	"rimokon tv on":  {tv: to{"power": "standby"}, out: "on\n", after: power("on")},
	"for n in 1 2 3 4 5; do rimokon tv key right; rimokon tv key left; done": pressed("DPAD_RIGHT", "DPAD_LEFT",
		"DPAD_RIGHT", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_LEFT"),
	"rimokon tv key home":    pressed("HOME"),
	"rimokon tv key back":    pressed("BACK"),
	"rimokon tv app netflix": {after: func(h *home) { h.wantLaunches(market + "com.netflix.ninja") }},
	"rimokon status --json":  {tv: to{"app": "com.netflix.ninja"}, out: `(?s).*"app": "com\.netflix\.ninja".*`},
	"rimokon tv app com.example.not.installed": {tv: to{"refuse_link": 1}, code: 1,
		err: `.*the TV couldn't open com\.example\.not\.installed.*\n`},
	"rimokon doctor": {out: `(?s).*\nall good\n`},
	"for way in up up up down down down; do rimokon tv vol $way; rimokon tv vol; done": {out: "26\n27\n28\n27\n26\n25\n"},
	"rimokon tv vol <what it was>":   {out: "25\n"},
	"rimokon tv key --hold 2s down":  pressed("DPAD_DOWN/1", "DPAD_DOWN/2"),
	"rimokon tv key --hold 1s enter": pressed("DPAD_CENTER/1", "DPAD_CENTER/2"),
	"rimokon tv key info":            pressed("DPAD_CENTER/1", "DPAD_CENTER/2"),
	`rimokon type --adb "it's 50% off"`: {after: func(h *home) {
		h.wantEdits()
		if typed := strings.Join(h.adbLines("script"), "\n"); !strings.Contains(typed, "input text") || !strings.Contains(typed, "off") {
			h.t.Errorf("the TV's shell was given %q", typed)
		}
	}},
	"rimokon voice": {typed: talkInTerminal},
	"rimokon remote": {typed: func(_ *home, tm *contract.Terminal) {
		tm.WaitFor("v talk to the TV")
		tm.Type("v")
		tm.WaitFor("The TV is listening.")
		tm.Type("q")
	}},
	"RIMOKON_DEBUG=1 rimokon tv key home\nrimokon logs --bundle": {out: `(?s).*`, err: `(?s).*`, after: func(h *home) {
		h.wantKeys("HOME")
		files, err := filepath.Glob(h.Path("rimokon-log-*.txt"))
		must(h.t, err)
		if len(files) != 1 {
			h.t.Fatalf("log files in the home folder: %q", files)
		}
		log, err := os.ReadFile(files[0])
		must(h.t, err)
		if !strings.Contains(string(log), " DEBUG [") || strings.Contains(string(log), h.host) || strings.Contains(string(log), "living") {
			h.t.Errorf("the log has no details, or it has an address or a name:\n%s", log)
		}
	}},
}

// Each command does what the guide says, with the simulator.
func TestGuide_TheChecksForARealTV(t *testing.T) {
	commands := guideCommands(t, "docs/testing-on-a-real-tv.md", "Android TV and Google TV")
	slices.Sort(commands)
	commands = slices.Compact(commands)
	for command := range guideChecks {
		if !slices.Contains(commands, command) {
			t.Errorf("the guide doesn't have %q any more", command)
		}
	}
	for _, command := range commands {
		if strings.Contains(command, "openssl s_client") {
			t.Run("the certificate", func(t *testing.T) { wantFingerprints(t, command) })
			continue
		}
		t.Run(command, func(t *testing.T) {
			check, ok := guideChecks[command]
			if !ok {
				t.Fatal("the guide has a command that isn't checked here")
			}
			if check.typed != nil {
				typedInTerminal(t, command, check.typed)
				return
			}
			h := newTV(t)
			h.tv(line{adb: strings.Contains(command, "--adb")})
			h.sim.Set(check.tv)
			p := h.Script(strings.ReplaceAll(command, "<what it was>", "25"))
			p.CloseInput()
			p.Wait().WantMatch(check.code, check.out, check.err)
			if check.after != nil {
				check.after(h)
			}
		})
	}
}

// typedInTerminal runs a command from a guide in a terminal, with a TV that listens.
func typedInTerminal(t *testing.T, command string, typed func(*home, *contract.Terminal)) {
	t.Helper()
	h := newListener(t, "pw-record")
	tm := h.ScriptInTerminal(command)
	typed(h, tm)
	tm.WaitFor("ended 0")
	h.wantHeard(0)
}

func talkInTerminal(_ *home, tm *contract.Terminal) {
	tm.WaitFor(listening)
	tm.Type("\r")
}

// The guide's section on talking to the TV (#188): its commands do what it says, and the pipe has the words it names.
func TestGuide_Talking(t *testing.T) {
	const file, heading = "docs/using-beam.md", "Talking to an Android TV"
	typed := map[string]func(*home, *contract.Terminal){
		"rimokon voice": talkInTerminal,
		"rimokon remote": func(h *home, tm *contract.Terminal) {
			tm.WaitFor("v talk to the TV")
			tm.Type("v")
			tm.WaitFor("The TV is listening. Press Enter when you're done.")
			tm.Type("\r")
			h.wantHeard(1)
			tm.Type("q")
		},
	}
	commands := guideCommands(t, file, heading)
	if len(commands) != len(typed) {
		t.Errorf("the guide has the commands %q", commands)
	}
	for _, command := range commands {
		t.Run(command, func(t *testing.T) {
			if typed[command] == nil {
				t.Fatal("the guide has a command that isn't checked here")
			}
			typedInTerminal(t, command, typed[command])
		})
	}
	text, err := os.ReadFile(contract.Repo(file))
	must(t, err)
	for _, word := range []string{"hold VOICE", "release VOICE", talking, talkedOut, tappedOut} {
		if !strings.Contains(string(text), "`"+word+"`") {
			t.Errorf("the guide doesn't have %s", word)
		}
	}
}

// wantFingerprints runs the guide's check of the certificate: a TV on its own ports shows the same key at both. It has
// nothing of Rimokon's in it, and openssl isn't for a test's home.
func wantFingerprints(t *testing.T, command string) {
	_, err := exec.LookPath("openssl")
	contract.Need(t, err == nil, "the guide's check of the certificate needs openssl")
	h := newPairedTV(t, atvremote.Options{APIPort: 6466, PairPort: 6467})
	out, err := exec.Command("bash", "-c", strings.ReplaceAll(command, "<the TV's address>", h.host)).Output()
	must(t, err)
	key := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: h.sim.Simulator.(*atvremote.Sim).Certificate().RawSubjectPublicKeyInfo})
	line := fmt.Sprintf(`.*= ?%x\n`, sha256.Sum256(key))
	if !regexp.MustCompile(`\A` + line + line + `\z`).Match(out) {
		t.Errorf("%s\n%q, want the fingerprint of the TV's key twice, like %s", command, out, line)
	}
}
