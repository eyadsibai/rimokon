package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// Settings are plain values: each line of the learned file and the config is blank, a comment,
// or NAME=value with the value written out (quoted or not). Rimokon reads them and never runs
// them as shell, so a line that a shell would make something of (a $NAME, a $(command), a
// backtick, a \ escape, a command, two settings on a line) stops every command that reads them,
// with the file, the line and how to write it plainly.

// NotPlain is a settings line that isn't a plain value: Path's line Line, and Why.
type NotPlain struct {
	Path string
	Line int
	Why  string
}

func (e NotPlain) Error() string { return fmt.Sprintf("%s:%d: %s", e.Path, e.Line, e.Why) }

// Renamed is what the line has by its name until v0.14.0, and its name now; "" when it's something else.
func (e NotPlain) Renamed() string {
	for _, do := range []string{moveRenames, writeThat} {
		if what, is := strings.CutSuffix(e.Why, do); is {
			return what
		}
	}
	return ""
}

// ForLog identifies the line without including its settings or the suggested value.
func (e NotPlain) ForLog() string {
	if e.Renamed() != "" {
		return fmt.Sprintf("line %d of the settings has an old name", e.Line)
	}
	if strings.HasPrefix(e.Why, "invalid TOML settings") || strings.HasPrefix(e.Why, "invalid or unknown TOML setting") {
		return fmt.Sprintf("line %d of config.toml is invalid TOML", e.Line)
	}
	if strings.HasPrefix(e.Why, aMissing) {
		return fmt.Sprintf("line %d of config.toml needs a setting that isn't there", e.Line)
	}
	return fmt.Sprintf("line %d of the settings isn't a plain value", e.Line)
}

// aMissing begins the reason of a line in config.toml that needs a setting which isn't there; its name follows.
const aMissing = "missing TOML setting "

// RedactSettingValuesEnv is set for commands whose diagnostic may reach a remote or journal.
// It asks for a correction without the resolved setting value.
const RedactSettingValuesEnv = "RIMOKON_CORE_REDACT_SETTING_VALUES"

const (
	notRun      = "settings are plain values, which Rimokon doesn't run as shell"
	notALine    = "settings are plain NAME=value lines, comments and blank lines, which Rimokon doesn't run as shell; this one isn't"
	writeItOut  = notRun + ": write the value out, as %s=value"
	writeItAs   = notRun + ": write it as %s"
	theEnvs     = notRun + ": %s is the environment's, not a setting; set it there instead"
	notASetting = notRun + ": %s isn't a setting, as settings' names are in capitals (RIMOKON_CAST_HWENC): remove the line"
	proxyCase   = notRun + ": %s is read in small letters or in capitals: write it as %s or %s"
	aBOM        = "a byte order mark starts the file, which makes its first line no setting: save it without one"
	oldName     = "%s is called %s now"
	moveRenames = ": rimokon settings move changes the names in this file"
	writeThat   = ": write that instead"
)

// startsAssignment is a line that sets NAME, whatever comes after the =.
var startsAssignment = lazy.Pattern(`^[ \t]*(?:export[ \t]+)?([A-Za-z_][A-Za-z0-9_]*)=`)

// Plain says the first line of the learned file and then the config that isn't a plain value.
// A file that isn't there has none.
func Plain() error {
	_, err := ReadDispatchSettings()
	return err
}

// firstNotPlain is the first line of a settings file's text that isn't a plain value (counted
// from 0), and why; "" when there's none. The values of those before it are put in values.
func firstNotPlain(text string, values map[string]string) (int, string) {
	for i, l := range linesAsRead(text) {
		if why := plainWhy(l, values); why != "" {
			return i, why
		}
	}
	return -1, ""
}

// linesAsRead treats CRLF and a lone CR as line endings. Reading and editing must agree
// on where each setting ends.
func linesAsRead(text string) []string {
	return strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
}

