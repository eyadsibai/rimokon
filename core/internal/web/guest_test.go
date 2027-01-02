package web

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/androidtv"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/cec"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/chromecast"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/dlnatv"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/firetv"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/lg"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/samsung"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/cast"
	"github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// guestServer is a server whose settings have the TV living.
func guestServer(t *testing.T, tv string) *Server {
	t.Helper()
	_, rimokon := newFake(t)
	for _, kind := range device.Kinds() {
		if v := config.AddressVariable(kind); v != "" {
			t.Setenv(v, "")
		}
	}
	must(t, os.MkdirAll(config.KeysDir(), 0o700))
	must(t, config.WritePrivate(config.ConfigFile(), []byte("[tv.living]\n"+tv)))
	s := &Server{Rimokon: rimokon, keyNow: func() string { return "the owner's key" }}
	t.Cleanup(s.guests.close)
	return s
}

// pass is a new link's key.
func pass(t *testing.T, s *Server, lasts time.Duration, most int) (*guestPass, string) {
	t.Helper()
	target, err := targetOf("living")
	must(t, err)
	p := &guestPass{tv: "living", most: most, target: target}
	key, err := s.guests.add(p, lasts, s.ownerKey(), s.ownerKey)
	must(t, err)
	return p, key
}

func pressed(s *Server, key, action, body string) (code int, a struct {
	OK    bool
	Error string
	Data  map[string]any
}) {
	r := httptest.NewRequest(http.MethodPost, "/guest/api/"+action, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: guestCookie, Value: key})
	w := httptest.NewRecorder()
	s.handle(w, r)
	json.Unmarshal(w.Body.Bytes(), &a)
	return w.Code, a
}

func TestAGuestOnAnAndroidTV(t *testing.T) {
	s := guestServer(t, "kind = 'dlna'\nhost = '127.0.0.1'\n")
	cert, key := config.SecretFile("androidtv-cert.pem"), config.SecretFile("androidtv-key.pem")
	_, err := remotev2.EnsureIdentity(cert, key, "Beam", config.WritePrivate)
	must(t, err)
	text, err := os.ReadFile(cert)
	must(t, err)
	block, _ := pem.Decode(text)
	mine, err := x509.ParseCertificate(block.Bytes)
	must(t, err)
	sim, err := atvremote.Start(atvremote.Options{Paired: []*x509.Certificate{mine}})
	must(t, err)
	t.Cleanup(func() { sim.Close() })
	set := func(name, value string) {
		t.Helper()
		must(t, sim.Set(map[string]json.RawMessage{name: json.RawMessage(value)}))
	}
	conf := func(mac string) {
		must(t, config.WritePrivate(config.ConfigFile(), []byte(fmt.Sprintf("[tv.living]\nkind = 'androidtv'\nhost = '%s'\nmac = '%s'\napi_port = %d\npair_port = %d\n",
			sim.Host(), mac, sim.APIPort(), sim.PairPort()))))
	}
	conf(sim.MAC())
	_, guest := pass(t, s, time.Hour, 40)
	set("volume", "20")
	if _, a := pressed(s, guest, "key", `{"key":"up"}`); !a.OK {
		t.Errorf("a key: %s", a.Error)
	}
	if _, a := pressed(s, guest, "volume", `{"step":"up"}`); !a.OK || *sim.State().Volume != 21 || a.Data["volume"] != 21.0 {
		t.Errorf("a step up: %+v, at %d", a, *sim.State().Volume)
	}
	set("volume_step", "8") // nobody can say how far a volume key goes
	set("volume", "33")
	if _, a := pressed(s, guest, "volume", `{"step":"up"}`); a.OK || *sim.State().Volume != 33 {
		t.Errorf("a step that might pass the limit: %+v, at %d", a, *sim.State().Volume)
	}
	set("volume", "60")
	set("muted", "true")
	if _, a := pressed(s, guest, "volume", `{"mute":false}`); a.OK || !sim.State().Muted {
		t.Errorf("unmuted above the limit: %+v", a)
	}
	conf("02:00:00:00:00:99")
	_, guest = pass(t, s, time.Hour, 40)
	keys := len(sim.State().Keys)
	if code, a := pressed(s, guest, "key", `{"key":"up"}`); code != 200 || a.OK || len(sim.State().Keys) != keys {
		t.Errorf("another TV at the address: %d, %+v", code, a)
	}
}

