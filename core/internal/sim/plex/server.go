//go:build linux || darwin

package plex

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

const version = "1.41.0.8994"

// library is the name of the part of a server that has its films.
const library = "com.plexapp.plugins.library"

// Item is a film or an episode on a server.
type Item struct {
	Key                     string // its ratingKey
	Type                    string // "movie" (also for ""), "episode" or "clip"
	Title, Show             string
	Year, Season, Number    int // Number is the episode's
	Length                  time.Duration
	Added                   int64
	Container, Video, Audio string // "": mp4, h264 and aac
	Parts                   int    // the files it's split into (0: one)
	File                    string // what its address serves ("": a few bytes)
	Subtitles               string // the text of its .srt ("": it has none)
}

// saved is what the server remembers of an item for one account.
type saved struct {
	at      time.Duration
	last    time.Time
	seen    bool // to its end
	next    bool // the episode after the one that was watched last
	started bool
}

// Connection is one way to reach a server, as plex.tv lists it.
type Connection struct {
	URI, Address       string
	Port               int
	Local, Relay, IPv6 bool
}

// ServerOptions is which server. The zero value is somebody else's, shared with the viewer.
type ServerOptions struct {
	Name  string
	ID    string   // its machineIdentifier ("": made from its name)
	Owner *Account // nil: somebody who isn't here
	CA    *CA      // it speaks https, with a certificate of this authority's
	// Strict has it refuse its list of players to everybody but its owner. Whether a real one does is unknown.
	Strict bool
}

// Server is a Plex Media Server.
type Server struct {
	*front
	opts   ServerOptions
	server simkit.Server
	url    string
	cloud  *Cloud

	mu      sync.Mutex
	gone    bool
	at      []Connection // what plex.tv says of it (nil: where it is)
	tokens  map[string]*Account
	old     []string // tokens it gave out once
	items   []Item
	saved   map[int]map[string]*saved // by the account, and the item
	queues  map[int]*queue
	players []*Player // those it sees, or passes commands on to
	count   int
	owners  []string // the owner's pages that were asked for
	latency time.Duration
}

// queue is a play queue.
type queue struct {
	id      int
	account *Account
	client  string
	item    string
}

// Server starts one that plex.tv knows, shared with the viewer, until the test ends.
func (c *Cloud) Server(opts ServerOptions) *Server {
	c.t.Helper()
	if opts.ID == "" {
		opts.ID = strings.ReplaceAll(simkit.UUID("plex server "+opts.Name), "-", "")
	}
	s := &Server{front: newFront(), opts: opts, cloud: c, tokens: map[string]*Account{}, saved: map[int]map[string]*saved{},
		queues: map[int]*queue{}, count: 9630}
	s.url = serve(c.t, &s.server, "127.0.0.1", 0, opts.CA, s.handler(s.serve))
	c.t.Cleanup(func() { s.end(); s.server.Close() })
	c.mu.Lock()
	c.servers = append(c.servers, s)
	c.mu.Unlock()
	s.Share(c.Viewer)
	return s
}

// URL is where it is, and ID what it calls itself.
func (s *Server) URL() string { return s.url }
func (s *Server) ID() string  { return s.opts.ID }

// Close takes it off the network; plex.tv still lists it.
func (s *Server) Close() {
	s.mu.Lock()
	s.gone = true
	s.mu.Unlock()
	s.server.Stop()
}

func (s *Server) away() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone
}

// Listed is what plex.tv says of where it is, in place of where it is.
func (s *Server) Listed(at ...Connection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.at = at
}

func (s *Server) connections() []Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at != nil {
		return slices.Clone(s.at)
	}
	return []Connection{At(s.url)}
}

// At is a connection in the home to an address.
func At(address string) Connection {
	u, _ := url.Parse(address)
	port, _ := strconv.Atoi(u.Port())
	return Connection{URI: address, Address: u.Hostname(), Port: port, Local: true}
}

// Share gives an account access to it, and Unshare takes it back.
func (s *Server) Share(who *Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[word(20)] = who
}

