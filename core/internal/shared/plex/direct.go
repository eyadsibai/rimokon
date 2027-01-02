package plex

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

// Plex gives each server a certificate for names that have an address in them: 192-168-1-10.<the server's own part>.plex.direct
// is 192.168.1.10 (https://words.filippo.io/how-plex-is-doing-https-for-all-its-users/). Many a home's router doesn't
// answer for such a name, as it takes a public name with an address of the home for an attack. The name isn't needed to
// find the server, only to check its certificate, so nobody is asked for it.
var directName = lazy.Pattern(`(?i)^([0-9]{1,3}(?:-[0-9]{1,3}){3})\.[0-9a-f]+\.plex\.direct$`)

// Direct has a client go to a plex.direct name's own address. The certificate is still checked for the whole name.
func Direct(c *http.Client) {
	if t, ok := c.Transport.(*http.Transport); ok && t.DialContext != nil {
		t.DialContext = DialDirect(t.DialContext)
	}
}

// DialDirect is dial, but to a plex.direct name's own address.
func DialDirect(dial func(ctx context.Context, network, addr string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return dial(ctx, network, direct(addr))
	}
}

// direct is addr with the address that its name says, when it says one.
func direct(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	m := directName.FindStringSubmatch(host)
	if m == nil {
		return addr
	}
	ip := strings.ReplaceAll(m[1], "-", ".")
	if net.ParseIP(ip) == nil {
		return addr
	}
	return net.JoinHostPort(ip, port)
}