// One that only takes levels, and is known by its MAC address alone.
func TestAGuestOnTVsWithoutAPairing(t *testing.T) {
	was := neighbour
	t.Cleanup(func() { neighbour = was })
	const mac = "02:00:00:00:00:42"
	d, err := dlna.Start(dlna.Options{})
	must(t, err)
	t.Cleanup(func() { d.Close() })
	var c *cast.Sim
	must(t, simkit.OwnHost(func(host string) (err error) { c, err = cast.Start(cast.Options{Host: host}); return err }))
	t.Cleanup(func() { c.Close() })
	for kind, tv := range map[string]struct {
		host   string
		volume func() int
	}{
		"dlna": {d.Host(), func() int { return d.State().Volume }},
		"chromecast": {c.Host(), func() int {
			n, err := strconv.Atoi(fmt.Sprint(c.State().Get("volume")))
			must(t, err)
			return n
		}},
	} {
		t.Run(kind, func(t *testing.T) {
			neighbour = func(string) string { return mac }
			s := guestServer(t, "kind = '"+kind+"'\nhost = '"+tv.host+"'\nmac = '"+mac+"'\n")
			owner := func(to int) {
				t.Helper()
				drv, err := device.Open(device.Config{Kind: kind, Host: tv.host})
				must(t, err)
				session, err := drv.Connect(t.Context(), device.PairNever)
				must(t, err)
				defer session.Close()
				must(t, session.SetVolume(t.Context(), device.VolumeChange{To: to}))
			}
			_, guest := pass(t, s, time.Hour, 40)
			owner(35)
			if _, a := pressed(s, guest, "volume", `{"step":"up"}`); !a.OK || tv.volume() <= 35 || tv.volume() > 40 {
				t.Errorf("a step up: %+v, at %d", a, tv.volume())
			}
			owner(40)
			if _, a := pressed(s, guest, "volume", `{"step":"up"}`); a.OK || tv.volume() != 40 {
				t.Errorf("a step at the limit: %+v, at %d", a, tv.volume())
			}
			owner(60)
			if _, a := pressed(s, guest, "volume", `{"step":"up"}`); a.OK || tv.volume() != 60 {
				t.Errorf("a step above the limit: %+v, at %d", a, tv.volume())
			}
			if _, a := pressed(s, guest, "volume", `{"mute":false}`); a.OK {
				t.Errorf("unmuted above the limit: %+v", a)
			}
			if _, a := pressed(s, guest, "volume", `{"step":"down"}`); !a.OK || tv.volume() >= 60 {
				t.Errorf("a step down: %+v, at %d", a, tv.volume())
			}
			if _, a := pressed(s, guest, "key", `{"key":"up"}`); a.OK || a.Error != guestCant {
				t.Errorf("a key: %+v", a)
			}
			for what, at := range map[string]string{"another device": "02:00:00:00:00:43", "nobody knows": ""} {
				neighbour = func(string) string { return at }
				before := tv.volume()
				if _, a := pressed(s, guest, "volume", `{"step":"down"}`); a.OK || tv.volume() != before {
					t.Errorf("%s: %+v, at %d", what, a, tv.volume())
				}
			}
		})
	}
}

// A pass is only for a TV that Rimokon can hold on to.
func TestTVsWithoutGuests(t *testing.T) {
	for what, tv := range map[string]string{
		"not on the network":     "kind = 'cec'\nhost = 'auto'\n",
		"no address":             "kind = 'lg'\n",
		"a name for an address":  "kind = 'lg'\nhost = 'tv.example.com'\n",
		"everybody's address":    "kind = 'lg'\nhost = '0.0.0.0'\n",
		"not paired":             "kind = 'lg'\nhost = '127.0.0.2'\n",
		"not paired, Android TV": "kind = 'androidtv'\nhost = '127.0.0.2'\nmac = '02:00:00:00:00:42'\n",
		"no MAC address":         "kind = 'chromecast'\nhost = '127.0.0.2'\n",
	} {
		guestServer(t, tv)
		if _, err := targetOf("living"); err == nil || err == errUnreadable {
			t.Errorf("%s: %v", what, err)
		}
	}
	guestServer(t, "kind = 'lg'\nhost = '127.0.0.2'\n")
	must(t, pair.Save(pair.Path("lg", "living", "client-key"), "key"))
	target, err := targetOf("living")
	if err != nil || !target.Pinned {
		t.Fatalf("%+v, %v", target, err)
	}
	t.Setenv("RIMOKON_LG_HOST", "127.0.0.3")
	if _, err := targetOf("living"); err == nil {
		t.Error("RIMOKON_LG_HOST is another TV's")
	}
	t.Setenv("RIMOKON_LG_HOST", "")
	// A MAC address learned since is no change; another one is
	must(t, config.WritePrivate(config.ConfigFile(), []byte("[tv.living]\nkind = 'lg'\nhost = '127.0.0.2'\nmac = '02:00:00:00:00:42'\n")))
	learned, err := targetOf("living")
	if err != nil || !target.still(learned) || learned.still(target) {
		t.Errorf("a learned MAC address: %v", err)
	}
}

// slowTV is one that a test holds up.
type slowTV struct {
	device.Session
	volume func(context.Context) (device.Volume, error)
	keys   atomic.Int32
}

func (f *slowTV) Close() error                                      { return nil }
func (f *slowTV) Volume(ctx context.Context) (device.Volume, error) { return f.volume(ctx) }
func (f *slowTV) Key(context.Context, device.Key) error             { f.keys.Add(1); return nil }

func fixedServer(t *testing.T) *Server {
	t.Helper()
	s := guestServer(t, "kind = 'lg'\nhost = '127.0.0.2'\n")
	must(t, pair.Save(pair.Path("lg", "living", "client-key"), "key"))
	return s
}

