// Package shows recognises public title IDs offline. Neither a link nor a
// free-form launch parameter is part of a saved show.
package shows

import (
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

// Title is one film, series, episode, clip or playlist. Its ID has all that the link says about which one it
// is, also where Rimokon knows no way to ask for it yet: a button saved today works once there is one.
type Title struct {
	Service string
	ID      string // as the link has it, after the kind that the owner chose, if any: movie:81411100
}

const (
	aUUID = `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`
	aSlug = `[a-z0-9][a-z0-9_-]{0,127}`
)

var (
	number   = lazy.Pattern(`^[0-9]{1,18}$`)
	video    = lazy.Pattern(`^[A-Za-z0-9_-]{11}$`)
	playlist = lazy.Pattern(`^playlist/[A-Za-z0-9_-]{13,64}$`) // (everybody's own "Watch later" is WL)
	shahid   = lazy.Pattern(`^((series|show|episode|movie|clip)-[0-9]{1,18}|season-[0-9]{1,18}-[0-9]{1,18})$`)
	prime    = lazy.Pattern(`^([A-Z0-9]{10}|[A-Z0-9]{26}|amzn1\.dv\.gti\.` + aUUID + `)$`)
	plex     = lazy.Pattern(`^(movie/` + aSlug + `|show/` + aSlug + `(/season/[0-9]{1,4}(/episode/[0-9]{1,5})?)?)$`)
	uuid     = lazy.Pattern(`^` + aUUID + `$`)
	disney   = lazy.Pattern(`^(entity-` + aUUID + `|play/` + aUUID + `|(movies|series)/[A-Za-z0-9]{12})$`)
	language = lazy.Pattern(`^[a-z]{2}(-[A-Za-z0-9]{2,3})?$`)
	amazon   = lazy.Pattern(`^((www|watch)\.)?amazon\.(com|co\.uk|de|co\.jp)$`) // Prime Video has its own site elsewhere
)

// Only these exact addresses are a service's own.
var hosts = map[string]string{
	"netflix.com": "Netflix", "www.netflix.com": "Netflix",
	"youtu.be": "YouTube", "youtube.com": "YouTube", "www.youtube.com": "YouTube", "m.youtube.com": "YouTube", "music.youtube.com": "YouTube",
	"shahid.mbc.net": "Shahid",
	"primevideo.com": "Prime Video", "www.primevideo.com": "Prime Video", "app.primevideo.com": "Prime Video",
	"watch.plex.tv":  "Plex",
	"disneyplus.com": "Disney+", "www.disneyplus.com": "Disney+",
}

// ErrNoLink is a paste with no link in it. What a Share button copies can have it on the next line.
var ErrNoLink = exitcode.Wrong("there's no link in that; copy the title's whole link, from https:// on")

var invalid = exitcode.Wrong("that link names no title on Netflix, YouTube, Shahid, Prime Video, Plex or Disney+; open the title's own page and copy its link")

func (s Title) Parts() (kind, id string) {
	k, v, ok := strings.Cut(s.ID, ":")
	if ok {
		return k, v
	}
	return "", s.ID
}

// Kinds are what the owner can say that a title is, when its link doesn't say it and a TV may have to know.
func (s Title) Kinds() []string {
	switch {
	case s.Service == "Netflix" && number.MatchString(s.ID):
		return []string{"movie", "series", "episode"}
	case s.Service == "Disney+" && uuid.MatchString(s.ID):
		return []string{"movie"}
	}
	return nil
}

// As is the title with one of its Kinds.
func (s Title) As(kind string) Title { return Title{s.Service, kind + ":" + s.ID} }

// Clip says whether it's one YouTube video, which is all that a TV's YouTubePlayer takes.
func (s Title) Clip() bool { return s.Service == "YouTube" && video.MatchString(s.ID) }

// Valid is also checked on manual edits. Only these literal values can
// reach a driver. An ID is never interpreted as an app name or a URL.
func (s Title) Valid() bool { return s.Mistake() == "" }

// Mistake is the field that's wrong, service or id, or "" when neither is.
func (s Title) Mistake() string {
	if !slices.Contains([]string{"Netflix", "YouTube", "Shahid", "Prime Video", "Plex", "Disney+"}, s.Service) {
		return "service"
	}
	if !s.validID() {
		return "id"
	}
	return ""
}

func (s Title) validID() bool {
	if kind, id := s.Parts(); kind != "" {
		return slices.Contains(Title{s.Service, id}.Kinds(), kind)
	}
	switch s.Service {
	case "Netflix":
		return number.MatchString(s.ID)
	case "Disney+":
		return uuid.MatchString(s.ID) || disney.MatchString(s.ID)
	case "YouTube":
		return video.MatchString(s.ID) || playlist.MatchString(s.ID)
	case "Shahid":
		return shahid.MatchString(s.ID)
	case "Prime Video":
		return prime.MatchString(s.ID)
	case "Plex":
		return plex.MatchString(s.ID)
	}
	return false
}

// Parse takes a paste, never looks it up, and returns only an ID. It follows no redirect. What a phone's
// Share button copies has words before the link, which are dropped.
func Parse(paste, kind string) (Title, error) {
	link, err := onlyLink(paste)
	if err != nil {
		return Title{}, err
	}
	host, parts, query := page(link)
	if len(parts) == 0 {
		return Title{}, invalid
	}
	t := titleOn(host, parts, query)
	if !t.Valid() {
		return Title{}, invalid
	}
	if kind == "" {
		return t, nil
	}
	if kinds := t.Kinds(); !slices.Contains(kinds, kind) {
		use := "leave --kind out"
		if len(kinds) > 0 {
			use = "use --kind " + strings.Join(kinds, " or ")
		}
		return Title{}, exitcode.Wrong("with this %s link, %s", t.Service, use)
	}
	return t.As(kind), nil
}

// onlyLink is the one link in a paste. Of two, nobody knows which was meant.
func onlyLink(paste string) (string, error) {
	paste = strings.TrimSpace(paste) // a paste often brings one along
	if len(paste) > 4096 || strings.ContainsFunc(paste, func(r rune) bool { return r != '\t' && unicode.IsControl(r) }) {
		return "", invalid
	}
	var links []string
	for _, word := range strings.FieldsFunc(paste, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("<>\"`", r) }) {
		if link := linkIn(word); link != "" && !slices.Contains(links, link) {
			links = append(links, link)
		}
	}
	switch len(links) {
	case 0:
		return "", ErrNoLink
	case 1:
		return links[0], nil
	}
	return "", exitcode.Wrong("paste one link, not several")
}

