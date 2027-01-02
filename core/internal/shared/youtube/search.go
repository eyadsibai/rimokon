// Package youtube recognizes pasted links, searches with yt-dlp and tells a TV app
// what to play through the YouTube lounge. Each driver finds its own screen ID.
package youtube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// linkRe matches a pasted link only when it fills the whole input.
var linkRe = lazy.Pattern(`(?i)^https?://\S+$`)

// IsLink says whether s, its whitespace runs made one space (" ".join(s.split())), is a
// pasted link rather than a search: a search for its words would find junk.
func IsLink(s string) bool { return linkRe.MatchString(strings.Join(textfmt.Fields(s), " ")) }

// ErrLink is what a search that's a link says.
var ErrLink = errors.New("that's a link, not a search: play it with rimokon tv youtube (a YouTube " +
	"video) or rimokon cast (any other link)")

// ErrNotJSON means yt-dlp returned invalid JSON. The command exits with status 2.
var ErrNotJSON = errors.New("yt-dlp's answer isn't JSON")

// anyLinkRe finds links in yt-dlp errors. Treat İ and ı as variants of i, including in a
// scheme. A word boundary in Go would miss them at the start of the link.
var (
	anyLinkRe         = lazy.Pattern(`(?i)(?:\b[a-z]|[İı])[a-z0-9İı+.-]*://\S+`)
	afterSearchLinkRe = lazy.Pattern(`^\S*?://\S+`)
)

func isLinkTailPunct(s string) bool {
	for _, r := range s {
		if !strings.ContainsRune("'\"’”)]}>.,;", r) {
			return false
		}
	}
	return true
}

// isLinkSpace matches RE2's \s (what anyLinkRe's \S+ stops at).
func isLinkSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func missingSearchTool() error {
	return fmt.Errorf("YouTube search needs yt-dlp (%s)", installhint.YTDLP.Hint())
}

// Search writes one JSON line per video, up to n results. Pass the search to yt-dlp
// as a quoted option on stdin so it stays out of the process list. Replace the query and
// links in errors with "the search" and "the link".
func Search(ctx context.Context, query string, n int, out io.Writer) error {
	query = strings.Join(textfmt.Fields(query), " ")
	if linkRe.MatchString(query) {
		return ErrLink
	}
	path, err := exec.LookPath("yt-dlp")
	if err != nil {
		return missingSearchTool()
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--flat-playlist", "-J", "--no-warnings", "--config-locations", "-")
	cmd.Args[0] = "yt-dlp"
	// The downloader may run helpers. Cancel its group and bound the wait for its pipes.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	cmd.Stdin = strings.NewReader(textfmt.ShellQuote(fmt.Sprintf("ytsearch%d:%s", n, query)) + "\n")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if strings.TrimSpace(stderr.String()) != "" && rimokonlog.Debugging() {
		// yt-dlp's own words, at DEBUG: the lines about the search left out, links redacted
		lines := strings.Split(hideSearch(stderr.String(), query), "\n")
		var keep []string
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				keep = append(keep, l)
			}
		}
		for _, l := range keep[max(0, len(keep)-40):] {
			rimokonlog.Log("yt-dlp", "DEBUG", l)
		}
	}
	if ctx.Err() != nil {
		return fmt.Errorf("Command '%s' timed out after 60 seconds", "yt-dlp")
	}
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return missingSearchTool()
	}
	if err != nil {
		lines := textfmt.SplitLines(textfmt.Strip(textfmt.DecodeIgnore([]byte(stderr.String()))))
		why := "yt-dlp failed"
		if len(lines) > 0 {
			why = lines[len(lines)-1]
		}
		return errors.New(searchError(why, query))
	}
	v, err := jsonv.Load([]byte(stdout.String()))
	if err != nil {
		return ErrNotJSON
	}
	entries, _ := jsonv.AsObject(v).Get("entries").([]any)
	var b strings.Builder
	for _, e := range entries {
		d := jsonv.AsObject(e)
		if d == nil || !jsonv.Truthy(d.Get("id")) {
			continue
		}
		orEmpty := func(k string) any {
			if jsonv.Truthy(d.Get(k)) {
				return d.Get(k)
			}
			return ""
		}
		row := jsonv.NewObject().Set("id", d.Get("id")).Set("title", orEmpty("title")).Set("channel", orEmpty("channel")).
			Set("duration", d.Get("duration")).Set("live", d.Get("live_status") == "is_live").Set("views", d.Get("view_count"))
		b.WriteString(jsonv.Dumps(row, false) + "\n")
	}
	_, err = io.WriteString(out, b.String())
	return err
}

// hideSearch removes lines that mention the query, its encoded forms or yt-dlp's own
// search terms before hiding links. A link may be part of the query, so replacing
// it first could leave the rest of the query visible.
func hideSearch(text, query string) string {
	q := strings.Join(textfmt.Fields(query), " ")
	var forms []string
	for _, f := range append([]string{q}, searchEncodings(q)...) {
		if f != "" {
			forms = append(forms, foldI.Replace(textfmt.Lower(f)))
		}
	}
	lines := textfmt.SplitLines(text)
	for i, line := range lines {
		low := foldI.Replace(strings.Join(textfmt.Fields(textfmt.Lower(line)), " "))
		about := strings.Contains(low, "ytsearch") || strings.Contains(low, "youtube:search")
		for _, f := range forms {
			about = about || strings.Contains(low, f)
		}
		if about {
			line = "(a line about the search, left out)"
		}
		lines[i] = anyLinkRe.ReplaceAllString(line, "the link")
	}
	return strings.Join(lines, "\n")
}

