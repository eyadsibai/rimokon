package caster

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

func TestRemoteCannotOpenMediaDoor(t *testing.T) {
	t.Setenv(route.Selected, "127.0.0.1")
	s := new(Server)
	if url, release, err := s.Open("127.0.0.1", []string{"127.0.0.1"}); err != route.ErrMedia || url != "" || release != nil {
		if release != nil {
			release()
		}
		t.Fatalf("opened a listener: %s %v", url, err)
	}
}

// What a command shows on its own has no TV of the service's: what its owner says of the address set up counts,
// also for a name, whose own address says nothing of it.
func TestTheDoorForACommandOfItsOwn(t *testing.T) {
	for setting, refused := range map[string]bool{"": true, "remote=true": true, "remote=false": false} {
		roomRoutes(t, "[tv.den]\nkind='lg'\nhost='localhost'\n"+setting+"\n[tv.other]\nkind='lg'\nhost='127.0.0.1'\nremote=true\n")
		if _, err := config.Settings(); err != nil {
			t.Fatal(err)
		}
		if err := notServed(t.Context(), "localhost"); (err == route.ErrMedia) != refused {
			t.Errorf("%q: before anything is made: %v", setting, err)
		}
		_, done, err := new(Server).openFor("", "localhost", "127.0.0.1", []string{"127.0.0.1"})
		if (err == route.ErrMedia) != refused {
			t.Errorf("%q: at the door: %v", setting, err)
		}
		if done != nil {
			done()
		}
	}
}

// A name says nothing of the way to a TV: it's looked up before a message is drawn, as drawing may take a while.
func TestNoMessageIsDrawnForATVOnARemoteRoute(t *testing.T) {
	roomRoutes(t, "[tv.den]\nkind='lg'\nhost='localhost'\n[tv.other]\nkind='lg'\nhost='127.0.0.1'\nremote=true\n")
	if _, err := config.Settings(); err != nil {
		t.Fatal(err)
	}
	err := ShowMessage(t.Context(), MessageTarget{Name: "den", Host: "localhost"}, false, time.Second, io.Discard, func(context.Context, string) (string, error) {
		t.Error("it was drawn")
		return "", errors.New("not for this TV")
	})
	if err != route.ErrMedia {
		t.Error(err)
	}
}

func roomRoutes(t *testing.T, conf string) {
	t.Helper()
	h := newHome(t)
	t.Setenv("HOME", h.dir)
	t.Setenv("XDG_CONFIG_HOME", h.path("config"))
	t.Setenv("XDG_STATE_HOME", h.path("state"))
	t.Setenv("RIMOKON_NO_DISCOVERY", "1")
	t.Setenv("RIMOKON_TV", "den")
	t.Setenv("RIMOKON_CAST_HOST", "")
	t.Setenv(route.Selected, "")
	t.Setenv(route.Local, "")
	h.write("config/rimokon/config.toml", conf, 0600)
	t.Cleanup(func() { route.Saved(nil) }) // the next test has other TVs at these addresses
}

func TestRemoteGroupLeavesCastableMembers(t *testing.T) {
	for how, den := range map[string]string{"its setting": "host='127.0.0.1'\nremote=true", "its name": "host='den.tail1234.ts.net'"} {
		t.Run(how, func(t *testing.T) { leavesCastableMembers(t, den) })
	}
}

func leavesCastableMembers(t *testing.T, den string) {
	roomRoutes(t, "[tv.den]\nkind='lg'\n"+den+"\n[tv.hall]\nkind='dlna'\nhost='127.0.0.2'\n")
	for _, names := range []string{"", "den,hall", "den"} {
		var log bytes.Buffer
		c := &command{stderr: &log}
		var to *string
		if names != "" {
			to = &names
		}
		m, skipped, err := c.group(to, false)
		if !strings.Contains(log.String(), "skipping den: it's reached over a remote route") {
			t.Errorf("no clear reason: %v %s", err, log.String())
		}
		if names == "den" {
			if err == nil {
				t.Fatal("empty broadcast started")
			}
			continue
		}
		if err != nil || len(m) != 1 || len(skipped) != 1 || jsonv.AsObject(m[0]).Get("name") != "hall" || jsonv.AsObject(skipped[0]).Get("name") != "den" {
			t.Errorf("home TV lost: %v %v %v", m, skipped, err)
		}
	}
}