// A press that waits for the connection isn't sent once its link has ended, however it ended.
func TestAWaitingPressEndsWithItsPass(t *testing.T) {
	for how, end := range map[string]func(*Server, *guestPass){
		"revoked": func(s *Server, p *guestPass) { s.guests.revoke(p.id) },
		"expired": func(*Server, *guestPass) {},
		"another TV": func(*Server, *guestPass) {
			config.WritePrivate(config.ConfigFile(), []byte("[tv.living]\nkind = 'lg'\nhost = '127.0.0.3'\n"))
		},
		"stopped": func(s *Server, _ *guestPass) { s.guests.close() },
	} {
		t.Run(how, func(t *testing.T) {
			s := fixedServer(t)
			lasts := time.Hour
			if how == "expired" {
				lasts = 300 * time.Millisecond
			}
			p, key := pass(t, s, lasts, 40)
			tv, waiting := &slowTV{}, make(chan struct{})
			s.connect = func(ctx context.Context, _ device.Config) (device.Session, error) {
				close(waiting)
				<-ctx.Done()
				return tv, nil // a driver that opened it all the same
			}
			done := make(chan int, 1)
			go func() { code, _ := pressed(s, key, "key", `{"key":"up"}`); done <- code }()
			<-waiting
			end(s, p)
			select {
			case code := <-done:
				if code != 403 || tv.keys.Load() != 0 {
					t.Errorf("it answers %d, after %d keys", code, tv.keys.Load())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("it goes on")
			}
		})
	}
}

// A computer that slept: the link's time is over by the clock, which its timer doesn't know, as that
// stands still in a sleep.
func TestAGuestLinkEndsWhileTheComputerSleeps(t *testing.T) {
	slept := func(p *guestPass) { p.expires = time.Now().Round(0).Add(-time.Minute) }
	s := fixedServer(t)
	tv := &slowTV{}
	s.connect = func(context.Context, device.Config) (device.Session, error) { return tv, nil }
	p, key := pass(t, s, time.Hour, 40)
	slept(p)
	if code, _ := pressed(s, key, "key", `{"key":"up"}`); code != 403 || tv.keys.Load() != 0 {
		t.Errorf("a press answers %d, after %d keys", code, tv.keys.Load())
	}
	if left := s.guests.list(s.ownerKey); len(left) != 0 {
		t.Errorf("the owner still has %d links", len(left))
	}

	// and a press that was waiting for the TV as it went to sleep
	p, key = pass(t, s, time.Hour, 40)
	waiting := make(chan struct{})
	s.connect = func(ctx context.Context, _ device.Config) (device.Session, error) {
		close(waiting)
		<-ctx.Done()
		return tv, nil
	}
	done := make(chan int, 1)
	go func() { code, _ := pressed(s, key, "key", `{"key":"up"}`); done <- code }()
	<-waiting
	s.guests.mu.Lock()
	slept(p)
	s.guests.mu.Unlock()
	if code := <-done; code != 403 || tv.keys.Load() != 0 {
		t.Errorf("the waiting press answers %d, after %d keys", code, tv.keys.Load())
	}
}

// Presses go one at a time, and one that has waited too long isn't sent: the pass goes on.
func TestAGuestsLatePress(t *testing.T) {
	s := fixedServer(t)
	p, key := pass(t, s, time.Hour, 40)
	tv := &slowTV{}
	s.connect = func(context.Context, device.Config) (device.Session, error) { return tv, nil }
	p.turn <- struct{}{} // another press has the TV
	code, a := pressed(s, key, "key", `{"key":"up"}`)
	if code != 200 || a.OK || a.Error != guestLate || tv.keys.Load() != 0 {
		t.Errorf("%d, %+v, %d keys", code, a, tv.keys.Load())
	}
	<-p.turn
	if _, a = pressed(s, key, "key", `{"key":"up"}`); !a.OK || tv.keys.Load() != 1 {
		t.Errorf("%+v, %d keys", a, tv.keys.Load())
	}
}

// A TV that doesn't open a connection in time doesn't get the press either, and the guest isn't left waiting: any
// driver stops with its context.
func TestAGuestsPressWhileTheTVDoesntConnect(t *testing.T) {
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "1")
	s := fixedServer(t)
	_, key := pass(t, s, time.Hour, 40)
	for _, why := range []error{keypress.ErrLate, context.Canceled} {
		s.connect = func(ctx context.Context, _ device.Config) (device.Session, error) { <-ctx.Done(); return nil, why }
		began := time.Now()
		if _, a := pressed(s, key, "key", `{"key":"up"}`); a.OK || a.Error != guestNoTV {
			t.Errorf("%v: %+v", why, a)
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%v: it took %v", why, took)
		}
	}
}

