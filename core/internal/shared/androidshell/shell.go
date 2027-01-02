// Package androidshell is what Rimokon asks a TV with Android over ADB, and how it reads the answers: the apps and
// how they're opened and closed, what plays and seeking in it, the picture on the screen, and typing. How a line
// gets to the TV's shell is the driver's own (TV): Android's adb program, or a client of Rimokon's.
//
// Each line is fixed or made of quoted words (Line), so that a package's name, a link or what somebody typed can't
// become a command on the TV.
package androidshell

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// TV is a TV whose shell is reached. Each call has the driver's own time limit.
type TV interface {
	// Shell runs a line: what it wrote, and its errors. Some commands say only there that they failed.
	Shell(ctx context.Context, line string) (out, errs string, err error)
	// Private is Shell for a line that no other program on this computer may see.
	Private(ctx context.Context, line string) (out, errs string, err error)
	// Bytes is what a line wrote, as it is.
	Bytes(ctx context.Context, line string) ([]byte, error)
}

func failed(msg string) error { return device.Errorf(device.ErrNoAnswer, msg) }

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Line is one command for the TV's shell, each word quoted.
func Line(words ...string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = textfmt.ShellQuote(w)
	}
	return strings.Join(q, " ")
}

// LastLine is the last line of what the TV said, minus control characters: it ends
// up in a terminal and the log.
func LastLine(text string) string {
	lines := textfmt.SplitLines(textfmt.Strip(text))
	if len(lines) == 0 {
		return ""
	}
	return Clean(lines[len(lines)-1])
}

// ---------- installed apps ----------

// Package is what an app's package name looks like.
var Package = lazy.Pattern(`^[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+$`)

// The entries an app can have in a TV's launcher.
const (
	Leanback = "android.intent.category.LEANBACK_LAUNCHER"
	Launcher = "android.intent.category.LAUNCHER"
)

var componentRe = lazy.Pattern(`^\s*([^/\s]+)/\S+\s*$`)

// parseComponents is the packages in `cmd package query-activities --components`
// ("pkg/.Activity" a line), in order, each once.
func parseComponents(text string) []string {
	return packagesOf(text, func(line string) string {
		if m := componentRe.FindStringSubmatch(line); m != nil {
			return m[1]
		}
		return ""
	})
}

// parsePackages is the packages in `pm list packages` ("package:com.example.app" a line).
func parsePackages(text string) []string {
	return packagesOf(text, func(line string) string {
		name, _ := strings.CutPrefix(textfmt.Strip(line), "package:")
		return name
	})
}

