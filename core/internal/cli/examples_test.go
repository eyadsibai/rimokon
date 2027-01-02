package cli

import (
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// otherTimes are the documents whose commands aren't held against this program's, each with its reason.
var otherTimes = []struct{ path, why string }{
	{"docs/design/", "plans and measurements: of commands as they were, and of some that were never made"},
	{"docs/release-notes/", "what a released version said"},
	{"docs/go-redesign.md", "history: the finished Go design"},
	{"docs/dependency-audit.md", "history: the audit from before the rename"},
}

// examplePages are the repository's documents, by path: all of them but otherTimes, so that a new guide
// is read from its first day.
func examplePages(t *testing.T) map[string]string {
	t.Helper()
	const root = "../../.."
	pages, left := map[string]string{}, map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, path)
		name = filepath.ToSlash(name)
		if entry.IsDir() {
			hidden := strings.HasPrefix(entry.Name(), ".") && name != "." && name != ".github"
			if hidden || slices.Contains([]string{"vendor", "testdata", "node_modules"}, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		form := strings.HasPrefix(name, ".github/ISSUE_TEMPLATE/") && strings.HasSuffix(name, ".yml")
		if !entry.Type().IsRegular() || !form && !slices.Contains([]string{".md", ".html"}, filepath.Ext(name)) {
			return nil
		}
		for _, other := range otherTimes {
			if name == other.path || strings.HasSuffix(other.path, "/") && strings.HasPrefix(name, other.path) {
				left[other.path] = true
				return nil
			}
		}
		text, err := os.ReadFile(path)
		pages[name] = string(text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range otherTimes {
		if !left[other.path] {
			t.Errorf("there is no %s any more: take it off the list", other.path)
		}
	}
	return pages
}

var (
	codeHTML  = regexp.MustCompile(`(?s)<(?:code|pre)\b[^>]*>(.*?)</(?:code|pre)>`)
	tagHTML   = regexp.MustCompile(`<[^>]*>`)
	codeBlock = regexp.MustCompile("(?ms)^ *```[a-z]*\n(.*?)^ *```")
	codeSpan  = regexp.MustCompile("`([^`\n]+)`")
	// A command starts a line of code, or follows a variable, another command, a quote or a bracket
	commandStart = regexp.MustCompile(`(^|\| |&& |-- |"|\()(?:[A-Z_]+=\S+ )*(?:rimokon|nix run \S+ --) (.*)`)
)

// examplesIn are the rimokon commands written out in a page.
func examplesIn(name, text string) []string {
	var code []string
	if strings.HasSuffix(name, ".html") {
		for _, m := range codeHTML.FindAllStringSubmatch(text, -1) {
			code = append(code, strings.Split(html.UnescapeString(tagHTML.ReplaceAllString(m[1], "")), "\n")...)
		}
	} else {
		text = codeBlock.ReplaceAllStringFunc(text, func(block string) string {
			code = append(code, strings.Split(codeBlock.FindStringSubmatch(block)[1], "\n")...)
			return ""
		})
		for _, m := range codeSpan.FindAllStringSubmatch(text, -1) {
			code = append(code, strings.ReplaceAll(m[1], `\|`, "|")) // as a table has it
		}
	}
	var out []string
	for _, line := range code {
		found := commandStart.FindStringSubmatch(strings.TrimPrefix(strings.TrimSpace(line), "$ "))
		for found != nil {
			example, end := found[2], map[string]string{`"`: `"`, "(": ")"}[found[1]]
			if found = commandStart.FindStringSubmatch(example); found != nil {
				example = strings.TrimSuffix(example, found[0])
			}
			if end != "" {
				example, _, _ = strings.Cut(example, end)
			}
			out = append(out, strings.TrimSpace(example))
		}
	}
	return out
}

var (
	literalText = regexp.MustCompile(`"[^"]*"|'[^']*'|<[^>]*>`)
	placeholder = regexp.MustCompile(`^(?:X|=?[A-Z][A-Z_-]*\S*|\.\.\.)$`)
	inBrackets  = regexp.MustCompile(`\[[^]]*\]`)
	// Other people's programs that an answer goes to. After any other | is another word of Rimokon's
	pipedInto = regexp.MustCompile(` \| (?:grep|jq|wl-copy)(?: .*)?$`)
)

// exampleWords are an example's words. What's literalText or <named> is X, and what follows two spaces
// or a # is about the command. Of [set <token>|gui] it has set|gui.
func exampleWords(example string) []string {
	example, _, _ = strings.Cut(literalText.ReplaceAllString(example, "X"), "  ")
	example, _, _ = strings.Cut(example, " #")
	example = pipedInto.ReplaceAllString(example, "")
	example = inBrackets.ReplaceAllStringFunc(example, func(group string) string {
		inner := strings.Trim(group, "[]")
		if strings.Contains(inner, "|") {
			var first []string
			for _, one := range strings.Split(inner, "|") {
				one, _, _ = strings.Cut(strings.TrimSpace(one), " ")
				first = append(first, one)
			}
			inner = strings.Join(first, "|")
		}
		return " " + inner + " "
	})
	example = strings.ReplaceAll(example, " | ", "|")
	var out []string
	for words := strings.Fields(example); len(words) > 0 && words[0] != "--"; words = words[1:] {
		if len(words) > 1 && slices.Contains([]string{"-t", "-s", "--tv", "--speaker"}, words[0]) {
			words = words[1:]
			continue
		}
		out = append(out, words[0])
	}
	return out
}

// unlistedOptions are options that work and that the help leaves out: LG's inputs by their IDs.
var unlistedOptions = map[string]string{"input": "--json --exact"}

// helpOf is all that the program's help says of a command.
func helpOf(command string) string {
	var out strings.Builder
	b := &beam{stdout: &out, stderr: &out}
	b.commandHelp([]string{"help", command})
	out.WriteString(helpDetails(command) + unlistedOptions[command])
	for _, help := range append(tvHelps(), allHelpText) {
		for _, line := range entriesOf(help, command) {
			out.WriteString(line)
		}
	}
	return out.String()
}

func tvHelps() []string {
	return []string{tvHelpText, samsungHelp, androidtvHelp, rokuHelp, cecHelp, dlnaHelp, chromecastHelp}
}

// entriesOf are the lines of help about rimokon tv <command>.
func entriesOf(help, command string) []string {
	var out []string
	on := false
	for line := range strings.Lines(help) {
		entry, ok := strings.CutPrefix(line, "  rimokon tv ")
		if ok {
			usage, _, _ := strings.Cut(entry, "  ")
			on = command == "tv" || slices.Contains(regexp.MustCompile(`[a-z-]+`).FindAllString(usage, -1), command)
		} else if !strings.HasPrefix(line, "     ") {
			on = false
		}
		if on {
			out = append(out, line)
		}
	}
	return out
}

// helpUsages are the commands that each of the program's own helps writes out, word by word: "speaker
// power on|off" is speaker power on, and speaker power off.
var helpUsages = sync.OnceValue(func() (helps [][][]string) {
	// The caster's and the screen's help have the names of programs of their own
	caster := strings.ReplaceAll(helpFile("caster/usage.txt"), "\n  cast ", "\n  rimokon cast ")
	screen := strings.ReplaceAll(helpFile("screen/help.txt"), "\n  tv-screen ", "\n  rimokon screen ")
	for _, help := range append(tvHelps(), allHelpText, libraryHelp, caster, screen) {
		var usages [][]string
		for line := range strings.Lines(help) {
			usage, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), "  rimokon ")
			if !ok {
				continue
			}
			usage, _, _ = strings.Cut(usage, "  ")
			program := regexp.MustCompile(`^(?:(?:tv|cast|library|screen) )?`).FindString(usage)
			for _, one := range strings.Split(strings.TrimPrefix(usage, program), " | ") {
				usages = append(usages, spelledOut(program+one)...)
			}
		}
		helps = append(helps, usages)
	}
	var topics [][]string
	for _, topic := range helpTopics() {
		topics = append(topics, []string{"help", topic})
	}
	return append(helps, topics)
})

// anyWord is a name, a number or a text that a help leaves to the reader.
const anyWord = "*"

var (
	usageWord = regexp.MustCompile(`\[[^]]*\]|\S+`)
	plainWord = regexp.MustCompile(`^[a-z][a-z-]*$`)
	// What the helps leave to the reader in small letters, outside <>
	toFillIn = []string{"ip", "secs", "file", "n", "name"}
)

// spelledOut are the commands that a usage is short for, each up to its first option.
func spelledOut(usage string) (out [][]string) {
	var parts [][]string
	for _, word := range usageWord.FindAllString(usage, -1) {
		part := strings.Split(strings.Trim(word, "[]"), "|")
		switch {
		case strings.HasPrefix(word, "<"):
			part = []string{anyWord}
		case strings.HasPrefix(word, "[-"): // an option, maybe with its value
			part = []string{""}
		case strings.HasPrefix(word, "["):
			part = append(part, "")
		}
		parts = append(parts, part)
	}
	for _, line := range oneOfEach(parts) {
		var words []string
		for i, word := range strings.Fields(line) {
			if i > 0 && strings.HasPrefix(word, "-") {
				break
			}
			if i > 0 && (!plainWord.MatchString(word) || slices.Contains(toFillIn, word)) {
				word = anyWord
			}
			words = append(words, word)
		}
		if len(words) > 0 {
			out = append(out, words)
		}
	}
	return out
}

func oneOfEach(parts [][]string) []string {
	lines := []string{""}
	for _, part := range parts {
		var longer []string
		for _, line := range lines {
			for _, words := range part {
				longer = append(longer, line+" "+words)
			}
		}
		lines = longer
	}
	return lines
}

// unknownWords are an example's words up to the first that no help of the program has there: "" when one
// has them all.
func unknownWords(example []string) string {
	var parts [][]string
	for _, word := range example {
		parts = append(parts, strings.Split(word, "|"))
	}
	for _, line := range oneOfEach(parts) {
		words, known := strings.Fields(line), 0
		for _, usages := range helpUsages() {
			known = max(known, knownWords(usages, words))
		}
		if known < len(words) {
			return strings.Join(words[:known+1], " ")
		}
	}
	return ""
}

// knownWords is how many of these words, from the first, one help's usages have in their places. They're
// followed up to the first option, as what comes after it could be its value.
func knownWords(usages [][]string, words []string) int {
	for i, word := range words {
		if i > 0 && strings.HasPrefix(word, "-") {
			break
		}
		var same, open [][]string
		others := false // whether the program has other words of its own here
		for _, usage := range usages {
			at := ""
			if i < len(usage) {
				at = usage[i]
			} else if usage[len(usage)-1] == anyWord {
				at = anyWord // a text can have more words
			}
			switch at {
			case word:
				same = append(same, usage)
			case anyWord:
				open = append(open, usage)
			case "":
			default:
				others = true
			}
		}
		// Where it has, a name is one that the pages have: any slip could be a name
		name := len(open) > 0 && (!others || slices.Contains(exampleNames, word))
		if len(same) == 0 && plainWord.MatchString(word) && !name {
			return i
		}
		if usages = same; len(same) == 0 {
			usages = open
		}
		if len(usages) == 0 {
			break // NAME, X or a number where the help has words: it can't be told
		}
	}
	return len(words)
}

// exampleNames are the names that the pages' examples have: a TV, a scene and a folder.
var exampleNames = []string{"bedroom", "movie", "photos"}

// exampleProblem says why an example wouldn't work: "" if it would.
func exampleProblem(words []string) string {
	if len(words) == 0 {
		return ""
	}
	if placeholder.MatchString(words[0]) || slices.Contains(exampleNames, words[0]) {
		if len(words) > 1 && strings.HasPrefix(words[1], "-") {
			return "" // rimokon ... --window: any command
		}
		return exampleProblem(words[1:])
	}
	if words[0] == "explain" && len(words) > 1 {
		return exampleProblem(slices.DeleteFunc(slices.Clone(words[1:]), func(word string) bool { return word == "--json" }))
	}
	for _, command := range strings.Split(words[0], "|") {
		if !isCommand(command) && !slices.Contains([]string{"--complete", "--widget-status", "--widget-migrate", "--sleep-timer"}, command) {
			return "there is no rimokon " + command
		}
		help, rest := helpOf(command), words[1:]
		if command == "--widget-migrate" || command == "help" {
			help += allHelpText
		}
		if unknown := unknownWords(append([]string{command}, rest...)); unknown != "" {
			return "there is no rimokon " + unknown
		}
		if command == "tv" && len(rest) > 0 {
			for _, sub := range strings.Split(rest[0], "|") {
				help += helpOf(sub)
			}
		}
		for _, word := range rest {
			for _, option := range strings.Split(word, "|") {
				option, _, _ = strings.Cut(option, "=")
				if strings.HasPrefix(option, "--") && option != "--help" && !regexp.MustCompile(regexp.QuoteMeta(option)+`(?:[^a-z-]|$)`).MatchString(help) {
					return "the help of rimokon " + command + " has no " + option
				}
			}
		}
	}
	return ""
}

// Every command that the repository's documents write out is one the program has, with the words and
// the options its help tells of. In a release's source that's the release's commands; between
// releases the website is published from main, and can be ahead of them.
func TestExamplesWork(t *testing.T) {
	pages := examplePages(t)
	for _, problem := range exampleProblems(pages) {
		t.Error(problem)
	}
	for name, least := range map[string]int{"README.md": 60, "docs/using-beam.md": 350, "skills/rimokon/SKILL.md": 150, "site/index.html": 60,
		"site/tv/lg.html": 20, "CONTRIBUTING.md": 30, "extension/README.md": 15} {
		if found := len(examplesIn(name, pages[name])); found < least {
			t.Errorf("%s: only %d examples were found", name, found)
		}
	}
}

func exampleProblems(pages map[string]string) (problems []string) {
	for name, text := range pages {
		for _, example := range examplesIn(name, text) {
			if problem := exampleProblem(exampleWords(example)); problem != "" {
				problems = append(problems, fmt.Sprintf("%s: rimokon %s: %s", name, example, problem))
			}
		}
	}
	return problems
}

// A wrong command is found in whichever document it's written.
func TestEveryDocumentsExamplesAreRead(t *testing.T) {
	pages := examplePages(t)
	for name, text := range pages {
		planted := "\n\n`rimokon statsu`\n"
		if strings.HasSuffix(name, ".html") {
			planted = "<code>rimokon statsu</code>"
		}
		got := exampleProblems(map[string]string{name: text + planted})
		if want := name + ": rimokon statsu: there is no rimokon statsu"; !slices.Equal(got, []string{want}) {
			t.Errorf("rimokon statsu, planted in %s: it found %q", name, got)
		}
	}
	for _, name := range strings.Fields("README.md CONTRIBUTING.md SECURITY.md core/DRIVERS.md core/cmd/rimokon-e2e-real/README.md docs/design.md " +
		"docs/performance.md extension/README.md extension/options.html raycast/README.md .github/ISSUE_TEMPLATE/bug_report.yml") {
		if _, ok := pages[name]; !ok {
			t.Errorf("%s isn't read", name)
		}
	}
}

func TestExamplesThatWouldNotWork(t *testing.T) {
	for _, c := range []struct{ name, page, problem string }{
		{"a.md", "Run `rimokon frobnicate`.", "there is no rimokon frobnicate"},
		{"a.md", "```sh\n$ rimokon statsu --json\n```", "there is no rimokon statsu"},
		{"a.html", "<code>rimokon demos</code>", "there is no rimokon demos"},
		{"a.html", "<pre>rimokon -t <span>den</span> tv blink</pre>", "there is no rimokon tv blink"},
		{"a.md", "`rimokon bedroom vool 20`", "there is no rimokon vool"},
		{"a.md", "`rimokon -t =living explain vool 20`", "there is no rimokon vool"},
		{"a.md", "`rimokon explain --json vool 20`", "there is no rimokon vool"},
		{"a.md", "`rimokon NAME offf`", "there is no rimokon offf"},
		{"a.md", "`rimokon tvs | speekers`", "there is no rimokon speekers"},
		{"a.md", "`rimokon cast rezume`", "there is no rimokon cast rezume"},
		{"a.md", "`rimokon cast recent enabel`", "there is no rimokon cast recent enabel"},
		{"a.md", "`rimokon library brows`", "there is no rimokon library brows"},
		{"a.md", "`rimokon screen on|of`", "there is no rimokon screen of"},
		{"a.md", "`rimokon screen audio tb`", "there is no rimokon screen audio tb"},
		{"a.md", "`rimokon present nxt`", "there is no rimokon present nxt"},
		{"a.md", "| `rimokon present next\\|prv\\|N` |", "there is no rimokon present prv"},
		{"a.md", "`rimokon shows ad family`", "there is no rimokon shows ad"},
		{"a.md", "`rimokon activity stpo`", "there is no rimokon activity stpo"},
		{"a.md", "`rimokon mqtt revew`", "there is no rimokon mqtt revew"},
		{"a.md", "`rimokon youtube serch cats`", "there is no rimokon youtube serch"},
		{"a.md", "`rimokon vol upp`", "there is no rimokon vol upp"},
		{"a.md", "`rimokon speaker power of`", "there is no rimokon speaker power of"},
		{"a.md", "`rimokon schedule add dayly 23:00`", "there is no rimokon schedule add dayly"},
		{"a.md", "`rimokon devmode [renew|staus|set <token>|gui]`", "there is no rimokon devmode staus"},
		{"a.md", "`rimokon help presnt`", "there is no rimokon help presnt"},
		{"a.md", "`rimokon on bedroom`", "there is no rimokon on bedroom"}, // the current TV would come on
		{"a.md", "`rimokon cast --planned <file>`", "the help of rimokon cast has no --planned"},
		{"a.md", "`rimokon status [--jsn]  what's on`", "the help of rimokon status has no --jsn"},
		{"a.md", "`rimokon status --jsn | jq .tv`", "the help of rimokon status has no --jsn"},
		{"a.md", "`rimokon status | jqq .tv`", "there is no rimokon jqq"},
		// Not at the start of their line
		{"a.md", "`RIMOKON_TV=den rimokon vool 20`", "there is no rimokon vool"},
		{"a.md", "```sh\nprintf '%s\\n' \"$TEXT\" | rimokon -t den notfy --stdin\n```", "there is no rimokon notfy"},
		{"a.md", "`bind(\"SUPER + P\", \"rimokon palete\")`", "there is no rimokon palete"},
		{"a.md", "```\nrimokon app <name>   open an app\n  (rimokon ap netflix)\n```", "there is no rimokon ap"},
		{"a.html", "<pre>nix run github:eyadsibai/rimokon -- setpu</pre>", "there is no rimokon setpu"},
	} {
		if got := exampleProblems(map[string]string{c.name: c.page}); len(got) != 1 || !strings.HasSuffix(got[0], ": "+c.problem) {
			t.Errorf("%s: %q, want %q", c.page, got, c.problem)
		}
	}
	for _, example := range []string{"bedroom off", "off --in 45m", "movie", "-s avr vol -35.5dB", "cast movie.mkv", "cast ~/Music/album",
		"type -- --help", "version | --version  installed Rimokon version", "tv seek 42:00", "web --port=8080", "... --window",
		"activity movie --plan", "activity forget 3f2a", "present bedroom talk.pdf", "present living,den ~/album", "present 12", "shows add family",
		"youtube search cats and dogs", "youtube dQw4w9WgXcQ", "sound-mode night_sound", "schedule add weekdays 23:00 --zone Europe/London off", "tv input box",
		"link none", "setup 192.0.2.20", "help cast", "agents install claude codex", "cast add a.mkv b.mkv", "-t den screen audio local", "shot - | wl-copy", "-t =den status --json | jq '.tv | {app, app_name}'"} {
		if problem := exampleProblem(exampleWords(example)); problem != "" {
			t.Errorf("rimokon %s: %s", example, problem)
		}
	}
}

// The command reference has every command of the program: a new one can't be forgotten there.
func TestTheGuideHasEveryCommand(t *testing.T) {
	const guide = "docs/using-beam.md"
	text := examplePages(t)[guide]
	has := map[string]bool{}
	for _, example := range examplesIn(guide, text) {
		for _, word := range exampleWords(example) {
			for _, one := range strings.Split(word, "|") {
				has[one] = true
			}
		}
	}
	for _, m := range codeSpan.FindAllStringSubmatch(text, -1) {
		has[m[1]] = true // one of a row: `rimokon on`, `off`, `vol`
	}
	for _, command := range names(helpCatalog) {
		if !has[command] {
			t.Errorf("%s has no rimokon %s", guide, command)
		}
	}
}

var (
	// In what a package says, a command stands among other words: it ends where the sentence goes on.
	hintedCommand = regexp.MustCompile(`(?m)(?:(?:^|[\s(:=])rimokon|/bin/\w+) `)
	sentenceOn    = regexp.MustCompile(`[,.;()\n]|  |\b(?:and|as|if|in|instead|or|so|to)\b`)
)

// hintsIn are the commands that a package's own text tells people to run. Its comments tell them nothing.
func hintsIn(text string) (out []string) {
	text = regexp.MustCompile(`(?m)^\s*#.*$`).ReplaceAllString(text, "")
	for _, at := range hintedCommand.FindAllStringIndex(text, -1) {
		command := sentenceOn.Split(text[at[1]:], 2)[0]
		if command = strings.TrimSpace(command); command != "" {
			out = append(out, command)
		}
	}
	return out
}

// What the packages say after an installation, and what their menu entries and services start, are commands
// that the program has.
func TestThePackagesHintsWork(t *testing.T) {
	for file, least := range map[string]int{
		"packaging/homebrew/Formula/rimokon.rb": 2, "packaging/aur/rimokon.install": 5,
		".local/share/applications/rimokon.desktop": 2, "examples/systemd/rimokon-mpris.service": 1,
		"examples/systemd/lgtv-devmode-renew.service": 1,
	} {
		text, err := os.ReadFile(filepath.Join("../../..", file))
		if err != nil {
			t.Fatal(err)
		}
		hints := hintsIn(string(text))
		if len(hints) < least {
			t.Errorf("%s: only %q were found", file, hints)
		}
		for _, hint := range hints {
			if problem := exampleProblem(exampleWords(hint)); problem != "" {
				t.Errorf("%s: rimokon %s: %s", file, hint, problem)
			}
		}
	}
	for text, problem := range map[string]string{
		"==> Set up your TV:   rimokon setup (on Omarchy it also offers a remote)": "",
		"allow rimokon so the TV can fetch the file":                               "",
		"Run rimokon menu install as your normal user.":                            "",
		"==> Windows: rimokon remote --window, rimokon cast --window (needs qs)":   "",
		"ExecStart=%h/.local/bin/rimokon mpris":                                    "",
		"    # The old formula brought rimokon too\n":                              "",
		"  rimokon setpu\n":                                                          "there is no rimokon setpu",
		"# Once installed:\n  rimokon setpu\n":                                       "there is no rimokon setpu",
		"Run rimokon menu instal as your normal user.":                               "there is no rimokon menu instal",
		"==> Windows: rimokon remote --window, rimokon cast --windows (needs qs)":    "the help of rimokon cast has no --windows",
		"save the token first (rimokon devmode fetsh, or rimokon devmode set TOKEN)": "there is no rimokon devmode fetsh",
		"ExecStart=%h/.local/bin/rimokon mprsi":                                      "there is no rimokon mprsi",
	} {
		var got string
		for _, hint := range hintsIn(text) {
			got += exampleProblem(exampleWords(hint))
		}
		if got != problem {
			t.Errorf("%q: %q, want %q", text, got, problem)
		}
	}
}
