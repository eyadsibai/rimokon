package ci

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// Beam is called Rimokon since v0.13.0 (docs/design/rename-rimokon.md), and the documents say
// so. These are the places that still say Beam, each with its reason. An entry that nothing
// needs any more fails the test, so the list only gets shorter.

// oldNameDocuments still say Beam all over.
var oldNameDocuments = []struct{ file, why string }{
	{"docs/dependency-audit.md", "history: the audit from before the rename"},
	{"docs/go-redesign.md", "history: the finished Go design"},
	{"docs/design/config-toml.md", "history: a finished design"},
	{"docs/design/daemon-185-measurements.md", "history: finished measurements"},
	{"docs/design/refactor-613.md", "history: an approved plan"},
	{"docs/design/remote-controls.md", "history: the approved v0.12 design"},
	{"docs/design/roku.md", "history: a proposal from before the Go redesign"},
	{"docs/design/rename-rimokon.md", "the plan for the rename itself: it's about both names"},
	{"docs/release-notes/v0.11.0.md", "history: what a released version said"},
	{"docs/release-notes/v0.12.0.md", "history: what a released version said"},
	{"core/DRIVERS.md", "until the code has the new name (#737): it quotes the code"},
	{"core/internal/sim/cast/testdata/provenance.md", "history: where a test's data came from"},
	{"core/internal/shared/apps/ucdgen/README.md", "until the code has the new name (#737): the module's path"},
}

// oldNamePhrases may say Beam in one document, or in any (file is ""). The words are a regular
// expression, matched as written: capitals count.
var oldNamePhrases = []struct{ file, words, why string }{
	// What people see when they come from Beam, or from v0.13, which still knew its names
	{"README.md", "or from Beam, as Rimokon was called before", "points people who had Beam to the update steps"},
	{"docs/install.md", `Rimokon was called Beam until v0\.13\.0`, "says what happened to the name"},
	{"docs/install.md", "these two are `beam tv off --cancel`|disable --now beam-mpris\\.service|user/beam-mpris\\.service", "what to stop before the update, and a copy to remove after it"},
	{"docs/install.md", "The old ones run `beam`|The old one runs `beam`", "files for LG's Developer Mode that people copied, and the rows in Omarchy's menu"},
	{"docs/install.md", "remove `beam-tv-bin` or `beam-tv`|package `beam-tv` to|`brew uninstall --cask beam`", "the packages people take out"},
	{"docs/install.md", "turns `beam-tv`, and the menu-bar app `beam`, into `rimokon`|brew migrate --cask eyadsibai/tap/beam|have it as `beam`", "the packages that Homebrew gives the new name"},
	{"docs/install.md", "(?m)^.*`~/\\.config/beam`, `~/\\.local/state/beam` and `~/\\.cache/beam`.*$", "the folders that settings move renames"},
	{"docs/install.md", "(?m)^\\| `[^|]*beam[^|]*\\||every other `BEAM_\\.\\.\\.`|`BEAM_TV`|`BEAM_SONOS`", "the table of old names and new ones"},
	{"docs/install.md", `plugin uninstall beam@beam-tv`, "the plugin people take out"},
	{"docs/install.md", "Remove the folder `beam` from the agent's skills|if its settings start `beam`", "the skill and the command that an AI agent or app may still have"},
	{"docs/install.md", "tv\\.beam\\.Beam", "the Mac app keeps its bundle id, or its settings and permissions would be lost"},
	{"skills/rimokon/SKILL.md", "a `beam` command instead", "an agent may find an older version"},
	{"docs/install.md", `nix profile remove beam-tv`, "the package people take out"},
	{"docs/install.md", `eyad\.beam`, "the old bar widget, and how to replace it"},
	{"docs/install.md", `remove Beam in System Settings`, "the login item the Mac keeps"},
	{"docs/release-notes/v0.13.0.md", `Beam is now \*\*Rimokon\*\*`, "says what happened to the name"},
	{"docs/release-notes/v0.13.0.md", "`beam` command still works", "the old command works for now"},
	{"docs/release-notes/v0.13.0.md", "`beam-tv` formula and the `beam` cask", "the old packages, which stay and get updates"},
	{"docs/release-notes/v0.13.0.md", "`beam-tv` and `beam-tv-bin` packages", "the old AUR packages, which stay and get updates"},
	{"docs/release-notes/v0.13.0.md", "`beam version` now starts|instead of `beam_tv`", "what a script can notice"},
	{"docs/release-notes/v0.13.0.md", `brew uninstall (--cask beam|--formula --force beam-tv)`, "the packages people take out"},
	{"docs/release-notes/v0.13.0.md", `nix profile remove beam-tv`, "the package people take out"},
	{"docs/release-notes/v0.13.0.md", `omarchy plugin update eyad\.beam`, "the bar widget people have"},
	{"docs/release-notes/v0.13.0.md", `remove Beam in System Settings`, "the login item the Mac keeps"},
	{"docs/release-notes/v0.13.0.md", `still says "Beam"`, "Samsung TVs know this computer by that name"},
	{"docs/install.md", `is still called "Beam"`, "Samsung and Android TVs, Plex and Jellyfin know this computer by that name"},
	{"docs/design.md", `extension/icons/beam-`, "the icon files keep their names"},
	{"docs/configuration.md", "(?m)^\\| `BEAM_[A-Z_]+(<name>)?` \\|", "the plain settings file from before v0.11 has these names"},
	{"docs/using-beam.md", `remove \*\*Beam\*\*|before Beam became Rimokon`, "Samsung TVs know this computer by that name"},
	{"docs/omarchy-and-mac.md", `eyad\.beam`, "the old bar widget, to be replaced"},
	{"docs/omarchy-and-mac.md", `tv\.beam\.Beam`, "the Mac app keeps its bundle id, or its settings and permissions would be lost"},
	{"docs/troubleshooting.md", `remove \*\*Beam\*\*`, "Samsung TVs know this computer by that name"},
	{"skills/rimokon/SKILL.md", `remove Beam from its Device List`, "Samsung TVs know this computer by that name"},
	{"skills/rimokon/SKILL.md", "formerly `beam`", "so an agent finds the skill when someone says beam"},

	// Names of real files and settings, which the code changes later (#737)
	{"packaging/aur/README.md", `beam-tv, beam-tv-bin and beam-tv-git|check-upgrade\.sh takes beam-tv-bin`, "the packages that these take the place of"},
	{"", `using-beam\.md`, "this guide's file name: released versions link to it"},
	{"CONTRIBUTING.md", `called Beam until v0\.13\.0|a document says Beam`, "says what happened to the name, and what this check does"},
	{"docs/install.md", `tv\.beam\.devmode-renew`, "the old launch agent, to be taken out"},
	{"extension/README.md", `'beam_send'`, "the bookmarklet's window, as people have it saved"},
	{"CONTRIBUTING.md", `BeamLog`, "a name in the code"},
	{"core/cmd/rimokon-e2e-real/README.md", `<beam or tv>`, "what the timing checks print"},
	{"CONTRIBUTING.md", `beam-tv-emulator|beam-atv-emulator`, "the emulators' folders"},
	{"", `RIMOKON_E2E_BEAM\b`, "the real-TV checks' setting for the program to test"},
}