// plainWhy is why the line l isn't a plain setting, "" when it is one (or blank, or a
// comment): its value, then, is in values.
func plainWhy(l string, values map[string]string) string {
	key, uses, ok := plainLine(l)
	if strings.HasPrefix(l, "\ufeff") {
		return aBOM
	}
	if m := startsAssignment.FindStringSubmatch(l); m != nil {
		if now := naming.NewVariable(m[1]); now != "" {
			return fmt.Sprintf(oldName, m[1], now) + moveRenames
		}
	}
	if !ok {
		m := startsAssignment.FindStringSubmatch(l)
		// NAME=~/x: a shell writes the home folder there, as for $HOME (~bob's isn't known)
		if m != nil && (strings.HasPrefix(l[len(m[0]):], "~/") || l[len(m[0]):] == "~" ||
			strings.HasPrefix(l[len(m[0]):], "~ ") || strings.HasPrefix(l[len(m[0]):], "~\t")) {
			return plainWhy(m[0]+"$HOME"+l[len(m[0])+1:], values)
		}
		switch {
		case m != nil && shellNames.MatchString(m[1]): // what a shell, or what it runs, goes by
			return fmt.Sprintf(theEnvs, m[1])
		case m != nil && aProxy.MatchString(m[1]) && !plainName.MatchString(m[1]): // Https_Proxy
			return fmt.Sprintf(proxyCase, m[1], strings.ToLower(m[1]), strings.ToUpper(m[1]))
		case m != nil && !plainName.MatchString(m[1]): // a shell's own variable, size=1920x1080
			return fmt.Sprintf(notASetting, m[1])
		case m != nil && (strings.ContainsAny(l, "$`") || strings.HasPrefix(l[len(m[0]):], "~")):
			return fmt.Sprintf(writeItOut, m[1])
		}
		return notALine
	}
	if key == "" {
		return ""
	}
	_, raw, _ := assignment([]rune(l))
	known := true
	words, err := shellWordsWith(raw, func(v string) string {
		if value, set := values[v]; set {
			return value
		}
		if value, there := os.LookupEnv(v); there && above.MatchString(v) {
			return value
		}
		known = false
		return ""
	})
	if err != nil || len(words) > 1 {
		return notALine
	}
	value := strings.Join(words, "")
	values[key] = value
	if len(uses) == 0 && !escapes(raw) {
		return ""
	}
	if plain, ok := plainForm(value); known && ok && os.Getenv(RedactSettingValuesEnv) != "1" {
		return fmt.Sprintf(writeItAs, key+"="+plain)
	}
	return fmt.Sprintf(writeItOut, key)
}

// escapes says whether a value has a \ outside single quotes: an escape, to a shell.
// For a validated assignment, the first unquoted blank ends the value. The rest is a comment.
func escapes(value []rune) bool {
	quote := rune(0)
	for _, c := range value {
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case quote == 0 && (c == ' ' || c == '\t'):
			return false
		case c == '\\':
			return true
		case c == '"' && quote == '"':
			quote = 0
		case c == '"':
			quote = c
		case c == '\'' && quote == 0:
			quote = c
		}
	}
	return false
}

// plainForm is value as a plain setting writes it: bare, or in double or single quotes. ok is
// false for one no quotes can hold plainly.
func plainForm(value string) (string, bool) {
	bare := value != "" && value[0] != '#'
	for i := 0; i < len(value); i++ {
		if c := value[i]; !(isAlpha(c) || c >= '0' && c <= '9' || strings.IndexByte("_./:,@%+=-", c) >= 0) {
			bare = false
		}
	}
	switch {
	case bare:
		return value, true
	case strings.ContainsAny(value, lineEnds+"\n"):
		return "", false
	case !strings.ContainsAny(value, "\"$`\\"):
		return `"` + value + `"`, true
	case !strings.Contains(value, "'"):
		return "'" + value + "'", true
	}
	return "", false
}
