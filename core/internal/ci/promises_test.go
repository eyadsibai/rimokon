package ci

import (
	"fmt"
	"html"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// What the pages may promise was decided on 14 December 2026 (#195): the openings name no make of TV, no page says
// that Rimokon finds every TV, what's only planned is called that, and what's there isn't.

// makes are the names that belong in the tables of what works on each TV, and not in an opening.
var makes = regexp.MustCompile(`\b(LG|webOS|Samsung|Tizen|Android TV|Google TV|Google Cast|Chromecast|Nest|Sony|Bravia|BRAVIA|Philips|TCL|Hisense|Xiaomi|Roku|Fire TV|Apple TV|Sonos|Denon|Marantz|HEOS|Yamaha|MusicCast)\b`)

// promises to find TVs. What's true: Rimokon looks for compatible TVs and speakers on your network, and takes the
// address of one that it doesn't find.
var promises = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bfinds?(, \w+)*( and \w+)?( all| every| any| each| your| the)?( \w+)?( TVs| every TV| speakers)\b`),
	regexp.MustCompile(`(?i)\b(found|finds?|detects?|detected|discovers?|discovered) (automatically|by itself|by themselves)\b`),
	regexp.MustCompile("(?i)\\bfound by `?rimokon setup"),
}

// planned are things that pages mention before they exist. Each sentence with one of them has to call it planned.
var planned = []string{"Fire TV", "doesn't need Quickshell", "Windows tray"}

var calledPlanned = regexp.MustCompile(`\b(planned|future|is next|preview|isn't supported yet)\b`)

// The panel, the Remote and Cast were designed in remotesDesign, and are there since. Of what's in it only the Windows
// tray isn't, so a sentence with a link to it calls nothing else planned.
const remotesDesign = "design/remote-controls.md"

var ofTheWindowsTray = regexp.MustCompile(`[^,.:;]*Windows tray[^,.:;]*`)

// peoplesPages are what people read of Rimokon as they choose it and set it up, by file: the README, the guides, the
// website, the agents' skill, the command's help, what the remotes say, and what the packages say of themselves (a Mac
// asks about the network with the words in build-app.sh). Each is without its tags, and with straight apostrophes. What
// tells the history of a design isn't among them.
func peoplesPages(t *testing.T) map[string]string {
	t.Helper()
	root := packagingRoot(t)
	files := []string{"README.md", "extension/README.md", "skills/rimokon/SKILL.md", "core/internal/cli/help.txt", "core/internal/cli/help-all.txt",
		"core/internal/cli/setup.go", "core/internal/cli/menu.go", "packaging/homebrew/Formula/rimokon.rb", "packaging/homebrew/Casks/rimokon.rb",
		".config/omarchy/plugins/eyad.rimokon/i18n/en.json", ".config/omarchy/plugins/eyad.rimokon/manifest.json", "packaging/omarchy-plugin/README.md",
		"apps/linux/i18n/en.json", ".local/share/applications/rimokon.desktop", "packaging/aur/rimokon/PKGBUILD", "packaging/aur/rimokon-bin/PKGBUILD",
		"packaging/linux/nfpm.yaml", "flake.nix", "install.sh", "macos/build-app.sh", "raycast/README.md", "raycast/package.json", "extension/manifest.json"}
	for _, pattern := range []string{"docs/*.md", "site/*.html", "site/tv/*.html", "macos/Sources/*/*.swift"} {
		found, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil || len(found) == 0 {
			t.Fatalf("no %s: %v", pattern, err)
		}
		for _, f := range found {
			file, _ := filepath.Rel(root, f)
			if !slices.Contains([]string{"docs/go-redesign.md", "docs/dependency-audit.md", "docs/design.md"}, file) {
				files = append(files, file)
			}
		}
	}
	tags := regexp.MustCompile(`(?s)<(script|style|svg)\b.*?</(script|style|svg)>|<[^>]+>`)
	pages := map[string]string{}
	for _, file := range files {
		text := packagingRead(t, filepath.Join(root, file))
		if strings.HasSuffix(file, ".html") {
			text = html.UnescapeString(tags.ReplaceAllString(text, ""))
		}
		pages[file] = strings.ReplaceAll(text, "’", "'")
	}
	return pages
}

