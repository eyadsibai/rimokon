//go:build linux || darwin

package plex

import (
	"cmp"
	"encoding/xml"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// SearchPort is where a player hears that somebody looks for one (github.com/plexinc/plex-media-player,
// src/remote/GDMManager.cpp).
const SearchPort = 32412

// PlayerOptions is which player, and on which TV.
type PlayerOptions struct {
	Host     string    // the TV's address
	Port     int       // 0: one nobody has
	Name     string    // what the person called it
	ID       string    // "": made from its name
	Product  string    // "": Plex for LG
	Version  string    // the app's
	Can      string    // its protocolCapabilities ("": all of them)
	Account  *Account  // who is signed in to the app
	Servers  []*Server // those it can reach
	Behind   *Server   // it doesn't listen by itself: this server passes on what it's told
	Silent   bool      // it hears nobody who looks for players
	Closed   bool      // it isn't open yet, until Opens
	Protocol string    // its protocolVersion ("": 1)
}

// Player is Plex's app on a TV, open, with somebody signed in.
type Player struct {
	*front
	t      testing.TB
	opts   PlayerOptions
	server simkit.Server

	mu       sync.Mutex
	gone     bool // it isn't open
	search   net.PacketConn
	port     int
	now      *film
	met      map[string]bool // the remotes that have asked it something
	last     map[string]int  // the last number of each one's commands
	commands []string        // what it was told, without the questions

	// How it is, as tests have it
	stale      bool          // its first answer to a remote says that nothing plays
	toggles    bool          // pause and play are one button, as in Plex Home Theater
	ignores    bool          // it starts at the beginning, whatever it's told
	deaf       bool          // it says yes to a film, and plays nothing
	cant       bool          // the same, and then it says that it couldn't
	slow       time.Duration // until a film plays
	lags       time.Duration // until it says anything of a film that it was told to play: it says what it said before
	plays      string        // another film than it's told ("": that one)
	pausesLate time.Duration // until a pause counts
	stuck      bool          // its clock stands still, though it says that it plays
}

// film is what it plays.
type film struct {
	server *Server
	item   Item
	state  string // playing, paused or error
	at     time.Duration
	since  time.Time
	starts time.Time // until then it's loading
	queue  int
}

// StartPlayer opens the app on a TV, until the test ends.
func StartPlayer(t testing.TB, opts PlayerOptions) *Player {
	t.Helper()
	opts.Product, opts.Version = cmp.Or(opts.Product, "Plex for LG"), cmp.Or(opts.Version, "5.90.1")
	opts.Can, opts.Protocol = cmp.Or(opts.Can, "timeline,playback,navigation,mirror,playqueues"), cmp.Or(opts.Protocol, "1")
	if opts.ID == "" {
		opts.ID = strings.ReplaceAll(simkit.UUID("plex player "+opts.Name), "-", "")[:24]
	}
	p := &Player{front: newFront(), t: t, opts: opts, gone: true, port: opts.Port}
	if opts.Behind != nil {
		opts.Behind.Sees(p)
	}
	t.Cleanup(func() { p.end(); p.Close(); p.server.Close() })
	if !opts.Closed {
		p.Opens()
	}
	return p
}

// Opens opens the app, or opens it again: nothing plays then, and it knows none of the remotes any more. It listens at the
// port that it had.
func (p *Player) Opens() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.gone {
		return
	}
	p.gone, p.now, p.met, p.last = false, nil, map[string]bool{}, map[string]int{}
	if p.opts.Behind != nil {
		return
	}
	l, err := simkit.Listen(p.opts.Host, p.port)
	if err != nil {
		p.t.Error(err) // (it may be opened by something else than the test itself)
		return
	}
	p.port = l.Addr().(*net.TCPAddr).Port
	p.server.ServeHandler(l, nil, p.handler(p.serve))
	if p.opts.Silent {
		return
	}
	if p.search, err = net.ListenPacket("udp4", net.JoinHostPort(p.opts.Host, strconv.Itoa(SearchPort))); err != nil {
		p.t.Error(err)
		return
	}
	go p.answers(p.search, p.port)
}

