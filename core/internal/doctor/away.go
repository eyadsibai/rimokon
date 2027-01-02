package doctor

import (
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// A TV or speaker that's reached over a remote route (#191): what can't work from here is said as that, and not as
// something to fix.

// over is how a device is reached: as its owner says, or else by the way to its address.
func (d *Doctor) over(device *config.Dict, answered map[address]portReply) route.Path {
	host := device.Value("host")
	if at := addressOf(device, answered); at.IsValid() {
		host = at.String()
	}
	return d.path(host, device.Value("remote"))
}

func (d *Doctor) away(device *config.Dict, answered map[address]portReply) bool {
	return d.over(device, answered).Remote()
}

// notFromHere is what a TV can't do for this computer when it can't reach it.
func (d *Doctor) notFromHere() string {
	if d.linux {
		return "casting files and the wireless screen don't work from here"
	}
	return "casting files doesn't work from here"
}

// checkWaking is about turning on a TV that's away, for a kind that takes a wake packet.
func checkWaking(r *Report, tv *config.Dict) {
	group := "tv " + tv.Value("name")
	if relay := tv.Value("wake_relay"); relay != "" {
		r.add(group, OK, "can be woken", "by "+relay+", its wake_relay", "")
		return
	}
	r.add(group, Skip, "can be woken", "not from here: a wake packet only works on the TV's own network",
		"a computer at home can do it: set wake_relay ("+route.RelayGuide+")")
}

// unreachableAway is unreachableTV for one that's away.
func unreachableAway(tv *config.Dict, why portFailure) (Status, string, string) {
	host := tv.Value("host")
	switch why {
	case noName:
		return Fail, "can't resolve " + host, "check the VPN, and the TV's name"
	case noRoute:
		return Fail, "no network route to " + host, "connect the VPN"
	}
	fix := "check the VPN. If the TV's address has changed, put the new one in config.toml, as its host: Rimokon can't look for it away from home"
	if device.About(tv.Value("kind")).WakeOnLAN {
		wake := "turn it on there"
		if tv.Value("wake_relay") != "" {
			wake = "rimokon -t " + tv.Value("name") + " tv on"
		}
		fix = "if it's asleep, " + wake + "; else " + fix
	}
	return Warn, host + " doesn't answer: can't tell whether it's off, asleep, at a new address, or not reached through the VPN", fix
}

// overVPN is an interface as it's said: with what it is, where its name says that.
func overVPN(iface string) string {
	if route.Over(iface) == route.Tailscale {
		return "Tailscale (" + iface + ")"
	}
	return strings.TrimSpace(iface)
}
