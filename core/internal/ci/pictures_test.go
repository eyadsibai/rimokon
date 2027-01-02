package ci

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	pageImage   = regexp.MustCompile(`<img\b[^>]*>`)
	imageFile   = regexp.MustCompile(`\b(?:src|data-anim)="([^"]+\.(?:png|gif))"`)
	imageWidth  = regexp.MustCompile(`\bwidth="(\d+)"`)
	imageHeight = regexp.MustCompile(`\bheight="(\d+)"`)
)

// misshapen are the pictures of a page of the website that it gives another shape than they have: it jumps as they
// come in. So a picture that's taken again with another size needs its width and height changed there too.
func misshapen(t *testing.T, root, page string) (problems []string) {
	t.Helper()
	size := func(re *regexp.Regexp, tag string) int {
		if m := re.FindStringSubmatch(tag); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
		return 0
	}
	for _, tag := range pageImage.FindAllString(page, -1) {
		width, height := size(imageWidth, tag), size(imageHeight, tag)
		for _, m := range imageFile.FindAllStringSubmatch(tag, -1) {
			path := filepath.Join(root, "site", m[1])
			if strings.HasPrefix(m[1], "assets/") { // pages.yml puts them there
				path = filepath.Join(root, m[1])
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			is, _, err := image.DecodeConfig(f)
			f.Close()
			if err != nil {
				t.Fatalf("%s: %v", m[1], err)
			}
			if want := (width*is.Height + is.Width/2) / is.Width; width == 0 || height < want-1 || height > want+1 {
				problems = append(problems, fmt.Sprintf("%s is %dx%d, and the page says width=\"%d\" height=\"%d\"", m[1], is.Width, is.Height, width, height))
			}
		}
	}
	return problems
}

func TestTheWebsitesPicturesHaveTheirShape(t *testing.T) {
	root := packagingRoot(t)
	page, err := os.ReadFile(filepath.Join(root, "site", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pageImage.FindAllString(string(page), -1)) < 8 {
		t.Error("the website has lost its pictures, or writes them another way")
	}
	for _, problem := range misshapen(t, root, string(page)) {
		t.Error(problem)
	}
	for tag, want := range map[string]int{
		`<img src="assets/mac-cast.png" width="1012" height="624" alt="">`:                                         0,
		`<img src="assets/mac-cast.png" width="506" height="312" alt="">`:                                          0,
		`<img src="assets/mac-cast.png" width="1012" height="700" alt="">`:                                         1,
		`<img src="assets/mac-cast.png" alt="">`:                                                                   1,
		`<img src="img/remote-still.png" data-anim="assets/remote.gif" width="400" height="500" alt="the remote">`: 2,
	} {
		if got := misshapen(t, root, tag); len(got) != want {
			t.Errorf("%s: %q, want %d", tag, got, want)
		}
	}
}