// MovesTo has it listen at another port the next time that it's opened: 0 is one that nobody has.
func (p *Player) MovesTo(port int) { p.set(func() { p.port = port }) }

// answers tells whoever looks for players that it is one.
func (p *Player) answers(search net.PacketConn, port int) {
	buf := make([]byte, 2048)
	for {
		n, from, err := search.ReadFrom(buf)
		if err != nil {
			return
		}
		if !strings.HasPrefix(string(buf[:n]), "M-SEARCH *") {
			continue
		}
		fmt.Fprintf(to{search, from}, "HTTP/1.0 200 OK\r\nContent-Type: plex/media-player\r\nName: %s\r\nPort: %d\r\nProduct: %s\r\n"+
			"Protocol: plex\r\nProtocol-Capabilities: %s\r\nProtocol-Version: %s\r\nResource-Identifier: %s\r\nVersion: %s\r\n\r\n",
			p.opts.Name, port, p.opts.Product, p.opts.Can, p.opts.Protocol, p.opts.ID, p.opts.Version)
	}
}

type to struct {
	from net.PacketConn
	to   net.Addr
}

func (t to) Write(b []byte) (int, error) { return t.from.WriteTo(b, t.to) }

// ID, Name and Port say which it is, and where it listens.
func (p *Player) ID() string   { return p.opts.ID }
func (p *Player) Name() string { return p.opts.Name }
func (p *Player) Port() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.port
}

// Close closes the app: nothing answers any more.
func (p *Player) Close() {
	p.mu.Lock()
	gone, search := p.gone, p.search
	p.gone, p.search = true, nil
	p.mu.Unlock()
	if gone {
		return
	}
	if p.opts.Behind == nil {
		p.server.Stop()
	}
	if search != nil {
		search.Close()
	}
}

func (p *Player) away() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gone
}

// resource is its row in plex.tv's list of the account's devices. That a player is in it, and what its row has, is
// an ASSUMPTION: the remote control's page only says that it's one of the places to look for players.
func (p *Player) resource() object {
	at := []object{}
	if p.opts.Behind == nil {
		at = append(at, object{"protocol": "http", "address": p.opts.Host, "port": p.Port(), "uri": fmt.Sprintf("http://%s:%d", p.opts.Host, p.Port()),
			"local": true, "relay": false, "IPv6": false})
	}
	return object{"name": p.opts.Name, "product": p.opts.Product, "productVersion": p.opts.Version, "platform": "webOS",
		"clientIdentifier": p.opts.ID, "provides": "client,player,pubsub-player", "owned": true, "accessToken": nil, "presence": !p.away(),
		"connections": at}
}

// Lists has plex.tv list a player among the devices of its account.
func (c *Cloud) Lists(p *Player) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.players = append(c.players, p)
}

// ---------- how it is ----------

// StaleAtFirst has its first answer to each remote say that nothing plays (plex-media-player does that).
func (p *Player) StaleAtFirst() { p.set(func() { p.stale = true }) }

// Toggles makes pause and play one button (Plex Home Theater does that).
func (p *Player) Toggles() { p.set(func() { p.toggles = true }) }

// IgnoresThePlace has it start each film at its beginning.
func (p *Player) IgnoresThePlace() { p.set(func() { p.ignores = true }) }

// PlaysNothing has it say yes to a film, and play nothing: what Plex Home Theater does with a list that it can't load.
func (p *Player) PlaysNothing() { p.set(func() { p.deaf = true }) }

// CantPlay has it say yes to a film, and then that there was an error ("valid values are stopped, paused, playing, buffering
// and error").
func (p *Player) CantPlay() { p.set(func() { p.deaf, p.cant = true, true }) }

// PlaysInstead has it play another film than the one that it's told.
func (p *Player) PlaysInstead(key string) { p.set(func() { p.plays = key }) }

