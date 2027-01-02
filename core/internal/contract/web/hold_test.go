//go:build linux || darwin

package web

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// A finger that stays on a key of the page (#270), with the real pipe: the TV gets the key pressed once and let
// go once, and repeats it by itself meanwhile. The page says every second that the finger is still there.

// onSamsung is the page for a Samsung TV that notes presses and releases.
func onSamsung(t *testing.T, env ...string) (*remote, *samsung.Sim) {
	t.Helper()
	w := newRemote(t)
	tv, err := samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...)})
	must(t, err)
	t.Cleanup(func() { tv.Close() })
	must(t, tv.Set(object{"record_key_actions": true}))
	w.ConfigTOML("default='living'\n[tv.living]\nkind='samsung'\nhost='" + tv.Host() + "'\n")
	w.Rimokon("tv", "pair")
	w.Install("cast") // for its status, which has the page know the TV
	w.Stub("tv-screen", "exit 1")
	w.start(startWeb{env: env})
	w.status()
	return w, tv
}

// edges waits until the TV has had these, "+KEY_DOWN" for a press and "-KEY_DOWN" for its release, and no other.
func (w *remote) edges(tv *samsung.Sim, want ...string) []samsung.KeyAction {
	w.t.Helper()
	w.Until("the key's edges", func() bool { return len(tv.State().KeyActions) >= len(want) })
	var got []string
	for _, a := range tv.State().KeyActions {
		got = append(got, map[string]string{"Press": "+", "Release": "-"}[a.Command]+a.Key)
	}
	if !slices.Equal(got, want) {
		w.t.Fatalf("the TV got %q, want %q", got, want)
	}
	return tv.State().KeyActions
}

// isHeld is what the page is told of a key that it holds, or asks to.
func (w *remote) isHeld(action string, body object, want bool) {
	w.t.Helper()
	jsonEqual(w.t, w.accepted(action, body)["data"], object{"held": want})
}

func TestAHeldKey(t *testing.T) {
	w, tv := onSamsung(t)
	w.isHeld("hold", object{"key": "down", "id": "one"}, true)
	for range 4 { // longer than the page may say nothing
		time.Sleep(time.Second)
		w.isHeld("holding", object{"id": "one"}, true)
		w.edges(tv, "+KEY_DOWN")
	}
	w.accepted("release", object{"id": "one"})
	edges := w.edges(tv, "+KEY_DOWN", "-KEY_DOWN")
	if held := edges[1].At - edges[0].At; held < 3.9 {
		t.Errorf("the TV saw the key held for %.1f s", held)
	}
	w.isHeld("holding", object{"id": "one"}, false)
	// Another finger's tap, or its hold, lets go of this one; its release is then nobody else's
	w.isHeld("hold", object{"key": "up", "id": "two"}, true)
	w.accepted("key", object{"key": "ok"})
	w.isHeld("holding", object{"id": "two"}, false)
	w.isHeld("hold", object{"key": "left", "id": "three"}, true)
	w.accepted("release", object{"id": "two"})
	w.isHeld("holding", object{"id": "three"}, true)
	w.edges(tv, "+KEY_DOWN", "-KEY_DOWN", "+KEY_UP", "-KEY_UP", "+KEY_LEFT")
	w.accepted("release", object{"id": "three"})
	w.edges(tv, "+KEY_DOWN", "-KEY_DOWN", "+KEY_UP", "-KEY_UP", "+KEY_LEFT", "-KEY_LEFT")
	equals(t, tv.State().Keys, []string{"KEY_DOWN", "KEY_UP", "KEY_ENTER", "KEY_LEFT"})
	// Menu does something else when it's held, and is pressed once; the volume has limits
	w.isHeld("hold", object{"key": "menu", "id": "four"}, false)
	equals(t, tv.State().Keys, []string{"KEY_DOWN", "KEY_UP", "KEY_ENTER", "KEY_LEFT", "KEY_MENU"})
	for _, key := range []string{"volumeup", "VOLUMEUP", "power", ""} {
		equals(t, w.refused("hold", object{"key": key, "id": "five"}), "unknown key")
	}
	w.edges(tv, "+KEY_DOWN", "-KEY_DOWN", "+KEY_UP", "-KEY_UP", "+KEY_LEFT", "-KEY_LEFT")
	// The log has the holds, and each second's word that one goes on only with debugging on, as here
	w.logMatches(` web INFO \[\d+\] POST /api/hold 200 `)
	w.logMatches(` web DEBUG \[\d+\] POST /api/holding 200 `)
}

