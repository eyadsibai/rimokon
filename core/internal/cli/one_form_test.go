package cli

import (
	"strings"
	"testing"
)

// A mistake in the words of any command is answered by one message in the form of all others: what the
// command takes. The help's texts have the rest.
func TestAMistakeGetsOneMessage(t *testing.T) {
	sandbox(t, "default = \"living\"\n[tv.living]\nkind = \"lg\"\nhost = \"127.0.0.1\"\n")
	const agents = "usage: rimokon agents [status] | install [AGENT...] | remove [AGENT...]"
	for args, want := range map[string]string{
		"agents frob":            agents,
		"agents status claude":   agents,
		"agents install nosuch":  `unknown agent "nosuch"`,
		"settings frob":          "usage: rimokon settings move",
		"settings move now":      "usage: rimokon settings move",
		"doctor --frob":          "usage: rimokon doctor [--json]",
		"status --all --frob":    "usage: rimokon status [--all] [--json]",
		"palette --frob":         paletteUsage,
		"-t living palette":      paletteUsage,
		"remote --window --frob": "usage: rimokon remote --window [--toggle | --check]",
		"mcp serve":              "unrecognized arguments: serve; see: rimokon mcp --help",
		"mqtt frob":              "usage: rimokon mqtt [review | withdraw | install | remove]",
		"mqtt review now":        "usage: rimokon mqtt [review | withdraw | install | remove]",
		"web --frob":             "unrecognized arguments: --frob; see: rimokon web --help",
		"web --port x":           "argument --port: invalid int value: 'x'; see: rimokon web --help",
	} {
		if code, out, errs, _ := runRimokon(t, strings.Fields(args)...); code != 2 || out != "" || errs != "rimokon: "+want+"\n" {
			t.Errorf("%s: exit %d, %q, %q; want %q", args, code, out, errs, want)
		}
	}
}
