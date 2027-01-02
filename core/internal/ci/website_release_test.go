package ci

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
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
	ciWorkflowContains(t, "the website's first job", "\n"+pages.jobs["check"], `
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

// The job that runs the release's code can only read. The one that may publish runs none: it takes what the
// first one has packed, and only if that one has passed.
func TestTheWebsitesDeployRunsNoCodeOfOurs(t *testing.T) {
	pages := ciWorkflowRead(t, ".github/workflows/pages.yml")
	if _, may, _ := strings.Cut(pages.head, "\npermissions:\n"); strings.TrimSpace(may) != "contents: read" {
		t.Errorf("each job of pages.yml may %q, want only to read", may)
	}
	ciWorkflowExcludes(t, "the job that checks", pages.jobs["check"], "permissions:", "environment:")
	ciWorkflowContains(t, "the job that publishes", "\n"+pages.jobs["deploy"], "\n    needs: check\n",
		"\n    permissions:\n      pages: write\n      id-token: write\n    ", "\n      name: github-pages\n")
	if len(pages.jobs) != 2 {
		t.Errorf("pages.yml has %d jobs, want two", len(pages.jobs))
	}
	for _, s := range websiteSteps(t, "deploy") {
		if action, _, _ := strings.Cut(s.uses, "@"); action != "actions/deploy-pages" || s.script != "" {
			t.Errorf("the job that publishes has more than that: %+v", s)
		}
	}
}

// websiteStep is a step of one of the website's jobs: an action with what it's given, or a shell script.
type websiteStep struct {
	uses, when, dir, script string
	id                      string
	given                   map[string]string
}

func websiteSteps(t *testing.T, job string) (steps []websiteStep) {
	t.Helper()
	field := regexp.MustCompile(`(?m)^(?: {8})?(id|if|uses|working-directory): (.*)$`)
	given := regexp.MustCompile(`(?m)^ {10}([A-Za-z_-]+): (.*)$`)
	_, text, _ := strings.Cut("\n"+ciWorkflowRead(t, ".github/workflows/pages.yml").jobs[job], "\n    steps:")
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

// Both jobs' steps in their order, with folders for what GitHub would check out and stand-ins for gh and go. What
// goes out has to have been checked in the newest release's own source: in its tag's commit, as a branch can have
// the tag's name.
func TestWebsiteIsTheNewestReleases(t *testing.T) {
	const commit = "0123456789012345678901234567890123456789"
	for _, tc := range []struct {
		name, newest, corrected string
		noTag                   bool   // GitHub doesn't say which commit the tag is
		has                     string // what the release's source has of the check
		refused                 bool   // a command on it isn't the release's
		checked, out            string
	}{
		{name: "a release", newest: "v0.14.1", has: "TestExamplesWork", checked: "v0.14.1's site by v0.14.1's program", out: "v0.14.1's site"},
		{name: "a correction", newest: "v0.14.1", corrected: "site-fix", has: "TestExamplesWork", checked: "site-fix's site by v0.14.1's program", out: "site-fix's site"},
		{name: "a correction with a command of the next release", newest: "v0.14.1", corrected: "site-fix", has: "TestExamplesWork", refused: true, checked: "site-fix's site by v0.14.1's program"},
		{name: "a release from before the check", newest: "v0.13.0", corrected: "site-fix", has: "TestExamplesThatWouldNotWork"},
		{name: "no answer about the newest release"},
		{name: "no answer about its tag", newest: "v0.14.1", noTag: true, has: "TestExamplesWork"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, tools := t.TempDir(), packagingTools(t, "bash", "cat", "cp", "mkdir", "mv", "rm", "grep")
			checked, output := filepath.Join(t.TempDir(), "checked"), filepath.Join(t.TempDir(), "output")
			tool := func(name, script string) {
				testFile(t, filepath.Join(tools, name), "#!"+filepath.Join(tools, "bash")+"\nset -eu\n"+script, 0700)
			}
			tool("sleep", "")
			// (as gh does, an error's answer is on stdout too)
			tool("gh", `[[ $GH_TOKEN = a-token && -n $NEWEST ]]
case "$*" in
"release view -R eyadsibai/rimokon --json tagName -q .tagName") echo "$NEWEST";;
"api repos/eyadsibai/rimokon/commits/refs/tags/$NEWEST --jq .sha") [[ $NO_TAG = false ]] || { echo '{"status":"422"}'; exit 1; }; echo `+commit+`;;
*) exit 2;;
esac`)
			whose := map[string]string{commit: tc.newest, tc.corrected: tc.corrected}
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
			for _, s := range append(websiteSteps(t, "check"), websiteSteps(t, "deploy")...) {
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
					env := []string{"GITHUB_REPOSITORY=eyadsibai/rimokon", "GITHUB_OUTPUT=" + output, "NEWEST=" + tc.newest, "NO_TAG=" + strconv.FormatBool(tc.noTag), "CHECKED=" + checked}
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
					who := whose[s.given["ref"]]
					if there, _ := os.ReadDir(into); who == "" || len(there) > 0 {
						t.Fatalf("checks out %q, where there is %v already: want the tag's commit or the correction", s.given["ref"], there)
					}
					if s.given["persist-credentials"] != "false" {
						t.Errorf("the token stays in the checkout of %s", who)
					}
					for name, text := range map[string]string{"site/index.html": "site", "site/tv/lg.html": "site", "assets/logo.svg": "site", "core/program": "program"} {
						ciWorkflowWrite(t, into, name, who+"'s "+text)
					}
				case "actions/setup-go":
					tool("go", `case "$*" in
"test -list . ./internal/cli") echo `+tc.has+`;;
"test -run ^TestExamplesWork$ ./internal/cli") echo "$(cat ../site/index.html) by $(cat program)" > "$CHECKED"; exit `+map[bool]string{true: "1", false: "0"}[tc.refused]+`;;
*) exit 2;;
esac`)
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
