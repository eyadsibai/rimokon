package tvpages

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// built are the sentences in which both front pages say how Rimokon is built, and the tests that hold each: a folder in
// core, and the test's name. TestHowItsBuiltIsTrue holds the others.
var built = []struct {
	says string
	by   []string
}{
	{"The program is written in Go, with the MIT license.", nil},
	{"Your TVs, speakers and settings are in one text file that you can read and edit, ~/.config/rimokon/config.toml.",
		[]string{"internal/contract/setup TestSetup_TheSpeakersFound"}},
	{"Every change to the program is tested with a simulated TV of each kind.",
		[]string{"internal/ci TestCIPlanClassification", "cmd/contract-shards TestPlanKeepsEveryGoContractPackage"}},
	{"The tests run Rimokon itself, and check what it prints and what reaches the TV.",
		[]string{"cmd/contract-shards TestRunPassesExactlyItsPackagesToUncachedStrictGoTest"}},
	{"They are an LG TV and a Sonos speaker.", // the checks for real devices take no other
		[]string{"internal/e2e/real TestGenericAllAlreadyOnJourneysOnFakeDevices", "internal/e2e/real TestDirectedSpeakerModeOnFakeDevices"}},
	{"Everything else has only been tried with programs that play its part, such as simulators and Google’s own TV emulator.", nil},
	{"Pairing keys are in files that only you can read.",
		[]string{"internal/contract/lg TestLGPairing_PairAgain", "internal/contract/samsung TestPairing_LooseModesAreTightened",
			"internal/contract/androidtv TestPairing_ItMakesTheCertificate"}},
	{"Rimokon keeps them and the pairing codes out of its log, and off the command lines of the programs it starts, which other programs can read.",
		[]string{"internal/shared/rimokonlog TestRedactCorpus", "internal/contract/samsung TestLog_NothingSecretIsLogged",
			"internal/contract/androidtv TestLog_NothingSecretIsLogged", "internal/contract/lg TestKeysAreOnNoCommandLine",
			"internal/contract/samsung TestTheTokenIsOnNoCommandLine", "internal/contract/androidtv TestPairingCodesAreOnNoCommandLine"}},
}

// builtOnTheSite is what the home page says of it, each text with its name. The first has none.
func builtOnTheSite(t *testing.T) (all [][2]string) {
	t.Helper()
	part := regexp.MustCompile(`(?s)<h3 id="built".*?</dl>`).FindString(read(t, "site/index.html"))
	for _, m := range regexp.MustCompile(`<p[^>]*>(.*?)</p>`).FindAllStringSubmatch(part, -1) {
		all = append(all, [2]string{"", untagged(m[1])})
	}
	for _, m := range regexp.MustCompile(`<dt>(.*?)</dt><dd>(.*?)</dd>`).FindAllStringSubmatch(part, -1) {
		all = append(all, [2]string{untagged(m[1]), untagged(m[2])})
	}
	return all
}

// builtInTheReadme is what the README says of it, as the home page writes it.
func builtInTheReadme(t *testing.T) (all [][2]string) {
	t.Helper()
	_, part, _ := strings.Cut(read(t, "README.md"), "\n### How it's built\n")
	part, _, _ = strings.Cut(part, "\n## ")
	for _, line := range strings.Split(part, "\n") {
		if m := regexp.MustCompile(`^- \*\*(.*?)\.\*\* (.*)$`).FindStringSubmatch(line); m != nil {
			all = append(all, [2]string{unmarked(m[1]), unmarked(m[2])})
		} else if line != "" {
			all = append(all, [2]string{"", unmarked(line)})
		}
	}
	return all
}

// tests are the names of the tests in a folder of core.
func tests(t *testing.T, folder string) (names []string) {
	t.Helper()
	files, err := filepath.Glob(root + "core/" + folder + "/*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		for _, m := range regexp.MustCompile(`(?m)^func (Test\w+)\(`).FindAllStringSubmatch(read(t, strings.TrimPrefix(f, root)), -1) {
			names = append(names, m[1])
		}
	}
	return names
}

// Both front pages say how Rimokon is built, with the same words, and a test holds each sentence.
func TestThePagesSayHowItsBuilt(t *testing.T) {
	site, readme := builtOnTheSite(t), builtInTheReadme(t)
	if !slices.Equal(site, readme) {
		t.Errorf("the website says\n\t%q\nand the README\n\t%q", site, readme)
	}
	said := map[string]int{}
	for _, row := range slices.Concat(site, readme) {
		left := row[1]
		for _, b := range built {
			said[b.says] += strings.Count(left, b.says)
			left = strings.ReplaceAll(left, b.says, "")
		}
		if left = strings.TrimSpace(left); left != "" {
			t.Errorf("no test holds this, or it isn't in the list: %s", left)
		}
	}
	for _, b := range built {
		if said[b.says] != 2 {
			t.Errorf("it's %d times on the two pages: %s", said[b.says], b.says)
		}
		for _, by := range b.by {
			if folder, name, _ := strings.Cut(by, " "); !slices.Contains(tests(t, folder), name) {
				t.Errorf("core/%s has no %s, which holds: %s", folder, name, b.says)
			}
		}
	}
}

// What they say of it, where no other test holds it.
func TestHowItsBuiltIsTrue(t *testing.T) {
	if !strings.HasPrefix(read(t, "LICENSE"), "MIT License\n") || !strings.Contains(read(t, "core/cmd/rimokon/main.go"), "\nfunc main() {") {
		t.Error("the program isn't in Go, or its license isn't MIT's")
	}
	for _, kind := range config.OwnKinds {
		if len(tests(t, "internal/contract/"+kind)) == 0 {
			t.Errorf("no test runs Rimokon with a simulated TV of the kind %s", kind)
		}
	}
	standIn := regexp.MustCompile(`simulator|simulated|emulator`)
	for _, p := range pages { // each kind's own page says what it was tried on
		onAReal := strings.Contains(p.Tested, "on a real") && !strings.Contains(p.Tested, "not yet on a real")
		if onAReal != (p.Kind == "lg") || !onAReal && !standIn.MatchString(p.Tested) {
			t.Errorf("the front pages say that an LG is the only real TV it was tried on, and the page of %s says %q", p.Kind, p.Tested)
		}
	}
}