// TakesToStart is how long it loads a film.
func (p *Player) TakesToStart(d time.Duration) { p.set(func() { p.slow = d }) }

// SaysItLate has it say yes to a film at once, and go on saying what it said before until it has loaded it. That an app may is an
// ASSUMPTION: the remote control's page says neither that, nor that an app says "buffering" from the start.
func (p *Player) SaysItLate(d time.Duration) { p.set(func() { p.lags = d }) }

// Failed is a film that somebody couldn't play on the TV, which its app still says.
func (p *Player) Failed(s *Server, key string) {
	p.Plays(s, key, 0)
	p.toState("error")
}

// PausesLate has a pause count only after a while.
func (p *Player) PausesLate(d time.Duration) { p.set(func() { p.pausesLate = d }) }

// StandsStill has it say that it plays, while its clock doesn't move.
func (p *Player) StandsStill() { p.set(func() { p.stuck = true }) }

func (p *Player) set(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f()
}

// SignIn is another account in the app, which can reach these servers.
func (p *Player) SignIn(who *Account, servers ...*Server) {
	p.set(func() { p.opts.Account, p.opts.Servers = who, servers })
}

// Plays is somebody who starts a film on the TV with its own remote.
func (p *Player) Plays(s *Server, key string, at time.Duration) {
	it, ok := s.item(key)
	if !ok {
		panic("no item " + key)
	}
	p.mu.Lock()
	p.now = &film{server: s, item: it, state: "playing", at: at, since: time.Now()}
	p.mu.Unlock()
}

// Pauses is somebody who pauses it with the TV's remote.
func (p *Player) Pauses() { p.toState("paused") }

// State is what it does: "stopped", "buffering", "playing" or "paused"; which film of which server; and where in it.
func (p *Player) State() (state string, server *Server, key string, at time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.now == nil {
		return "stopped", nil, "", 0
	}
	state, at = p.now.where(time.Now(), p.stuck)
	return state, p.now.server, p.now.item.Key, at
}

// Commands are what it was told, in order, without the questions: "pause", "playMedia 1 600000", "seekTo 600000".
func (p *Player) Commands() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.commands)
}

// where is a film's state and place at a time.
func (f *film) where(now time.Time, stuck bool) (string, time.Duration) {
	switch {
	case f.state != "playing" || stuck:
		return f.state, f.at
	case now.Before(f.starts):
		return "buffering", f.at
	}
	return f.state, min(f.at+now.Sub(f.since), f.item.Length)
}

// toState pauses it, or lets it go on, and tells the server.
func (p *Player) toState(state string) {
	p.mu.Lock()
	f := p.now
	if f == nil || f.state == state {
		p.mu.Unlock()
		return
	}
	_, f.at = f.where(time.Now(), p.stuck)
	f.state, f.since = state, time.Now()
	who, at := p.opts.Account, f.at
	p.mu.Unlock()
	f.server.report(who, f.item.Key, at)
}

// ---------- what it answers ----------

type timeline struct {
	XMLName xml.Name `xml:"Timeline"`
	Attr    []xml.Attr
}

func (t timeline) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	el := xml.StartElement{Name: xml.Name{Local: "Timeline"}, Attr: t.Attr}
	if err := e.EncodeToken(el); err != nil {
		return err
	}
	return e.EncodeToken(el.End())
}

// says answers with the remote control's own XML.
func says(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/xml;charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprint(w, xml.Header+text)
}

func refusal(w http.ResponseWriter, status int, why string) {
	var b strings.Builder
	xml.EscapeText(&b, []byte(why))
	says(w, status, fmt.Sprintf(`<Response code="%d" status="%s"/>`, status, b.String()))
}

func quoted(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return `"` + b.String() + `"`
}

