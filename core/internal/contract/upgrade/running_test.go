//go:build linux

package upgrade

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
)

// ---------- a cast ----------

func (r *room) startFilm() (link string) {
	r.t.Helper()
	r.t.Cleanup(r.endCast)
	r.ok("cast", "play", r.Path(film), r.Path(second))
	r.playing("the film to play")
	return r.state().DLNA.URI
}

// at is how far the film is, in seconds.
func (r *room) at() float64 {
	r.t.Helper()
	s, _ := r.json("cast", "status", "--json")["position"].(float64)
	return s
}

// serves is whether the TV can still fetch the film.
func serves(t *testing.T, link string) {
	t.Helper()
	req, err := http.NewRequest("GET", link, nil)
	must(t, err)
	req.Header.Set("Range", "bytes=1000-1003")
	host, _, err := net.SplitHostPort(req.URL.Host)
	must(t, err)
	c := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DialContext: (&net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(host)}}).DialContext}}
	res, err := c.Do(req)
	must(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 206 || string(b) != "film" {
		t.Errorf("the film's link: %d %q", res.StatusCode, b)
	}
}

func TestACastGoesOn(t *testing.T) {
	r := living(t, "rimokon")
	link := r.startFilm()
	loads := func() int {
		return len(slices.DeleteFunc(slices.Clone(r.state().DLNA.Actions), func(a string) bool { return a != "SetAVTransportURI" }))
	}
	was := loads()
	r.upgrade()
	pause(3 * time.Second) // the service looks at its install
	if st := r.json("cast", "status", "--json"); st["state"] != "playing" || st["title"] == "" {
		t.Errorf("cast status: %v", st)
	}
	r.ok("cast", "pause")
	r.Until("the pause", func() bool { return r.state().DLNA.State == "PAUSED_PLAYBACK" })
	r.ok("cast", "resume")
	r.playing("it to go on")
	r.ok("cast", "seek", "20:00")
	r.Until("the jump", func() bool { return r.at() >= 1200 })
	if s := r.state().DLNA; s.URI != link || loads() != was {
		t.Errorf("the film was sent again: %d loads, %d before", loads(), was)
	}
	serves(t, link)

	// The next video in the queue, by the old service; then a new one, by the new
	r.ok("cast", "next")
	r.Until("the second", func() bool { d := r.state().DLNA; return d.URI != link && d.State == "PLAYING" })
	r.ok("cast", "quit")
	r.ok("cast", "play", r.Path(film))
	r.playing("the film, again")
	r.Until("the film to go on from where it was", func() bool { return r.at() >= 1195 })
	r.notAskedAgain()
}

// `add` with the old service playing: what's playing goes on in the new one, from where it was.
func TestAddingToACastOfTheOldProgram(t *testing.T) {
	r := living(t, "rimokon")
	r.startFilm()
	r.ok("cast", "seek", "20:00")
	r.Until("the jump", func() bool { return r.at() >= 1200 })
	pause(6 * time.Second) // it saves its place
	r.upgrade()
	r.ok("cast", "add", r.Path(second))
	r.Until("the film to be playing where it was", func() bool {
		d := r.state().DLNA
		return d.State == "PLAYING" && r.at() >= 1195
	})
	st := r.json("cast", "status", "--json")
	if q, _ := st["queue"].([]any); len(q) != 3 {
		t.Errorf("the queue: %v", st)
	}
}

// ---------- the phone ----------

type phone struct {
	r       *room
	address string
	token   string
	server  *contract.Process
}

func (r *room) web() *phone {
	r.t.Helper()
	ph := &phone{r: r}
	p, address := r.WebOnFreePort("127.0.0.1", ph.start)
	ph.address = address
	ph.serves(p)
	return ph
}

// again starts the installed program's server where the phone's link has the one that runs.
func (ph *phone) again() {
	ph.r.t.Helper()
	ph.stop()
	_, port, _ := net.SplitHostPort(ph.address)
	ph.serves(ph.start(port))
}

func (ph *phone) start(port string) *contract.Process {
	ph.r.t.Helper()
	return ph.r.Program("rimokon", "web", "--host", "127.0.0.1", "--port", port)
}

