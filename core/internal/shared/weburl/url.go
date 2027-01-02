// Package weburl splits, joins and quotes links. Every command must interpret a link
// and report errors in the same way.
package weburl

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// URL keeps absent parts distinct from empty ones because they join differently.
type URL struct {
	Scheme, Netloc, Path, Query, Fragment string
	HasNetloc, HasQuery, HasFragment      bool
}

var errInvalidIPv6 = errors.New("Invalid IPv6 URL")

const schemeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+-."

// SplitURL splits a link and checks its brackets. For non-ASCII hosts, callers must
// also use CheckNetloc to catch delimiters hidden by normalization.
func SplitURL(url string) (URL, error) {
	var u URL
	url = strings.TrimLeftFunc(url, func(r rune) bool { return r <= ' ' })
	url = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(url)
	if i := strings.IndexByte(url, ':'); i > 0 && isASCIIAlpha(url[0]) {
		ok := true
		for j := 0; j < i; j++ {
			if strings.IndexByte(schemeChars, url[j]) < 0 {
				ok = false
				break
			}
		}
		if ok {
			u.Scheme, url = strings.ToLower(url[:i]), url[i+1:]
		}
	}
	if strings.HasPrefix(url, "//") {
		end := len(url)
		for _, c := range "/?#" {
			if i := strings.IndexRune(url[2:], c); i >= 0 && i+2 < end {
				end = i + 2
			}
		}
		u.Netloc, url, u.HasNetloc = url[2:end], url[end:], true
		open, closed := strings.Contains(u.Netloc, "["), strings.Contains(u.Netloc, "]")
		if open != closed {
			return u, errInvalidIPv6
		}
		if open {
			if err := checkBracketedNetloc(u.Netloc); err != nil {
				return u, err
			}
		}
	}
	if i := strings.IndexByte(url, '#'); i >= 0 {
		url, u.Fragment, u.HasFragment = url[:i], url[i+1:], true
	}
	if i := strings.IndexByte(url, '?'); i >= 0 {
		url, u.Query, u.HasQuery = url[:i], url[i+1:], true
	}
	u.Path = url
	return u, nil
}

func isASCIIAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func checkBracketedNetloc(netloc string) error {
	hostport := netloc[strings.LastIndexByte(netloc, '@')+1:]
	var host string
	if before, bracketed, ok := strings.Cut(hostport, "["); ok {
		if before != "" {
			return errInvalidIPv6
		}
		var port string
		host, port, _ = strings.Cut(bracketed, "]")
		if port != "" && !strings.HasPrefix(port, ":") {
			return errInvalidIPv6
		}
	} else {
		host, _, _ = strings.Cut(hostport, ":")
	}
	if strings.HasPrefix(host, "v") || strings.HasPrefix(host, "V") {
		dot := strings.IndexByte(host, '.')
		if dot < 2 || dot == len(host)-1 || strings.Trim(host[1:dot], "0123456789abcdefABCDEF") != "" {
			return errors.New("IPvFuture address is invalid")
		}
		return nil
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return errors.New(textfmt.Repr(host) + " does not appear to be an IPv4 or IPv6 address")
	}
	if addr.Is4() {
		return errors.New("An IPv4 address cannot be in brackets")
	}
	return nil
}

// Hostname returns the lowercase host without brackets or a port, or "" when absent.
func (u URL) Hostname() string {
	hostinfo := u.Netloc[strings.LastIndexByte(u.Netloc, '@')+1:]
	var host string
	if _, bracketed, ok := strings.Cut(hostinfo, "["); ok {
		host, _, _ = strings.Cut(bracketed, "]")
	} else {
		host, _, _ = strings.Cut(hostinfo, ":")
	}
	if host == "" {
		return ""
	}
	h, zone, ok := strings.Cut(host, "%")
	if ok {
		return textfmt.Lower(h) + "%" + zone
	}
	return textfmt.Lower(h)
}

var usesRelative = set("", "ftp", "http", "gopher", "nntp", "imap", "wais", "file", "https", "shttp", "mms",
	"prospero", "rtsp", "rtsps", "rtspu", "sftp", "svn", "svn+ssh", "ws", "wss")
var usesNetloc = set("", "ftp", "http", "gopher", "nntp", "telnet", "imap", "wais", "file", "mms", "https",
	"shttp", "snews", "prospero", "rtsp", "rtsps", "rtspu", "rsync", "svn", "svn+ssh", "sftp", "nfs", "git",
	"git+ssh", "ws", "wss", "itms-services")

func set(items ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range items {
		m[s] = true
	}
	return m
}