func (p *Player) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Plex-Client-Identifier", p.opts.ID)
	if at := r.Header.Get("X-Plex-Target-Client-Identifier"); at != "" && at != p.opts.ID {
		refusal(w, http.StatusNotFound, "Not this player")
		return
	}
	if r.URL.Path == "/resources" {
		says(w, http.StatusOK, fmt.Sprintf(`<MediaContainer size="1"><Player title=%s machineIdentifier=%s product=%s version=%s platform="webOS"`+
			` platformVersion="6.3" protocolVersion=%s protocolCapabilities=%s deviceClass="tv"/></MediaContainer>`, quoted(p.opts.Name),
			quoted(p.opts.ID), quoted(p.opts.Product), quoted(p.opts.Version), quoted(p.opts.Protocol), quoted(p.opts.Can)))
		return
	}
	what, ok := strings.CutPrefix(r.URL.Path, "/player/")
	if !ok {
		refusal(w, http.StatusNotFound, "Not found")
		return
	}
	remote, q := r.Header.Get("X-Plex-Client-Identifier"), r.URL.Query()
	number, err := strconv.ParseInt(q.Get("commandID"), 10, 32)
	if remote == "" || err != nil {
		refusal(w, http.StatusInternalServerError, "No X-Plex-Client-Identifier or commandID")
		return
	}
	p.mu.Lock()
	first, before := !p.met[remote], p.last[remote]
	if what == "timeline/poll" {
		p.met[remote] = true
	}
	p.last[remote] = max(before, int(number))
	p.mu.Unlock()
	if what == "timeline/poll" {
		if r.Header.Get("X-Plex-Device-Name") == "" {
			refusal(w, http.StatusBadRequest, "No X-Plex-Device-Name")
			return
		}
		p.poll(w, first, number)
		return
	}
	switch {
	case first: // "command from a controller that hasn't polled" (plex-media-player, src/remote/RemoteComponent.cpp)
		refusal(w, http.StatusNotAcceptable, "Not subscribed")
		return
	case int(number) <= before: // "commandID: an increasing number"; what a player does with an old one is an ASSUMPTION
		refusal(w, http.StatusInternalServerError, "Old commandID")
		return
	}
	p.told(w, strings.TrimPrefix(what, "playback/"), q)
}

// poll is what plays, for each kind of thing that can.
func (p *Player) poll(w http.ResponseWriter, first bool, number int64) {
	p.mu.Lock()
	f, stale, stuck := p.now, p.stale, p.stuck
	var state string
	var at time.Duration
	var film film
	if f != nil {
		film = *f
		state, at = f.where(time.Now(), stuck)
	}
	p.mu.Unlock()
	nothing := func(kind string) timeline {
		return timeline{Attr: []xml.Attr{attr("type", kind), attr("state", "stopped"), attr("time", "0")}}
	}
	video, location := nothing("video"), "navigation"
	if f != nil && !(first && stale) {
		u, _ := url.Parse(film.server.URL())
		video = timeline{Attr: []xml.Attr{attr("type", "video"), attr("state", state), attr("time", strconv.FormatInt(at.Milliseconds(), 10)),
			attr("duration", strconv.FormatInt(film.item.Length.Milliseconds(), 10)), attr("ratingKey", film.item.Key),
			attr("key", "/library/metadata/"+film.item.Key), attr("machineIdentifier", film.server.ID()), attr("protocol", u.Scheme),
			attr("address", u.Hostname()), attr("port", u.Port()), attr("token", ""), attr("mediaIndex", "0"), attr("partIndex", "0"),
			attr("partCount", strconv.Itoa(film.item.Parts)), attr("controllable", "playPause,stop,seekTo")}}
		if film.queue != 0 {
			video.Attr = append(video.Attr, attr("containerKey", fmt.Sprintf("/playQueues/%d", film.queue)))
		}
		location = "fullScreenVideo"
	}
	b, _ := xml.Marshal(struct {
		XMLName   xml.Name `xml:"MediaContainer"`
		CommandID int64    `xml:"commandID,attr"`
		Location  string   `xml:"location,attr"`
		Timelines []timeline
	}{CommandID: number, Location: location, Timelines: []timeline{nothing("music"), nothing("photo"), video}})
	says(w, http.StatusOK, string(b))
}

