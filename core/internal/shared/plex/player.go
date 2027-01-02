package plex

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
	rundir "github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

// Plex's app on a TV is a player: it says what it plays, and where in it, and does what a remote control tells it
// (https://github.com/plexinc/plex-media-player/wiki/Remote-control-API). That page is from 2015. What an app of today still
// does of it is known only by asking it, so each player says what it can, and nothing counts as done until it says so.
//
// No token is ever sent to a player: it plays with its own sign-in.

// Player is the Plex app of a TV, as the person tied it to that TV (rimokon plex bind).
type Player struct {
	ID      string `json:"id"`   // it names itself so, whatever its address
	Name    string `json:"name"` // what it's called in Plex
	Product string `json:"product"`
	Can     string `json:"can"`              // what it says it understands
	Port    int    `json:"port,omitempty"`   // where it answers at the TV's own address
	Server  string `json:"server,omitempty"` // else the server that passes on what it's told
	Account string `json:"account"`          // whose sign-in it was tied with (Account.Whose)
	Titles  bool   `json:"titles,omitempty"` // status may show what it plays
	Host    string `json:"-"`                // where a server sees it, when that's who told of it
}

// Does says whether a player understands a part of the remote control: timeline, playback, playqueues.
func (p Player) Does(what string) bool { return slices.Contains(strings.Split(p.Can, ","), what) }

const playerKey = ".plex-player"

// playerFile is beside the TV's other keys, and is forgotten with them.
func playerFile(tv string) string { return config.SecretFile(tv + playerKey) }

// Bound is the player that was tied to a TV: nil when none was.
func Bound(tv string) (*Player, error) {
	data, err := os.ReadFile(playerFile(tv))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fail("can't read which Plex app is on %s: %s", tv, config.Describe(err))
	}
	var p Player
	if json.Unmarshal(data, &p) != nil || !idText.MatchString(p.ID) {
		return nil, fail("can't read which Plex app is on %s; tie it again: rimokon plex bind %s", tv, tv)
	}
	return &p, nil
}

// Bind ties a player to a TV.
func (p *Player) Bind(tv string) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := config.WritePrivate(playerFile(tv), append(data, '\n')); err != nil {
		return fail("couldn't save which Plex app is on %s: %s", tv, config.Describe(err))
	}
	return nil
}

// Unbind takes that back: false when none was tied.
func Unbind(tv string) (bool, error) {
	err := os.Remove(playerFile(tv))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fail("couldn't forget which Plex app is on %s: %s", tv, config.Describe(err))
	}
	return true, nil
}

// UnbindAll is for the end of the sign-in that they were tied with: all go but those of this account, "" for none. It gives the TVs.
func UnbindAll(but string) (tvs []string, failed error) {
	files, _ := filepath.Glob(config.SecretFile("*" + playerKey))
	for _, file := range files {
		tv := strings.TrimSuffix(filepath.Base(file), playerKey)
		if p, err := Bound(tv); err == nil && p != nil && but != "" && p.Account == but {
			continue
		}
		if _, err := Unbind(tv); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		tvs = append(tvs, tv)
	}
	return tvs, failed
}

// ---------- finding one ----------

const (
	searchPort = 32412 // where a player hears that somebody looks for one (src/remote/GDMManager.cpp there)
	searchWait = 2 * time.Second
)

// Look asks a TV itself whether a player is on it: at its own address, and no other. nil when none answers.
func Look(ctx context.Context, host string) (*Player, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	to, err := netdial.ResolveUDP4(ctx, net.JoinHostPort(host, strconv.Itoa(searchPort)))
	if err != nil {
		return nil, fail("the TV's address isn't found")
	}
	c, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, fail("can't look for Plex's app: %s", config.Describe(err))
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	end := time.Now().Add(searchWait)
	go func() { // a packet can get lost
		for range 3 {
			c.WriteTo([]byte("M-SEARCH * HTTP/1.1\r\n\r\n"), to)
			select {
			case <-ctx.Done():
				return
			case <-time.After(searchWait / 4):
			}
		}
	}()
	buf := make([]byte, 4096)
	for {
		c.SetReadDeadline(end)
		n, from, err := c.ReadFrom(buf)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, nil // nobody, in all that time
		}
		if at, ok := from.(*net.UDPAddr); !ok || !at.IP.Equal(to.IP) {
			continue
		}
		if p := announced(buf[:n]); p != nil {
			return p, nil
		}
	}
}