func packagesOf(text string, name func(line string) string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range textfmt.SplitLines(text) {
		if p := name(line); Package.MatchString(p) && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// Launchable is the packages with any of these entries in the TV's launcher. Android before 7.1 can't say:
// then it's the apps installed beside the system's. One that lists none of those and says something else, as
// while it starts, is an error.
func Launchable(ctx context.Context, tv TV, entries ...string) ([]string, error) {
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = Line("cmd", "package", "query-activities", "--components", "-a", "android.intent.action.MAIN", "-c", e)
	}
	out, errs, err := tv.Shell(ctx, strings.Join(lines, "; "))
	if err != nil {
		return nil, err
	}
	if pkgs := parseComponents(out); pkgs != nil {
		return pkgs, nil
	}
	if out, errs, err = tv.Shell(ctx, Line("pm", "list", "packages", "-3")); err != nil {
		return nil, err
	}
	pkgs := parsePackages(out)
	if pkgs == nil && textfmt.Strip(out+errs) != "" {
		return nil, failed("the TV didn't list its apps")
	}
	return pkgs, nil
}

// Apps is Launchable with names to show.
func Apps(ctx context.Context, tv TV, known map[string]string, entries ...string) ([]device.App, error) {
	pkgs, err := Launchable(ctx, tv, entries...)
	if err != nil {
		return nil, err
	}
	out := []device.App{}
	for _, p := range pkgs {
		out = append(out, device.App{ID: p, Name: Label(p, known)})
	}
	return out, nil
}

var wordGapRe = lazy.Pattern(`[_-]+`)

// Label is a name to show for a package: the one Rimokon knows, else one made from the
// package ("com.hbo.hbonow" is "Hbonow"): Android gives real labels only to code on the TV.
func Label(pkg string, known map[string]string) string {
	if l, ok := known[pkg]; ok {
		return l
	}
	parts := strings.Split(pkg, ".")
	last := parts[len(parts)-1]
	switch strings.ToLower(last) {
	case "tv", "android", "androidtv", "app", "leanback", "atv", "ott":
		if len(parts) > 2 {
			last = parts[len(parts)-2]
		}
	}
	last = wordGapRe.ReplaceAllString(last, " ")
	if last == "" {
		return ""
	}
	return strings.ToUpper(last[:1]) + last[1:]
}

var squashRe = lazy.Pattern(`[^a-z0-9+]`)

func squash(s string) string { return squashRe.ReplaceAllString(textfmt.Lower(s), "") }

// Find is the package among the installed apps that name means: the same package,
// else the only app with that name, else the only one whose name or package contains it.
// Names made from packages can repeat (com.a.player and org.b.player are both "Player"), so
// a name counts only when it's one app's. list is the command that lists them.
func Find(name string, installed []device.App, list string) (string, error) {
	want := squash(name)
	var same, has []string
	for _, a := range installed {
		if a.ID == name {
			return name, nil
		}
		if want == "" {
			continue
		}
		label := squash(a.Name)
		if label == want {
			same = append(same, a.ID)
		}
		if strings.Contains(label, want) || strings.Contains(squash(a.ID), want) {
			has = append(has, a.ID)
		}
	}
	hits := same
	if hits == nil {
		hits = has
	}
	switch len(hits) {
	case 0:
		return "", device.Errorf(device.ErrCantDo, fmt.Sprintf("no app called %s is installed on the TV (see: %s)", textfmt.Repr(name), list))
	case 1:
		return hits[0], nil
	}
	return "", device.Errorf(device.ErrCantDo, fmt.Sprintf("%s could be %s; give the package name", textfmt.Repr(name),
		strings.Join(hits[:min(6, len(hits))], ", ")))
}

func checkPackage(pkg string) error {
	if !Package.MatchString(pkg) {
		return failed("not a package name: " + textfmt.Repr(pkg))
	}
	return nil
}

// Installed says whether the TV has a package.
func Installed(ctx context.Context, tv TV, pkg string) (bool, error) {
	out, _, err := tv.Shell(ctx, Line("pm", "path", pkg))
	return strings.HasPrefix(textfmt.Strip(out), "package:"), err
}

// Stop closes an app, whatever it's doing.
func Stop(ctx context.Context, tv TV, pkg string) error {
	if err := checkPackage(pkg); err != nil {
		return err
	}
	_, _, err := tv.Shell(ctx, Line("am", "force-stop", pkg))
	return err
}

// Open opens an installed app at its entry in the TV's launcher: monkey sends it the intent, so no activity's name
// is needed. opened is false when it has no such entry. more are monkey's other options.
func Open(ctx context.Context, tv TV, pkg, entry string, more ...string) (opened bool, err error) {
	if err := checkPackage(pkg); err != nil {
		return false, err
	}
	words := append(append([]string{"monkey", "-p", pkg, "-c", entry}, more...), "1")
	out, errs, err := tv.Shell(ctx, Line(words...))
	if err != nil {
		return false, err
	}
	// "** No activities found to run, monkey aborted." (exit 0 or not)
	said := out + "\n" + errs
	return !strings.Contains(said, "No activities found") && !strings.Contains(said, "monkey aborted"), nil
}

var amErrorRe = lazy.Pattern(`(?m)^(?:Error|Exception|java\.lang\.)`)

// Refused says whether am couldn't start what it was asked to. It says so as an error, and still exits 0 on some
// versions.
func Refused(out, errs string) bool { return amErrorRe.MatchString(out) || amErrorRe.MatchString(errs) }

// View has one app open a link: pkg only, never whichever else would take it. opened is false when it didn't, and
// what the TV says then isn't passed on, as the link is in it.
func View(ctx context.Context, tv TV, link, pkg string) (opened bool, err error) {
	out, errs, err := tv.Private(ctx, Line("am", "start", "-a", "android.intent.action.VIEW", "-d", link, "-p", pkg))
	return err == nil && !Refused(out, errs), err
}

// ---------- the screen and text ----------

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// Screencap is the TV's screen as a PNG file. Protected video (Netflix, live TV, HDMI)
// comes out black.
func Screencap(ctx context.Context, tv TV) ([]byte, error) {
	b, err := tv.Bytes(ctx, "screencap -p")
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(b, pngMagic) {
		msg := "the TV didn't send a picture"
		if len(b) > 0 {
			msg += ": " + Clean(textfmt.DecodeReplace(b[:min(200, len(b))]))
		}
		return nil, failed(msg)
	}
	return b, nil
}

// Typeable says whether text can be typed as key presses: `input text` takes ASCII only.
func Typeable(text string) bool {
	for _, r := range text {
		if r < ' ' || r > '~' {
			return false
		}
	}
	return text != ""
}

// ASCIIOnly is said of a text that isn't Typeable.
const ASCIIOnly = "typing over adb takes plain ASCII letters, digits and punctuation only"

// Type types into the field with focus, as key presses (`input text`), which reads %s
// as a space: so that's how spaces go, and a "%s" the user typed is split between two
// calls ("%", then "s..."), so it can't turn into one.
func Type(ctx context.Context, tv TV, text string) error {
	if !Typeable(text) {
		return failed(ASCIIOnly)
	}
	for text != "" {
		part := text
		if i := strings.Index(text, "%s"); i >= 0 {
			part = text[:i+1]
		}
		text = text[len(part):]
		if _, _, err := tv.Private(ctx, Line("input", "text", strings.ReplaceAll(part, " ", "%s"))); err != nil {
			return err
		}
	}
	return nil
}