func (s *Server) Unshare(who *Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, a := range s.tokens {
		if a == who {
			s.old = append(s.old, token)
			delete(s.tokens, token)
		}
	}
}

// Renew gives the account another token for it: the one that it had is refused from now on.
func (s *Server) Renew(who *Account) { s.Unshare(who); s.Share(who) }

func (s *Server) revoke() {
	s.mu.Lock()
	all := slices.Collect(maps.Values(s.tokens))
	s.mu.Unlock()
	for _, who := range all {
		s.Renew(who)
	}
}

func (s *Server) tokenFor(who *Account) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, a := range s.tokens {
		if a == who {
			return token
		}
	}
	return ""
}

// Token is the account's for it, as plex.tv hands it out.
func (s *Server) Token(who *Account) string { return s.tokenFor(who) }

func (s *Server) secrets() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(slices.Collect(maps.Keys(s.tokens)), s.old...)
}

// OwnersPages are the pages asked for that are only the owner's affair: who else watches, and who may.
func (s *Server) OwnersPages() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.owners)
}

// Sees has the server list a player of its network.
func (s *Server) Sees(p *Player) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.players = append(s.players, p)
}

// ---------- what's on it ----------

// Add puts items on it, in place of those of the same key.
func (s *Server) Add(items ...Item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range items {
		it.Type, it.Container = cmp.Or(it.Type, "movie"), cmp.Or(it.Container, "mp4")
		it.Video, it.Audio, it.Parts = cmp.Or(it.Video, "h264"), cmp.Or(it.Audio, "aac"), max(it.Parts, 1)
		if i := slices.IndexFunc(s.items, func(had Item) bool { return had.Key == it.Key }); i >= 0 {
			s.items[i] = it
			continue
		}
		s.items = append(s.items, it)
	}
}

func (s *Server) item(key string) (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.items, func(it Item) bool { return it.Key == key }); i >= 0 {
		return s.items[i], true
	}
	return Item{}, false
}

func (s *Server) of(who *Account, key string) *saved {
	if s.saved[who.ID] == nil {
		s.saved[who.ID] = map[string]*saved{}
	}
	if s.saved[who.ID][key] == nil {
		s.saved[who.ID][key] = &saved{}
	}
	return s.saved[who.ID][key]
}

// Watched is the viewer who stopped an item at a place, in some Plex app, at a time.
func (s *Server) Watched(key string, at time.Duration, when time.Time) {
	s.WatchedBy(s.cloud.Viewer, key, at, when)
}

// WatchedBy is Watched for another account.
func (s *Server) WatchedBy(who *Account, key string, at time.Duration, when time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.of(who, key)
	o.at, o.last, o.started, o.next = at, when, true, false
}

// Next is an episode that comes after one that the viewer saw to its end at that time: it isn't begun, so the
// server has no place and no time of its own for it, but it's in Continue Watching.
func (s *Server) Next(key string, when time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.of(s.cloud.Viewer, key)
	o.last, o.next = when, true
}

// Place is where the server has the viewer in an item.
func (s *Server) Place(key string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.of(s.cloud.Viewer, key).at
}

