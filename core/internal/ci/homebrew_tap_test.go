package ci

import (
	"cmp"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	tapSourceSHA = strings.Repeat("a", 64)
	tapAppSHA    = strings.Repeat("b", 64)
)

func homebrewFile(t *testing.T, parts ...string) string {
	t.Helper()
	return filepath.Join(append([]string{packagingRoot(t), "packaging", "homebrew"}, parts...)...)
}

func runTap(t *testing.T, script string, args ...string) packagingResult {
	t.Helper()
	return runPackaging(t, t.TempDir(), packagingTools(t, "bash", "dirname", "basename", "mkdir", "cp", "rm"), nil, true, append([]string{script}, args...)...)
}

// beforeTheNewName is what the tap has from the time before v0.14.0.
var beforeTheNewName = map[string]string{
	"README.md": "readme\n", ".github/workflows/test.yml": "name: Install\n",
	"Formula/beam-tv.rb": "class BeamTv < Formula\nend\n", "Casks/beam.rb": "cask \"beam\" do\nend\n",
}

// The old names' packages go, and the tap says that they're rimokon now: so an update takes whoever
// has one of them along. The tap's other files aren't this script's.
func TestHomebrewTapHasOnePackageOfEachKind(t *testing.T) {
	tap := t.TempDir()
	for name, text := range beforeTheNewName {
		ciWorkflowWrite(t, tap, name, text)
	}
	for _, release := range []string{"0.13.9", "0.14.0"} { // and the next one, when the old names are gone already
		if r := runTap(t, homebrewFile(t, "tap.sh"), tap, release, tapSourceSHA, tapAppSHA); r.code != 0 {
			t.Fatalf("tap.sh: %+v", r)
		}
	}
	var files []string
	err := fs.WalkDir(os.DirFS(tap), ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, name)
		}
		return err
	})
	want := []string{".github/workflows/test.yml", "Casks/rimokon.rb", "Formula/rimokon.rb", "README.md", "cask_renames.json", "formula_renames.json"}
	if err != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("the tap has %q (%v), want %q", files, err, want)
	}
	read := func(name string) string { return packagingRead(t, filepath.Join(tap, name)) }
	for _, name := range []string{"README.md", ".github/workflows/test.yml"} {
		if got := read(name); got != beforeTheNewName[name] {
			t.Errorf("the tap's %s was changed:\n%s", name, got)
		}
	}
	for name, old := range map[string]string{"formula_renames.json": "beam-tv", "cask_renames.json": "beam"} {
		var renames map[string]string
		if err := json.Unmarshal([]byte(read(name)), &renames); err != nil || !reflect.DeepEqual(renames, map[string]string{old: "rimokon"}) {
			t.Errorf("%s says %q (%v), want that %s is rimokon now", name, renames, err, old)
		}
	}
	for name, filled := range map[string][][2]string{
		"Formula/rimokon.rb": {{"refs/tags/v0.0.0.tar.gz", "refs/tags/v0.14.0.tar.gz"}, {strings.Repeat("0", 64), tapSourceSHA}},
		"Casks/rimokon.rb":   {{`version "0.0.0"`, `version "0.14.0"`}, {strings.Repeat("0", 64), tapAppSHA}},
	} {
		text := packagingRead(t, homebrewFile(t, name))
		for _, f := range filled {
			packagingRequireContains(t, text, f[0])
			text = strings.Replace(text, f[0], f[1], 1)
		}
		if got := read(name); got != text {
			t.Errorf("%s isn't this repository's with the release filled in:\n%s", name, got)
		}
	}
}

// An old name is rimokon itself once the tap says so. If the app conflicts with its old name then,
// Homebrew 7.0 refuses each update of it: "Cask 'rimokon' conflicts with 'rimokon'".
func TestHomebrewPackagesDontConflictWithTheirOldNames(t *testing.T) {
	conflict := regexp.MustCompile(`(?m)^ *conflicts_with .*\bbeam\b.*$`)
	for _, name := range []string{"Formula/rimokon.rb", "Casks/rimokon.rb"} {
		if said := conflict.FindString(packagingRead(t, homebrewFile(t, name))); said != "" {
			t.Errorf("%s has %q", name, said)
		}
	}
	packagingRequireContains(t, packagingRead(t, homebrewFile(t, "Casks/rimokon.rb")), "\n  depends_on formula: \"eyadsibai/tap/rimokon\"\n")
}