// announced is the player that an answer to a search describes.
func announced(answer []byte) *Player {
	r := textproto.NewReader(bufio.NewReader(bytes.NewReader(answer)))
	line, err := r.ReadLine()
	if err != nil || !strings.HasPrefix(line, "HTTP/") || !strings.Contains(line, " 200") {
		return nil
	}
	h, err := r.ReadMIMEHeader()
	if err != nil && len(h) == 0 || h.Get("Content-Type") != "plex/media-player" {
		return nil
	}
	port, err := strconv.Atoi(h.Get("Port"))
	if id := h.Get("Resource-Identifier"); err == nil && port > 0 && port < 65536 && idText.MatchString(id) {
		return &Player{ID: id, Name: discover.Clean(h.Get("Name")), Product: discover.Clean(h.Get("Product")), Can: h.Get("Protocol-Capabilities"), Port: port}
	}
	return nil
}

// Players are the players that plex.tv lists among the account's devices at a TV's addresses: another way to find where one
// listens. (That it lists players is only said in passing, and how isn't documented.)
func (a *Account) Players(ctx context.Context, at []net.IPAddr) ([]Player, error) {
	rows, err := a.devices(ctx)
	if err != nil {
		return nil, err
	}
	var all []Player
	for _, d := range rows {
		if !d.is("player") || !idText.MatchString(string(d.ClientIdentifier)) {
			continue
		}
		for _, c := range d.Connections {
			port, err := strconv.Atoi(string(c.Port))
			if err == nil && port > 0 && port < 65536 && IsAt(string(c.Address), at) {
				all = append(all, Player{ID: string(d.ClientIdentifier), Name: discover.Clean(string(d.Name)), Product: discover.Clean(string(d.Product)), Port: port})
				break
			}
		}
	}
	return all, nil
}

// IsAt says whether an address is one of a TV's.
func IsAt(address string, at []net.IPAddr) bool {
	ip := net.ParseIP(address)
	return ip != nil && slices.ContainsFunc(at, func(a net.IPAddr) bool { return a.IP.Equal(ip) })
}

// ---------- asking and telling ----------

// Reply is what a player answers, or a server for it.
type Reply struct {
	Status int
	Header http.Header
	Body   []byte
}

// Way is how a player is reached: at the TV's own address (At), or through a server (library.Server.Passes).
type Way interface {
	Ask(ctx context.Context, path string, query url.Values, header http.Header) (Reply, error)
	// Players are those that a server sees and passes commands on to; known is false for a way to one player itself.
	Players(ctx context.Context) (all []Player, known bool, err error)
}

// At is a player that answers at the TV's own address.
type At string

const replyMax = 1 << 20

// Ask asks it, as Rimokon asks a TV: never through a proxy. Nothing in the question is a secret, as it goes through the home's
// network as it is.
func (at At) Ask(ctx context.Context, path string, query url.Values, header http.Header) (Reply, error) {
	c := &http.Client{Transport: &http.Transport{DialContext: netdial.Dialer{}.DialContext, DisableKeepAlives: true}}
	return Get(ctx, c, "http://"+string(at)+path, query, header)
}

func (At) Players(context.Context) ([]Player, bool, error) { return nil, false, nil }

// Get is one question of a Way's. An error is never about what was answered, which is the Reply's.
func Get(ctx context.Context, c *http.Client, address string, query url.Values, header http.Header) (Reply, error) {
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Reply{}, fail("that isn't an address that Plex's app can be asked at")
	}
	for name, values := range header {
		req.Header[name] = values
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return Reply{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, replyMax))
	return Reply{resp.StatusCode, resp.Header, body}, err
}

// Remote is Rimokon as the remote control of a player.
type Remote struct {
	Player Player
	client string // who it says it is
	way    Way
	asked  bool // it has answered this command once
}

// Control is a player's remote control, by the account that's signed in.
func (a *Account) Control(p Player, way Way) *Remote {
	return &Remote{Player: p, client: a.Client, way: way}
}

const (
	answerWait = 4 * time.Second // for a player's answer
	turnWait   = 8 * time.Second // for another command of Rimokon's that talks to it
)

// Unsure is a command that may have got to the player or not: no answer came.
type Unsure struct{ error }