// metadata is an item as the server describes it to an account.
func (s *Server) metadata(who *Account, it Item) object {
	s.mu.Lock()
	o := *s.of(who, it.Key)
	s.mu.Unlock()
	m := object{"ratingKey": it.Key, "key": "/library/metadata/" + it.Key, "guid": "plex://" + it.Type + "/" + it.Key, "type": it.Type,
		"title": it.Title, "duration": it.Length.Milliseconds(), "addedAt": it.Added}
	if it.Year != 0 {
		m["year"] = it.Year
	}
	if it.Type == "episode" {
		m["grandparentTitle"], m["parentIndex"], m["index"] = it.Show, it.Season, it.Number
		m["parentRatingKey"], m["grandparentRatingKey"] = fmt.Sprint(9000+it.Season), "9000"
	}
	if o.started && !o.seen && o.at > 0 {
		m["viewOffset"] = o.at.Milliseconds()
	}
	if o.started {
		m["lastViewedAt"] = o.last.Unix()
	}
	if o.seen {
		m["viewCount"] = 1
	}
	var parts []object
	for i := range it.Parts {
		id := it.Key + "0" + strconv.Itoa(i)
		streams := []object{{"id": 1, "streamType": 1, "codec": it.Video, "index": 0, "width": 1920, "height": 1080, "frameRate": 24.0, "bitDepth": 8},
			{"id": 2, "streamType": 2, "codec": it.Audio, "index": 1, "channels": 2, "selected": true}}
		if it.Subtitles != "" {
			streams = append(streams, object{"id": 3, "streamType": 3, "codec": "srt", "format": "srt", "key": "/library/streams/" + id,
				"languageCode": "eng", "selected": true})
		}
		parts = append(parts, object{"id": id, "key": "/library/parts/" + id + "/1735776000/file." + it.Container, "duration": it.Length.Milliseconds(),
			"container": it.Container, "size": 1 << 20, "Stream": streams})
	}
	m["Media"] = []object{{"id": it.Key, "duration": it.Length.Milliseconds(), "width": 1920, "height": 1080, "container": it.Container,
		"videoCodec": it.Video, "audioCodec": it.Audio, "Part": parts}}
	return m
}

// ---------- what it answers ----------

// ownersPages are for the one who runs the server (the API's documentation: "Status", "Security", and so on).
var ownersPages = []string{"/status/", "/security/", "/accounts", "/devices", "/:/prefs", "/statistics", "/activities", "/butler", "/log"}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/identity" { // it says that much to anybody
		container(w, r, object{"size": 0, "claimed": true, "machineIdentifier": s.ID(), "version": version})
		return
	}
	token := cmp.Or(r.Header.Get("X-Plex-Token"), r.URL.Query().Get("X-Plex-Token"))
	s.mu.Lock()
	who := s.tokens[token]
	s.mu.Unlock()
	if who == nil { // also for the account's own token: a server takes the one that plex.tv's list has for it
		refuse(w, http.StatusUnauthorized)
		return
	}
	if slices.ContainsFunc(ownersPages, func(p string) bool { return strings.HasPrefix(path, p) }) {
		s.mu.Lock()
		s.owners = append(s.owners, path)
		s.mu.Unlock()
		refuse(w, http.StatusForbidden)
		return
	}
	switch {
	case path == "/":
		container(w, r, object{"size": 0, "friendlyName": s.opts.Name, "machineIdentifier": s.ID(), "version": version, "claimed": true})
	case path == "/hubs/continueWatching":
		s.continueWatching(w, r, who)
	case path == "/hubs/search":
		s.search(w, r, who)
	case strings.HasPrefix(path, "/library/sections"):
		s.sections(w, r, who)
	case strings.HasPrefix(path, "/library/metadata/"):
		s.one(w, r, who)
	case strings.HasPrefix(path, "/library/parts/"), strings.HasPrefix(path, "/library/streams/"):
		s.file(w, r)
	case path == "/playQueues" && r.Method == http.MethodPost:
		s.newQueue(w, r, who)
	case strings.HasPrefix(path, "/playQueues/"):
		s.queue(w, r, who)
	case path == "/clients":
		s.clients(w, r, who)
	case strings.HasPrefix(path, "/player/"): // not /resources: the page calls a server's own "upcoming"
		s.passOn(w, r)
	default:
		refuse(w, http.StatusNotFound)
	}
}

func (s *Server) rows(who *Account, keep func(Item, saved) bool) []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Item
	for _, it := range s.items {
		if keep(it, *s.of(who, it.Key)) {
			out = append(out, it)
		}
	}
	return out
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, who *Account, items []Item, fields object) {
	rows := []object{}
	for _, it := range items {
		rows = append(rows, s.metadata(who, it))
	}
	all := object{"size": len(rows), "Metadata": rows}
	maps.Copy(all, fields)
	container(w, r, all)
}

