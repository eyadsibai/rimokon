package ci

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// How a document says something is for its reader to judge. These tests hold what can be wrong in it: a link
// that leads nowhere, a file that no release has, a command that doesn't do what it's there for.

var (
	markdownLink = regexp.MustCompile(`\]\(\s*<?([^()\s>]+(?:\([^()\s]*\)[^()\s>]*)?)>?(?:\s+"[^"]*")?\s*\)`)
	htmlLink     = regexp.MustCompile(`(?:href|src)="([^"]+)"`)
	// The program, the apps and the packages send people to the documents on GitHub
	repositoryLink = regexp.MustCompile("https://(?:github\\.com/eyadsibai/rimokon/(?:blob|tree|raw)|raw\\.githubusercontent\\.com/eyadsibai/rimokon)/main/([^\\s\"'`<>()\\\\]+)")
	inlineCode     = regexp.MustCompile("`[^`\n]*`")
	htmlID         = regexp.MustCompile(`(?:id|name)="([^"]+)"`)
)

// proseOf is a Markdown document without its code, which has no links.
func proseOf(text string) string {
	var out []string
	opened := ""
	for _, line := range strings.Split(text, "\n") {
		if m := codeFence.FindStringSubmatch(line); m != nil && (opened == "" || strings.HasPrefix(m[1], opened)) {
			if opened == "" {
				opened = m[1]
			} else {
				opened = ""
			}
			line = ""
		} else if opened != "" {
			line = ""
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// headingLinks are the names that GitHub gives a document's headings: "On Ubuntu, Debian" is on-ubuntu-debian,
// and a second one of them on-ubuntu-debian-1.
func headingLinks(text string) []string {
	var out []string
	seen := map[string]int{}
	for _, line := range strings.Split(proseOf(text), "\n") {
		hashes := len(line) - len(strings.TrimLeft(line, "#"))
		if hashes == 0 || hashes > 6 || !strings.HasPrefix(line[hashes:], " ") {
			continue
		}
		title := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line[hashes:]), "#"))
		title = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(title, "$1")
		name := strings.Map(func(r rune) rune {
			switch {
			case r == ' ':
				return '-'
			case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r), r == '-', r == '_':
				return unicode.ToLower(r)
			}
			return -1
		}, title)
		again := seen[name]
		seen[name]++
		if again > 0 {
			name = fmt.Sprintf("%s-%d", name, again)
		}
		out = append(out, name)
	}
	return out
}

// linksIn are the links of a file: all of a document's and a web page's, and of anything else, the pages that the
// program serves too, the ones to our repository.
func linksIn(file, text string) (links []string) {
	patterns := []*regexp.Regexp{htmlLink}
	switch kind := path.Ext(file); {
	case kind == ".md":
		text = inlineCode.ReplaceAllString(proseOf(text), "`code`")
		patterns = append(patterns, markdownLink)
	case kind != ".html" || !strings.HasPrefix(file, "site/"):
		for _, link := range repositoryLink.FindAllString(text, -1) {
			links = append(links, strings.TrimRight(link, ".,;:"))
		}
		return links
	}
	for _, pattern := range patterns {
		for _, m := range pattern.FindAllStringSubmatch(text, -1) {
			links = append(links, m[1])
		}
	}
	return links
}

// deadLink says what a file's link doesn't find in root: "" when it's there, or leads to another place.
func deadLink(root, file, link string) string {
	if strings.ContainsAny(link, "%{$") {
		return "" // the program fills it in
	}
	target := link
	if m := repositoryLink.FindStringSubmatch(link); m != nil {
		target = "/" + m[1]
	} else if regexp.MustCompile(`^(?:[a-z][a-z0-9+.-]*:|//)`).MatchString(link) {
		return ""
	}
	target, heading, _ := strings.Cut(target, "#")
	target, _, _ = strings.Cut(target, "?")
	there := file
	if strings.HasPrefix(target, "/") {
		there = strings.TrimPrefix(path.Clean(target), "/")
	} else if target != "" {
		there = path.Join(path.Dir(file), target)
	}
	// The website has the repository's pictures beside its pages (.github/workflows/pages.yml)
	there = strings.Replace(there, "site/assets/", "assets/", 1)
	full := filepath.Join(root, filepath.FromSlash(there))
	if _, err := os.Stat(full); err != nil {
		return "there is no " + there
	}
	if kind := path.Ext(there); heading == "" || kind != ".md" && kind != ".html" {
		return ""
	}
	page, err := os.ReadFile(full)
	if err != nil {
		return err.Error()
	}
	var names []string
	for _, m := range htmlID.FindAllStringSubmatch(string(page), -1) {
		names = append(names, m[1])
	}
	if path.Ext(there) == ".md" {
		names = append(names, headingLinks(string(page))...)
	}
	if !slices.Contains(names, heading) {
		return there + " has no heading or place of that name"
	}
	return ""
}

