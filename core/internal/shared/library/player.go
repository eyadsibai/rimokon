package library

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/places"
	plextv "github.com/eyadsibai/rimokon/core/internal/shared/plex"
	"github.com/eyadsibai/rimokon/core/internal/shared/urlopen"
)

// What a Plex server has for the app on a TV that plays from it (shared/plex): the film that the app names, a play queue for it,
// and the way to an app that doesn't listen by itself.

// Film is the item with this number on the server. one says that it's a film or an episode in one file, or in versions of the
// same length: a place in it is then the same place for every player.
func (s *Server) Film(ctx context.Context, id string) (r Row, one bool, err error) {
	it, err := s.lookup(ctx, id)
	if err != nil {
		return Row{}, false, err
	}
	all, _ := places.Default().Places() // (none when they can't be read)
	return s.row(it, all), oneFile(it), nil
}

func oneFile(it *jsonv.Object) bool {
	versions := list(it.Get("Media"))
	if !slices.Contains([]string{"movie", "episode", "clip"}, text(it.Get("type"))) || len(versions) == 0 {
		return false
	}
	length := number(versions[0].Get("duration"))
	return !slices.ContainsFunc(versions, func(m *jsonv.Object) bool {
		return len(list(m.Get("Part"))) != 1 || math.Abs(number(m.Get("duration"))-length) > 2000
	})
}

// Queue makes a play queue with the item alone in it, for a player to play from: it's what Plex's own apps hand each other.
// It's the account's, so an app where somebody else is signed in can't open it. (https://developer.plex.tv/pms/, "Play Queues".)
func (s *Server) Queue(ctx context.Context, id string) (string, error) {
	q := urlopen.Form{"type", "video", "uri", "server://" + s.Server + "/com.plexapp.plugins.library/library/metadata/" + id,
		"shuffle", "0", "repeat", "0", "continuous", "0"}
	v, err := ask(ctx, s.URL+"/playQueues?"+q.Encode(), s.api.headers(s), []byte{}, timeout)
	if err != nil {
		return "", s.saysNo(err)
	}
	made := word(jsonv.AsObject(jsonv.AsObject(v).Get("MediaContainer")).Get("playQueueID"))
	if !isID(made) {
		return "", unlike(s.URL)
	}
	return "/playQueues/" + made + "?window=200&own=1", nil
}

// Passes is the way to a player through this server, which passes on what it's told for one that it sees.
func (s *Server) Passes() plextv.Way { return through{s} }

type through struct{ s *Server }

func (t through) Ask(ctx context.Context, path string, query url.Values, header http.Header) (plextv.Reply, error) {
	h := t.s.api.headers(t.s)
	for name, values := range header {
		h[name] = values
	}
	return plextv.Get(ctx, Client(timeout), t.s.URL+path, query, h)
}

// Players are those that the server sees. It may not tell everybody: then it refuses. (GET /clients is in the remote control's
// page; its fields, and who may ask, are only known from Plex's own apps.)
func (t through) Players(ctx context.Context) (all []plextv.Player, known bool, err error) {
	o, err := t.s.object(ctx, "/clients", nil)
	if err != nil {
		return nil, true, err
	}
	for _, p := range list(jsonv.AsObject(o.Get("MediaContainer")).Get("Server")) {
		if id := text(p.Get("machineIdentifier")); isID(id) {
			all = append(all, plextv.Player{ID: id, Name: discover.Clean(text(p.Get("name"))), Product: discover.Clean(text(p.Get("product"))),
				Can: strings.TrimSpace(text(p.Get("protocolCapabilities"))), Server: t.s.Server, Host: text(p.Get("address"))})
		}
	}
	return all, true, nil
}
