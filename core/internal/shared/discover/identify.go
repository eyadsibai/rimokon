package discover

import (
	"cmp"
	"context"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	drivers "github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Identifying: each address that answered is asked who it is. What it said in the search is a claim.

// identify asks each candidate who it is. A device that's part of another is listed with that one.
func (c candidates) identify(ctx context.Context) []Device {
	ips := c.addresses()
	var wg sync.WaitGroup
	devices := make([]Device, len(ips))
	groups := make([]speakerGroup, len(ips))
	slots, webSlots := make(chan struct{}, 32), make(chan struct{}, webServersAtOnce)
	// The deadline bounds network I/O, not the assembly of replies already received.
	// Each worker stops enrichment on cancellation and still classifies the facts it has.
	for i, ip := range ips {
		slots := slots
		if c.priority(ip) == webServer {
			slots = webSlots
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			devices[i], groups[i] = c.at(ctx, ip)
		}()
	}
	wg.Wait()
	return collapseSpeakerGroups(devices, groups)
}

// at asks the candidate at ip who it is.
func (c candidates) at(ctx context.Context, ip netip.Addr) (dev Device, group speakerGroup) {
	h := c.said[ip]
	if h == nil {
		h = &heard{}
	}
	desc, had := c.described[ip]
	if h.roku || c.open[ip][rokuPort] {
		if roku, ok := rokuDescription(ctx, ip, c.rokuLocations[ip]); ok {
			desc, had = roku, true
		}
	}
	if !had && h.location != "" && ctx.Err() == nil {
		desc = describe(ask(ctx, h.location, ip))
	}
	if h.dial != "" && !h.roku && !h.webOS && !h.samsung && !h.act {
		if d := describe(ask(ctx, h.dial, ip)); isFireTV(d) { // an app there may play videos for others, but it's this TV
			desc, desc.fireTV = d, true
		}
	}
	advert, isCast := c.casts[ip]
	var cast *Cast
	if isCast {
		cast = &advert
	}
	cast = setupCast(ctx, ip, cast, c.open[ip][castPort])
	ports := c.open[ip]
	// Probe only a matching device description. Don't scan receiver ports
	// across the network or treat an open socket as proof of identity.
	if !h.act && !desc.heos && Allowed(ip.String()) {
		if _, k, ok := receiverProtocol(desc.maker); ok && k.Probe(ctx, ip, k.Port) {
			ports = maps.Clone(ports)
			if ports == nil {
				ports = make(map[int]bool)
			}
			ports[k.Port] = true
		}
	}
	kind := kindOf(h, ports, desc, cast)

	kind, desc, group = speakerDescription(ctx, ip, kind, desc, c.open[ip], c.speakers[ip])
	android, advertised := c.androids[ip]
	if advertised && (kind == "" || kind == "chromecast" || kind == "dlna") {
		kind = "androidtv"
	}
	if kind == "androidtv" && advertised && desc.name == "" {
		desc.name = android.Name
		if cast != nil && desc.model == "" {
			desc.model = cast.Model
		}
	}
	if kind == "" && c.open[ip][adbPort] && hasADB(ctx, ip) { // pairing finds out whether it is one
		desc = description{name: "Android device with ADB debugging", fireTV: true}
		kind = kindOf(h, ports, desc, cast)
	}
	// A Samsung whose player wasn't heard
	if ctx.Err() == nil && kind == "samsung" && (desc.name == "" || !desc.plays) && !(cast != nil && cast.Video && cast.Name != "") {
		name, model, older, answered := samsungInfo(ask(ctx, "http://"+ip.String()+":8001/api/v2/", ip))
		if answered && desc.name == "" {
			desc.name, desc.model, desc.maker = name, model, "Samsung"
		}
		if older { // and it has a player all the same
			desc.older, desc.plays = true, true
			kind = kindOf(h, ports, desc, cast)
		}
	}
	dev = deviceOf(ip, kind, desc, cast)
	if kind == "androidtv" && advertised {
		dev.AdvertisedMAC = android.AdvertisedMAC
	}
	return dev, group
}

// isFireTV says whether a description that DIAL led to is a Fire TV's. Its model is one of Amazon's, which all
// start so, also where another company made the TV.
// https://developer.amazon.com/docs/device-specs/identify-fire-tv-devices.html
func isFireTV(d description) bool { return strings.HasPrefix(d.model, "AFT") }

// hasADB says whether an address has Android's network debugging at its port. Nothing is asked at its screen.
func hasADB(ctx context.Context, ip netip.Addr) bool {
	if !Allowed(ip.String()) {
		return false
	}
	greeting, err := adb.Greet(ctx, net.JoinHostPort(ip.String(), strconv.Itoa(adbPort)), adbWait)
	return err == nil && !greeting.Wireless
}

// adbWait is how long it has to answer.
const adbWait = 3 * time.Second

// receiverProtocol checks the description without opening another socket.
func receiverProtocol(maker string) (string, drivers.SpeakerKind, bool) {
	if maker != "" {
		for _, kind := range drivers.SpeakerKinds() {
			k := drivers.AboutSpeaker(kind)
			if k.Probe != nil && k.ProbeMaker != nil && k.ProbeMaker(textfmt.Lower(maker)) {
				return kind, k, true
			}
		}
	}
	return "", drivers.SpeakerKind{}, false
}

// kindOf is the kind of device these tell of, or "". An Android TV that's a Cast device too is
// still an Android TV, and a speaker that is (a Google Home) isn't a TV.
func kindOf(h *heard, open map[int]bool, d description, c *Cast) string {
	maker := textfmt.Lower(d.maker)
	receiver, protocol, recognised := receiverProtocol(maker)
	switch {
	case d.roku:
		return "roku"
	case d.fireTV:
		return "firetv"
	case h.webOS, open[lgPort] && (strings.Contains(maker, "lg") || strings.Contains(h.server, "webos")),
		strings.Contains(maker, "lg electronics") && d.plays && !d.older:
		return "lg"
	case h.act || d.heos: // a Denon or Yamaha receiver plays too, but it's no TV
		return "heos"
	case recognised && open[protocol.Port]:
		return receiver
	case d.musicCast:
		return "musiccast"
	case (strings.Contains(maker, "samsung") || h.samsung || open[samsungPort]) && !d.older:
		return "samsung"
	case strings.Contains(maker, "sonos"):
		return "sonos"
	case open[androidPort]: // Google TV, Sony, Philips, TCL, Hisense, Shield, ...
		return "androidtv"
	case open[lgPort] && !d.plays: // webOS answers here even when no search finds it
		return "lg"
	case c != nil && c.Video: // a Chromecast, a Nest display, a TV with Chromecast built in
		return "chromecast"
	case d.plays:
		return "dlna"
	}
	return ""
}

// deviceOf is the device of a kind at ip, from its description and its Cast answer.
func deviceOf(ip netip.Addr, kind string, d description, c *Cast) Device {
	screen := c != nil && c.Video
	if screen && (kind == "chromecast" || d.name == "") {
		d.name, d.model = cmp.Or(c.Name, d.name), cmp.Or(d.model, c.Model)
		if kind == "chromecast" {
			d.maker = cmp.Or(d.maker, "Google")
		}
	}
	switch {
	case d.name != "":
	case kind == "lg":
		d.name, d.maker = "LG webOS TV", "LG"
	case kind == "androidtv":
		d.name = "Android/Google TV"
	case d.fireTV:
		d.name = "Fire TV"
	}
	dev := Device{IP: ip.String(), Kind: kind, Name: d.name, Maker: d.maker, Model: d.model}
	// The id goes on an Android TV's line (cast=), so rimokon cast uses Google Cast for it
	if screen && (kind == "androidtv" || kind == "chromecast") {
		dev.Cast = cmp.Or(c.ID, "yes")
	}
	dev.CanControl = kind == "lg" || kind == "samsung" || kind == "androidtv" || d.roku || d.fireTV && dev.Shut() == ""
	// A sender may advertise both an audio endpoint and a renderer.
	// Follow the registered receiver policy without losing that renderer.
	controlOnly := d.roku || d.fireTV || slices.Contains(drivers.SpeakerKinds(), kind) && drivers.AboutSpeaker(kind).ControlOnly
	dev.CanCast = !controlOnly && (d.plays || dev.Cast != "" || kind == "lg" || kind == "samsung")
	return dev
}
