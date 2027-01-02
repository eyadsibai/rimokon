package ci

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The website tells of the newest release. So it goes out after each release, as the bar plugin does, and a
// change on main doesn't publish it: main has commands that nobody can install yet (#797).
func TestTheWebsiteFollowsTheRelease(t *testing.T) {
	pages := ciWorkflowRead(t, ".github/workflows/pages.yml")
	_, on, _ := strings.Cut(pages.head, "\non:\n")
	on, _, _ = strings.Cut(on, "\npermissions:\n")
	var events []string
	for _, event := range regexp.MustCompile(`(?m)^  ([a-z_]+):`).FindAllStringSubmatch(on, -1) {
		events = append(events, event[1])
	}
	if want := []string{"workflow_run", "workflow_dispatch"}; !reflect.DeepEqual(events, want) {
		t.Errorf("pages.yml starts on %q, want %q", events, want)
	}
	// (The release's own event wouldn't do: what a workflow publishes with its own token starts no other workflow. Nor would
	// a job in release.yml: to publish pages it needs id-token, which only the one that signs the files has there.)
	name, _, _ := strings.Cut(strings.TrimPrefix(ciPlanRead(t, ".github/workflows/release.yml"), "name: "), "\n")
	ciWorkflowContains(t, "pages.yml", on, "  workflow_run:\n    workflows: ["+name+"]\n    types: [completed]\n")
	ciWorkflowContains(t, "the website's job", "\n"+pages.jobs["deploy"], `
    if: >-
      (github.event_name == 'workflow_dispatch' && github.ref == 'refs/heads/main') ||
      (github.event.workflow_run.conclusion == 'success' &&
      github.event.workflow_run.event == 'push' &&
      github.event.workflow_run.head_repository.full_name == github.repository &&
      startsWith(github.event.workflow_run.head_branch, 'v'))
`)
	if !strings.Contains(ciPlanRead(t, "core/internal/cli/examples_test.go"), "\nfunc TestExamplesWork(") {
		t.Error("the check that pages.yml runs is gone: TestExamplesWork")
	}
}

// websiteStep is a step of the website's job: an action with what it's given, or a shell script.
type websiteStep struct {
	uses, when, dir, script string
	id                      string
	given                   map[string]string
}

func websiteSteps(t *testing.T) (steps []websiteStep) {
	t.Helper()
	field := regexp.MustCompile(`(?m)^(?: {8})?(id|if|uses|working-directory): (.*)$`)
	given := regexp.MustCompile(`(?m)^ {10}([A-Za-z_-]+): (.*)$`)
	_, text, _ := strings.Cut("\n"+ciWorkflowRead(t, ".github/workflows/pages.yml").jobs["deploy"], "\n    steps:")
	for _, step := range strings.Split(text, "\n      - ")[1:] {
		s := websiteStep{given: map[string]string{}}
		settings, _, shell := strings.Cut(step, "        run: |\n")
		if shell {
			s.script = ciWorkflowScript(t, step)
		}
		for _, f := range field.FindAllStringSubmatch(settings, -1) {
			*map[string]*string{"id": &s.id, "if": &s.when, "uses": &s.uses, "working-directory": &s.dir}[f[1]] = f[2]
		}
		for _, g := range given.FindAllStringSubmatch(settings, -1) {
			s.given[g[1]] = g[2]
		}
		steps = append(steps, s)
	}
	return steps
}