// continueWatching is what was begun, and the next episodes, the last watched first. The documentation's example
// has other lists of the server's home page beside it.
func (s *Server) continueWatching(w http.ResponseWriter, r *http.Request, who *Account) {
	items := s.rows(who, func(_ Item, o saved) bool { return o.started && !o.seen && o.at > 0 || o.next })
	s.mu.Lock()
	slices.SortStableFunc(items, func(a, b Item) int { return s.of(who, b.Key).last.Compare(s.of(who, a.Key).last) })
	s.mu.Unlock()
	n, err := strconv.Atoi(r.URL.Query().Get("count"))
	if err != nil {
		n = len(items)
	}
	rows, recent := []object{}, []object{}
	for _, it := range items[:min(n, len(items))] {
		rows = append(rows, s.metadata(who, it))
	}
	for _, it := range s.rows(who, func(Item, saved) bool { return true }) {
		recent = append(recent, s.metadata(who, it))
	}
	container(w, r, object{"size": 2, "Hub": []object{
		{"hubIdentifier": "home.movies.recent", "context": "hub.home.movies.recent", "key": "/hubs/home/recentlyAdded?type=1", "title": "Recently Added Movies",
			"type": "movie", "size": len(recent), "more": false, "Metadata": recent},
		{"hubIdentifier": "home.continue", "context": "hub.home.continue", "key": "/hubs/home/continueWatching", "title": "Continue Watching",
			"type": "mixed", "size": len(rows), "more": len(rows) < len(items), "Metadata": rows}}})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request, who *Account) {
	query := strings.ToLower(r.URL.Query().Get("query"))
	found := s.rows(who, func(it Item, _ saved) bool {
		return strings.Contains(strings.ToLower(it.Title), query) || strings.Contains(strings.ToLower(it.Show), query)
	})
	rows := []object{}
	for _, it := range found {
		rows = append(rows, s.metadata(who, it))
	}
	container(w, r, object{"size": 1, "Hub": []object{{"hubIdentifier": "movie", "type": "movie", "title": "Movies", "size": len(rows), "Metadata": rows}}})
}

func (s *Server) sections(w http.ResponseWriter, r *http.Request, who *Account) {
	kinds := map[string]string{"1": "movie", "2": "episode"}
	if r.URL.Path == "/library/sections" {
		container(w, r, object{"size": 2, "Directory": []object{{"key": "1", "type": "movie", "title": "Movies"}, {"key": "2", "type": "show", "title": "TV"}}})
		return
	}
	kind := kinds[strings.Split(strings.TrimPrefix(r.URL.Path, "/library/sections/"), "/")[0]]
	s.list(w, r, who, s.rows(who, func(it Item, _ saved) bool { return it.Type == kind }), nil)
}

// one is an item, or the episodes of a season: /library/metadata/9001/children.
func (s *Server) one(w http.ResponseWriter, r *http.Request, who *Account) {
	key, more, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/library/metadata/"), "/")
	if n, err := strconv.Atoi(key); more == "children" && err == nil {
		s.list(w, r, who, s.rows(who, func(it Item, _ saved) bool { return it.Type == "episode" && it.Season == n-9000 }), nil)
		return
	}
	it, ok := s.item(key)
	if !ok || more != "" {
		refuse(w, http.StatusNotFound)
		return
	}
	s.list(w, r, who, []Item{it}, nil)
}

func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	kind, id, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/library/"), "/")
	id, _, _ = strings.Cut(id, "/")
	it, ok := s.item(id[:max(len(id)-2, 0)])
	switch {
	case !ok:
		refuse(w, http.StatusNotFound)
	case kind == "streams":
		w.Header().Set("Content-Type", "application/x-subrip")
		fmt.Fprint(w, it.Subtitles)
	case it.File == "":
		w.Header().Set("Content-Type", "video/mp4")
		fmt.Fprint(w, "a film")
	default:
		f, err := os.Open(it.File)
		if err != nil {
			refuse(w, http.StatusNotFound)
			return
		}
		defer f.Close()
		http.ServeContent(w, r, "", time.Time{}, f)
	}
}