func TestRemoteMemberDoesNotPoisonSharedVideo(t *testing.T) {
	roomRoutes(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\nremote=true\n[tv.hall]\nkind='dlna'\nhost='127.0.0.2'\n")
	f := &format{}
	f.once.Do(func() {}) // a home member has already prepared this copy
	g := &broadcast{ctx: t.Context(), formats: map[way]*format{byDLNA: f}}
	a := &member{g: g, name: "den", host: "127.0.0.1"}
	b := &member{g: g, name: "hall", host: "127.0.0.2"}
	g.members = []*member{a, b}
	if _, err := g.ready(byDLNA, func(string) {}); err != nil {
		t.Fatal("blocked the ready home copy", err)
	}
	if err := a.begin(); err != route.ErrMedia {
		t.Fatalf("changed route did not stop just its own member: %v", err)
	}
}

func TestRemoteReceiverUsesCurrentSavedChoiceAtTheDoor(t *testing.T) {
	roomRoutes(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\nremote=false\n[tv.hall]\nkind='lg'\nhost='127.0.0.2'\nremote=true\n")
	t.Setenv(route.Selected, "127.0.0.1")
	if !remoteReceiver("hall", "127.0.0.2") || remoteReceiver("den", "127.0.0.1") {
		t.Fatal("wrong route for one member")
	}
	s := new(Server)
	if _, done, err := s.openFor("den", "127.0.0.1", "127.0.0.1", []string{"127.0.0.1"}); err == route.ErrMedia {
		t.Fatal("caster kept last selection from the process that started it")
	} else if done != nil {
		done()
	}
}

func TestRemoteYouTubeHandedToCastApp(t *testing.T) {
	roomRoutes(t, "[tv.den]\nkind='chromecast'\nhost='127.0.0.1'\nremote=true\n")
	was := oembed
	oembed = "http://127.0.0.1:9/?"
	defer func() { oembed = was }()
	const link = "https://youtu.be/dQw4w9WgXcQ?t=70"
	c := &command{stderr: io.Discard}
	for _, cmd := range []string{"play", "add"} {
		for _, bad := range [][]string{{link, "--transcode"}, {link, "--audio"}, {"https://films.example/a.mp4", "--transcode"}} {
			if _, _, err := c.parse(cmd, bad); err != route.ErrMedia {
				t.Fatalf("opened local path for %q: %v", bad, err)
			}
		}
		_, opts, err := c.parse(cmd, []string{link})
		if err != nil {
			t.Error(cmd, err)
			continue
		}
		if cmd == "play" {
			k := newTable(t)
			k.tvs["127.0.0.1"] = k.tvs["192.0.2.1"]
			k.prep.visit = nowhere
			k.prep.resolve = func(context.Context, string, *Encoder) (*Link, error) {
				return nil, errors.New("unexpected stream lookup")
			}
			s := k.plays(opts, link)
			if s.last.app != "dQw4w9WgXcQ" || s.last.url != "" || k.on.mode != "app" || k.pos.at != 70 {
				t.Fatal("did not hand off a YouTube ID to the receiver")
			}
			s.refuse = errors.New("simulated app refusal")
			k.do("play", opts, link)
			k.settle()
			if k.state != "error" || k.message != errAwayApp.Error() {
				t.Errorf("app failure would start a media relay: %q %s", k.state, k.message)
			}

		}
	}
}

// A TV on a remote route can't fetch from here, so a video isn't moved there: said before either TV is asked.
func TestAMoveToARemoteTVIsRefusedAtOnce(t *testing.T) {
	roomRoutes(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\n[tv.hall]\nkind='dlna'\nhost='127.0.0.2'\nremote=true\n")
	p := &queuePlayer{tv: tv{name: "den", host: "127.0.0.1", via: "dlna"}}
	if _, err := p.targets("den", "hall"); err != route.ErrMedia {
		t.Errorf("a remote TV: %v", err)
	}
	if err := os.WriteFile(config.ConfigFile(), []byte("[tv.den]\nkind='lg'\nhost='127.0.0.1'\n[tv.hall]\nkind='dlna'\nhost='127.0.0.2'\nremote=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.targets("den", "hall"); err != nil {
		t.Errorf("one at home: %v", err)
	}
}

// A call on this computer pauses what it casts at home, and not what somebody watches elsewhere.
func TestACallLeavesATVAwayFromHomeAlone(t *testing.T) {
	roomRoutes(t, "[tv.den]\nkind='lg'\nhost='127.0.0.1'\nremote=false\n[tv.hall]\nkind='lg'\nhost='127.0.0.2'\nremote=true\n")
	for _, c := range []struct{ tv, host, want string }{{"den", "127.0.0.1", "playing"}, {"hall", "127.0.0.2", forTheCall}} {
		for _, state := range []string{"playing", "starting"} {
			st := &status{handle: "h", TV: c.tv, Host: c.host, State: jsonv.NewObject().Set("state", state)}
			want := c.want
			if state == "starting" && c.want != forTheCall {
				want = "starting"
			}
			if got := castSummary(st); got.Get("playing") != want || (got.Get("handle") != nil) != (want == "playing") {
				t.Errorf("%s, %s: %v", c.tv, state, got)
			}
		}
	}
}