// The job's steps in their order, with folders for what GitHub would check out and stand-ins for gh and go. What
// goes out has to have been checked in the newest release's own source.
func TestWebsiteIsTheNewestReleases(t *testing.T) {
	for _, tc := range []struct {
		name, newest, corrected string
		has                     string // what the release's source has of the check
		refused                 bool   // a command on it isn't the release's
		checked, out            string
	}{
		{name: "a release", newest: "v0.14.1", has: "TestExamplesWork", checked: "v0.14.1's site by v0.14.1's program", out: "v0.14.1's site"},
		{name: "a correction", newest: "v0.14.1", corrected: "site-fix", has: "TestExamplesWork", checked: "site-fix's site by v0.14.1's program", out: "site-fix's site"},
		{name: "a correction with a command of the next release", newest: "v0.14.1", corrected: "site-fix", has: "TestExamplesWork", refused: true, checked: "site-fix's site by v0.14.1's program"},
		{name: "a release from before the check", newest: "v0.13.0", corrected: "site-fix", has: "TestExamplesThatWouldNotWork"},
		{name: "no answer about the newest release"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, tools := t.TempDir(), packagingTools(t, "bash", "cat", "cp", "mkdir", "mv", "rm", "grep")
			checked, output := filepath.Join(t.TempDir(), "checked"), filepath.Join(t.TempDir(), "output")
			tool := func(name, script string) {
				testFile(t, filepath.Join(tools, name), "#!"+filepath.Join(tools, "bash")+"\nset -eu\n"+script, 0700)
			}
			tool("sleep", "")
			tool("gh", `[[ "$*" = "release view -R eyadsibai/rimokon --json tagName -q .tagName" && $GH_TOKEN = a-token && -n $NEWEST ]]; echo "$NEWEST"`)
			values := map[string]string{"${{ github.token }}": "a-token", "${{ inputs.ref }}": tc.corrected}
			files := func(dir string) map[string]string {
				found := map[string]string{}
				for _, name := range []string{"index.html", "tv/lg.html", "assets/logo.svg"} {
					text, _ := os.ReadFile(filepath.Join(dir, name))
					found[name] = string(text)
				}
				return found
			}
			var uploaded, out map[string]string
			for _, s := range websiteSteps(t) {
				if s.when != "" && s.when != "inputs.ref != ''" {
					t.Fatalf("a step runs if %s, which this test doesn't know", s.when)
				}
				if s.when != "" && tc.corrected == "" {
					continue
				}
				for name, value := range s.given {
					if known, ok := values[value]; ok {
						s.given[name] = known
					} else if strings.Contains(value, "${{") {
						t.Fatalf("a step is given %s: %s, which this test doesn't know", name, value)
					}
				}
				action, _, _ := strings.Cut(s.uses, "@")
				switch action {
				case "": // a shell script
					env := []string{"GITHUB_REPOSITORY=eyadsibai/rimokon", "GITHUB_OUTPUT=" + output, "NEWEST=" + tc.newest, "CHECKED=" + checked}
					for name, value := range s.given {
						env = append(env, name+"="+value)
					}
					if r := runPackaging(t, filepath.Join(root, s.dir), tools, env, true, "-e", "-c", s.script); r.code != 0 {
						if tc.out != "" {
							t.Errorf("a step ended with %d: %s%s", r.code, s.script, r.out)
						}
						goto ended
					}
					if said, err := os.ReadFile(output); err == nil && s.id != "" {
						name, value, _ := strings.Cut(strings.TrimSpace(string(said)), "=")
						values["${{ steps."+s.id+".outputs."+name+" }}"] = value
					}
				case "actions/checkout":
					into := filepath.Join(root, s.given["path"])
					if there, _ := os.ReadDir(into); s.given["ref"] == "" || len(there) > 0 {
						t.Fatalf("checks out %q where there is %v already", s.given["ref"], there)
					}
					for name, text := range map[string]string{"site/index.html": "site", "site/tv/lg.html": "site", "assets/logo.svg": "site", "core/program": "program"} {
						ciWorkflowWrite(t, into, name, s.given["ref"]+"'s "+text)
					}
				case "actions/setup-go":
					tool("go", `case "$*" in
"test -list . ./internal/cli") echo `+tc.has+`;;
"test -run ^TestExamplesWork$ ./internal/cli") echo "$(cat ../site/index.html) by $(cat program)" > "$CHECKED"; exit `+map[bool]string{true: "1", false: "0"}[tc.refused]+`;;
*) exit 2;;
esac`)
				case "actions/configure-pages":
				case "actions/upload-pages-artifact":
					uploaded = files(filepath.Join(root, s.given["path"]))
				case "actions/deploy-pages":
					out = uploaded
				default:
					t.Fatalf("a step uses %s, which this test doesn't know", s.uses)
				}
			}
		ended:
			if got, _ := os.ReadFile(checked); strings.TrimSpace(string(got)) != tc.checked {
				t.Errorf("checked %q, want %q", got, tc.checked)
			}
			var want map[string]string
			if tc.out != "" {
				want = map[string]string{"index.html": tc.out, "tv/lg.html": tc.out, "assets/logo.svg": tc.out}
			}
			if !reflect.DeepEqual(out, want) {
				t.Errorf("published %q, want %q", out, want)
			}
		})
	}
}