// oldNameProblems is every line of the documents that says Beam without being allowed to, and
// every entry of the lists that allows nothing.
func oldNameProblems(documents map[string]string) []string {
	var problems []string
	whole := map[string]bool{}
	for _, d := range oldNameDocuments {
		whole[d.file] = true
		if !strings.Contains(strings.ToLower(documents[d.file]), "beam") {
			problems = append(problems, fmt.Sprintf("%s doesn't say Beam any more: take it off the list (%s)", d.file, d.why))
		}
	}
	used := make([]bool, len(oldNamePhrases))
	for file, text := range documents {
		if whole[file] {
			continue
		}
		left := text
		for i, p := range oldNamePhrases {
			if p.file != "" && p.file != file {
				continue
			}
			words := regexp.MustCompile(p.words)
			used[i] = used[i] || strings.Contains(strings.ToLower(strings.Join(words.FindAllString(text, -1), " ")), "beam")
			left = words.ReplaceAllString(left, "")
		}
		lines := strings.Split(text, "\n")
		for i, line := range strings.Split(left, "\n") {
			if strings.Contains(strings.ToLower(line), "beam") {
				problems = append(problems, fmt.Sprintf("%s:%d says Beam: write Rimokon, or add the words to oldNamePhrases with the reason\n\t%s", file, i+1, lines[i]))
			}
		}
	}
	for i, p := range oldNamePhrases {
		if !used[i] {
			problems = append(problems, fmt.Sprintf("%q in %q allows no Beam any more: take it off the list (%s)", p.words, p.file, p.why))
		}
	}
	slices.Sort(problems)
	return problems
}

// oldNameDocs is what the repo's own documents say, by path: its Markdown, and the forms on GitHub that
// people fill in to report something.
func oldNameDocs(t *testing.T) map[string]string {
	t.Helper()
	root := packagingRoot(t)
	paths, err := noPythonPaths(root)
	if err != nil {
		t.Fatal(err)
	}
	documents := map[string]string{}
	for _, path := range paths {
		if (strings.HasSuffix(path, ".md") || strings.HasPrefix(path, ".github/ISSUE_TEMPLATE/")) && !strings.HasPrefix(path, "core/vendor/") {
			documents[path] = packagingRead(t, filepath.Join(root, path))
		}
	}
	return documents
}

