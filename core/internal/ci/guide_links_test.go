package ci

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A link to a part of a page on GitHub, and one between the pages: the page, and the heading's anchor.
var (
	guideLink = regexp.MustCompile(`https://github\.com/eyadsibai/rimokon/blob/main/([\w./-]+\.md)#([^\s"'<>()\\]+)`)
	pageLink  = regexp.MustCompile(`\]\(([\w./-]*\.md)?#([^\s)]+)\)`)
	heading   = regexp.MustCompile(`(?m)^#{1,6} +(.+?) *#*$`)
	fenced    = regexp.MustCompile("(?ms)^ *```.*?^ *```")
	linkText  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	notAnchor = regexp.MustCompile(`[^\p{L}\p{N}\p{M}_ -]`)
	htmlID    = regexp.MustCompile(`(?:id|name)="([^"]+)"`)
)

// anchors are those of a page, as GitHub makes them from its headings.
func anchors(page string) map[string]bool {
	found := map[string]bool{}
	for _, m := range htmlID.FindAllStringSubmatch(page, -1) {
		found[m[1]] = true
	}
	for _, m := range heading.FindAllStringSubmatch(fenced.ReplaceAllString(page, ""), -1) {
		text := strings.ToLower(linkText.ReplaceAllString(m[1], "$1"))
		found[strings.ReplaceAll(notAnchor.ReplaceAllString(text, ""), " ", "-")] = true
	}
	return found
}

// A message that names a part of the guide is a dead end once the heading has other words.
func TestLinksIntoThePagesLeadToAHeading(t *testing.T) {
	root := packagingRoot(t)
	paths, err := noPythonPaths(root)
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]map[string]bool{}
	leads := func(page, anchor string) bool {
		if pages[page] == nil {
			data, err := os.ReadFile(filepath.Join(root, page))
			if err != nil {
				return false
			}
			pages[page] = anchors(string(data))
		}
		return pages[page][anchor]
	}
	links := 0
	for _, p := range paths {
		if strings.HasPrefix(p, "core/vendor/") || strings.HasPrefix(p, "docs/release-notes/") || strings.HasPrefix(p, "docs/design/") {
			continue // others' pages, and what was said then
		}
		full := filepath.Join(root, p)
		if st, err := os.Lstat(full); err != nil || !st.Mode().IsRegular() {
			continue // a link, or a file that's deleted and not committed yet
		}
		data, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		check := func(page, anchor string) {
			links++
			if !leads(page, anchor) {
				t.Errorf("%s links to %s#%s, and there's no such heading", p, page, anchor)
			}
		}
		for _, m := range guideLink.FindAllStringSubmatch(string(data), -1) {
			check(m[1], strings.TrimRight(m[2], ".,;`"))
		}
		if strings.HasSuffix(p, ".md") {
			for _, m := range pageLink.FindAllStringSubmatch(string(data), -1) {
				page := p
				if m[1] != "" {
					page = path.Join(path.Dir(p), m[1])
				}
				check(page, m[2])
			}
		}
	}
	if links < 50 {
		t.Errorf("only %d links found: the patterns don't find them any more", links)
	}
}