// linkingFiles are the files that could send someone to one of ours: everything but what others wrote, the tests'
// own data, and the page of the bar widget's own repository (TestThePluginsRepository).
func linkingFiles(t *testing.T) map[string]string {
	t.Helper()
	root := packagingRoot(t)
	paths, err := noPythonPaths(root)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, file := range paths {
		if regexp.MustCompile(`^(?:core/vendor|tests/fixtures|packaging/omarchy-plugin)/|/testdata/|_test\.go$`).MatchString(file) {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(file))
		st, err := os.Lstat(full)
		if err != nil || !st.Mode().IsRegular() {
			continue // a link, or a file that's deleted and not committed yet
		}
		if text := packagingRead(t, full); !strings.Contains(text[:min(len(text), 8000)], "\x00") {
			files[file] = text
		}
	}
	return files
}

// Every link to a file of ours, or to a heading in it, leads to something: in the documents, on the website, and
// in what the program, the apps and the packages say.
func TestLinksLeadSomewhere(t *testing.T) {
	root := packagingRoot(t)
	found := 0
	for file, text := range linkingFiles(t) {
		for _, link := range linksIn(file, text) {
			found++
			if problem := deadLink(root, file, link); problem != "" {
				t.Errorf("%s links to %s: %s", file, link, problem)
			}
		}
	}
	if found < 800 {
		t.Errorf("only %d links were found in the whole repository", found)
	}
}

