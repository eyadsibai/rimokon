//go:build linux || darwin

package caster

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/cookiejar"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// A jump the TV refuses ends cast seek with 1 and says so, and cast status goes on by the TV (#782). One
// it refuses while it's paused at the TV itself, as a real LG C1 did, doesn't hide the pause.
func TestLGCastSaysTheTVRefusedAJump(t *testing.T) {
	f := bareFixture(t)
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: quickLoad, PausedSeekRefused: true})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	const refused = "the TV didn't take the jump"
	f.ok("play", f.video("a.mp4", nil, nil))
	f.untilFor(45*time.Second, object{"state": "playing", "position": func(v any) bool { return num(v) >= 3 }})
	sim.LoadsAs(lg.RealLoad())

	sim.RefuseSeeks(1)
	f.fails(refused, "seek", "25")
	for range 8 {
		time.Sleep(250 * time.Millisecond)
		if st, played := obj(f.ask(object{"cmd": "status"})["state"]), sim.Played(); st["state"] != "playing" || math.Abs(float64(num(st["position"])-played)) > 1.5 {
			t.Errorf("cast status says %v at %v; the TV plays at %d", st["state"], st["position"], played)
		}
	}

	player, err := dlna.FindPlayer(context.Background(), sim.Host(), 0)
	must(t, err)
	must(t, player.Pause(context.Background()))
	f.fails(refused, "seek", "25")
	f.untilFor(3*time.Second, object{"state": "paused", "position": func(v any) bool { return math.Abs(float64(num(v)-sim.Played())) <= 1 }})
	must(t, player.Play(context.Background(), 30*time.Second))
	f.until(object{"state": "playing"})
	f.ok("seek", "25")
	f.until(object{"position": func(v any) bool { return num(v) >= 25 }})
}

// A jump that came while the video was starting is made once it plays. When the TV refuses it then, cast
// status says so, and is where the TV is. It starts for half as long as on a real LG, which is time enough
// for the command; then the caster asks the TV three times, a second apart.
func TestLGCastSaysTheTVRefusedAJumpThatWaited(t *testing.T) {
	f := bareFixture(t)
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true, LoadTransition: lg.RealLoad().Scaled(0.5)})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	sim.RefuseSeeks(3) // all its tries
	f.ok("play", f.video("a.mp4", nil, nil))
	f.until(object{"state": "starting"})
	f.ok("seek", "200")
	const says = "The TV didn't take the jump to 3:20"
	f.untilFor(45*time.Second, object{"state": "playing", "message": says})
	for range 8 {
		if st, played := obj(f.ask(object{"cmd": "status"})["state"]), sim.Played(); st["message"] != says || math.Abs(float64(num(st["position"])-played)) > 1.5 {
			t.Errorf("cast status says %q at %v; the TV plays at %d", st["message"], st["position"], played)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if out := f.cast("status").Out; !strings.Contains(out, says) {
		t.Errorf("cast status prints\n%s", out)
	}
	f.ok("seek", "25")
	f.until(object{"state": "playing", "message": "", "position": func(v any) bool { return num(v) >= 25 }})
}

// The phone page's one jump is Previous, back to the video's start. The page is told when the TV refuses it,
// and the place that it shows stays the TV's own. What the page does with that is in
// web/page_cast_refused_test.go.
func TestThePhonePageIsToldTheTVRefusedPrevious(t *testing.T) {
	f := bareFixture(t)
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true})
	must(t, err)
	t.Cleanup(func() { must(t, sim.Close()) })
	f.configure(tvConfig{"living", "lg", sim.Host()})
	t.Cleanup(f.end)
	f.ok("play", f.video("a.mp4", nil, nil))
	f.untilFor(45*time.Second, object{"state": "playing"}) // a jump before that would wait for it
	f.ok("seek", "100")
	f.until(object{"state": "playing", "position": func(v any) bool { return inRange(v, 100, 115) }})

	ask := f.phonePage()

	sim.RefuseSeeks(1)
	if a := ask("cast", object{"cmd": "prev"}); a.OK || a.Error != "the TV didn't take the jump" { // (without the program's name in front)
		t.Errorf("the page is told %+v", a)
	}
	shown, played := obj(ask("status", object{}).Data["cast"]), float64(sim.Played())
	if at := float64(num(shown["position"])); shown["state"] != "playing" || at < 100 || math.Abs(at-played) > 2 {
		t.Errorf("the page shows %v at %v; the TV plays at %v", shown["state"], at, played)
	}
	if a := ask("cast", object{"cmd": "prev"}); !a.OK { // it takes the next one
		t.Errorf("the page is told %+v", a)
	}
	f.Until("the film at its start", func() bool { return num(f.status()["position"]) < 20 })
}

// pageAnswer is what the phone page gets for what it asks.
type pageAnswer struct {
	OK    bool
	Error string
	Data  object
}

// phonePage starts rimokon web, and asks it as an opened phone page does.
func (f *fixture) phonePage() func(action string, body object) pageAnswer {
	f.t.Helper()
	web, address := f.WebOnFreePort("127.0.0.1", func(port string) *contract.Process {
		p := f.Start("web", "--host", "127.0.0.1", "--port", port)
		p.CloseInput()
		return p
	})
	f.t.Cleanup(func() { web.Signal(syscall.SIGTERM); web.Wait() })
	jar, err := cookiejar.New(nil)
	must(f.t, err)
	phone := http.Client{Jar: jar, Timeout: 60 * time.Second}
	opened, err := phone.Get(regexp.MustCompile(`http://` + regexp.QuoteMeta(address) + `/\?t=\S+`).FindString(web.Out()))
	must(f.t, err)
	opened.Body.Close()
	return func(action string, body object) (answer pageAnswer) {
		f.t.Helper()
		sent, err := json.Marshal(body)
		must(f.t, err)
		r, err := phone.Post("http://"+address+"/api/"+action, "application/json", bytes.NewReader(sent))
		must(f.t, err)
		defer r.Body.Close()
		must(f.t, json.NewDecoder(r.Body).Decode(&answer))
		return answer
	}
}