// A driver stops waiting for the TV once the press is too late, and ends with its context. The guest is told that it
// took too long, and not that the TV refused.
func TestAGuestsPressThatTheTVKeepsWaiting(t *testing.T) {
	t.Setenv("RIMOKON_TEST_KEY_WAIT", "1")
	s := fixedServer(t)
	_, key := pass(t, s, time.Hour, 40)
	tv := &slowTV{volume: func(ctx context.Context) (device.Volume, error) { <-ctx.Done(); return device.Volume{}, ctx.Err() }}
	s.connect = func(context.Context, device.Config) (device.Session, error) { return asksFirst{tv}, nil }
	if _, a := pressed(s, key, "volume", `{"step":"up"}`); a.OK || a.Error != guestLate {
		t.Errorf("%+v", a)
	}
}

// asksFirst is a TV that's asked how loud it is before it's turned up.
type asksFirst struct{ *slowTV }

func (f asksFirst) SetVolume(ctx context.Context, _ device.VolumeChange) error {
	_, err := f.Volume(ctx)
	return err
}

// A page left open doesn't connect to the TV each time it asks, and is never told the driver's words.
func TestWhatAGuestSeesOfTheTV(t *testing.T) {
	s := fixedServer(t)
	_, key := pass(t, s, time.Hour, 40)
	tv, connected := &slowTV{volume: func(context.Context) (device.Volume, error) { return device.Volume{Level: 12, Known: true}, nil }}, 0
	s.connect = func(context.Context, device.Config) (device.Session, error) { connected++; return tv, nil }
	for range 5 {
		if _, a := pressed(s, key, "status", `{}`); a.Data["volume"] != 12.0 || a.Data["answers"] != true {
			t.Fatalf("%+v", a)
		}
	}
	if connected != 1 {
		t.Errorf("%d connections", connected)
	}
	s.connect = func(context.Context, device.Config) (device.Session, error) {
		return nil, device.Wrap(device.ErrUnreachable, "TV at 127.0.0.2 not reachable", errors.New("no route"))
	}
	if _, a := pressed(s, key, "key", `{"key":"up"}`); a.Error != guestNoTV {
		t.Errorf("%+v", a)
	}
	_, key = pass(t, s, time.Hour, 40)
	if code, a := pressed(s, key, "status", `{}`); code != 200 || a.Data["answers"] != false || a.Data["volume"] != nil {
		t.Errorf("%d, %+v", code, a)
	}
}

// ---------- the page ----------

