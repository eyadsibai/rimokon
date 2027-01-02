package plex

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
)

// Server is a Plex Media Server that the account can reach: its own, or one that somebody shares with it.
type Server struct {
	ID    string // its machineIdentifier
	Name  string // what its owner calls it
	Alias string // what it's called here: a name for a library
	Owned bool
	Owner string // who shares it, "" for one's own
	Away  bool   // plex.tv hasn't heard from it lately
	Token string // the account's for this server, and no other
	ways  []way
}

// A server printed by mistake shows no token.
func (Server) String() string   { return "a Plex server" }
func (Server) GoString() string { return "a Plex server" }

// way is an address that a server may be at, the nearest first.
type way struct {
	url  string
	rank int // 0: in the home, 1: from outside, 2: through Plex's relay
}

// device is a row of plex.tv's list. The documentation says that it has the servers, with accessToken, the addresses, local
// and relay. The names of the rest are those in the XML that Plex's app for Kodi reads; the same in the JSON is an assumption.
type device struct {
	Name, ClientIdentifier, Provides, AccessToken, SourceTitle, Product loose
	Owned                                                               yes
	Presence                                                            *yes
	Connections                                                         []struct {
		URI, Address, Port loose
		Local, Relay       yes
	}
}

func (d device) is(what string) bool {
	return slices.Contains(strings.Split(string(d.Provides), ","), what)
}

// yes is a true of an answer, in any of its ways: true, 1, "1".
type yes bool

func (y *yes) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	*y = s == "true" || s == "1"
	return nil
}

func (a *Account) devices(ctx context.Context) ([]device, error) {
	var rows []device
	return rows, a.get(ctx, "/api/v2/resources?includeHttps=1&includeRelay=1&includeIPv6=1", &rows)
}

var idText = lazy.Pattern(`^[0-9A-Za-z._:-]{1,128}$`)

// Servers are the servers that the account can reach, as plex.tv has them now.
func (a *Account) Servers(ctx context.Context) ([]Server, error) {
	rows, err := a.devices(ctx)
	if err != nil {
		return nil, err
	}
	var all []Server
	for _, d := range rows {
		if !d.is("server") || d.AccessToken == "" || !idText.MatchString(string(d.ClientIdentifier)) {
			continue
		}
		rimokonlog.NoteSecret(string(d.AccessToken))
		s := Server{ID: string(d.ClientIdentifier), Name: discover.Clean(string(d.Name)), Owned: bool(d.Owned), Token: string(d.AccessToken),
			Away: d.Presence != nil && !bool(*d.Presence)}
		if !s.Owned {
			s.Owner = discover.Clean(string(d.SourceTitle))
		}
		for _, c := range d.Connections {
			if at, ok := MaySend(string(c.URI)); ok {
				rank := 1
				switch {
				case bool(c.Relay):
					rank = 2
				case bool(c.Local):
					rank = 0
				}
				s.ways = append(s.ways, way{at, rank})
			}
		}
		all = append(all, s)
	}
	alias(all)
	return all, nil
}

// MaySend is an address that a server's token may be sent to: over https, or to this computer itself. It's without the / at
// its end.
func MaySend(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsFunc(address, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", false
	}
	ok := u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
	return strings.TrimRight(address, "/"), ok
}

// alias gives each server a name to type here, made from its own. Two of the same name are told apart by a number, which
// goes by their ids, so that each keeps its.
func alias(all []Server) {
	order := make([]int, len(all))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int { return cmp.Compare(all[i].ID, all[j].ID) })
	taken := map[string]bool{}
	for _, i := range order {
		name := plainName(all[i].Name)
		as := name
		for n := 2; taken[as]; n++ {
			as = fmt.Sprintf("%s_%d", name, n)
		}
		taken[as] = true
		all[i].Alias = as
	}
}

// plainName is a name as Rimokon's settings take one: small letters, digits and _.
func plainName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_") && r != '\'' && r != '’':
			b.WriteByte('_')
		}
	}
	as := strings.Trim(b.String(), "_")
	if len(as) > 30 {
		as = strings.Trim(as[:30], "_")
	}
	if !config.IsName(as) {
		return "plex"
	}
	return as
}

// Pick is the server that a person means: by its name here, or the start of it. With only one, none needs to be named.
func Pick(all []Server, want string) (Server, error) {
	if len(all) == 0 {
		return Server{}, fail("your Plex account has no server, and nobody shares one with it")
	}
	var names []string
	for _, s := range all {
		names = append(names, s.Alias)
	}
	if want == "" {
		if len(all) == 1 {
			return all[0], nil
		}
		return Server{}, &Error{Msg: "which server? rimokon plex use NAME (" + strings.Join(names, ", ") + ")", Log: "which server?", Wrong: true}
	}
	name, err := config.Pick(want, names, "Plex server")
	if err != nil {
		return Server{}, &Error{Msg: err.Error(), Log: "no such Plex server", Wrong: true}
	}
	return all[slices.Index(names, name)], nil
}

const (
	reachWait  = 6 * time.Second         // for a server to answer at any of its addresses
	reachGrace = 1500 * time.Millisecond // how long a nearer one is still waited for, once one has answered
)

// Reach is where the server is now: the nearest address at which it answers, and says that it is that server. Its token
// isn't sent for that. Plex's relay is slow, so it's only for when nothing else answers. near says that the address is
// the server's own in its home, and no way to it from outside.
func (s Server) Reach(ctx context.Context) (address string, near bool, err error) {
	if len(s.ways) == 0 {
		return "", false, &Error{Msg: s.Name + " can be reached only without encryption, so Rimokon doesn't send it your key. Turn on secure connections there " +
			"(Settings, Network), or give its address yourself: rimokon library add plex URL", Log: "the server has no encrypted address"}
	}
	waits, cancel := context.WithTimeout(ctx, reachWait)
	defer cancel()
	type answer struct {
		way
		ok bool
	}
	answers := make(chan answer, len(s.ways))
	left := map[int]int{} // the addresses of each rank that haven't answered yet
	for _, w := range s.ways {
		left[w.rank]++
		go func() { answers <- answer{w, identity(waits, w.url) == s.ID} }()
	}
	var best *way
	var grace <-chan time.Time
	for range s.ways {
		select {
		case a := <-answers:
			left[a.rank]--
			if a.ok && (best == nil || a.rank < best.rank) {
				best = &a.way
				if a.rank < 2 && grace == nil {
					grace = time.After(reachGrace)
				}
			}
			if best != nil && (best.rank == 0 || left[0] == 0 && (best.rank == 1 || left[1] == 0)) {
				return best.url, best.rank == 0, nil
			}
		case <-grace:
			return best.url, best.rank == 0, nil
		}
	}
	switch {
	case ctx.Err() != nil:
		return "", false, ctx.Err()
	case best != nil:
		return best.url, best.rank == 0, nil
	case s.Away:
		return "", false, &Error{Msg: s.Name + " doesn't answer, and plex.tv hasn't heard from it lately: is it on?", Log: "the Plex server doesn't answer"}
	}
	return "", false, &Error{Msg: s.Name + " doesn't answer at any address that plex.tv has for it", Log: "the Plex server doesn't answer"}
}

// identity is which server answers at an address: the page that needs no token.
func identity(ctx context.Context, address string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/identity", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", Product)
	resp, err := client(reachWait).Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var got struct {
		MediaContainer struct{ MachineIdentifier loose }
	}
	if err != nil || resp.StatusCode != http.StatusOK || json.Unmarshal(data, &got) != nil {
		return ""
	}
	return string(got.MediaContainer.MachineIdentifier)
}