// A script that a document has people run is in the repository: one that's only on its writer's computer is of no use
// to them.
func TestDocumentsNameScriptsThatAreThere(t *testing.T) {
	paths, err := noPythonPaths(packagingRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	there := []string{"caps.sh", "ci.sh", "test-go-versions.sh"} // go-toml's, which CONTRIBUTING.md has people delete
	for _, file := range paths {
		there = append(there, path.Base(file))
	}
	address, script := regexp.MustCompile(`https?://\S+`), regexp.MustCompile("(?:^|[\\s\"'`(/=])([\\w-]+\\.sh)\\b")
	for file, text := range oldNameDocs(t) {
		if strings.HasPrefix(file, "docs/release-notes/") {
			continue // what a released version said
		}
		for i, line := range strings.Split(address.ReplaceAllString(text, ""), "\n") {
			for _, m := range script.FindAllStringSubmatch(line, -1) {
				if !slices.Contains(there, m[1]) {
					t.Errorf("%s:%d names %s, and the repository has no such script", file, i+1, m[1])
				}
			}
		}
	}
}

func TestDeadLinksAreFound(t *testing.T) {
	root := t.TempDir()
	ciWorkflowWrite(t, root, "docs/install.md", "# Install\n\n## Ubuntu, Debian, Fedora\n\n### With `brew` (Mac)\n\n## Again\n\n## Again\n\n```sh\n# not a heading\n```\n")
	ciWorkflowWrite(t, root, "site/index.html", `<h2 id="install">Install</h2>`)
	ciWorkflowWrite(t, root, "assets/logo.png", "")
	for _, tc := range []struct{ file, text, dead string }{
		{"README.md", "[a](docs/install.md)", ""},
		{"README.md", "[a](docs/install.md#ubuntu-debian-fedora) and [b](docs/install.md#with-brew-mac)", ""},
		{"README.md", "[a](docs/install.md#again-1) [here](#own)\n\n## Own", ""},
		{"docs/other.md", "[a](install.md#install) [up](../site/index.html#install)", ""},
		{"site/index.html", `<h2 id="install">Install</h2> <a href="#install">a</a> <a href="https://github.com/eyadsibai/rimokon/blob/main/docs/install.md#again">b</a>`, ""},
		{"site/tv/lg.html", `<img src="../assets/logo.png"> <a href="../index.html#install">a</a>`, ""},
		{"a.go", `"see https://github.com/eyadsibai/rimokon/blob/main/docs/install.md#ubuntu-debian-fedora)"`, ""},
		{"a.go", `"https://github.com/eyadsibai/rimokon/blob/main/docs/%s"`, ""},
		{"README.md", "[a](https://example.com/docs/none.md) `[code](none.md)`", ""},
		{"README.md", "```md\n[a](none.md)\n```", ""},
		{"README.md", "[a](docs/instal.md)", "docs/instal.md"},
		{"README.md", "[a](docs/install.md#ubuntu-and-debian)", "docs/install.md"},
		{"README.md", "[a](docs/install.md#not-a-heading)", "docs/install.md"},
		{"README.md", "[a](docs/install.md#again-2)", "docs/install.md"},
		{"README.md", "[a](#own)", "README.md"},
		{"docs/other.md", "[a](docs/install.md)", "docs/docs/install.md"},
		{"README.md", `<img src="docs/none.png">`, "docs/none.png"},
		{"site/index.html", `<a href="#instal">a</a>`, "site/index.html"},
		{"site/index.html", `<img src="assets/none.png">`, "assets/none.png"},
		{"a.go", `"see https://github.com/eyadsibai/rimokon/blob/main/docs/install.md#debian."`, "docs/install.md"},
		{"a.qml", `"https://github.com/eyadsibai/rimokon/blob/main/docs/none.md"`, "docs/none.md"},
	} {
		ciWorkflowWrite(t, root, tc.file, tc.text)
		var got []string
		for _, link := range linksIn(tc.file, tc.text) {
			if problem := deadLink(root, tc.file, link); problem != "" {
				got = append(got, problem)
			}
		}
		if said := strings.Join(got, "; "); (tc.dead == "") != (said == "") || !strings.Contains(said, tc.dead) || len(got) > 1 {
			t.Errorf("%s with %q: %q, want %q", tc.file, tc.text, said, tc.dead)
		}
	}
}

// releaseFileName is a name that looks like a file of a release. A * stands for the rest of it.
var releaseFileName = regexp.MustCompile(`\brimokon-linux-[a-z0-9*]+(?:\.(?:deb|rpm|tar\.gz|zip))?|\b\w+-macOS\.zip`)

// unknownReleaseFiles are the names in a text that look like a release's file and are none (releaseFiles).
func unknownReleaseFiles(text string) []string {
	return slices.DeleteFunc(releaseFileName.FindAllString(text, -1), func(name string) bool {
		return slices.ContainsFunc(releaseFiles, func(one string) bool { ok, _ := path.Match(name, one); return ok })
	})
}

// The guides and the website name only files that a release has, and the guide installs each Linux package.
func TestGuidesNameTheReleasesFiles(t *testing.T) {
	pages := installPages(t)
	pages["packaging/aur/README.md"] = ciPlanRead(t, "packaging/aur/README.md")
	for file, text := range pages {
		if notPasted.MatchString(file) {
			continue // plans, and what a version had
		}
		for _, name := range unknownReleaseFiles(text) {
			t.Errorf("%s names %s, which a release doesn't have: %q", file, name, releaseFiles)
		}
	}
	guide := pages["docs/install.md"]
	for _, name := range releaseFiles {
		program, kind := strings.TrimSuffix(name, path.Ext(name)), path.Ext(name)
		if kind != ".deb" && kind != ".rpm" {
			continue
		}
		// (for ARM, the reader writes arm64 in place of amd64)
		command := `install \./` + regexp.QuoteMeta(strings.Replace(program, "arm64", "amd64", 1)+kind)
		if !regexp.MustCompile(command).MatchString(guide) || !strings.Contains(guide, program) {
			t.Errorf("docs/install.md doesn't say how to install %s", name)
		}
	}
	for text, wrong := range map[string]int{
		"`rimokon-linux-amd64.deb`": 0, "the files `rimokon-linux-*`": 0, "Rimokon-macOS.zip": 0,
		"`rimokon-linux-x86.deb`": 1, "rimokon-linux-amd64.zip": 1, "Remote-macOS.zip": 1,
	} {
		if got := unknownReleaseFiles(text); len(got) != wrong {
			t.Errorf("%s: %q, want %d", text, got, wrong)
		}
	}
}

var (
	goCommand  = regexp.MustCompile("\\bgo (?:-C (\\S+) )?(?:test|vet|build|run|generate) [^`\n]*")
	goPackages = regexp.MustCompile(`(?:^| )\./([\w/.-]*)`)
	goTestName = regexp.MustCompile(`-run (?:'([^']*)'|"([^"]*)"|([\w^$]+))`)
)

// contributorProblems is what's wrong with the commands that a page has contributors run: a package that isn't
// there, a -run that picks no test (go test says nothing of that, and succeeds), and the tools of the Python code
// that the Go code replaced.
func contributorProblems(root, page string) (problems []string) {
	var code []string
	for _, span := range codeSpans.FindAllStringSubmatch(proseOf(page), -1) {
		code = append(code, span[1])
	}
	for _, block := range regexp.MustCompile("(?ms)^[ \t]*```[a-z]*\n(.*?)^[ \t]*```").FindAllStringSubmatch(page, -1) {
		code = append(code, strings.Split(block[1], "\n")...)
	}
	for _, line := range code {
		if len(pythonSourceProblems(line)) > 0 {
			problems = append(problems, line+": there's no Python here any more")
		}
		for _, command := range goCommand.FindAllStringSubmatch(line, -1) {
			module := filepath.Join(root, "core")
			if command[1] != "" {
				module = filepath.Join(root, command[1])
			}
			var tests []string
			for _, pkg := range goPackages.FindAllStringSubmatch(command[0], -1) {
				dir, below := strings.CutSuffix(strings.TrimRight(pkg[1], "/"), "...")
				found, err := testsIn(filepath.Join(module, filepath.FromSlash(dir)), below)
				if err != nil {
					problems = append(problems, command[0]+": "+err.Error())
				}
				tests = append(tests, found...)
			}
			if run := goTestName.FindStringSubmatch(command[0]); run != nil && len(tests) > 0 {
				picks, err := regexp.Compile(run[1] + run[2] + run[3])
				if err != nil {
					problems = append(problems, command[0]+": "+err.Error())
				} else if !slices.ContainsFunc(tests, picks.MatchString) {
					problems = append(problems, command[0]+": there is no such test")
				}
				// (each name of ^(TestA|TestB)$ is one)
				for _, name := range regexp.MustCompile(`\bTest\w+`).FindAllString(run[0], -1) {
					if !slices.ContainsFunc(tests, func(test string) bool { return strings.HasPrefix(test, name) }) {
						problems = append(problems, command[0]+": there is no "+name)
					}
				}
			}
		}
	}
	return problems
}

// testsIn are the tests of the Go package in dir, and of those below it. It's an error when there's no package.
func testsIn(dir string, below bool) (tests []string, err error) {
	packages := 0
	err = filepath.WalkDir(dir, func(file string, entry os.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir():
			if file != dir && !below || entry.Name() == "vendor" {
				return filepath.SkipDir
			}
		case strings.HasSuffix(file, ".go"):
			packages++
			if strings.HasSuffix(file, "_test.go") {
				text, err := os.ReadFile(file)
				if err != nil {
					return err
				}
				for _, m := range regexp.MustCompile(`(?m)^func (Test\w+)\(`).FindAllStringSubmatch(string(text), -1) {
					tests = append(tests, m[1])
				}
			}
		}
		return nil
	})
	if err == nil && packages == 0 {
		err = fmt.Errorf("%s has no Go package", dir)
	}
	return tests, err
}