func unsplit(scheme string, netloc *string, path string, query, fragment *string) string {
	url := path
	if netloc != nil {
		if url != "" && url[0] != '/' {
			url = "/" + url
		}
		url = "//" + *netloc + url
	} else if strings.HasPrefix(url, "//") {
		url = "//" + url
	}
	if scheme != "" {
		url = scheme + ":" + url
	}
	if query != nil {
		url += "?" + *query
	}
	if fragment != nil {
		url += "#" + *fragment
	}
	return url
}

func opt(s string, ok bool) *string {
	if ok {
		return &s
	}
	return nil
}

// Join resolves a reference against base.
func Join(base, url string) (string, error) {
	if base == "" {
		return url, nil
	}
	if url == "" {
		return base, nil
	}
	b, err := SplitURL(base)
	if err != nil {
		return "", err
	}
	u, err := SplitURL(url)
	if err != nil {
		return "", err
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = b.Scheme
	}
	if scheme != b.Scheme || (scheme != "" && !usesRelative[scheme]) {
		return url, nil
	}
	netloc := opt(u.Netloc, u.HasNetloc)
	query, fragment := opt(u.Query, u.HasQuery), opt(u.Fragment, u.HasFragment)
	if scheme == "" || usesNetloc[scheme] {
		if u.Netloc != "" {
			return unsplit(scheme, netloc, u.Path, query, fragment), nil
		}
		netloc = opt(b.Netloc, b.HasNetloc)
	}
	path := u.Path
	if path == "" {
		path = b.Path
		if query == nil {
			query = opt(b.Query, b.HasQuery)
			if fragment == nil {
				fragment = opt(b.Fragment, b.HasFragment)
			}
		}
		return unsplit(scheme, netloc, path, query, fragment), nil
	}
	baseParts := strings.Split(b.Path, "/")
	if baseParts[len(baseParts)-1] != "" {
		baseParts = baseParts[:len(baseParts)-1]
	}
	var segments []string
	if strings.HasPrefix(path, "/") {
		segments = strings.Split(path, "/")
	} else {
		segments = append(append([]string{}, baseParts...), strings.Split(path, "/")...)
		if len(segments) > 2 {
			mid := []string{segments[0]}
			for _, s := range segments[1 : len(segments)-1] {
				if s != "" {
					mid = append(mid, s)
				}
			}
			segments = append(mid, segments[len(segments)-1])
		}
	}
	var resolved []string
	for _, seg := range segments {
		switch seg {
		case "..":
			if len(resolved) > 0 {
				resolved = resolved[:len(resolved)-1]
			}
		case ".":
		default:
			resolved = append(resolved, seg)
		}
	}
	if last := segments[len(segments)-1]; last == "." || last == ".." {
		resolved = append(resolved, "")
	}
	joined := strings.Join(resolved, "/")
	if joined == "" {
		joined = "/"
	}
	return unsplit(scheme, netloc, joined, query, fragment), nil
}

// Quote escapes UTF-8 bytes except ASCII letters, digits and _.-~/.
func Quote(s string) string { return QuoteSafe(s, "/") }

// QuoteSafe escapes UTF-8 bytes except ASCII letters, digits, _.-~ and the ASCII characters in safe.
func QuoteSafe(s, safe string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isASCIIAlpha(c) || c >= '0' && c <= '9' || strings.IndexByte("_.-~", c) >= 0 || c < 0x80 && strings.IndexByte(safe, c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

// Unquote decodes %XX escapes as UTF-8, replacing invalid text with U+FFFD. A percent
// sign without two hex digits stays as it is.
func Unquote(s string) string {
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && unhex(s[i+1]) >= 0 && unhex(s[i+2]) >= 0 {
			out = append(out, byte(unhex(s[i+1])<<4|unhex(s[i+2])))
			i += 2
		} else {
			out = append(out, s[i])
		}
	}
	return textfmt.DecodeReplace(out)
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// nfkcDelimiters lists characters that normalize to text containing /, ?, #, @ or : in
// Unicode 16. Check one character at a time because NFKC never combines two into ASCII.
const nfkcDelimiters = "\u2047\u2048\u2049\u2100\u2101\u2105\u2106\u2a74\ufe13\ufe16\ufe55\ufe56\ufe5f\ufe6b" +
	"\uff03\uff0f\uff1a\uff1f\uff20"

// CheckNetloc rejects hosts with characters that turn into URL delimiters under NFKC.
func CheckNetloc(netloc string) error {
	if strings.ContainsAny(netloc, nfkcDelimiters) {
		return errors.New("netloc '" + netloc + "' contains invalid characters under NFKC normalization")
	}
	return nil
}