func TestTheGuestPageHasWhatAGuestMayDo(t *testing.T) {
	page := string(guestPage)
	for action, attribute := range map[string]string{"key": "key", "media": "cmd", "volume": "step"} {
		var there []any
		for _, m := range regexp.MustCompile(`data-`+attribute+`="([^"]+)"`).FindAllStringSubmatch(page, -1) {
			there = append(there, m[1])
		}
		for _, one := range guestCan[action][attribute] {
			if !slices.Contains(there, one) {
				t.Errorf("no button for %s %v", action, one)
			}
		}
		if len(there) != len(guestCan[action][attribute]) {
			t.Errorf("%s: the buttons are %v", action, there)
		}
	}
	for _, m := range regexp.MustCompile(`#i-([a-z]+)`).FindAllStringSubmatch(page, -1) {
		if !strings.Contains(page, `<symbol id="i-`+m[1]+`"`) {
			t.Errorf("no icon is drawn for %q", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`(?s)<button([^>]*)>(.*?)</button>`).FindAllStringSubmatch(page, -1) {
		if strings.TrimSpace(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(m[2], "")) == "" && !strings.Contains(m[1], "aria-label=") {
			t.Errorf("a button has no name: %s", m[0])
		}
	}
	if m := regexp.MustCompile(`(?:src|href|url)[=(]["']?https?:`).FindString(page); m != "" {
		t.Errorf("the page asks another server: %s", m)
	}
}

// Its simple layout (#759) has the same keys, each with its word, and none of those that only the owner has.
func TestTheGuestPagesSimpleLayoutHasWhatAGuestMayDo(t *testing.T) {
	page := string(forGuests(guestPage))
	if strings.Contains(page, string(simpleHere)) || strings.Contains(page, "data-owner") || strings.Contains(page, `id="s-power"`) || strings.Contains(page, `id="s-apps"`) {
		t.Fatal("a guest's page has the owner's keys, or no simple layout")
	}
	layout := pageSection(t, page, `<main id="simple"`, "</main>")
	for action, c := range map[string]struct {
		attribute, name string
		want            []string // the guest's playback has no Stop and no winding here, as the owner's has none
	}{
		"key": {"key", "key", []string{"back", "up", "left", "ok", "right", "down"}}, "media": {"cmd", "media", []string{"play", "pause"}},
		"volume": {"step", "vol", []string{"down", "up"}},
	} {
		var there []string
		for _, m := range regexp.MustCompile(`data-`+c.name+`="([^"]+)"`).FindAllStringSubmatch(layout, -1) {
			there = append(there, m[1])
			if !slices.Contains(guestCan[action][c.attribute], any(m[1])) {
				t.Errorf("a guest may not do %s %s", action, m[1])
			}
		}
		if !slices.Equal(there, c.want) {
			t.Errorf("%s: the keys are %q, want %q", action, there, c.want)
		}
	}
	for _, m := range regexp.MustCompile(`#i-([a-z]+)`).FindAllStringSubmatch(page, -1) {
		if !strings.Contains(page, `<symbol id="i-`+m[1]+`"`) {
			t.Errorf("no icon is drawn for %q", m[1])
		}
	}
}

// guestPhone is as much of a browser as the guests' page needs in node: what it showed is in made. Only what's in the page is
// found there, so what only the owner has is null.
var guestPhone = `
const ids = [` + strings.ReplaceAll(strings.Join(regexp.MustCompile(`\bid="[^"]+"`).FindAllString(string(forGuests(guestPage)), -1), ","), "id=", "") + `];
const made = {}, listeners = {}, store = {};
const thing = () => ({ hidden: true, textContent: "", dataset: {}, on: {}, children: [], classList: { toggle() {} }, lastElementChild: { textContent: "" },
  addEventListener(what, f) { this.on[what] = f; }, querySelectorAll: () => [], replaceChildren(...all) { this.children = all; } });
const document = { hidden: false, documentElement: {}, getElementById: (id) => made[id] ||= ids.includes(id) ? thing() : null, createElement: thing, querySelector: () => null,
  addEventListener: (what, f) => listeners[what] = f };
const location = { pathname: "/guest" }, history = { replaceState: (a, b, to) => { location.pathname = to; } };
const localStorage = { getItem: (k) => store[k] ?? null, setItem: (k, v) => { store[k] = v; } };
const navigator = { language: "en" }, scrollTo = () => {};
`

// guestScript is the JavaScript of the guests' page: that of its simple layout comes first, as in a browser.
func guestScript() string { return script(forGuests(guestPage)) }

func TestTheGuestPageRuns(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	before := guestPhone + `
const asked = [], setInterval = () => {};
let clock = 1e12;
Date.now = () => clock;
let reply = { status: 200, json: async () => ({ ok: true, data: { tv: "living_room", expires: "2027-01-01T20:00:00Z", max_volume: 40, volume: 12, muted: false, answers: true, can_keys: true, can_media: false, can_level: true } }) };
const fetch = async (path, o) => { asked.push([path, o.body]); if (reply.hold) await reply.hold; return reply; };
`
	const after = `
;(async () => {
  const settle = async () => { for (let i = 0; i < 40; i++) await null; };
  const click = (dataset) => listeners.click({ target: { closest: () => ({ dataset }) } });
  await settle();
  const out = { up: made.up.hidden, mutes: made.mutes.hidden, tv: made.tv.textContent, most: made.most.textContent, vol: made.vol.textContent, keys: made.keys.hidden, media: made.media.hidden };
  asked.length = 0;
  let go;
  reply = { status: 200, json: async () => ({ ok: true, data: { volume: 13 } }), hold: new Promise((r) => go = r) };
  click({ step: "up" });
  click({ key: "ok" });
  await settle();
  out.first = asked.length;
  clock += 1500;                       // the TV is slow
  go(); await settle();
  out.asked = asked.slice();
  out.after = made.vol.textContent;
  out.late = made.says.textContent;
  const poll = async (r) => { reply = r; await listeners.visibilitychange(); await settle(); return made.says.textContent; };
  const data = { tv: "living_room", expires: "2027-01-01T20:00:00Z", max_volume: 40, can_level: true, volume: 13, muted: true, answers: true };
  const fine = (d) => ({ status: 200, json: async () => ({ ok: true, data: { ...data, ...d } }) });
  out.kept = await poll(fine({}));
  out.muted = made.most.textContent;
  out.away = [await poll({ status: 200, json: async () => { throw Error(); } }), await poll(fine({})), await poll(fine({ answers: false })), await poll(fine({}))];
  await poll(fine({ volume: null, muted: false }));
  out.unsaid = [made.vol.textContent, made.most.textContent];
  await poll(fine({ can_level: false, volume: null, muted: false }));
  out.steps = [made.up.hidden, made.mutes.hidden, made.vol.textContent, made.most.textContent];
  reply = { status: 403 };
  click({ mute: "false" }); await settle();
  out.ended = [made.controls.hidden, made.says.textContent];
  asked.length = 0;
  click({ key: "up" }); await settle();
  out.then = asked.length;
  console.log(JSON.stringify(out));
})();`
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "-e", before+guestScript()+after)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin", "TZ=UTC"}
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			t.Fatalf("%v: %s", err, exit.Stderr)
		}
		t.Fatal(err)
	}
	const want = `{"up":false,"mutes":false,"tv":"living room","most":"up to 40","vol":12,"keys":false,"media":true,"first":1,` +
		`"asked":[["/guest/api/volume","{\"step\":\"up\"}"]],"after":13,"late":"Not sent: the TV is taking too long.",` +
		`"kept":"Not sent: the TV is taking too long.","muted":"muted",` +
		`"away":["Can't reach Rimokon. Is this phone on the Wi-Fi?","","The TV doesn't answer. It may be off.",""],` +
		`"unsaid":["Volume","up to 40"],` +
		`"steps":[true,true,"Volume","down only"],` +
		`"ended":[true,"This guest link has ended. Ask for a new one."],"then":0}`
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// The link of rimokon web --guest … --simple opens the large keys (#759): those that this TV has, in the
// phone's language. What the page says to a guest is there in Arabic too.
func TestTheGuestPagesSimpleLayout(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	before := `
const assert = require("assert").strict;
const settle = async () => { for (let i = 0; i < 40; i++) await null; };
const lg = { tv: "living_room", expires: "2027-01-01T20:00:00Z", max_volume: 40, volume: 12, muted: false, answers: true, can_keys: true, can_media: true, can_level: true };
const open = (path, phone, had = {}) => {` + guestPhone + `
  location.pathname = path; navigator.language = phone; Object.assign(store, had);
  document.getElementById("says").dataset.says = "Connecting…";  // as the page has it
  const asked = [], setInterval = () => {};
  let reply = { status: 200, json: async () => ({ ok: true, data: lg }) };
  const fetch = async (path, o) => { asked.push(path.replace("/guest/api/", "") + " " + o.body); return reply; };
`
	const after = `
  return { made, store, asked, location, document, say,
    press: async (dataset) => { listeners.click({ target: { closest: () => ({ dataset }) } }); await settle(); },
    poll: async (r) => { reply = r.status ? r : { status: 200, json: async () => ({ ok: true, data: { ...lg, ...r } }) }; await listeners.visibilitychange(); await settle(); } };
};
(async () => {
  const p = open("/guest/simple", "ar-SA"), { made } = p;
  const keys = () => ["s-keys", "s-plays", "s-volume", "s-mute", "s-louder"].filter((id) => !made[id].hidden).join(" ");
  assert(!made.simple.hidden && made.full.hidden, "the link doesn't open the large keys");
  assert.equal(p.document.documentElement.dir, "rtl");
  assert.equal(keys(), "s-mute s-louder", "keys before the TV is known, outside what's hidden");
  assert.equal(made.says.textContent, "جارٍ الاتصال…");
  await settle();
  assert.equal(keys(), "s-keys s-volume s-mute s-louder");
  assert.deepEqual([made["s-name"].textContent, made["s-state"].textContent.slice(0, 4), made["s-level"].textContent, made.says.textContent], ["living room", "حتى ", "الصوت 12", ""]);

  p.asked.length = 0;
  for (const key of [{ key: "ok" }, { media: "play" }, { vol: "down" }]) await p.press(key);
  made["s-mute"].on.click(); await settle();
  await p.poll({ muted: true });
  assert.equal(made["s-mute"].lastElementChild.textContent, "إلغاء الكتم");
  made["s-mute"].on.click(); await settle();
  assert.deepEqual(p.asked, ['key {"key":"ok"}', 'media {"cmd":"play"}', 'volume {"step":"down"}', 'volume {"mute":true}', "status {}", 'volume {"mute":false}']);

  await p.poll({ answers: false, volume: null });
  assert.deepEqual([made.says.textContent, keys()], ["التلفاز لا يجيب. قد يكون مطفأً.", "s-keys s-volume s-mute s-louder"]);
  assert(!made["s-level"].hidden, "the level's place goes with it");
  await p.poll({ status: 200, json: async () => { throw Error(); } });
  assert.match(made.says.textContent, /^تعذّر الوصول إلى ريموكون/);
  await p.poll({});
  assert.equal(made.says.textContent, "");

  // What each kind of TV can do: one for casting only, and one that never says how loud it is
  await p.poll({ can_keys: false });
  assert.equal(keys(), "s-plays s-volume s-mute s-louder");
  assert.deepEqual(made["s-plays"].children.map((b) => [b.textContent, b.dataset.media]), [["تشغيل", "play"], ["إيقاف مؤقت", "pause"]]);
  await p.poll({ can_keys: false, can_media: false });
  assert.equal(keys(), "s-volume s-mute s-louder");
  await p.poll({ can_level: false, volume: null });
  assert.equal(keys(), "s-keys s-volume");
  assert(made["s-level"].hidden, "an empty line for a level that's never said");

  // The link is over: nothing is left to press, and it's said in the language that's chosen
  await p.poll({ status: 403 });
  assert(made["s-keys"].hidden && made["s-plays"].hidden && made["s-volume"].hidden, "keys of a link that's over");
  assert.match(made.says.textContent, /^انتهى رابط الضيف هذا/);
  made["s-language"].on.click();
  assert.equal(made.says.textContent, "This guest link has ended. Ask for a new one.");
  assert.equal(p.document.documentElement.dir, "ltr");

  // Chosen on the page, it's kept on the phone, and so is the way back
  let q = open("/guest", "en-GB");
  assert(q.made.simple.hidden && !q.made.full.hidden, "the usual link opens the large keys");
  q.made["to-simple"].on.click();
  assert.equal(q.location.pathname, "/guest/simple");
  q = open("/guest", "en-GB", q.store);
  assert(!q.made.simple.hidden, "the layout isn't kept");
  q.made["s-full"].on.click();
  assert.equal(q.location.pathname, "/guest");
  assert(open("/guest", "en-GB", q.store).made.simple.hidden, "the way back isn't kept");

  // All that guest.go says to a guest has its Arabic
  const r = open("/guest/simple", "ar");
  for (const text of sentences) { r.say(text, true); assert.notEqual(r.made.says.textContent, text, "no Arabic for " + text); }
})().catch((e) => { console.error(e); process.exitCode = 1; });`
	if !strings.Contains(string(guestPage), `data-says="Connecting…">Connecting…</p>`) {
		t.Error("the page doesn't say at first that it's connecting")
	}
	sentences, err := json.Marshal([]string{guestNoTV, guestTooLoud, guestLate, guestNoLevel, guestCant, guestFailed, errUnreadable.Error()})
	must(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "-e", "const sentences = "+string(sentences)+";"+before+guestScript()+after)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir, "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin", "TZ=UTC"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
}