func TestDocumentsSayRimokon(t *testing.T) {
	for _, problem := range oldNameProblems(oldNameDocs(t)) {
		t.Error(problem)
	}
}

// aVariable is a word that looks like a variable's name.
var aVariable = regexp.MustCompile(`\b[A-Z][A-Z0-9]*_[A-Z0-9_]+`)

// refusedVariable is the first variable in a line that stops Rimokon, and what it's called now; "" when
// there's none. The program's own list decides.
func refusedVariable(line string) (old, now string) {
	for _, name := range aVariable.FindAllString(line, -1) {
		if now := naming.NewVariable(name); now != "" {
			return name, now
		}
	}
	return "", ""
}

// Whoever does what a guide says mustn't be refused for it. (Two tables have the old names in their first
// column, beside the new ones.)
func TestGuidesNameNoVariableThatRimokonRefuses(t *testing.T) {
	history := regexp.MustCompile(`^docs/(design|release-notes)/`)
	oldColumn := regexp.MustCompile("(?m)^\\| `[^|\n]*\\|")
	for file, text := range oldNameDocs(t) {
		if history.MatchString(file) || slices.ContainsFunc(oldNameDocuments, func(d struct{ file, why string }) bool { return d.file == file }) {
			continue
		}
		if file == "docs/configuration.md" || file == "docs/install.md" {
			text = oldColumn.ReplaceAllString(text, "")
		}
		for i, line := range strings.Split(text, "\n") {
			if old, now := refusedVariable(line); old != "" {
				t.Errorf("%s:%d says %s, which stops Rimokon: it's %s now", file, i+1, old, now)
			}
		}
	}
	if old, now := refusedVariable("Set `BEAM_TV=den`, or RIMOKON_TV."); old != "BEAM_TV" || now != "RIMOKON_TV" {
		t.Errorf("a planted BEAM_TV was taken for %q, now %q", old, now)
	}
}

func TestDocumentsOldNameCheckFindsAPlantedBeam(t *testing.T) {
	for _, tc := range []struct{ name, file, add, want string }{
		{"the name", "README.md", "Beam plays films.", "README.md:"},
		{"the command", "docs/troubleshooting.md", "Run `beam doctor`.", "docs/troubleshooting.md:"},
		{"a variable people set", "docs/install.md", "Set BEAM_TV=den.", "docs/install.md:"},
		{"the old address", "SECURITY.md", "https://github.com/eyadsibai/beam-tv", "SECURITY.md:"},
		{"beside words that may say it", "README.md", ", or from Beam, as Rimokon was called before Beam is here.", "README.md:"},
		{"words another document may say", "README.md", "Beam is now called Rimokon", "README.md:"},
		{"a new document", "docs/new.md", "# Beam", "docs/new.md:"},
		{"a form to report something with", ".github/ISSUE_TEMPLATE/tv_report.yml", "        - label: \"`beam status`\"", ".github/ISSUE_TEMPLATE/tv_report.yml:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			documents := oldNameDocs(t)
			before := oldNameProblems(documents)
			text := documents[tc.file]
			documents[tc.file] = text + "\n" + tc.add + "\n"
			line := strings.Count(text, "\n") + 2
			var found []string
			for _, problem := range oldNameProblems(documents) {
				if !slices.Contains(before, problem) {
					found = append(found, problem)
				}
			}
			if len(found) != 1 || !strings.HasPrefix(found[0], fmt.Sprintf("%s%d ", tc.want, line)) {
				t.Errorf("planted %q in %s line %d, and the check said %q", tc.add, tc.file, line, found)
			}
		})
	}
	t.Run("an entry that only allows the new name", func(t *testing.T) {
		saved := oldNamePhrases
		defer func() { oldNamePhrases = saved }()
		oldNamePhrases = append(slices.Clone(saved), struct{ file, words, why string }{"README.md", `Rimokon`, "planted"})
		if !slices.ContainsFunc(oldNameProblems(oldNameDocs(t)), func(p string) bool { return strings.Contains(p, "planted") }) {
			t.Error("the check keeps an entry whose words don't say Beam")
		}
	})
	t.Run("an entry nothing needs", func(t *testing.T) {
		documents := oldNameDocs(t)
		documents["README.md"] = strings.ReplaceAll(documents["README.md"], ", or from Beam, as Rimokon was called before", "")
		if !slices.ContainsFunc(oldNameProblems(documents), func(p string) bool {
			return strings.Contains(p, "or from Beam, as Rimokon was called before") && strings.Contains(p, "take it off the list")
		}) {
			t.Error("the check keeps an entry that allows nothing")
		}
	})
}
