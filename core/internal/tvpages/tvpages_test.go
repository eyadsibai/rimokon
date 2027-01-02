package tvpages

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

const root = "../../../"

func read(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(root + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func made(t *testing.T) map[string]string {
	t.Helper()
	files, err := Pages(read(t, "site/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// The pages in site/tv are what these facts make, and there's one for each kind.
func TestThePagesAreMadeFromTheFacts(t *testing.T) {
	files := made(t)
	for _, kind := range config.OwnKinds {
		if files[kind+".html"] == "" {
			t.Errorf("no page for %s", kind)
		}
	}
	const how = "; RIMOKON_GOLDEN=write go test ./internal/tvpages writes it"
	for name, page := range files {
		path := root + "site/tv/" + name
		if os.Getenv("RIMOKON_GOLDEN") == "write" {
			if err := os.WriteFile(path, []byte(page), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if is, err := os.ReadFile(path); err != nil || string(is) != page {
			t.Errorf("site/tv/%s isn't what the facts make (%v)%s", name, err, how)
		}
	}
	there, _ := filepath.Glob(root + "site/tv/*")
	if len(there) != len(files) {
		t.Errorf("site/tv has %q", there)
	}
}

// Each page is found by its own name, from the home page and by search engines.
func TestThePagesCanBeFound(t *testing.T) {
	home, sitemap := read(t, "site/index.html"), read(t, "site/sitemap.xml")
	seen := map[string]bool{}
	for _, p := range pages {
		for _, s := range []string{p.Title, p.About} {
			if s == "" || seen[s] {
				t.Errorf("%s: %q isn't its own", p.Kind, s)
			}
			seen[s] = true
		}
		if n := len([]rune(p.About)); n > 165 {
			t.Errorf("%s: %d letters is too long for a search result", p.Kind, n)
		}
		if !strings.Contains(home, `href="tv/`+p.File()+`"`) {
			t.Errorf("the home page has no link to %s", p.File())
		}
		if !strings.Contains(sitemap, "<loc>https://rimokon.dev/tv/"+p.File()+"</loc>") {
			t.Errorf("sitemap.xml lacks %s", p.File())
		}
	}
}

// What the pages say to type is there to be typed, and their links lead somewhere.
func TestCommandsAndLinks(t *testing.T) {
	help := read(t, "core/internal/cli/help-all.txt")
	commandRE := regexp.MustCompile(`<code>rimokon ([a-z-]+)`)
	hrefRE := regexp.MustCompile(`(?:href|src)="([^"]+)"`)
	idRE := regexp.MustCompile(` id="([^"]+)"`)
	for name, page := range made(t) {
		for _, m := range commandRE.FindAllStringSubmatch(page, -1) {
			if !regexp.MustCompile(`(?m)\brimokon (?:tv )?(?:[a-z]+ \| )*` + regexp.QuoteMeta(m[1]) + `\b`).MatchString(help) {
				t.Errorf("%s: rimokon help all has no rimokon %s", name, m[1])
			}
		}
		if at := strings.Index(page, "`"); at >= 0 {
			t.Errorf("%s: a stray mark: %q", name, page[at:min(at+30, len(page))])
		}
		for _, m := range hrefRE.FindAllStringSubmatch(page, -1) {
			link, part, _ := strings.Cut(m[1], "#")
			in, file := page, ""
			switch docs, isDoc := strings.CutPrefix(link, "https://github.com/eyadsibai/rimokon/blob/main/"); {
			case isDoc:
				file = docs
			case strings.HasPrefix(link, "https://"), link == "":
			case link == "../":
				file = "site/index.html"
			case strings.HasPrefix(link, "../assets/"):
				file = strings.TrimPrefix(link, "../")
			default:
				file = filepath.Join("site/tv", link)
			}
			if file != "" {
				in = read(t, file)
			}
			var ids []string
			for _, id := range idRE.FindAllStringSubmatch(in, -1) {
				ids = append(ids, id[1])
			}
			if strings.HasSuffix(file, ".md") {
				for _, h := range regexp.MustCompile(`(?m)^#+ (.+)$`).FindAllStringSubmatch(in, -1) {
					ids = append(ids, strings.ReplaceAll(regexp.MustCompile(`[^a-z0-9 _-]`).ReplaceAllString(strings.ToLower(h[1]), ""), " ", "-"))
				}
			}
			if part != "" && !slices.Contains(ids, part) {
				t.Errorf("%s: %s has no #%s", name, m[1], part)
			}
		}
	}
}

// What to do with the pairing prompt is only for a kind that pairs.
func TestPairingIsForAKindThatPairs(t *testing.T) {
	for _, p := range pages {
		_, pairs := device.Paired(p.Kind, "box")
		if nothing := strings.Contains(p.Paired, "nothing to pair") || strings.Contains(p.Paired, "no pairing"); nothing == pairs {
			t.Errorf("%s pairs: %t, and its page says %q", p.Kind, pairs, p.Paired)
		}
	}
}

// combined is one answer for several features: yes if it has all, no if it has none.
func combined(kind string, ids ...string) Answer {
	all := Answers(kind)
	first := all[ids[0]]
	for _, id := range ids {
		if all[id] != first {
			return Partly
		}
	}
	return first
}

// rows are the features that the website's table and the README's have as well, by a part of the
// row's name.
var rows = []struct {
	name string
	ids  []string
}{
	{"Power, inputs, apps, keys, terminal remote", []string{"power", "keys", "apps"}},
	{"Volume and mute", []string{"volume"}},
	{"Typing into the TV", []string{"type"}},
	{"Remote window on Linux", []string{"window"}},
	{"YouTube playback", []string{"youtube"}},
	{"What’s playing and where", []string{"playing"}},
	{"Cast files and web links", []string{"cast"}},
	{"full-screen message", []string{"message"}},
	{"See the TV’s screen on the laptop", []string{"shot"}},
	{"The TV as a wireless screen", []string{"screen"}},
}

// The website's table, the README's and the pages can't disagree.
func TestTheTablesSayTheSame(t *testing.T) {
	kinds := []string{"lg", "samsung", "androidtv", "firetv", "roku", "chromecast", "dlna", "cec"} // the columns
	compare := func(where, row string, cells []Answer) {
		t.Helper()
		for _, r := range rows {
			if !strings.Contains(row, r.name) {
				continue
			}
			if len(cells) != len(kinds) {
				t.Errorf("%s: %s has %d answers", where, r.name, len(cells))
				return
			}
			for i, kind := range kinds {
				if want := combined(kind, r.ids...); cells[i] != want {
					t.Errorf("%s: %s, on %s: %s, and its page says %s", where, r.name, kind, cells[i], want)
				}
			}
			return
		}
	}
	found := map[string]int{}
	note := func(where, row string) {
		for _, r := range rows {
			if strings.Contains(row, r.name) {
				found[where+r.name]++
			}
		}
	}

	cellRE := regexp.MustCompile(`<td class="(?:lg|ss|atv|ftv|rk|cc|dlna|cec) ([ypn])"`)
	for _, row := range regexp.MustCompile(`(?s)<tr><th scope="row">.*?</tr>`).FindAllString(read(t, "site/index.html"), -1) {
		var cells []Answer
		for _, m := range cellRE.FindAllStringSubmatch(row, -1) {
			cells = append(cells, Answer(m[1]))
		}
		compare("the website", row, cells)
		note("site", row)
	}

	inTable := false
	for _, line := range strings.Split(read(t, "README.md"), "\n") {
		inTable = strings.HasPrefix(line, "| Feature |") || inTable && strings.HasPrefix(line, "|")
		if !inTable {
			continue
		}
		cols := strings.Split(strings.ReplaceAll(line, "'", "’"), "|")
		var cells []Answer
		for _, c := range cols[2 : len(cols)-2] {
			switch c = strings.TrimSpace(c); {
			case strings.HasPrefix(c, "✅"):
				cells = append(cells, Yes)
			case strings.HasPrefix(c, "No"):
				cells = append(cells, No)
			default:
				cells = append(cells, Partly)
			}
		}
		compare("the README", cols[1], cells)
		note("readme", cols[1])
	}
	for _, r := range rows {
		if found["site"+r.name] != 1 || found["readme"+r.name] != 1 {
			t.Errorf("%q is in the website's table %d times and in the README's %d", r.name, found["site"+r.name], found["readme"+r.name])
		}
	}
}

// ways are the ways to control a TV that both front pages compare, and wayRows what they compare them by.
var (
	ways    = []string{"A remote for one device", "An app on the TV", "Rimokon"}
	wayRows = []string{"TVs and speakers", "What goes on the TV", "Beyond the remote", "Where you use it", "What you install"}
)

// untagged is a piece of the website as people read it.
func untagged(s string) string {
	return html.UnescapeString(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(s, ""))
}

// unmarked is a piece of the README as the website writes it: no marks, no links, and curly apostrophes.
func unmarked(s string) string {
	s = regexp.MustCompile(`\[([^]]+)\]\([^)]+\)`).ReplaceAllString(s, "$1")
	return strings.NewReplacer("**", "", "`", "", "'", "’").Replace(s)
}

// waysOnTheSite is the home page's table of the ways to control a TV: its head, then its rows. On a phone the
// head is hidden, so each answer has to carry the name of its way.
func waysOnTheSite(t *testing.T) [][]string {
	t.Helper()
	table := regexp.MustCompile(`(?s)<table class="ways"[^>]*>.*?</table>`).FindString(read(t, "site/index.html"))
	var all [][]string
	for _, row := range regexp.MustCompile(`(?s)<tr>.*?</tr>`).FindAllString(table, -1) {
		var cells []string
		for i, c := range regexp.MustCompile(`(?s)<t[hd]([^>]*)>(.*?)</t[hd]>`).FindAllStringSubmatch(row, -1) {
			cells = append(cells, untagged(c[2]))
			if len(all) > 0 && i > 0 && i <= len(ways) && c[1] != ` data-way="`+ways[i-1]+`"` {
				t.Errorf("the website: on a phone, %q has no %q above it: %q", cells[i], ways[i-1], c[1])
			}
		}
		all = append(all, cells)
	}
	return all
}

// waysInTheReadme is the README's table of them, as the home page writes it.
func waysInTheReadme(t *testing.T) [][]string {
	t.Helper()
	var all [][]string
	for _, line := range strings.Split(read(t, "README.md"), "\n") {
		if len(all) == 0 && !strings.HasPrefix(line, "| | "+ways[0]+" |") {
			continue
		}
		if !strings.HasPrefix(line, "|") {
			break
		}
		if strings.HasPrefix(line, "|---") {
			continue
		}
		var cells []string
		for _, c := range strings.Split(strings.Trim(line, "|"), "|") {
			cells = append(cells, strings.TrimSpace(unmarked(c)))
		}
		all = append(all, cells)
	}
	return all
}

// Both front pages compare the ways to control a TV, and with the same words.
func TestTheWaysAreComparedAlike(t *testing.T) {
	site, readme := waysOnTheSite(t), waysInTheReadme(t)
	for where, table := range map[string][][]string{"the website": site, "the README": readme} {
		if len(table) != 1+len(wayRows) {
			t.Errorf("%s compares the ways in %d rows, want %d", where, max(0, len(table)-1), len(wayRows))
			continue
		}
		if want := append([]string{""}, ways...); !slices.Equal(table[0], want) {
			t.Errorf("%s compares %q, want %q", where, table[0], want)
		}
		for i, name := range wayRows {
			row := table[1+i]
			if len(row) != 1+len(ways) || row[0] != name || slices.Contains(row, "") {
				t.Errorf("%s: row %d is %q, want %q and %d answers", where, 1+i, row, name, len(ways))
			}
		}
	}
	for i := range min(len(site), len(readme)) {
		if !slices.Equal(site[i], readme[i]) {
			t.Errorf("the website says\n\t%q\nand the README\n\t%q", site[i], readme[i])
		}
	}
}