// steps is a TV that only takes steps, whose mute key turns the sound on and off (a Roku).
type steps struct {
	slowTV
	did []string
}

func (f *steps) SetVolume(_ context.Context, c device.VolumeChange) error {
	f.did = append(f.did, fmt.Sprint("volume ", c.Step, c.To))
	return nil
}
func (f *steps) Mute(_ context.Context, on bool) error {
	f.did = append(f.did, fmt.Sprint("mute ", on))
	return nil
}

func init() { // once, however often the test runs
	device.Register("steps", device.Kind{Name: "Steps", Remote: true, MediaKeys: true, NoLevel: true,
		New: func(device.Config) device.Driver { return nil }})
}

// Without a level nobody knows how loud another step or an unmute would be, and a mute may be one.
func TestAGuestOnATVWithoutALevel(t *testing.T) {
	s := guestServer(t, "kind = 'steps'\nhost = '127.0.0.2'\nmac = '02:00:00:00:00:42'\n")
	tv := &steps{slowTV: slowTV{volume: func(context.Context) (device.Volume, error) { return device.Volume{}, device.ErrCantDo }}}
	s.connect = func(context.Context, device.Config) (device.Session, error) { return tv, nil }
	_, key := pass(t, s, time.Hour, 40)
	for _, body := range []string{`{"step":"up"}`, `{"mute":true}`, `{"mute":false}`} {
		if code, a := pressed(s, key, "volume", body); code != 200 || a.OK || a.Error != guestNoLevel {
			t.Errorf("%s: %d, %+v", body, code, a)
		}
	}
	if len(tv.did) != 0 {
		t.Errorf("the TV was sent %q", tv.did)
	}
	if _, a := pressed(s, key, "volume", `{"step":"down"}`); !a.OK || !slices.Equal(tv.did, []string{"volume -1 0"}) {
		t.Errorf("a step down: %+v, sent %q", a, tv.did)
	}
	if _, a := pressed(s, key, "status", `{}`); a.Data["can_level"] != false || a.Data["volume"] != nil || a.Data["answers"] != true {
		t.Errorf("%+v", a)
	}
}

