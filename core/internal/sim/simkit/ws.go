//go:build linux || darwin

package simkit

import (
	"net/http"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wsserver"
)

// ErrEnded is the end of a WebSocket, however it ended.
var ErrEnded = wsserver.ErrEnded

// WS is a simulated TV's end of a WebSocket (wsserver.Conn). It answers a client that gets the protocol
// wrong as aiohttp's server did: the same status and text for a bad handshake, the same close code
// for a bad frame.
type WS struct{ *wsserver.Conn }

// SendJSON sends v (see JSON).
func (ws *WS) SendJSON(v any) error { return ws.Send(JSON(v)) }

// Accept makes a request a WebSocket, or answers it with why not and returns nil. max is the
// size a message must stay under (0: 4 MB; less than 0: any).
func (s *Server) Accept(w http.ResponseWriter, r *http.Request, max int) *WS {
	key := r.Header.Get("Sec-WebSocket-Key")
	if why := badHandshake(r, key); why != "" {
		Reply(w, http.StatusBadRequest, "text/plain", why)
		return nil
	}
	conn, br, end, err := s.Hijack(w)
	if err != nil {
		return nil
	}
	return &WS{wsserver.Accept(conn, br, key, max, s.closeWait, end)}
}

// badHandshake is what's wrong with a WebSocket request, in aiohttp's words ("": nothing).
func badHandshake(r *http.Request, key string) string {
	said := func(name string) string {
		if v := r.Header.Values(name); v != nil {
			return v[0]
		}
		return "None"
	}
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return "No WebSocket UPGRADE hdr: " + said("Upgrade") + "\n Can \"Upgrade\" only to \"WebSocket\"."
	}
	if !slices.ContainsFunc(strings.Split(strings.Join(r.Header.Values("Connection"), ","), ","),
		func(v string) bool { return strings.EqualFold(strings.TrimSpace(v), "upgrade") }) {
		return "No CONNECTION upgrade hdr: " + said("Connection")
	}
	if v := r.Header.Get("Sec-WebSocket-Version"); v != "13" && v != "8" && v != "7" {
		return "Unsupported version: " + v
	}
	if b, ok := DecodeBase64(key); !ok || len(b) != 16 {
		if r.Header.Values("Sec-WebSocket-Key") == nil {
			return "Handshake error: None"
		}
		return "Handshake error: " + textfmt.Repr(key)
	}
	return ""
}
