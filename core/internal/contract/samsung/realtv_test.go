//go:build linux || darwin

package samsung

import (
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// guide is what docs/testing-on-a-real-tv.md has a person do with a real Samsung TV (#270), in a home with the
// simulated one.
type guide struct {
	*home
	text  string
	tried map[string]bool // its commands: whether the test has used them
}

func openGuide(t *testing.T) *guide {
	t.Helper()
	page, err := os.ReadFile(contract.Repo("docs/testing-on-a-real-tv.md"))
	must(t, err)
	_, text, _ := strings.Cut(string(page), "\n### A Samsung TV\n")
	text, _, _ = strings.Cut(text, "\n### ")
	g := &guide{home: newUnpaired(t).with(noWOL), text: text, tried: map[string]bool{}}
	for _, code := range regexp.MustCompile("`([^`\n]*rimokon [^`\n]*)`").FindAllStringSubmatch(text, -1) {
		g.tried[strings.ReplaceAll(code[1], `\|`, "|")] = false // (a table has | as \|)
	}
	return g
}

// has is a command as the guide has it.
func (g *guide) has(command string) string {
	g.t.Helper()
	if _, ok := g.tried[command]; !ok {
		g.t.Errorf("the guide has no %q", command)
	}
	g.tried[command] = true
	return command
}

// try types a command of the guide's, with name where the guide has <...>.
func (g *guide) try(command, name string, code int, says string) {
	g.t.Helper()
	p := g.Script(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(g.has(command), name))
	p.CloseInput()
	if r := p.Wait(); r.Code != code || !strings.Contains(r.Out+r.Err, says) {
		g.t.Errorf("$ %s\nexit %d, %q, %q; want exit %d and %q", command, r.Code, r.Out, r.Err, code, says)
	}
}

// The guide's checks, in its order: each command works as it's written there, and none is left out here.
func TestChecksForARealTV(t *testing.T) {
	g := openGuide(t)
	g.sim.Set(to{"record_key_actions": true})
	g.has("rimokon setup")    // (its own tests: cli/setup_samsung_linux_test.go)
	g.has("rimokon discover") // (for a set from before 2016: contract/discover's TestRecognised_ASamsungFromBefore2016)

	// Pairing
	g.try("rimokon pair", "", 0, "paired.\n")
	g.try("rimokon use <name>", "living", 0, "")
	g.try("rimokon key home", "", 0, "")
	g.try("rimokon key right right", "", 0, "")
	g.wantPrompts(1)
	g.try("rimokon key left left", "", 0, "")
	g.sim.Set(to{"pairing": "timeout"})
	g.try("rimokon pair", "", 1, "Nobody answered the prompt on the TV.\n")
	g.try("rimokon key right", "", 0, "")
	g.try("rimokon key left", "", 0, "")
	g.sim.Set(to{"pairing": "deny"})
	g.try("rimokon pair", "", 1, "> Device List")
	g.sim.Set(to{"pairing": "accept"})
	g.try("rimokon pair", "", 0, "paired.\n")
	g.wantKeys("KEY_HOME", "KEY_RIGHT", "KEY_RIGHT", "KEY_LEFT", "KEY_LEFT", "KEY_RIGHT", "KEY_LEFT")

	// Holding a key
	edges := []samsung.KeyAction{down("KEY_RIGHT"), up("KEY_RIGHT")}
	g.try("rimokon key --hold 3s right", "", 0, "")
	if got := g.wantKeyActions(edges...); got[1].At-got[0].At < 2.5 {
		t.Errorf("the TV had the key for %.1f s", got[1].At-got[0].At)
	}
	tm := g.ScriptInTerminal(g.has("RIMOKON_REMOTE_KEY_EVENTS=1 rimokon remote"))
	tm.WaitRaw()
	tm.WaitFor(keyEvents)
	tm.Type(presses("C") + repeats("C"))
	g.wantKeyActions(append(edges, down("KEY_RIGHT"))...)
	tm.Type(lets("C") + "q")
	tm.WantEnd(0)
	edges = append(edges, edges...)
	g.wantKeyActions(edges...)
	p := g.Script(g.has("rimokon key --hold 30s right"))
	g.wantKeyActions(append(edges, down("KEY_RIGHT"))...)
	g.sim.Set(to{"cut": true}) // the nearest to a network that's gone
	p.Wait().Want(1, "", "rimokon: the connection to the TV closed, so Rimokon let go of the key early\n")

	// Apps, and a TV that's asleep
	g.try("rimokon off", "", 0, "")
	p = g.Script(g.has("rimokon app netflix"))
	g.Until("the TV to be woken", func() bool { return p.Out() != "" || p.Ended() })
	g.sim.Set(to{"power": "on"})
	p.Wait().Want(0, "the TV is off: turning it on\nlaunched Netflix\n", "")
	g.try("rimokon apps --all", "", 0, "3201907018807")
	g.sim.Set(unlisted)
	g.try("rimokon apps --all", "", 2, "can't list its apps")
	g.withSDB(g.host)
	g.sim.Set(to{"apps": [][]any{{"ExampleTwo.SideLoad", "Side", 2}}})
	g.try("rimokon apps --all", "", 0, "ExampleTwo.SideLoad")
	g.try("rimokon app <one that you installed from a computer>", "sideload", 0, "launched ExampleTwo.SideLoad\n")
	g.wantLaunches(overREST("3201907018807"), overREST("ExampleTwo.SideLoad"))

	// A remote that stays open
	for _, command := range []string{"rimokon remote", "RIMOKON_DEBUG=1 rimokon remote"} {
		tm := g.ScriptInTerminal(g.has(command))
		tm.WaitRaw()
		g.types(tm, "\x1b[C", len(g.state().Keys)+1)
		g.try("rimokon key left left", "", 0, "") // (in another terminal)
		g.types(tm, "\x1b[C", len(g.state().Keys)+1)
		tm.Type("q")
		tm.WantEnd(0)
	}
	g.try("rimokon logs -n 20 | grep pings", "", 0, "the TV answers pings\n")
	g.wantPrompts(4) // the four times that somebody said pair

	// The TV's certificate
	_, script, _ := strings.Cut(g.text, "\n```sh\n")
	script, _, _ = strings.Cut(script, "\n```\n")
	if _, err := exec.LookPath("openssl"); err == nil {
		script = strings.Replace(script, "$(rimokon tv host)", strings.TrimSpace(g.Rimokon("tv", "host").Out), 1)
		out, err := exec.CommandContext(t.Context(), "bash", "-c", script).CombinedOutput()
		must(t, err)
		c, err := tls.Dial("tcp", net.JoinHostPort(g.host, "8002"), &tls.Config{InsecureSkipVerify: true})
		must(t, err)
		defer c.Close()
		cert := c.ConnectionState().PeerCertificates[0]
		sum := strings.ReplaceAll(fmt.Sprintf("% X", sha256.Sum256(cert.Raw)), " ", ":")
		key := fmt.Sprintf("%x", sha256.Sum256(cert.RawSubjectPublicKeyInfo))
		if !regexp.MustCompile(`^(?i:sha256 fingerprint)=` + sum + `\nnotBefore=.+\nnotAfter=.+\n\S*= ` + key + `\n$`).Match(out) {
			t.Errorf("the certificate is %s and its key %s, and the guide's commands said %q", sum, key, out)
		}
	}

	g.try("rimokon logs --bundle", "", 0, "")
	files, _ := filepath.Glob(g.Path("*.txt"))
	if len(files) != 1 {
		t.Fatalf("the bundle is %q", files)
	}
	if b, err := os.ReadFile(files[0]); err != nil || strings.Contains(string(b), g.host) || strings.Contains(string(b), "living") {
		t.Errorf("the TV's name or address is in the bundle: %v, %s", err, b)
	}

	for command, tried := range g.tried {
		if !tried {
			t.Errorf("the guide has %q, which isn't tried here", command)
		}
	}
}