// A press that never gets an answer (the phone slept meanwhile, or the computer went away) is given up:
// the presses after it go one at a time, and waited for it for ever.
func TestTheGuestPageGivesUpAPressWithNoAnswer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node to run the page")
	}
	before := guestPhone + `
document.hidden = true;
const asked = [], timers = [];
const setInterval = () => {}, setTimeout = (f, ms) => timers.push({ f, ms }), clearTimeout = () => {};
const fetch = (path, { signal, body }) => asked.push(body) > 1 ? Promise.resolve({ status: 200, json: async () => ({ ok: true }) })
  : new Promise((_, no) => signal?.addEventListener("abort", () => no(new Error("aborted"))));
`
	const after = `
;(async () => {
  const settle = async () => { for (let i = 0; i < 40; i++) await null; };
  const press = (key) => listeners.click({ target: { closest: () => ({ dataset: { key } }) } });
  press("up"); await settle();
  if (timers.length !== 1 || timers[0].ms < 15000) throw Error("it's given " + JSON.stringify(timers));
  timers[0].f(); await settle();
  press("ok"); await settle();
  console.log(asked.join());
})();`
	cmd := exec.CommandContext(t.Context(), node, "-e", before+guestScript()+after)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + cmd.Dir, "PATH=" + filepath.Dir(node), "TZ=UTC"}
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != `{"key":"up"},{"key":"ok"}`+"\n" {
		t.Errorf("%v: %s", err, out)
	}
}

