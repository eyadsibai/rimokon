package ci

import (
	"encoding/json"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/omarchy"
)

// What people get with `omarchy plugin add`: the mirror's own step, run on this repository's files as they are now, makes
// a repository that Omarchy takes, with a page whose pictures are there and whose links lead somewhere.
func TestThePluginsRepository(t *testing.T) {
	root, stage := packagingRoot(t), stagedPlugin(t)

	widget := filepath.Join(root, ".config/omarchy/plugins", omarchy.ID)
	want := append(filesIn(t, widget), "LICENSE", "README.md", "preview-arabic.png", "preview-light.png", "preview.png")
	slices.Sort(want)
	got := filesIn(t, stage)
	if !slices.Equal(got, want) {
		t.Errorf("it has %q, and the widget and its page are %q", got, want)
	}

	// Omarchy's rules for manifest.json (omarchy plugin validate), and every field that tells people what it is
	var m struct {
		SchemaVersion                                   int
		ID, Name, Version, Author, License, Description string
		Kinds                                           []string
		EntryPoints                                     map[string]string
		BarWidget                                       struct{ DisplayName, Description, Category, DefaultSection string }
	}
	if err := json.Unmarshal([]byte(packagingRead(t, filepath.Join(stage, "manifest.json"))), &m); err != nil {
		t.Fatal(err)
	}
	if m.SchemaVersion != 1 || m.ID != omarchy.ID || slices.Contains([]string{m.Name, m.Version, m.Author, m.License, m.Description,
		m.BarWidget.DisplayName, m.BarWidget.Description, m.BarWidget.Category, m.BarWidget.DefaultSection}, "") {
		t.Errorf("its manifest lacks something: %+v", m)
	}
	loads := map[string]string{"service": "service", "bar-widget": "barWidget"}
	for _, kind := range m.Kinds {
		if file := m.EntryPoints[loads[kind]]; file == "" || !slices.Contains(got, file) {
			t.Errorf("as a %s it would load %q, which isn't there", kind, file)
		}
	}

	page := packagingRead(t, filepath.Join(stage, "README.md"))
	for _, problem := range pageProblems(page, stage, root) {
		t.Error(problem)
	}
	for _, command := range []string{"omarchy plugin add " + omarchy.Repo + " --enable", "omarchy plugin update " + omarchy.ID, "omarchy plugin remove " + omarchy.ID} {
		if !strings.Contains(page, command) {
			t.Errorf("the page doesn't say %q", command)
		}
	}

	// Everybody who adds the widget downloads the pictures too
	size := int64(0)
	for _, name := range got {
		if !strings.HasSuffix(name, ".png") {
			continue
		}
		f, err := os.Open(filepath.Join(stage, name))
		if err != nil {
			t.Fatal(err)
		}
		picture, err := png.DecodeConfig(f)
		st, _ := f.Stat()
		f.Close()
		if err != nil || picture.Width < 600 {
			t.Errorf("%s is %d wide, %v: too little for a page", name, picture.Width, err)
		}
		size += st.Size()
	}
	if size > 1<<20 {
		t.Errorf("the pictures have %d bytes, more than 1 MiB", size)
	}
}

// stagedPlugin is the folder that the mirror would push, made from the files here.
func stagedPlugin(t *testing.T) string {
	t.Helper()
	checkout, home := t.TempDir(), t.TempDir()
	for _, name := range []string{".config/omarchy/plugins/" + omarchy.ID, "packaging/omarchy-plugin", "assets"} {
		if err := os.CopyFS(filepath.Join(checkout, name), os.DirFS(filepath.Join(packagingRoot(t), name))); err != nil {
			t.Fatal(err)
		}
	}
	ciWorkflowWrite(t, checkout, "LICENSE", packagingRead(t, filepath.Join(packagingRoot(t), "LICENSE")))
	ciWorkflowGit(t, home, checkout, "init", "-q")
	ciWorkflowGit(t, home, checkout, "add", ".")
	ciWorkflowGit(t, home, checkout, "commit", "-q", "-m", "fixture")
	output := filepath.Join(home, "outputs")
	testFile(t, output, "", 0600)
	tools := packagingTools(t, "bash", "git", "find", "mktemp", "cp", "jq")
	r := runPackaging(t, checkout, tools, []string{"RUNNER_TEMP=" + home, "GITHUB_OUTPUT=" + output}, false, "-e", "-c", mirrorStep(t, "rimokon-plugin-mirror.XXXXXX"))
	stage, ok := strings.CutPrefix(strings.TrimSpace(packagingRead(t, output)), "path=")
	if r.code != 0 || !ok {
		t.Fatalf("the mirror's step fails on the files here: %+v", r)
	}
	return stage
}

func filesIn(t *testing.T, dir string) (names []string) {
	t.Helper()
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// linkOrPicture is a link of a page, or the address of a picture in it.
var linkOrPicture = regexp.MustCompile(`\]\(([^)\s]+)\)|(?:src|href)="([^"]+)"`)

// pageProblems are the links and pictures of page that lead nowhere. Those without an address are for files beside it, in
// dir; those into Rimokon's repository have to be files and headings of the one in root. Other sites aren't asked.
func pageProblems(page, dir, root string) (problems []string) {
	for _, found := range linkOrPicture.FindAllStringSubmatch(page, -1) {
		link := found[1] + found[2]
		in, file := dir, link
		if rest, ours := strings.CutPrefix(link, "https://github.com/eyadsibai/rimokon"); ours {
			if rest == "" || rest == "/issues" {
				continue
			}
			in = root
			if file = strings.TrimPrefix(rest, "/blob/main/"); strings.HasPrefix(rest, "#") {
				file = "README.md" + rest
			}
		} else if strings.Contains(link, "://") {
			continue
		}
		file, heading, _ := strings.Cut(file, "#")
		text := page
		if file != "" {
			b, err := os.ReadFile(filepath.Join(in, file))
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s leads nowhere: %v", link, err))
				continue
			}
			text = string(b)
		}
		if heading != "" && !slices.Contains(headingLinks(text), heading) {
			problems = append(problems, fmt.Sprintf("%s leads to a page that has no such heading", link))
		}
	}
	return problems
}

func TestPageProblemsFindsThem(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	testFile(t, filepath.Join(dir, "here.png"), "", 0600)
	testFile(t, filepath.Join(root, "README.md"), "# The top\n\n## What you need, and why\n", 0600)
	const ours = "https://github.com/eyadsibai/rimokon"
	for page, want := range map[string]bool{
		`![a picture](here.png) <img src="here.png">`: true,
		`![a picture](gone.png)`:                      false,
		`<img src="gone.png">`:                        false,
		"[top](#here)\n## Here":                       true,
		"[top](#there)\n## Here":                      false,
		"[all](" + ours + ") [faults](" + ours + "/issues) [else](https://example.invalid/#x)": true,
		"[need](" + ours + "#what-you-need-and-why)":                                           true,
		"[need](" + ours + "/blob/main/README.md#what-you-need-and-why)":                       true,
		"[need](" + ours + "#what-you-want)":                                                   false,
		"[guide](" + ours + "/blob/main/docs/guide.md)":                                        false,
	} {
		if got := pageProblems(page, dir, root); (len(got) == 0) != want {
			t.Errorf("%s: %q", page, got)
		}
	}
}