// What the guides have a contributor type can be run: a test that got another name is found here, and not by
// somebody whose check silently does nothing.
func TestContributorsCommandsAreReal(t *testing.T) {
	root := packagingRoot(t)
	commands := 0
	for file, text := range oldNameDocs(t) {
		if notPasted.MatchString(file) {
			continue
		}
		commands += len(goCommand.FindAllString(text, -1))
		for _, problem := range contributorProblems(root, text) {
			t.Errorf("%s: %s", file, problem)
		}
	}
	if commands < 20 {
		t.Errorf("only %d commands were found", commands)
	}
	for page, wrong := range map[string]string{
		"```sh\ncd core && go test ./internal/ci -run TestLinksLeadSomewhere\n```":                "",
		"`go -C core test -run '^(TestLinksLeadSomewhere|TestDeadLinksAreFound)$' ./internal/ci`": "",
		"`go vet ./...` and `go -C core test -count=1 ./internal/...`":                            "",
		"`go test ./internal/cii`":                          "no such file",
		"`go -C macos test ./...`":                          "has no Go package",
		"`go test ./internal/ci -run TestLinksLeadNowhere`": "there is no such test",
		"`go -C core test ./internal/ci -run '^(TestLinksLeadSomewhere|TestDeadLinksAreMissed)$'`": "there is no TestDeadLinksAreMissed",
		"```sh\nuvx ruff check\n```": "no Python here",
	} {
		got := strings.Join(contributorProblems(root, page), "; ")
		if (got == "") != (wrong == "") || !strings.Contains(got, wrong) {
			t.Errorf("%s: %q, want %q", page, got, wrong)
		}
	}
}