// The settings are being saved as the guest opens the link, or the page: it opens once they're there. When
// that takes too long it says to try again, and not that the link has ended: nobody tries that one again.
func TestAGuestLinkOpenedWhileTheSettingsAreSaved(t *testing.T) {
	s := fixedServer(t)
	_, key := pass(t, s, time.Hour, 40)
	conf, err := os.ReadFile(config.ConfigFile())
	must(t, err)
	open := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if path == "/guest" {
			r.AddCookie(&http.Cookie{Name: guestCookie, Value: key})
		}
		w := httptest.NewRecorder()
		s.handle(w, r)
		return w
	}
	for path, want := range map[string]int{"/guest?t=" + key: 303, "/guest": 200} {
		must(t, config.WritePrivate(config.ConfigFile(), nil)) // as some editors leave it for a moment
		saved := make(chan error, 1)
		time.AfterFunc(300*time.Millisecond, func() { saved <- config.WritePrivate(config.ConfigFile(), conf) })
		w := open(path)
		must(t, <-saved)
		if w.Code != want {
			t.Errorf("%s answers %d: %s", path[:6], w.Code, w.Body)
		}
		must(t, config.WritePrivate(config.ConfigFile(), nil))
		if w = open(path); w.Code != 503 || strings.Contains(w.Body.String(), "ended") || !strings.Contains(w.Body.String(), "again") {
			t.Errorf("%s answers %d without settings: %s", path[:6], w.Code, w.Body)
		}
		must(t, config.WritePrivate(config.ConfigFile(), conf))
		if w = open(path); w.Code != want {
			t.Errorf("%s answers %d with its settings back: %s", path[:6], w.Code, w.Body)
		}
	}
}

// A link keeps to its TV. What Rimokon learns by itself about that one is no change; what would be
// another TV ends it, also when it's only learned after the link was made.
func TestAGuestLinkKeepsToItsTV(t *testing.T) {
	const mac, another = "02:00:00:00:00:42", "02:00:00:00:00:99"
	conf := func(host, mac, more string) string {
		if mac != "" {
			mac = "mac = '" + mac + "'\n"
		}
		return "kind = 'lg'\nhost = '" + host + "'\n" + mac + more
	}
	const old, moved = "127.0.0.2", "127.0.0.3"
	for name, c := range map[string]struct {
		made string
		then []string
		ends bool // with the last of them
	}{
		"a new address":                     {conf(old, mac, ""), []string{conf(moved, mac, "")}, false},
		"another spelling":                  {conf(old, mac, ""), []string{conf(moved, "02-00-00-00-00-42", "")}, false},
		"a port found again":                {conf(old, mac, ""), []string{conf(old, mac, "adbport = 5556\n")}, false},
		"another TV at the address":         {conf(old, mac, ""), []string{conf(old, another, "")}, true},
		"another TV elsewhere":              {conf(old, mac, ""), []string{conf(moved, another, "")}, true},
		"elsewhere, without a MAC":          {conf(old, mac, ""), []string{conf(moved, "", "")}, true},
		"another setting":                   {conf(old, mac, ""), []string{conf(moved, mac, "speaker = 'sound'\n")}, true},
		"elsewhere, never with a MAC":       {conf(old, "", ""), []string{conf(moved, "", "")}, true},
		"a MAC learned":                     {conf(old, "", ""), []string{conf(old, mac, "")}, false},
		"a MAC learned with a new address":  {conf(old, "", ""), []string{conf(moved, mac, "")}, true},
		"a MAC learned, then a new address": {conf(old, "", ""), []string{conf(old, mac, ""), conf(moved, mac, "")}, true},
		"a MAC learned, then another TV's":  {conf(old, "", ""), []string{conf(old, mac, ""), conf(old, another, "")}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := guestServer(t, c.made)
			must(t, pair.Save(pair.Path("lg", "living", "client-key"), "key"))
			_, key := pass(t, s, time.Hour, 40)
			tv, host := &slowTV{}, ""
			s.connect = func(_ context.Context, c device.Config) (device.Session, error) {
				host = c.Host + " " + c.Field("host")
				return tv, nil
			}
			for i, now := range c.then {
				must(t, config.WritePrivate(config.ConfigFile(), []byte("[tv.living]\n"+now)))
				want := 200
				if c.ends && i == len(c.then)-1 {
					want = 403
				}
				if code, a := pressed(s, key, "key", `{"key":"up"}`); code != want {
					t.Fatalf("after %q it answers %d: %s", now, code, a.Error)
				}
			}
			if at := strings.Contains(c.then[len(c.then)-1], moved); !c.ends && at && host != moved+" "+moved {
				t.Errorf("the press went to %q", host)
			}
			if c.ends {
				must(t, config.WritePrivate(config.ConfigFile(), []byte("[tv.living]\n"+c.made)))
				if code, _ := pressed(s, key, "key", `{"key":"up"}`); code != 403 {
					t.Error("it's back with the first settings")
				}
			}
		})
	}
	t.Run("a new address and another pairing", func(t *testing.T) {
		s := guestServer(t, conf(old, mac, ""))
		must(t, pair.Save(pair.Path("lg", "living", "client-key"), "key"))
		p, _ := pass(t, s, time.Hour, 40)
		must(t, config.WritePrivate(config.ConfigFile(), []byte("[tv.living]\n"+conf(moved, mac, ""))))
		must(t, pair.Save(pair.Path("lg", "living", "client-key"), "another"))
		if s.good(p) != errOver {
			t.Error("it goes on")
		}
	})
}