// linkIn is the link in a word, or "": without the words, brackets, full stop, emoji and unseen marks that
// touch it in a message. One that was cut short to show it stays wrong: its number would be another title's.
func linkIn(word string) string {
	before, _, ok := strings.Cut(word, "://")
	if !ok {
		return ""
	}
	if strings.HasSuffix(before, "https") {
		word = word[len(before)-len("https"):]
	}
	link := strings.TrimRightFunc(word, func(r rune) bool { // a title's address ends in a letter, a digit or one of these
		return r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_/", r)
	})
	if after := word[len(link):]; strings.Contains(after, "…") || strings.Contains(after, "..") {
		return word
	}
	return link
}

// page splits a link into its host, its path and its query. With no parts, it isn't a link to take.
func page(link string) (host string, parts []string, query url.Values) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Host == "" || u.Host != u.Hostname() || strings.ContainsAny(u.Path, "\\?#") {
		return "", nil, nil
	}
	// Some slugs are Arabic. Decode their bytes, but never an escaped path
	// separator, a dot segment, or a control character.
	path := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/")
	if strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.ContainsFunc(path, unicode.IsControl) {
		return "", nil, nil
	}
	parts = strings.Split(path, "/")
	for _, w := range parts {
		if w == "" || w == "." || w == ".." {
			return "", nil, nil
		}
	}
	if query, err = url.ParseQuery(u.RawQuery); err != nil {
		query = nil
	}
	return strings.ToLower(u.Host), parts, query
}