// Whatever becomes of the phone, of this computer's page or of the TV's own connection, the key is let go.
func TestAHeldKeyIsAlwaysLetGo(t *testing.T) {
	for _, c := range []struct {
		name string
		then func(*remote, *samsung.Sim)
	}{
		{"the phone is gone", func(*remote, *samsung.Sim) {}},
		{"rimokon web is stopped", func(w *remote, _ *samsung.Sim) { w.stop(syscall.SIGTERM) }},
		{"rimokon web is killed", func(w *remote, _ *samsung.Sim) { w.stop(syscall.SIGKILL) }},
		{"the connection to the TV drops", func(w *remote, tv *samsung.Sim) { must(w.t, tv.Set(object{"hang_up": true})) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, tv := onSamsung(t)
			w.isHeld("hold", object{"key": "right", "id": "one"}, true)
			c.then(w, tv)
			edges := w.edges(tv, "+KEY_RIGHT", "-KEY_RIGHT")
			if held := edges[1].At - edges[0].At; held > 5 {
				t.Errorf("the key was held for %.1f s more", held)
			}
			if !w.proc.Ended() { // the finger's own leaving comes after that
				w.accepted("release", object{"id": "one"})
				w.accepted("key", object{"key": "left"})
				w.Until("the next key", func() bool { return len(tv.State().Keys) == 2 })
				w.edges(tv, "+KEY_RIGHT", "-KEY_RIGHT")
			}
		})
	}
}

// androidTV is a simulated one, behind the gate if there's one, that this home is paired with, and its lines for the config.
func (w *remote) androidTV(g *simkit.Gate) (tv *atvremote.Sim, lines string) {
	w.t.Helper()
	cert, key, err := remotev2.MakeIdentity("Beam")
	must(w.t, err)
	b, _ := pem.Decode(cert)
	known, err := x509.ParseCertificate(b.Bytes)
	must(w.t, err)
	tv, err = atvremote.Start(atvremote.Options{Host: contract.Loopback(w.t), Paired: []*x509.Certificate{known}, Gate: g})
	must(w.t, err)
	w.t.Cleanup(func() { tv.Close() })
	must(w.t, os.MkdirAll(w.Path("config/rimokon/keys"), 0o700))
	w.File("config/rimokon/keys/androidtv-cert.pem", string(cert), 0o600)
	w.File("config/rimokon/keys/androidtv-key.pem", string(key), 0o600)
	return tv, fmt.Sprintf("host='%s'\napi_port=%d\npair_port=%d\n", tv.Host(), tv.APIPort(), tv.PairPort())
}

// An Android TV has a pipe of its own, which takes the same.
func TestAHeldKeyOnAnAndroidTV(t *testing.T) {
	w := newRemote(t)
	tv, line := w.androidTV(nil)
	w.ConfigTOML("default='living'\n[tv.living]\nkind='androidtv'\n" + line)
	w.Install("cast")
	w.Stub("tv-screen", "exit 1")
	w.start(startWeb{})
	w.status()
	got := func(want ...string) {
		t.Helper()
		w.Until("the TV to have the key", func() bool { return len(tv.State().Keys) >= len(want) })
		var keys []string
		for _, k := range tv.State().Keys {
			keys = append(keys, fmt.Sprintf("%d/%d", k.Code, k.Direction)) // 1: a long press begins, 2: it ends, 3: a tap
		}
		equals(t, keys, want)
	}
	w.isHeld("hold", object{"key": "ok", "id": "one"}, true)
	got("23/1")
	w.isHeld("holding", object{"id": "one"}, true)
	w.accepted("release", object{"id": "one"})
	got("23/1", "23/2")
	w.isHeld("hold", object{"key": "down", "id": "two"}, true) // and the phone is gone
	got("23/1", "23/2", "20/1", "20/2")
	w.accepted("key", object{"key": "ok"})
	got("23/1", "23/2", "20/1", "20/2", "23/3")
}