func TestHomebrewTapRefusesWhatItCantFillIn(t *testing.T) {
	const empty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	for name, args := range map[string][]string{
		"no version":        {"", tapSourceSHA, tapAppSHA},
		"a tag":             {"v0.13.0", tapSourceSHA, tapAppSHA},
		"no source hash":    {"0.13.0", "", tapAppSHA},
		"short app hash":    {"0.13.0", tapSourceSHA, tapAppSHA[1:]},
		"a failed download": {"0.13.0", empty, tapAppSHA},
		"an argument less":  {"0.13.0", tapSourceSHA},
	} {
		t.Run(name, func(t *testing.T) {
			tap := t.TempDir()
			if r := runTap(t, homebrewFile(t, "tap.sh"), append([]string{tap}, args...)...); r.code == 0 {
				t.Errorf("accepted: %+v", r)
			}
			if files, _ := os.ReadDir(tap); len(files) > 0 {
				t.Errorf("wrote %v", files)
			}
		})
	}
	// A package whose lines changed would be published with its placeholders
	for _, tc := range []struct{ file, line, instead string }{
		{"Formula/rimokon.rb", "refs/tags/v0.0.0.tar.gz", "refs/tags/v0.0.1.tar.gz"},
		{"Casks/rimokon.rb", `version "0.0.0"`, `version  "0.0.0"`},
		{"Casks/rimokon.rb", `  version "0.0.0"`, "  version \"0.0.0\"\n  # version \"0.0.0\""},
	} {
		t.Run(tc.line, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range []string{"tap.sh", "Formula/rimokon.rb", "Casks/rimokon.rb"} {
				text := packagingRead(t, homebrewFile(t, file))
				if file == tc.file {
					packagingRequireContains(t, text, tc.line)
					text = strings.Replace(text, tc.line, tc.instead, 1)
				}
				packagingMkdir(t, filepath.Dir(filepath.Join(dir, file)))
				testFile(t, filepath.Join(dir, file), text, 0600)
			}
			if r := runTap(t, filepath.Join(dir, "tap.sh"), t.TempDir(), "0.13.0", tapSourceSHA, tapAppSHA); r.code == 0 || !strings.Contains(r.out, "must have this once") {
				t.Errorf("accepted: %+v", r)
			}
		})
	}
}

// releaseTapStep is a step of the release's tap job: its name, the variables it's given and its shell.
type releaseTapStep struct {
	name, env, script string
}

func releaseTapSteps(t *testing.T) (steps []releaseTapStep) {
	t.Helper()
	for _, step := range strings.Split(ciWorkflowRead(t, ".github/workflows/release.yml").jobs["tap"], "\n      - ")[1:] {
		if strings.HasPrefix(step, "uses: ") {
			continue
		}
		name, _, _ := strings.Cut(step, "\n")
		body := withoutName(step)
		env, _, _ := strings.Cut(body, "        run: |\n")
		steps = append(steps, releaseTapStep{name, env, ciWorkflowScript(t, body)})
	}
	return steps
}

const releaseTapKey = "${{ secrets.HOMEBREW_TAP_DEPLOY_KEY }}"

// The rest runs what's in the release's checkout (tap.sh, and Ruby on the packages): not with
// the key, which only the push needs.
func TestOnlyThePushToTheTapHasItsKey(t *testing.T) {
	w := ciWorkflowRead(t, ".github/workflows/release.yml")
	secret := regexp.MustCompile(`secrets\.HOMEBREW_TAP_DEPLOY_KEY|secrets\[|toJSON\(secrets\)|secrets: inherit`)
	// Whether there is a key isn't the key
	said := strings.ReplaceAll(w.raw, "${{ secrets.HOMEBREW_TAP_DEPLOY_KEY != '' }}", "")
	if n := len(secret.FindAllString(said, -1)); n != 1 {
		t.Errorf("release.yml has the tap's key in %d places, want one", n)
	}
	var with []string
	for _, step := range releaseTapSteps(t) {
		if !strings.Contains(step.env, "TAP_KEY: "+releaseTapKey+"\n") {
			continue
		}
		with = append(with, step.name)
		if !strings.Contains(step.script, "git push --no-verify git@github.com:eyadsibai/homebrew-tap.git HEAD\n") {
			t.Errorf("step %q has the tap's key and doesn't push", step.name)
		}
		for _, other := range []string{"packaging", "ruby", "tap.sh", "gh ", "curl", "git clone", "git checkout", "git commit"} {
			if strings.Contains(step.script, other) {
				t.Errorf("step %q has the tap's key and runs more than the push: %s", step.name, other)
			}
		}
	}
	if len(with) != 1 {
		t.Errorf("the steps with the tap's key are %q, want one", with)
	}
}