// foldI treats both İ and ı as i so a change in case cannot reveal the search.
var foldI = strings.NewReplacer("i̇", "i", "ı", "i", "İ", "i")

// quoteFoldI matches literal text, treating i, I, İ and ı alike. Go's (?i) misses some of these.
func quoteFoldI(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'i', 'I', 'İ', 'ı':
			b.WriteString("[iIİı]")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return b.String()
}

type span struct {
	start, end int
	link       bool
}

// searchError hides both the query and links in a message. Find both in the original
// text and merge overlaps. A query covering a whole link becomes "the search". A link
// partly matched by a query, or formed by a query followed by ://, becomes "the link".
func searchError(text, query string) string {
	searches := searchSpans(text, query)
	var spans []span
	for _, m := range searches {
		spans = append(spans, span{m[0], m[1], false})
		if after := afterSearchLinkRe.FindStringIndex(text[m[1]:]); after != nil {
			spans = append(spans, span{m[0], m[1] + after[1], true})
		}
	}
	for _, m := range anyLinkRe.FindAllStringIndex(text, -1) {
		ls, le := m[0], m[1]
		covered := false
		for _, sm := range searches {
			if sm[0] <= ls && ls < sm[1] && sm[1] <= le && isLinkTailPunct(text[sm[1]:le]) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		spans = append(spans, span{ls, le, true})
	}
	if len(spans) == 0 {
		return text
	}
	slices.SortFunc(spans, func(a, b span) int {
		if a.start != b.start {
			return a.start - b.start
		}
		if a.end != b.end {
			return b.end - a.end // longer span first so a covering search precedes its link
		}
		if a.link != b.link {
			if !a.link {
				return -1
			}
			return 1
		}
		return 0
	})
	var out strings.Builder
	pos := 0
	for i := 0; i < len(spans); {
		s, e, isLink := spans[i].start, spans[i].end, spans[i].link
		origEnd := e
		for i++; i < len(spans) && spans[i].start < e; i++ {
			if spans[i].end > e {
				e = spans[i].end
			}
			if isLink || e > origEnd {
				for e < len(text) && !isLinkSpace(text[e]) {
					e++
				}
			}
		}
		out.WriteString(text[pos:s])
		if !isLink && e == origEnd {
			out.WriteString("the search")
		} else {
			out.WriteString("the link")
		}
		pos = e
	}
	out.WriteString(text[pos:])
	return out.String()
}

// nameNoSearch replaces the query with "the search" even when its case or spacing changes
// or its words are URL-encoded.
func nameNoSearch(text, query string) string {
	spans := searchSpans(text, query)
	if len(spans) == 0 {
		return text
	}
	var out strings.Builder
	last := 0
	for _, m := range spans {
		out.WriteString(text[last:m[0]])
		out.WriteString("the search")
		last = m[1]
	}
	out.WriteString(text[last:])
	return out.String()
}

// searchEncodings covers + and %20 for spaces and both / and %2F for slashes.
func searchEncodings(q string) []string {
	plus := url.QueryEscape(q)
	forms := []string{plus, strings.ReplaceAll(plus, "+", "%20")}
	for _, f := range forms[:2] {
		forms = append(forms, strings.ReplaceAll(f, "%2F", "/"))
	}
	if strings.Contains(q, " ") {
		forms = append(forms, strings.ReplaceAll(q, " ", "+"), strings.ReplaceAll(q, " ", "%20"))
	}
	slices.Sort(forms)
	return slices.Compact(forms)
}

// spaceRe allows whitespace between words, including vertical tabs, U+001C to U+001F and NBSP.
const spaceRe = `[\s\x0b\x1c-\x1f\p{Z}\x{85}]+`

// searchSpans finds every non-overlapping match of query in text (as given with any spacing,
// any case, or URL-encoded), checking whole-word boundaries only on edges of query that are
// letters or digits (isAlnum) so a search starting or ending with punctuation still matches.
func searchSpans(text, query string) [][2]int {
	words := textfmt.Fields(query)
	if len(words) == 0 {
		return nil
	}
	q := strings.Join(words, " ")
	for i, w := range words {
		words[i] = quoteFoldI(w)
	}
	forms := []string{strings.Join(words, spaceRe)}
	for _, f := range searchEncodings(q) {
		if f != q {
			forms = append(forms, quoteFoldI(f))
		}
	}
	// Try each form in turn. Check a boundary only if that end of the query is an ASCII
	// letter or digit. Use isAlnum for the neighbouring character.
	lead, trail := isASCIIAlnum(q[0]), isASCIIAlnum(q[len(q)-1])
	res := make([]*regexp.Regexp, len(forms))
	for i, f := range forms {
		res[i] = regexp.MustCompile("(?i)^(?:" + f + ")")
	}
	var spans [][2]int
	for i := 0; i < len(text); {
		end := -1
		if before, _ := utf8.DecodeLastRuneInString(text[:i]); !lead || i == 0 || !isAlnum(before) {
			for _, re := range res {
				if m := re.FindStringIndex(text[i:]); m != nil && (!trail || i+m[1] == len(text) || !isAlnum(firstRune(text[i+m[1]:]))) {
					end = i + m[1]
					break
				}
			}
		}
		if end <= i {
			_, size := utf8.DecodeRuneInString(text[i:]) // a match starts at a letter, not inside one
			i += size
			continue
		}
		spans = append(spans, [2]int{i, end})
		i = end
	}
	return spans
}

// isAlnum includes İ, ı, ſ and K because their case variants include ASCII letters.
func isAlnum(r rune) bool {
	switch r {
	case 'İ', 'ı', 'ſ', '\u212a':
		return true
	}
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func isASCIIAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}