// ask asks or tells it something. A player takes its commands by a number that only grows, whoever sends them for the same
// remote control: so one at a time does, and the last number is kept.
func (r *Remote) ask(ctx context.Context, path string, query url.Values) (Reply, error) {
	release, number, err := r.turn(ctx)
	if err != nil {
		return Reply{}, err
	}
	defer release()
	if query == nil {
		query = url.Values{}
	}
	query.Set("commandID", strconv.FormatInt(number, 10))
	header := Headers(r.client)
	header.Set("X-Plex-Target-Client-Identifier", r.Player.ID)
	waits, cancel := context.WithTimeout(ctx, answerWait)
	defer cancel()
	got, err := r.way.Ask(waits, path, query, header)
	if ctx.Err() != nil {
		return got, ctx.Err()
	}
	if err != nil {
		e := &Error{Msg: "its Plex app doesn't answer (" + reason(err, answerWait) + ")"}
		if op := (*net.OpError)(nil); errors.As(err, &op) && op.Op == "dial" {
			return got, e
		}
		return got, Unsure{e}
	}
	_, itself := r.way.(At)
	if id := got.Header.Get("X-Plex-Client-Identifier"); id != "" && id != r.Player.ID && got.Status == http.StatusOK ||
		itself && got.Status == http.StatusNotFound { // what it must answer to a command for another one
		return got, errAnother
	}
	return got, nil
}

var errAnother = fail("another Plex app answers there than the one that was tied to this TV; tie it again with: rimokon plex bind")

// turn waits for the other commands that talk to the player, and gives the next number.
func (r *Remote) turn(ctx context.Context) (release func(), number int64, err error) {
	dir, err := rundir.Dir("plex")
	if err != nil {
		return nil, 0, err
	}
	file := filepath.Join(dir, "player-"+r.Player.ID)
	release, err = rundir.LockContext(ctx, file+".lock", turnWait)
	if err != nil {
		if errors.Is(err, rundir.ErrBusy) {
			err = fail("another command is talking to its Plex app")
		}
		return nil, 0, err
	}
	// The time in seconds is ahead of any number that was used, and what's lost when the computer starts again
	number = time.Now().Unix()
	if b, err := os.ReadFile(file); err == nil {
		if last, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && last >= number && last < number+1e6 {
			number = last + 1
		}
	}
	if err := config.WritePrivate(file, []byte(strconv.FormatInt(number, 10)+"\n")); err != nil {
		release()
		return nil, 0, fail("can't keep the count of what the Plex app was told: %s", config.Describe(err))
	}
	return release, number, nil
}

// Check is the player as it describes itself now, or as its server does. Another one at its place is an error.
func (r *Remote) Check(ctx context.Context) (Player, error) {
	if all, known, err := r.way.Players(ctx); known || err != nil {
		i := slices.IndexFunc(all, func(p Player) bool { return p.ID == r.Player.ID })
		if i < 0 && err == nil {
			err = errNotThere
		}
		if err != nil {
			return Player{}, err
		}
		p := r.Player
		p.Name, p.Product, p.Can = all[i].Name, all[i].Product, all[i].Can
		return p, nil
	}
	got, err := r.ask(ctx, "/resources", nil)
	if err != nil {
		return Player{}, err
	}
	var all struct {
		Player []struct {
			Title   string `xml:"title,attr"`
			ID      string `xml:"machineIdentifier,attr"`
			Product string `xml:"product,attr"`
			Can     string `xml:"protocolCapabilities,attr"`
		}
	}
	if got.Status != http.StatusOK || xml.Unmarshal(got.Body, &all) != nil || len(all.Player) == 0 {
		return Player{}, refusal(got)
	}
	now := all.Player[0]
	if now.ID != r.Player.ID {
		return Player{}, errAnother
	}
	p := r.Player
	p.Name, p.Product, p.Can = discover.Clean(now.Title), discover.Clean(now.Product), now.Can
	return p, nil
}

// Now is what a player says that it plays.
type Now struct {
	State  string // "stopped", "buffering", "playing", "paused", or "error" for a film that it couldn't play
	Server string // the id of the server that it's from
	Key    string // the film's number there, "" for what isn't of a library: a song, a channel
	At     time.Duration
	Length time.Duration
}

// Same says whether both are the same film of the same server.
func (n Now) Same(o Now) bool { return n.Key != "" && n.Key == o.Key && n.Server == o.Server }

// Idle says that nothing plays, and nothing waits either.
func (n Now) Idle() bool { return n.State == "stopped" || n.State == "error" }

