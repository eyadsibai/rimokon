package roku

import (
	"cmp"
	"context"
	"strconv"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/rokuecp"
)

// Which Roku answers at the address, and where this one is when it isn't there any more (#187). It's known by
// the MAC address in its settings, which it gives itself as well: it's used at another address only when this
// computer's own neighbour table has that MAC address there too.

var errAnother = follow.AnotherOf("Roku")

// differentRoku is follow.ErrAnother by what the Roku there says of itself.
var differentRoku error = otherRoku{device.Errorf(device.ErrCantDo, "the address belongs to a different Roku; run rimokon setup")}

type otherRoku struct{ error }

func (otherRoku) Is(target error) bool { return target == follow.ErrAnother }
func (e otherRoku) Unwrap() error      { return e.error }

// known is nil for a Roku that has no MAC address saved yet, or whose address or port can't be used.
func known(c device.Config) *follow.Known {
	mac := rokuecp.ValidMAC(c.Field("mac"))
	port, err := strconv.Atoi(cmp.Or(c.Field("api_port"), strconv.Itoa(defaultPort)))
	if mac == "" || err != nil {
		return nil
	}
	return &follow.Known{Kind: "roku", Name: c.Name, Host: c.Host, Port: port, MAC: mac, Another: errAnother,
		ID: func(ctx context.Context, host string) (string, bool) {
			there := &Driver{cfg: c}
			there.cfg.Host = host
			id := there.Identity(ctx)
			return id, id != ""
		},
		Again: discover.RokuAgain,
		Save:  func(from, to string) bool { return follow.Remember("roku", c.Name, from, to) }}
}

// elsewhere says whether RIMOKON_ROKU_HOST gives another address than the one saved.
func (d *Driver) elsewhere() bool {
	other := config.OtherAddress("roku")
	return other != "" && other != d.cfg.Host
}

// where is the Roku's address now (follow.Known.Where). One that RIMOKON_ROKU_HOST gives, or a pinned one, is never left
// for another.
func (d *Driver) where(ctx context.Context, look bool) (string, error) {
	host := cmp.Or(config.OtherAddress("roku"), d.cfg.Host)
	if host == "" {
		return "", device.NoAddress()
	}
	host, err := rokuHost(host)
	if err != nil || d.known == nil || d.elsewhere() {
		return host, err
	}
	return d.known.Where(ctx, look && !d.cfg.Pinned && config.OtherAddress("roku") == "")
}

// ConnectForStatus is Connect for what's asked every few seconds: the Roku isn't looked for.
func (d *Driver) ConnectForStatus(ctx context.Context) (device.Session, error) {
	return d.open(ctx, false)
}

// Learn has nothing to save: setup keeps the MAC address in the settings.
func (d *Driver) Learn(context.Context) {}

// Is is follow.Known's (device.Recogniser).
func (d *Driver) Is(ctx context.Context, host string) (same, told bool) {
	if d.known == nil {
		return false, false
	}
	return d.known.Is(ctx, host)
}

// SameCard is follow.Known's.
func (d *Driver) SameCard(host string) (same, told bool) {
	if d.known == nil {
		return false, false
	}
	return d.known.SameCard(host)
}