// promiseProblems are the sentences that promise too much, and the planned things that no page mentions any more.
func promiseProblems(pages map[string]string) []string {
	var problems []string
	links := regexp.MustCompile(`\[([^]]+)\]\([^)]+\)`)
	said := map[string]bool{}
	for file, text := range pages {
		for i, line := range strings.Split(text, "\n") {
			for _, promise := range promises {
				if words := promise.FindString(line); words != "" {
					problems = append(problems, fmt.Sprintf("%s:%d promises to find TVs (%q). Write that Rimokon looks for compatible TVs and speakers, and what to do if it doesn't find one", file, i+1, words))
				}
			}
			for _, linked := range strings.SplitAfter(line, ". ") {
				sentence := links.ReplaceAllString(linked, "$1")
				if strings.Contains(linked, remotesDesign) && calledPlanned.MatchString(ofTheWindowsTray.ReplaceAllString(sentence, "")) {
					problems = append(problems, fmt.Sprintf("%s:%d calls something planned that is there: %s", file, i+1, strings.TrimSpace(sentence)))
				}
				for _, thing := range planned {
					if !strings.Contains(sentence, thing) {
						continue
					}
					said[thing] = true
					if !calledPlanned.MatchString(sentence) {
						problems = append(problems, fmt.Sprintf("%s:%d doesn't say that this is planned: %s", file, i+1, strings.TrimSpace(sentence)))
					}
				}
			}
		}
	}
	for _, thing := range planned {
		if !said[thing] {
			problems = append(problems, fmt.Sprintf("no page mentions %q any more: take it out of the list of planned things", thing))
		}
	}
	slices.Sort(problems)
	return problems
}

func TestNoPagePromisesTooMuch(t *testing.T) {
	for _, problem := range promiseProblems(peoplesPages(t)) {
		t.Error(problem)
	}
}

// openings are what people see first, by page: all of the README before its first heading, and of the home page its title, what
// other sites show of it, and its first part.
func openings(t *testing.T) map[string]string {
	t.Helper()
	root := packagingRoot(t)
	all := map[string]string{}
	for file, end := range map[string]string{"README.md": "\n## Why Rimokon\n", "site/index.html": "\n</section>\n"} {
		opening, _, ok := strings.Cut(packagingRead(t, filepath.Join(root, file)), end)
		if !ok {
			t.Errorf("%s: no end of its opening, %q", file, end)
		}
		all[file] = opening
	}
	return all
}

func TestTheOpeningsNameNoMake(t *testing.T) {
	for file, opening := range openings(t) {
		if names := makes.FindAllString(opening, -1); names != nil {
			t.Errorf("the opening of %s names %q: makes belong in its table of TVs", file, names)
		}
	}
}

// The check finds what it's for.
func TestPromisesAreFound(t *testing.T) {
	pages := peoplesPages(t)
	before := promiseProblems(pages)
	for _, c := range []struct{ plant, want string }{
		{"`rimokon setup` finds, pairs and names your TVs and speakers;", "promises to find TVs"},
		{"rimokon setup [ip]  find the TVs and speakers on the network, pair, name and save them", "promises to find TVs"},
		{"It finds every TV you have.", "promises to find TVs"},
		{"Your TVs are found automatically.", "promises to find TVs"},
		{"| Found by `rimokon setup` | Yes |", "promises to find TVs"},
		{"Use it with a Fire TV.", "doesn't say that this is planned"},
		{"It looks for compatible TVs and speakers on your network, and lists the ones it finds. Fire TV support is planned.", ""},
		{"The [design](docs/design/remote-controls.md) shows the planned panel, with a [future Windows tray](docs/design.md).", "calls something planned that is there"},
		{"Try the panel in its [design](docs/design/remote-controls.md), or the preview of the Windows tray. The next one is planned.", ""},
	} {
		saved := pages["README.md"]
		pages["README.md"] = saved + "\n" + c.plant + "\n"
		var found []string
		for _, problem := range promiseProblems(pages) {
			if !slices.Contains(before, problem) {
				found = append(found, problem)
			}
		}
		pages["README.md"] = saved
		if c.want == "" && found != nil || c.want != "" && (len(found) != 1 || !strings.Contains(found[0], c.want)) {
			t.Errorf("planted %q, and the check said %q, want %q", c.plant, found, c.want)
		}
	}
	for _, name := range []string{"LG", "Android TV", "Sonos"} {
		if !makes.MatchString("It turns on your " + name + ".") {
			t.Errorf("%s isn't taken for a make", name)
		}
	}
}

// Setup doesn't find every TV, so what the front pages say of the first TV says what to do then.
func TestTheFirstSetupSaysWhatIfNothingIsFound(t *testing.T) {
	pages := peoplesPages(t)
	for file, part := range map[string][2]string{
		"README.md":       {"\n## First run\n", "\n## "},
		"site/index.html": {"Then pair your first TV", "See a first setup"},
	} {
		_, text, ok := strings.Cut(pages[file], part[0])
		if ok {
			text, _, ok = strings.Cut(text, part[1])
		}
		if !ok {
			t.Errorf("%s: nothing between %q and %q", file, part[0], part[1])
		}
		if !strings.Contains(text, "rimokon setup <address>") {
			t.Errorf("%s doesn't say to give the address of a TV that setup doesn't find: rimokon setup <address>", file)
		}
	}
}
