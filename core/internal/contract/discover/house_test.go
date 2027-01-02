//go:build linux || darwin

package discover

import (
	"encoding/hex"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// heardAs is what a device heard of a kind, as (how, what) pairs.
func searches(h contract.Heard) map[[2]string]bool {
	got := map[[2]string]bool{}
	for _, s := range h.SSDP {
		got[[2]string{s.How, s.ST}] = true
	}
	return got
}

func questions(h contract.Heard) map[[2]string]bool {
	got := map[[2]string]bool{}
	for _, q := range h.MDNS {
		got[[2]string{q.How, hex.EncodeToString(q.Data)}] = true
	}
	return got
}

func houseHome(t *testing.T) *home {
	h := newHome(t)
	h.write("[tv.living]\nkind = 'lg'\nhost = '192.0.2.10'\n[speaker.arc]\nkind = 'sonos'\nhost = '192.0.2.16'\n")
	return h
}

func TestHouse_EveryKindAsJSON(t *testing.T) {
	h := houseHome(t)
	r := h.rimokon(house, "discover", "--json")
	want(t, decode(t, r.Out), houseFound)
	// ... and as jq lays it out, two spaces a level, its text as it is
	r.Want(0, asJQ(t, houseFound), searching)
	all := map[[2]string]bool{}
	for _, how := range []string{"multicast", "unicast"} {
		for _, st := range []string{renderer, webos, samsung, heos, "roku:ecp", dial} {
			all[[2]string{how, st}] = true
		}
	}
	for _, ip := range []string{"192.0.2.9", "192.0.2.10"} {
		if got := searches(r.Heard[ip]); !maps.Equal(got, all) {
			t.Errorf("%s heard %v, want %v", ip, got, all)
		}
	}
	// All four service questions: PTR, class IN, asking for direct answers.
	wantQuestions := map[[2]string]bool{}
	for _, how := range []string{"multicast", "unicast"} {
		for _, q := range [][]byte{castQuestion, androidQuestion, sonosQuestion, heosQuestion} {
			wantQuestions[[2]string{how, hex.EncodeToString(q)}] = true
		}
	}
	if got := questions(r.Heard["192.0.2.14"]); !maps.Equal(got, wantQuestions) {
		t.Errorf("192.0.2.14 was asked %v", got)
	}
}

func TestHouse_EveryKindAsText(t *testing.T) {
	h := houseHome(t)
	r := h.rimokon(house, "discover")
	// For people: the spaces `column` may leave at a line's end aren't part of it
	var out strings.Builder
	for line := range strings.Lines(r.Out) {
		out.WriteString(strings.TrimRight(line, " \t\n") + "\n")
	}
	r.Out = out.String()
	r.Want(0, houseText, searching)
}

func TestSetUpAs_ASpeakerOfAnyKindAndNeverATVAtItsAddress(t *testing.T) {
	h := newHome(t)
	h.write("[speaker.den]\nkind = 'heos'\nhost = '192.0.2.17'\npid = '5'\n[speaker.study]\nkind = 'musiccast'\nhost = '192.0.2.18'\n[tv.wrong]\nkind = 'lg'\nhost = '192.0.2.17'\n[speaker.odd]\nkind = 'heos'\nhost = '192.0.2.9'\n")
	got, _ := h.discover(bravia, house[8], house[9])
	as := map[string][2]string{}
	for _, d := range got {
		as[d.IP] = [2]string{d.Kind, d.SetupAs}
	}
	if w := map[string][2]string{"192.0.2.9": {"dlna", ""}, "192.0.2.17": {"heos", "den"}, "192.0.2.18": {"musiccast", "study"}}; !maps.Equal(as, w) {
		t.Errorf("found %v, want %v", as, w)
	}
}

// Devices that show what they are by one thing only, in one house: a search takes seconds.
func TestRecognised_ByOneThingAlone(t *testing.T) {
	h := newHome(t)
	denon := "<deviceType>urn:schemas-denon-com:device:ACT-Denon:1</deviceType>"
	pages := map[string]contract.Page{"/right.xml": page(description("The renderer", "Denon", "")),
		"/other.xml": page(description("Not this one", "Denon", ""))}
	right, act := contract.SSDP{ST: renderer, Location: "/right.xml"}, contract.SSDP{ST: heos, Location: "/other.xml"}
	lateRight, lateAct := right, act
	lateRight.Late, lateAct.Late = 300*ms, 300*ms
	group := cast{uid: strings.Repeat("e", 32), name: "Everywhere", model: "Google Home", caps: "2052"}.answer()
	got, _ := h.discover(
		upnp("192.0.2.9", renderer, page(description("By maker", "LG Electronics", ""))),
		upnp("192.0.2.10", renderer, page(description("By maker and port", "LGE", "")), tcp(3001)),
		upnp("192.0.2.11", renderer, page(description("By server and port", "", "")), server("WebOS/4.1.0 UPnP/1.0"), tcp(3001)),
		with(chromecast, func(d *contract.Device) { d.IP, d.TCP = "192.0.2.12", []int{3001} }), // an LG TV with Google Cast built in
		upnp("192.0.2.13", renderer, page(description("By maker", "Samsung Electronics", ""))),
		upnp("192.0.2.14", samsung, page(description("By what it answers to", "", ""))),
		upnp("192.0.2.15", renderer, page(describe("By its description", "Marantz", "", denon, "AVTransport", "RenderingControl"))),
		// The renderer's description is the one read, whichever answer comes first
		contract.Device{IP: "192.0.2.16", SSDP: []contract.SSDP{right, lateAct}, Pages: pages},
		contract.Device{IP: "192.0.2.17", SSDP: []contract.SSDP{lateRight, act}, Pages: pages},
		upnp("192.0.2.18", renderer, page(describe("Télé du salon", "Société", "", "<modelDescription>A TV</modelDescription>",
			"AVTransport", "RenderingControl"))),
		contract.Device{IP: "192.0.2.19", MDNS: [][]byte{group, cast{}.answer()}}) // two Cast devices at one address: the one with a screen
	want(t, got, []found{
		dev("192.0.2.9", "lg", "By maker", "LG Electronics", "", control),
		dev("192.0.2.10", "lg", "By maker and port", "LGE", "", control),
		dev("192.0.2.11", "lg", "By server and port", "", "", control),
		dev("192.0.2.12", "lg", "Den TV", "", "Chromecast", control),
		dev("192.0.2.13", "samsung", "By maker", "Samsung Electronics", "", control),
		dev("192.0.2.14", "samsung", "By what it answers to", "", "", control),
		dev("192.0.2.18", "dlna", "Télé du salon", "Société", "A TV"),
		dev("192.0.2.19", "chromecast", "Den TV", "Google", "Chromecast", castAs(castID)),
		dev("192.0.2.15", "heos", "By its description", "Marantz", ""),
		dev("192.0.2.16", "heos", "The renderer", "Denon", ""),
		dev("192.0.2.17", "heos", "The renderer", "Denon", ""),
	})
}

// An LG from before webOS can be cast to, and has nothing that Rimokon could pair with. Its player says
// so whatever the TV is called. The texts are those of real sets:
//   - 2013, NetCast 4.0, a 47LA620V: https://forum.serviio.org/viewtopic.php?f=12&t=13444. Its SERVER line is that of
//     another set of 2013: https://github.com/viniciusdsandrade/lan-remote-mac/blob/HEAD/PROTOCOLO.md
//   - 2012, a 32LM620S: https://www.universalmediaserver.com/forum/viewtopic.php?t=5808
//   - 2011, a 60PZ575S: https://forum.serviio.org/viewtopic.php?t=5510
//   - webOS, with a name of its owner: https://github.com/jellyfin/jellyfin/issues/9917
func TestRecognised_AnLGFromBeforeWebOS(t *testing.T) {
	h := newHome(t)
	lg := func(ip, name, maker, model, about string, more ...func(*contract.Device)) contract.Device {
		return upnp(ip, renderer, page(describe(name, maker, model, "<modelDescription>"+about+"</modelDescription>", "AVTransport", "RenderingControl")), more...)
	}
	got, _ := h.discover(
		lg("192.0.2.9", "[TV][LG]47LA620V-ZA", "LG Electronics.", "LG TV", "LG NetCast 4.0 DMRplus", server("Linux/i686 UPnP/1.0 DLNADOC/1.50 Platinum/1.0.3.0")),
		lg("192.0.2.10", "[TV]32LM620S-ZE", "LG Electronics", "LG TV", "UPnP Media Renderer 1.0"),
		lg("192.0.2.11", "60PZ575S-ZB", "LG Electronics", "MediaRenderer", "UPnP Media Renderer 1.0"),
		// webOS in a bad moment: it answers neither LG's own search nor at its remote's port
		lg("192.0.2.12", "LG dorm", "LG Electronics.", "LG TV", "LG WebOSTV DMRplus"))
	want(t, got, []found{
		dev("192.0.2.12", "lg", "LG dorm", "LG Electronics.", "LG TV", control),
		dev("192.0.2.9", "dlna", "TV [LG]47LA620V-ZA", "LG Electronics.", "LG TV"),
		dev("192.0.2.10", "dlna", "TV 32LM620S-ZE", "LG Electronics", "LG TV"),
		dev("192.0.2.11", "dlna", "60PZ575S-ZB", "LG Electronics", "MediaRenderer"),
	})
}

// A Samsung from before 2016 has another remote than Rimokon speaks, and can be cast to. Its player says which year's it
// is, and so does the page that a set of 2014 or later has at port 8001. The texts are those of real sets, without their IDs:
//   - 2010, a UN40C5000: https://github.com/mmende/homebridge-samsungtv-control2/issues/6
//   - 2011, a UE32D6100: https://github.com/cherezov/dlnap/issues/9, and 2016, a UA65KU6300: .../issues/5
//   - 2014, a UE55H6400: https://github.com/home-assistant/core/tree/dev/tests/components/samsungtv/fixtures,
//     and its page: https://github.com/kdschlosser/samsungctl/issues/40. The pages of 2015 and 2016 are in the fixtures too
//   - 2015, a UE32J5200: https://github.com/home-assistant/core/issues/117694
//   - 2015 with Tizen, a UE48J6300: https://github.com/home-assistant/supervisor/issues/4025
//   - 2018, a UE43LS03N: https://github.com/kdschlosser/samsungctl/issues/94. Its player says 2018 and its remote 2017,
//     so that what the remote says of the year doesn't count.
func TestRecognised_ASamsungFromBefore2016(t *testing.T) {
	h := newHome(t)
	set := func(ip, st, name, model, more string, services ...string) contract.Device {
		return upnp(ip, st, page(describe(name, "Samsung Electronics", model, more, services...)), func(d *contract.Device) { d.HTTPPort = 8001 })
	}
	player := func(ip, name, model, more string) contract.Device {
		return set(ip, renderer, name, model, "<modelDescription>Samsung TV DMR</modelDescription>"+more, "AVTransport", "RenderingControl")
	}
	remote := func(ip, name, model, can string) contract.Device {
		return set(ip, samsung, name, model, "<modelDescription>Samsung DTV RCR</modelDescription><sec:ProductCap>"+can+"</sec:ProductCap>", "MultiScreenService")
	}
	paged := func(d contract.Device, platform string) contract.Device { // with what its page says
		d.HTTPPort = 8001
		if d.Pages == nil {
			d.Pages = map[string]contract.Page{}
		}
		d.Pages["/api/v2/"] = page(fmt.Sprintf(`{"device": {"name": "[TV] Its page", "modelName": "Its model", "model": %q}}`, platform))
		return d
	}
	both := player("192.0.2.11", "[TV]Samsung LED55", "UE55H6400", "<serialNumber>20110517DMR</serialNumber><sec:ProductCap>Y2014,WebURIPlayable,SeekTRACK_NR,NavigateInPause</sec:ProductCap>")
	both.SSDP = append(both.SSDP, contract.SSDP{ST: samsung, Location: "/rcr.xml"})
	both.Pages["/rcr.xml"] = remote("", "[TV]Samsung LED55", "UE55H6400", "Resolution:1920X1080,ImageZoom,ImageRotate,Y2014,ENC").Pages["/dd.xml"]
	got, _ := h.discover(
		player("192.0.2.9", "[TV]Samsung LED40", "Samsung DTV DMR", "<serialNumber>20081224DMR</serialNumber>"),
		player("192.0.2.10", "[TV]UE32D6100", "UE32D6100", "<serialNumber>20081224DMR</serialNumber>"),
		both,
		player("192.0.2.12", "[TV] Samsung", "UE32J5200", "<sec:ProductCap>Y2014,WebURIPlayable,SeekTRACK_NR,NavigateInPause</sec:ProductCap>"),
		player("192.0.2.13", "[TV] UE48J6302", "UE48J6300", "<sec:ProductCap>Tizen,Y2015,WebURIPlayable,NavigateInPause</sec:ProductCap>"),
		// Nothing but its port is found, or nothing but its remote
		paged(contract.Device{IP: "192.0.2.14"}, "15_HAWKM_UHD_2D"),
		paged(remote("192.0.2.15", "[TV]Samsung LED55", "UE55H6400", "Resolution:1920X1080,ImageZoom,ImageRotate,Y2014,ENC"), "14_X14_BT"),
		// Newer ones
		player("192.0.2.16", "[TV] Samsung 6 Series (65)", "UA65KU6300", "<serialNumber>20160113DMR</serialNumber><sec:ProductCap>Tizen,Y2016,WebURIPlayable,NavigateInPause</sec:ProductCap>"),
		paged(contract.Device{IP: "192.0.2.17"}, "16_JAZZL_UHD_BASIC"),
		remote("192.0.2.18", "[TV] Samsung Frame Series (43)", "UE43LS03N", "Resolution:1920X1080,Tizen,Y2017"))
	want(t, got, []found{
		dev("192.0.2.16", "samsung", "TV Samsung 6 Series (65)", "Samsung Electronics", "UA65KU6300", control),
		dev("192.0.2.17", "samsung", "[TV] Its page", "Samsung", "Its model", control),
		dev("192.0.2.18", "samsung", "TV Samsung Frame Series (43)", "Samsung Electronics", "UE43LS03N", control),
		dev("192.0.2.9", "dlna", "TV Samsung LED40", "Samsung Electronics", "Samsung DTV DMR"),
		dev("192.0.2.10", "dlna", "TV UE32D6100", "Samsung Electronics", "UE32D6100"),
		dev("192.0.2.11", "dlna", "TV Samsung LED55", "Samsung Electronics", "UE55H6400"),
		dev("192.0.2.12", "dlna", "TV Samsung", "Samsung Electronics", "UE32J5200"),
		dev("192.0.2.13", "dlna", "TV UE48J6302", "Samsung Electronics", "UE48J6300"),
		dev("192.0.2.14", "dlna", "[TV] Its page", "Samsung", "Its model"),
		dev("192.0.2.15", "dlna", "TV Samsung LED55", "Samsung Electronics", "UE55H6400"),
	})
}