// The release's steps in their order, each with the variables it's given and no more. The git
// commands are real, in folders of the test's own, but for the clone (of a folder here), the
// fetch and the push: those are only written down, and nothing is sent anywhere.
func TestReleaseUpdatesTheHomebrewTap(t *testing.T) {
	const (
		changes = "D Casks/beam.rb A Casks/rimokon.rb D Formula/beam-tv.rb A Formula/rimokon.rb A cask_renames.json A formula_renames.json"
		noKey   = "no HOMEBREW_TAP_DEPLOY_KEY secret; skipping the tap\n"
	)
	for _, tc := range []struct {
		name, tag, latest string
		curl, ruby, key   string // what these stand-ins end with, and the secret
		pushes            bool   // the packages, at the latest version
		code              int
		says              string
	}{
		{name: "a release", tag: "v0.14.0", latest: "v0.14.0", pushes: true},
		{name: "v0.14 again, after v0.14.1", tag: "v0.14.0", latest: "v0.14.1", pushes: true, says: "v0.14.0 isn't the latest release; updating the tap to v0.14.1\n"},
		{name: "no key", tag: "v0.14.0", latest: "v0.14.0", key: "none", says: noKey},
		{name: "the source can't be downloaded", tag: "v0.14.0", latest: "v0.14.0", curl: "22", code: 22},
		{name: "a package that isn't Ruby", tag: "v0.14.0", latest: "v0.14.0", ruby: "1", code: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home, pushed := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "pushed")
			git := func(dir string, args ...string) { t.Helper(); ciWorkflowGit(t, home, dir, args...) }

			git(root, "init", "-q", "-b", "main")
			if err := os.CopyFS(filepath.Join(root, "packaging/homebrew"), os.DirFS(homebrewFile(t))); err != nil {
				t.Fatal(err)
			}
			git(root, "add", "-A")
			git(root, "commit", "-qm", "the packages")
			git(root, "tag", "v0.14.0")
			git(root, "tag", "v0.14.1")
			git(root, "checkout", "-q", tc.tag)

			remote := t.TempDir()
			git(remote, "init", "-q", "-b", "main")
			for name, text := range beforeTheNewName {
				ciWorkflowWrite(t, remote, name, text)
			}
			git(remote, "add", "-A")
			git(remote, "commit", "-qm", "the tap")

			tools := packagingTools(t, "bash", "dirname", "basename", "mkdir", "cp", "rm", "chmod", "cut", "sed", "cat")
			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			tool := func(name, script string) {
				testFile(t, filepath.Join(tools, name), "#!"+filepath.Join(tools, "bash")+`
set -eu
if [[ -n ${TAP_KEY:-} ]]; then echo "`+name+` $* had the tap's key" >> "$PUSHED.key"; fi
`+script, 0700)
			}
			tool("sleep", "")
			tool("gh", `case "$2" in
view) echo "$LATEST";;
download)
  [[ "$*" = "release download $LATEST --pattern Rimokon-macOS.zip "* ]]; echo app > macos/build/Rimokon-macOS.zip;;
esac`)
			tool("curl", `[[ "$*" = *"/refs/tags/$LATEST.tar.gz" ]]; echo source; exit `+cmp.Or(tc.curl, "0"))
			tool("shasum", `[[ "$1 $2" = "-a 256" ]]; read -r line < "${3:-/dev/stdin}"; case "$line" in source) echo `+tapSourceSHA+`;; app) echo `+tapAppSHA+`;; esac`)
			tool("ruby", `[[ $1 = -c && -s $2 ]]; exit `+cmp.Or(tc.ruby, "0"))
			testFile(t, filepath.Join(tools, "git"), "#!"+filepath.Join(tools, "bash")+`
set -eu
case "$1" in
clone) echo "$2" > "$PUSHED.cloned"; exec "`+realGit+`" clone -q "$REMOTE" "$3";;
fetch) [[ "$*" = "fetch --depth 1 origin tag $LATEST" ]];;
push)
  shift
  [[ $GIT_SSH_COMMAND = "ssh -i $HOME/.ssh/tap -o IdentitiesOnly=yes -o UserKnownHostsFile=$HOME/.ssh/known_hosts -o StrictHostKeyChecking=yes" ]]
  [[ $(cat "$HOME/.ssh/tap") = a-key && $(cat "$HOME/.ssh/known_hosts") = "github.com ssh-ed25519 "* ]]
  echo "$*" > "$PUSHED";;
*) if [[ -n ${TAP_KEY:-} ]]; then echo "git $* had the tap's key" >> "$PUSHED.key"; fi
  exec "`+realGit+`" "$@";;
esac`, 0700)

			key := map[string]string{"": "a-key"}[tc.key]
			values := map[string]string{
				"${{ github.token }}":                          "a-token",
				"${{ inputs.tag || github.ref_name }}":         tc.tag,
				releaseTapKey:                                  key,
				"${{ secrets.HOMEBREW_TAP_DEPLOY_KEY != '' }}": strconv.FormatBool(key != ""),
			}
			code, out := 0, ""
			for _, step := range releaseTapSteps(t) {
				env := append(ciPlanEnv(home), "GITHUB_REPOSITORY=eyadsibai/rimokon", "PUSHED="+pushed, "REMOTE="+remote, "LATEST="+tc.latest, "PATH="+tools)
				for _, v := range ciStepEnv.FindAllStringSubmatch(step.env, -1) {
					value, ok := values[v[2]]
					if !ok {
						t.Fatalf("step %q has %s, which this test doesn't know", step.name, v[0])
					}
					env = append(env, v[1]+"="+value)
				}
				r := runPackaging(t, root, tools, env, true, "-e", "-c", step.script)
				if code, out = r.code, out+r.out; code != 0 {
					break
				}
			}
			if code != tc.code || tc.says != "" && !strings.Contains(out, tc.says) {
				t.Errorf("ended with %d, want %d, and said %q; want %q in it", code, tc.code, out, tc.says)
			}
			if had, err := os.ReadFile(pushed + ".key"); err == nil {
				t.Errorf("not the push, and it had the key:\n%s", had)
			}
			if !tc.pushes {
				if got, err := os.ReadFile(pushed); err == nil {
					t.Errorf("pushed %q", got)
				}
				return
			}
			if got := packagingRead(t, pushed+".cloned"); got != "https://github.com/eyadsibai/homebrew-tap.git\n" {
				t.Errorf("cloned %q: that needs the key", got)
			}
			if got := packagingRead(t, pushed); got != "--no-verify git@github.com:eyadsibai/homebrew-tap.git HEAD\n" {
				t.Errorf("pushed %q", got)
			}
			// What was pushed is the clone's commit
			version := strings.TrimPrefix(tc.latest, "v")
			show := exec.Command(realGit, "-C", filepath.Join(root, "tap"), "show", "--format=%s", "--no-renames", "--name-status", "HEAD")
			show.Env = ciPlanEnv(home)
			committed, err := show.Output()
			if err != nil || strings.Join(strings.Fields(string(committed)), " ") != "rimokon "+version+" "+changes {
				t.Errorf("committed %q (%v), want rimokon %s with %s", committed, err, version, changes)
			}
			for _, name := range []string{"Casks/rimokon.rb", "Formula/rimokon.rb"} {
				text := packagingRead(t, filepath.Join(root, "tap", name))
				want := []string{"refs/tags/" + tc.latest + ".tar.gz", `sha256 "` + tapSourceSHA + `"`}
				if strings.HasPrefix(name, "Casks/") {
					want = []string{`version "` + version + `"`, `sha256 "` + tapAppSHA + `"`}
				}
				packagingRequireContains(t, text, want...)
			}
		})
	}
}