// ---------- play queues ----------

func (s *Server) newQueue(w http.ResponseWriter, r *http.Request, who *Account) {
	q := r.URL.Query()
	path, ok := strings.CutPrefix(q.Get("uri"), "server://"+s.ID()+"/"+library)
	key := strings.TrimPrefix(path, "/library/metadata/")
	it, has := s.item(key)
	if !ok || !has || q.Get("type") != "video" {
		refuse(w, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.count++
	one := &queue{s.count, who, r.Header.Get("X-Plex-Client-Identifier"), key}
	s.queues[one.id] = one
	s.mu.Unlock()
	s.list(w, r, who, []Item{it}, queueFields(one))
}

func queueFields(q *queue) object {
	return object{"playQueueID": q.id, "playQueueSelectedItemID": 2211762, "playQueueSelectedItemOffset": 0, "playQueueSelectedMetadataItemID": q.item,
		"playQueueShuffled": false, "playQueueTotalCount": 1, "playQueueVersion": 1, "playQueueSourceURI": "library://x/item/%2Flibrary%2Fmetadata%2F" + q.item}
}

// queue is one that was made: "only available to the account that owns it and to the server owner", a 404 to the rest.
func (s *Server) queue(w http.ResponseWriter, r *http.Request, who *Account) {
	id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/playQueues/"))
	q := s.queueOf(who, id)
	if q == nil {
		refuse(w, http.StatusNotFound)
		return
	}
	it, _ := s.item(q.item)
	s.list(w, r, who, []Item{it}, queueFields(q))
}

func (s *Server) queueOf(who *Account, id int) *queue {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q := s.queues[id]; q != nil && (q.account == who || s.opts.Owner == who) {
		return q
	}
	return nil
}

// ---------- its players ----------

// clients are the players that it sees. Names and addresses of the fields are an ASSUMPTION, as is who may ask: the
// remote control's page only says that the list is there.
func (s *Server) clients(w http.ResponseWriter, r *http.Request, who *Account) {
	if s.opts.Strict && s.opts.Owner != who {
		refuse(w, http.StatusForbidden)
		return
	}
	s.mu.Lock()
	players := slices.Clone(s.players)
	s.mu.Unlock()
	rows := []object{}
	for _, p := range players {
		if !p.away() {
			rows = append(rows, object{"name": p.opts.Name, "host": p.opts.Host, "address": p.opts.Host, "port": p.Port(),
				"machineIdentifier": p.opts.ID, "version": p.opts.Version, "protocol": "plex", "product": p.opts.Product,
				"deviceClass": "tv", "protocolVersion": "1", "protocolCapabilities": p.opts.Can})
		}
	}
	container(w, r, object{"size": len(rows), "Server": rows})
}

// passOn is a server that "masquerades" as a player: what names one is passed to it, a 404 when it isn't there.
func (s *Server) passOn(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	players := slices.Clone(s.players)
	s.mu.Unlock()
	for _, p := range players {
		if p.opts.ID == r.Header.Get("X-Plex-Target-Client-Identifier") && !p.away() {
			p.handler(p.serve)(w, r)
			return
		}
	}
	refuse(w, http.StatusNotFound)
}

// report is a player that says where it is, as it must "whenever the play state changes".
func (s *Server) report(who *Account, key string, at time.Duration) {
	it, ok := s.item(key)
	if !ok {
		return
	}
	s.mu.Lock()
	late := s.latency
	s.mu.Unlock()
	save := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		o := s.of(who, key)
		o.at, o.last, o.started, o.seen = at, time.Now(), true, at >= it.Length*9/10
	}
	if late == 0 {
		save()
		return
	}
	time.AfterFunc(late, save)
}

// SavesLate has it remember a place only after a while.
func (s *Server) SavesLate(by time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latency = by
}