func (ph *phone) serves(p *contract.Process) {
	ph.r.t.Helper()
	ph.server = p
	ph.r.t.Cleanup(ph.stop)
	ph.r.Until("rimokon web to answer", func() bool {
		if p.Ended() {
			ph.r.t.Fatalf("rimokon web ended: %+v", p.Wait())
		}
		c, err := net.Dial("tcp", ph.address)
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	if ph.token == "" {
		ph.token = strings.TrimSpace(ph.r.read(ph.r.in("state", "web-token")))
	}
}

func (ph *phone) stop() {
	if !ph.server.Ended() {
		ph.server.Signal(syscall.SIGTERM)
		ph.r.Until("rimokon web to end", ph.server.Ended)
	}
}

func (ph *phone) ask(method, path, body string, head ...string) (int, string) {
	ph.r.t.Helper()
	req, err := http.NewRequest(method, "http://"+ph.address+path, strings.NewReader(body))
	must(ph.r.t, err)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(head); i += 2 {
		req.Header.Set(head[i], head[i+1])
	}
	c := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	must(ph.r.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// works is that the phone's saved link and its cookie both open the remote, that a button on it
// reaches the TV, and that the key is taken from the extension.
func (ph *phone) works(when string) {
	t := ph.r.t
	t.Helper()
	if code, _ := ph.ask("GET", "/?t="+ph.token, ""); code != 303 {
		t.Errorf("%s: the saved link: %d", when, code)
	}
	cookie := "beam_web=" + ph.token
	if code, body := ph.ask("GET", "/", "", "Cookie", cookie); code != 200 || !strings.Contains(body, "<title>") {
		t.Errorf("%s: the page: %d", when, code)
	}
	code, body := ph.ask("POST", "/api/status", "{}", "Cookie", cookie)
	if code != 200 || !strings.Contains(body, `"living"`) {
		t.Errorf("%s: the page's status: %d %s", when, code, body)
	}
	was := ph.r.state().Volume
	code, body = ph.ask("POST", "/api/volume", `{"step":"up"}`, "Cookie", cookie)
	if got := ph.r.state().Volume; code != 200 || got <= was {
		t.Errorf("%s: volume up (%d %s): %d, was %d", when, code, body, got, was)
	}
	if code, body := ph.ask("GET", "/tvs", "", "X-Rimokon-Token", ph.token, "Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop"); code != 200 {
		t.Errorf("%s: the extension: %d %s", when, code, body)
	}
}

func TestThePhonesLink(t *testing.T) {
	for _, folder := range []string{"rimokon", "beam"} {
		t.Run("in "+folder, func(t *testing.T) {
			r := living(t, folder)
			ph := r.web()
			ph.works("before")
			r.upgrade()
			if folder == "beam" {
				r.move()
			}
			ph.again()
			ph.works("the new server")
			r.goBack()
			ph.again()
			ph.works("the old program, put back")
			r.notAskedAgain()
		})
	}
}

// ---------- the media keys ----------

// The bridge's name on the bus: the old program's, then the new one's. The player has the same one in both.
const (
	oldBridge = "io.github.beamtv.MprisBridge"
	newBridge = "io.github.eyadsibai.rimokon.MprisBridge"
	player    = "org.mpris.MediaPlayer2.rimokon"
)

type keys struct {
	r    *room
	conn *dbus.Conn
}

func (r *room) desk() *keys {
	r.t.Helper()
	contract.Need(r.t, dbustest.Daemon() != "", "no dbus-daemon")
	bus := dbustest.Start(r.t, r.Path("run/bus"), true)
	c, err := dbus.Dial(bus.Address)
	must(r.t, err)
	r.t.Cleanup(func() { c.Close() })
	return &keys{r, c}
}

// until is that these of the names, and no others, are on the bus.
func (k *keys) until(what string, want ...string) {
	k.r.t.Helper()
	k.r.Until(what, func() bool {
		got, err := k.conn.Call(k.r.t.Context(), "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "ListNames", "")
		must(k.r.t, err)
		names, _ := got[0].([]any)
		var there []string
		for _, one := range names {
			if n, _ := one.(string); strings.HasPrefix(n, "org.mpris.") || n == oldBridge || n == newBridge {
				there = append(there, n)
			}
		}
		slices.Sort(there)
		return slices.Equal(there, want)
	})
}

func (k *keys) run() *contract.Process {
	k.r.t.Helper()
	p := k.r.Program("rimokon", "mpris")
	k.r.t.Cleanup(func() { k.end(p) })
	return p
}

func (k *keys) end(p *contract.Process) {
	if !p.Ended() {
		p.Signal(syscall.SIGTERM)
		k.r.Until("mpris to end", p.Ended)
	}
}

func (k *keys) press(key string) {
	k.r.t.Helper()
	_, err := k.conn.Call(k.r.t.Context(), player, "/org/mpris/MediaPlayer2", "org.mpris.MediaPlayer2.Player", key, "")
	if err != nil {
		k.r.t.Errorf("%s of %s: %v", key, player, err)
	}
}

func (k *keys) toggles(when string) {
	k.r.t.Helper()
	k.r.Until("the player to be of the film, "+when, func() bool {
		got, err := k.conn.Call(k.r.t.Context(), player, "/org/mpris/MediaPlayer2", "org.freedesktop.DBus.Properties", "Get", "ss",
			"org.mpris.MediaPlayer2.Player", "Metadata")
		return err == nil && (strings.Contains(fmt.Sprint(got), "film") || strings.Contains(fmt.Sprint(got), "second"))
	})
	k.press("Pause")
	k.r.Until("the pause, "+when, func() bool { return k.r.state().DLNA.State == "PAUSED_PLAYBACK" })
	k.press("Play")
	k.r.playing("it to go on, " + when)
}

func TestTheMediaKeys(t *testing.T) {
	r := living(t, "rimokon")
	k := r.desk()
	r.startFilm()
	old := k.run()
	k.until("the old bridge", oldBridge, player)
	k.toggles("before")
	r.upgrade()
	k.end(old) // (it can't pause a cast any more, as it did that by the program called cast)
	p := k.run()
	k.until("the new bridge", newBridge, player)
	k.toggles("by the new bridge")

	// Another one leaves them to the one there is
	q := k.run()
	r.Within(20*time.Second, "it to end", q.Ended)
	q.Wait().Want(0, "", "")
	k.toggles("still")
	k.end(p)
}

// ---------- the sleep timer ----------

func (r *room) awake() {
	r.t.Helper()
	r.tv.Set(object{"power": "on"})
	if off(r.state()) {
		r.t.Fatal("the TV isn't on")
	}
}

// once is that the TV goes off by itself, and then stays on when it's turned on again. It gives when
// the TV was first seen off.
func (r *room) once(within time.Duration) (went time.Time) {
	r.t.Helper()
	r.Within(within, "the timer to turn the TV off", func() bool { return off(r.state()) })
	went = time.Now()
	r.awake()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); pause(100 * time.Millisecond) {
		if off(r.state()) {
			r.t.Fatal("the TV was turned off a second time")
		}
	}
	return went
}

// stays is that a timer that has come to its end turned nothing off.
func (r *room) stays(what string) {
	r.t.Helper()
	pause(8 * time.Second)
	if off(r.state()) {
		r.t.Errorf("%s turned the TV off", what)
	}
}

// One that was set before the upgrade turns nothing off, as the notes say, and isn't shown as if it did. Set again, it does, once.
func TestASleepTimer(t *testing.T) {
	r := living(t, "rimokon")
	r.ok("tv", "off", "--in", "4s")
	contains(t, r.ok("status"), "sleep:")
	r.upgrade()
	if out := r.ok("status"); strings.Contains(out, "sleep:") {
		t.Errorf("status shows the old one's timer: %s", out)
	}
	r.stays("the old one's timer")
	r.ok("tv", "off", "--in", "4s")
	contains(t, r.ok("status"), "sleep:")
	r.once(30 * time.Second)
	r.ok("tv", "off", "--in", "4s")
	r.goBack()
	r.stays("the new one's timer, gone back")
}

// By systemd: what it was told to run when the timer was set. (systemd-run is a stand-in that writes that down.)
func TestASleepTimerOfSystemd(t *testing.T) {
	r := living(t, "rimokon")
	r.Stub("systemd-run", `for a; do printf '%s\n' "$a"; done > "$HOME/unit"`)
	r.Stub("systemctl", "exit 0")
	unit := func() *contract.Result {
		lines := strings.Split(strings.TrimSpace(r.read("unit")), "\n")
		at := slices.Index(lines, "--")
		env := []string{}
		for _, l := range lines[:at] {
			if kv, ok := strings.CutPrefix(l, "--setenv="); ok {
				env = append(env, kv)
			}
		}
		script := "exec"
		for _, a := range lines[at+1:] {
			script += " '" + a + "'"
		}
		return r.With(env...).Script(script).Wait()
	}
	r.ok("tv", "off", "--in", "2s")
	r.upgrade()
	pause(2 * time.Second)
	t.Logf("the old one's unit: %+v", unit())
	if off(r.state()) {
		t.Error("the old one's timer turned the TV off")
	}
	r.ok("tv", "off", "--in", "2s")
	pause(2 * time.Second)
	unit().Want(0, "", "")
	if !off(r.state()) {
		t.Fatal("the TV is still on")
	}
	r.awake()
	unit()
	if off(r.state()) {
		t.Error("the same unit, run again, turned it off again")
	}
}

// ---------- all of it at once ----------

// An evening: a film on, the phone's page open and the media keys there. The program is upgraded, and the film goes on. It's
// ended for the folders to be moved; then what ran is started again, the next film too, and a timer turns the TV off once.
func TestAnEvening(t *testing.T) {
	r := living(t, "beam")
	k := r.desk()
	link := r.startFilm()
	ph := r.web()
	ph.works("before")
	old := k.run()
	k.until("the old bridge", oldBridge, player)
	r.upgrade()
	r.stopped("cast", "pause")
	r.stopped("mpris")
	r.playing("the film, still")
	serves(t, link)
	r.ok("cast", "quit")
	r.move()
	ph.again()
	ph.works("upgraded")
	k.end(old)
	k.run()
	r.ok("cast", "play", r.Path(second))
	r.playing("the second film, by the new service")
	k.until("the new bridge", newBridge, player)
	k.toggles("upgraded")
	r.ok("tv", "off", "--in", "6s")
	contains(t, r.ok("status"), "sleep:")
	r.once(60 * time.Second)
	r.notAskedAgain()
}