// The font for the windows' icons that a guide names for Arch is one that our packages there offer.
func TestGuidesNameTheIconFontOfThePackages(t *testing.T) {
	found := 0
	for file, text := range installPages(t) {
		for _, font := range regexp.MustCompile(`\bttf-[a-z0-9-]+`).FindAllString(text, -1) {
			found++
			for _, name := range aurPackages {
				if !strings.Contains(aurPKGBUILD(t, name), "'"+font+":") {
					t.Errorf("%s names %s, which %s doesn't offer", file, font, name)
				}
			}
		}
	}
	if found == 0 {
		t.Error("no guide names the font for the windows' icons")
	}
}

// guideSteps are the commands of the numbered list in docs/install.md that has this one in it.
func guideSteps(t *testing.T, has string) []string {
	t.Helper()
	guide := ciPlanRead(t, "docs/install.md")
	at := strings.Index(guide, has)
	if at < 0 {
		t.Fatalf("docs/install.md has no %q", has)
	}
	first := strings.LastIndex(guide[:at], "\n\n") + 2
	list, _, _ := strings.Cut(guide[first:], "\n\n")
	if !regexp.MustCompile(`^1\. `).MatchString(list) {
		t.Fatalf("%q isn't in a numbered list:\n%s", has, list)
	}
	var out []string
	for _, span := range codeSpans.FindAllStringSubmatch(list, -1) {
		if regexp.MustCompile(`^(?:\./|rm |systemctl |\w+ tv |command -v )`).MatchString(span[1]) {
			out = append(out, span[1])
		}
	}
	return out
}

var codeSpans = regexp.MustCompile("`([^`\n]+)`")

// Who had Rimokon from source, and installs the package, first takes the old one out. The guide's own commands,
// run in this order in a home that has copies of our services, leave none of them, and everything happens in
// time: a sleep timer runs the old program, so it's cancelled before that goes.
func TestGuideTakesOutASourceInstall(t *testing.T) {
	root := packagingRoot(t)
	checkout, home, tools := t.TempDir(), t.TempDir(), packagingTools(t, "bash", "rm", "ls")
	services := filepath.Join(home, ".config/systemd/user")
	packagingMkdir(t, services)
	units, err := filepath.Glob(filepath.Join(root, "examples/systemd/*"))
	if err != nil || len(units) < 3 {
		t.Fatalf("our services: %q, %v", units, err)
	}
	for _, unit := range units {
		testFile(t, filepath.Join(services, filepath.Base(unit)), packagingRead(t, unit), 0o600)
	}
	bash := "#!" + filepath.Join(tools, "bash") + "\n"
	testFile(t, filepath.Join(tools, "systemctl"), bash+`units=$HOME/.config/systemd/user
case "$*" in
"--user disable --now "*) [ -e "$units/$4" ] || { echo "there is no $4" >&2; exit 1; } ;;
"--user daemon-reload") [ -z "$(ls -A "$units")" ] || { echo "the old services are still there" >&2; exit 1; } ;;
esac
echo "systemctl $*" >> "$CALLS"
`, 0o700)
	testFile(t, filepath.Join(tools, "rimokon"), bash+"echo \"rimokon $*\" >> \"$CALLS\"\n", 0o700)
	// install.sh reads its options itself, and refuses what it doesn't know
	options := regexp.MustCompile(`(?s)\nparse_options\(\) \{\n.*?\n\}\n`).FindString(ciPlanRead(t, "install.sh"))
	if options == "" {
		t.Fatal("install.sh has no parse_options")
	}
	testFile(t, filepath.Join(checkout, "install.sh"), bash+"src=."+options+"parse_options \"$@\"\necho \"install.sh $mode\" >> \"$CALLS\"\n", 0o700)
	calls := filepath.Join(home, "calls")
	env := []string{"HOME=" + home, "PATH=" + tools, "CALLS=" + calls}
	for _, step := range guideSteps(t, "install.sh --uninstall") {
		cmd := exec.Command(filepath.Join(tools, "bash"), "-c", step)
		cmd.Dir, cmd.Env = checkout, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", step, err, out)
		}
	}
	left, err := os.ReadDir(services)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range left {
		t.Errorf("%s is still there: systemd would use it in place of the package's", unit.Name())
	}
	said := packagingRead(t, calls)
	last := -1
	for _, want := range []string{"rimokon tv off --cancel", "install.sh uninstall", "systemctl --user disable --now", "systemctl --user daemon-reload", "systemctl --user enable --now"} {
		at := strings.Index(said, want)
		if at <= last {
			t.Errorf("%q isn't done, or too early:\n%s", want, said)
		}
		last = max(last, at)
	}
	// What's turned on again at the end is what the package brings
	for _, m := range regexp.MustCompile(`enable --now (\S+)`).FindAllStringSubmatch(said, -1) {
		if _, err := os.Stat(filepath.Join(root, "examples/systemd", m[1])); err != nil {
			t.Errorf("the package has no %s", m[1])
		}
	}
}