// Now asks it. A player that hasn't been asked by this remote control before may first say that nothing plays (so does
// plex-media-player), so that's asked again.
func (r *Remote) Now(ctx context.Context) (Now, error) {
	for {
		got, err := r.ask(ctx, "/player/timeline/poll", url.Values{"wait": {"0"}})
		if err != nil {
			return Now{}, err
		}
		if got.Status != http.StatusOK {
			return Now{}, refusal(got)
		}
		now, err := timelines(got.Body)
		if first := !r.asked; err != nil || !first || !now.Idle() {
			r.asked = err == nil
			return now, err
		}
		r.asked = true
		select {
		case <-ctx.Done():
			return Now{}, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// timelines is the one of a player's timelines that isn't at a stop: of a video, a song or pictures.
func timelines(body []byte) (Now, error) {
	var all struct {
		Timeline []struct {
			Type      string `xml:"type,attr"`
			State     string `xml:"state,attr"`
			Time      string `xml:"time,attr"`
			Duration  string `xml:"duration,attr"`
			RatingKey string `xml:"ratingKey,attr"`
			Key       string `xml:"key,attr"`
			Server    string `xml:"machineIdentifier,attr"`
		}
	}
	if xml.Unmarshal(body, &all) != nil {
		return Now{}, fail("its Plex app answered something else than it should")
	}
	for _, t := range all.Timeline {
		if t.State == "stopped" || t.State == "" {
			continue
		}
		if !slices.Contains([]string{"playing", "paused", "buffering", "error"}, t.State) {
			return Now{}, fail("its Plex app is in a state that Rimokon doesn't know")
		}
		now := Now{State: t.State}
		if t.Type != "video" || now.Idle() {
			return now, nil
		}
		at, err := strconv.ParseInt(t.Time, 10, 64)
		if err != nil || at < 0 || at > 1e10 {
			return Now{}, fail("its Plex app didn't say where it is in the film")
		}
		now.At = time.Duration(at) * time.Millisecond
		if length, err := strconv.ParseInt(t.Duration, 10, 64); err == nil && length > 0 && length < 1e10 {
			now.Length = time.Duration(length) * time.Millisecond
		}
		key := t.RatingKey
		if of, ok := strings.CutPrefix(t.Key, "/library/metadata/"); ok && key == "" {
			key = of
		}
		if idText.MatchString(key) && idText.MatchString(t.Server) {
			now.Key, now.Server = key, t.Server
		}
		return now, nil
	}
	return Now{State: "stopped"}, nil
}

var errNotThere = fail("its Plex app doesn't answer; is Plex open on it?")

// refusal is the error for an answer that's no yes: with the player's own words, if it has any.
func refusal(got Reply) error {
	var why struct {
		Status string `xml:"status,attr"`
	}
	text := ""
	if xml.Unmarshal(got.Body, &why) == nil {
		text = discover.Clean(why.Status)
	}
	switch {
	case got.Status == http.StatusOK:
		return fail("its Plex app answered something else than it should")
	case got.Status == http.StatusNotFound && text == "":
		return errNotThere
	case text != "": // it may name the film
		return &Error{Status: got.Status, Msg: "its Plex app refused: " + text, Log: fmt.Sprintf("a TV's Plex app refused with HTTP %d", got.Status)}
	}
	return &Error{Status: got.Status, Msg: fmt.Sprintf("its Plex app answered HTTP %d", got.Status)}
}

func (r *Remote) tell(ctx context.Context, what string, query url.Values) error {
	if query == nil {
		query = url.Values{}
	}
	query.Set("type", "video")
	got, err := r.ask(ctx, "/player/playback/"+what, query)
	if err == nil && got.Status != http.StatusOK {
		err = refusal(got)
	}
	return err
}

// Pause and Resume are only for a film that plays and one that's paused: some players have one button for both, and would do
// the opposite.
func (r *Remote) Pause(ctx context.Context) error  { return r.tell(ctx, "pause", nil) }
func (r *Remote) Resume(ctx context.Context) error { return r.tell(ctx, "play", nil) }
func (r *Remote) Stop(ctx context.Context) error   { return r.tell(ctx, "stop", nil) }

// SeekTo goes to a place in what it plays.
func (r *Remote) SeekTo(ctx context.Context, at time.Duration) error {
	return r.tell(ctx, "seekTo", url.Values{"offset": {strconv.FormatInt(at.Milliseconds(), 10)}})
}

// Film is something to play: where it is, and from which place.
type Film struct {
	Server  string // the server's id: the player finds it by that, with its own sign-in
	Address string // where the server is, as the protocol wants it too
	Key     string
	Queue   string // a play queue with the film alone in it, "" for a player that has none
	At      time.Duration
}

// Play has the player start a film. That it says yes isn't that it plays.
func (r *Remote) Play(ctx context.Context, f Film) error {
	u, err := url.Parse(f.Address)
	if err != nil || u.Hostname() == "" {
		return fail("the film's server has no address")
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	key := "/library/metadata/" + f.Key
	return r.tell(ctx, "playMedia", url.Values{"key": {key}, "containerKey": {cmp.Or(f.Queue, key)}, "offset": {strconv.FormatInt(f.At.Milliseconds(), 10)},
		"machineIdentifier": {f.Server}, "protocol": {u.Scheme}, "address": {u.Hostname()}, "port": {port}})
}