// pastLanguage drops the language or the country that a site is read in: /sa-en/title/ID, /en-GB/show/NAME.
func pastLanguage(parts []string) []string {
	if len(parts) > 1 && language.MatchString(parts[0]) {
		return parts[1:]
	}
	return parts
}

// titleOn is what a page of a service's site is about, which may not be a title.
func titleOn(host string, parts []string, query url.Values) Title {
	service := hosts[host]
	if amazon.MatchString(host) {
		service = "Prime Video"
	}
	id := ""
	switch service {
	case "Netflix":
		id = netflixID(pastLanguage(parts), query)
	case "YouTube":
		id = youTubeID(host, parts, query)
	case "Shahid":
		id = shahidID(pastLanguage(parts))
	case "Prime Video":
		id = primeID(parts, query)
	case "Plex": // its whole address is the ID: a film and a series can have the same name
		id = strings.Join(pastLanguage(parts), "/")
	case "Disney+":
		id = disneyID(pastLanguage(parts))
	}
	return Title{service, id}
}

// one is the value that a query has once under this name, or "".
func one(query url.Values, name string) string {
	if v := query[name]; len(v) == 1 {
		return v[0]
	}
	return ""
}

func netflixID(parts []string, query url.Values) string {
	if len(parts) == 2 && (parts[0] == "title" || parts[0] == "watch") {
		return parts[1]
	}
	if slices.Contains([]string{"browse", "search", "latest"}, parts[0]) { // a title opens over the page you were on
		return one(query, "jbv")
	}
	return ""
}

func youTubeID(host string, parts []string, query url.Values) string {
	if host == "youtu.be" && len(parts) == 1 {
		return parts[0]
	}
	switch path := strings.Join(parts, "/"); {
	case path == "watch":
		return one(query, "v")
	case path == "playlist", path == "embed/videoseries":
		return "playlist/" + one(query, "list")
	case path == "embed/live_stream": // whatever a channel sends just then
		return ""
	case len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live"):
		return parts[1]
	}
	return ""
}

func shahidID(parts []string) string {
	if len(parts) == 3 && (parts[0] == "series" || parts[0] == "shows" || parts[0] == "movies") {
		return parts[2]
	}
	if len(parts) == 4 && parts[0] == "player" { // player/episodes/NAME/id-874705
		kind := map[string]string{"episodes": "episode", "movies": "movie", "clips": "clip"}[parts[1]]
		if n, ok := strings.CutPrefix(parts[3], "id-"); ok {
			return kind + "-" + n
		}
	}
	return ""
}

func primeID(parts []string, query url.Values) string {
	if len(parts) > 2 && (parts[0] == "-" || parts[0] == "region") { // its language: /-/ar/detail/ID, /region/eu/detail/ID
		parts = parts[2:]
	}
	if len(parts) > 2 && parts[0] == "gp" && parts[1] == "video" { // on Amazon's own site
		parts = parts[2:]
	}
	if len(parts) == 1 && (parts[0] == "detail" || parts[0] == "watch") { // what its app shares
		if id := one(query, "gti"); id != "" {
			return id
		}
		return one(query, "asin")
	}
	if len(parts) > 2 && strings.HasPrefix(parts[len(parts)-1], "ref=") { // where on the site it was copied
		parts = parts[:len(parts)-1]
	}
	switch n := len(parts); {
	case (n == 2 || n == 3) && parts[0] == "detail":
		return parts[n-1]
	case n == 2 && parts[0] == "dp", n == 3 && parts[1] == "dp": // what it has film makers hand out
		return parts[n-1]
	}
	return ""
}

func disneyID(parts []string) string {
	switch {
	case len(parts) == 2 && parts[0] == "video":
		return parts[1]
	case len(parts) == 2 && parts[0] == "browse" && strings.HasPrefix(parts[1], "entity-"): // (page-… is a shelf of them)
		return parts[1]
	case len(parts) == 2 && parts[0] == "play":
		return "play/" + parts[1]
	case len(parts) == 3 && (parts[0] == "movies" || parts[0] == "series"):
		return parts[0] + "/" + parts[2]
	}
	return ""
}