// The guide to vendoring, run in a copy: what it leaves is what's in the repository. go mod vendor can't run
// without a network, so a stand-in puts back what the modules' releases have and the repository leaves out.
func TestGuideTidiesTheVendoredModules(t *testing.T) {
	root := packagingRoot(t)
	guide := ciPlanRead(t, "CONTRIBUTING.md")
	var steps string
	for _, block := range regexp.MustCompile("(?ms)^```sh\n(.*?)^```").FindAllStringSubmatch(guide, -1) {
		if strings.Contains(block[1], "mod vendor") {
			steps = block[1]
		}
	}
	if steps == "" {
		t.Fatal("CONTRIBUTING.md doesn't say how to vendor")
	}
	// As the releases have them: eclipse/paho.mqtt.golang v1.5.1, gorilla/websocket v1.5.3, pelletier/go-toml v2
	upstream := map[string]string{
		"github.com/eclipse/paho.mqtt.golang": ".gitignore CODE_OF_CONDUCT.md CONTRIBUTING.md README.md SECURITY.md",
		"github.com/gorilla/websocket":        ".gitignore README.md",
		"github.com/pelletier/go-toml/v2": ".dockerignore .gitattributes .gitignore .golangci.toml .goreleaser.yaml AGENTS.md CONTRIBUTING.md Dockerfile " +
			"README.md SECURITY.md capability_baseline.txt caps.sh ci.sh test-go-versions.sh",
	}
	checkout, tools := t.TempDir(), packagingTools(t, "bash", "rm", "touch")
	committed := vendoredFiles(t, filepath.Join(root, "core/vendor"))
	var restored []string
	for module, files := range upstream {
		for _, name := range strings.Fields(files) {
			if slices.Contains(committed, module+"/"+name) {
				t.Errorf("core/vendor has %s/%s, which the guide removes", module, name)
			}
			restored = append(restored, module+"/"+name)
		}
	}
	for _, name := range committed {
		ciWorkflowWrite(t, checkout, "core/vendor/"+name, "")
	}
	testFile(t, filepath.Join(tools, "go"), "#!"+filepath.Join(tools, "bash")+"\n[ \"$*\" = '-C core mod vendor' ] || { echo \"go $*?\" >&2; exit 1; }\ncd core/vendor && touch "+strings.Join(restored, " ")+"\n", 0o700)
	code, out, errs := ciWorkflowRunScript(t, checkout, "set -e\n"+steps, []string{"PATH=" + tools, "HOME=" + checkout})
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	left := vendoredFiles(t, filepath.Join(checkout, "core/vendor"))
	for _, name := range left {
		if !slices.Contains(committed, name) {
			t.Errorf("the guide leaves %s", name)
		}
	}
	for _, name := range committed {
		if !slices.Contains(left, name) {
			t.Errorf("the guide removes %s", name)
		}
	}
}

func vendoredFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(file string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, file)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	if err != nil || len(out) == 0 {
		t.Fatalf("%s: %d files, %v", dir, len(out), err)
	}
	slices.Sort(out)
	return out
}
