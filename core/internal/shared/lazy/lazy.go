// Package lazy has what a command prepares when it's first used, not as the program starts.
// Most commands use few of Rimokon's patterns and tables, and the bar, the pages and the
// media player's service start one every few seconds: preparing them all was most of what a
// short command cost (#185).
package lazy

import (
	"regexp"
	"sync"
)

// Regexp is a regexp.Regexp for a package's variable, which its first use compiles. Its
// methods are regexp's.
type Regexp struct {
	text string
	once sync.Once
	re   *regexp.Regexp
}

var patterns []*Regexp

// Pattern is regexp.MustCompile, later: a wrong text panics at the first use, and in the
// test that tries them all (internal/cli). It's for package variables alone, as each one is
// kept in a list for that test.
func Pattern(text string) *Regexp {
	r := &Regexp{text: text}
	patterns = append(patterns, r)
	return r
}

// Patterns are the texts of the patterns of every package in the program.
func Patterns() []string {
	texts := make([]string, len(patterns))
	for i, r := range patterns {
		texts[i] = r.text
	}
	return texts
}

// Get is the pattern itself.
func (r *Regexp) Get() *regexp.Regexp {
	r.once.Do(func() { r.re = regexp.MustCompile(r.text) })
	return r.re
}

func (r *Regexp) String() string { return r.text }

func (r *Regexp) Match(b []byte) bool                    { return r.Get().Match(b) }
func (r *Regexp) MatchString(s string) bool              { return r.Get().MatchString(s) }
func (r *Regexp) FindString(s string) string             { return r.Get().FindString(s) }
func (r *Regexp) FindStringIndex(s string) []int         { return r.Get().FindStringIndex(s) }
func (r *Regexp) FindSubmatch(b []byte) [][]byte         { return r.Get().FindSubmatch(b) }
func (r *Regexp) FindStringSubmatch(s string) []string   { return r.Get().FindStringSubmatch(s) }
func (r *Regexp) FindStringSubmatchIndex(s string) []int { return r.Get().FindStringSubmatchIndex(s) }
func (r *Regexp) FindAllString(s string, n int) []string { return r.Get().FindAllString(s, n) }
func (r *Regexp) FindAllStringIndex(s string, n int) [][]int {
	return r.Get().FindAllStringIndex(s, n)
}
func (r *Regexp) FindAllSubmatch(b []byte, n int) [][][]byte { return r.Get().FindAllSubmatch(b, n) }
func (r *Regexp) FindAllStringSubmatch(s string, n int) [][]string {
	return r.Get().FindAllStringSubmatch(s, n)
}
func (r *Regexp) FindAllStringSubmatchIndex(s string, n int) [][]int {
	return r.Get().FindAllStringSubmatchIndex(s, n)
}
func (r *Regexp) ReplaceAll(src, repl []byte) []byte { return r.Get().ReplaceAll(src, repl) }
func (r *Regexp) ReplaceAllString(src, repl string) string {
	return r.Get().ReplaceAllString(src, repl)
}
func (r *Regexp) ReplaceAllLiteralString(src, repl string) string {
	return r.Get().ReplaceAllLiteralString(src, repl)
}
func (r *Regexp) ReplaceAllStringFunc(src string, repl func(string) string) string {
	return r.Get().ReplaceAllStringFunc(src, repl)
}
func (r *Regexp) Split(s string, n int) []string { return r.Get().Split(s, n) }