// told does what a remote says.
func (p *Player) told(w http.ResponseWriter, what string, q url.Values) {
	note := func(words ...string) {
		p.set(func() { p.commands = append(p.commands, strings.Join(words, " ")) })
	}
	if kind := q.Get("type"); what != "playMedia" && kind != "" && kind != "video" {
		w.WriteHeader(http.StatusOK)
		return
	}
	switch what {
	case "pause", "play":
		note(what)
		state := map[string]string{"pause": "paused", "play": "playing"}[what]
		p.mu.Lock()
		if p.toggles && p.now != nil {
			state = map[string]string{"playing": "paused", "paused": "playing"}[p.now.state]
		}
		late := p.pausesLate
		p.mu.Unlock()
		if late > 0 && state == "paused" {
			time.AfterFunc(late, func() { p.toState(state) })
			break
		}
		p.toState(state)
	case "stop":
		note(what)
		p.mu.Lock()
		f, who := p.now, p.opts.Account
		p.now = nil
		p.mu.Unlock()
		if f != nil {
			_, at := f.where(time.Now(), false)
			f.server.report(who, f.item.Key, at)
		}
	case "seekTo":
		ms, err := strconv.ParseInt(q.Get("offset"), 10, 64)
		if err != nil {
			refusal(w, http.StatusInternalServerError, "missing offset argument!")
			return
		}
		note(what, q.Get("offset"))
		p.mu.Lock()
		if p.now != nil {
			p.now.at, p.now.since = time.Duration(ms)*time.Millisecond, time.Now()
		}
		p.mu.Unlock()
	case "playMedia":
		note(what, strings.TrimPrefix(q.Get("key"), "/library/metadata/"), q.Get("offset"))
		if why := p.playMedia(q); why != "" {
			refusal(w, http.StatusInternalServerError, why)
			return
		}
	default:
		refusal(w, http.StatusNotFound, "Not found")
		return
	}
	says(w, http.StatusOK, `<Response code="200" status="OK"/>`)
}

// playMedia starts a film, as Plex Home Theater does (plex/Remote/PlexRemotePlayHandler.cpp): it must be on a server
// that the app knows by its id, whatever address the remote gives. A list that can't be loaded is found out later, when it
// has said yes.
func (p *Player) playMedia(q url.Values) (refused string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := strings.TrimPrefix(q.Get("key"), "/library/metadata/")
	if key == "" {
		return "Could not parse key argument"
	}
	i := slices.IndexFunc(p.opts.Servers, func(s *Server) bool { return s.ID() == q.Get("machineIdentifier") })
	if i < 0 {
		return "Did not find a server!"
	}
	s := p.opts.Servers[i]
	id := 0
	if in := q.Get("containerKey"); strings.HasPrefix(in, "/playQueues/") {
		in, _, _ = strings.Cut(strings.TrimPrefix(in, "/playQueues/"), "?")
		id, _ = strconv.Atoi(in)
		had := s.queueOf(p.opts.Account, id)
		if had == nil || had.item != key {
			return ""
		}
	}
	it, ok := s.item(cmp.Or(p.plays, key))
	if p.cant {
		p.now = &film{server: s, item: it, state: "error"}
	}
	if p.deaf {
		return ""
	}
	if !ok || s.tokenFor(p.opts.Account) == "" {
		return "Could not find that item"
	}
	ms, _ := strconv.ParseInt(q.Get("offset"), 10, 64)
	at := time.Duration(ms) * time.Millisecond
	if p.ignores {
		at = 0
	}
	starts := time.Now().Add(p.slow + p.lags)
	next := &film{server: s, item: it, state: "playing", at: at, since: starts, starts: starts, queue: id}
	if p.lags > 0 {
		time.AfterFunc(p.lags, func() { p.set(func() { p.now = next }) })
		return ""
	}
	p.now = next
	return ""
}
