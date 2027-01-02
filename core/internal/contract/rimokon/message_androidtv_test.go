//go:build linux || darwin

package rimokon

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	castsim "github.com/eyadsibai/rimokon/core/internal/sim/cast"
)

// What an Android TV has in front while something is cast to it.
const androidCastApp = "com.google.android.apps.mediashell"

// androidMessageHome has den, a paired Android TV that's sent videos over its own Google Cast: the two
// simulators are one TV, at one address. Its YouTube is open.
func androidMessageHome(t *testing.T) (*contract.Home, *contract.Sim, *contract.Sim) {
	t.Helper()
	h := contract.New(t)
	cast := contract.NewSim(t, func() (contract.Simulator, error) {
		return castsim.Start(castsim.Options{Host: contract.Loopback(t, castsim.CastPort, castsim.HTTPSPort, castsim.HTTPPort)})
	})
	cert, key, err := remotev2.MakeIdentity("Beam")
	must(t, err)
	b, _ := pem.Decode(cert)
	known, err := x509.ParseCertificate(b.Bytes)
	must(t, err)
	tv := contract.NewSim(t, func() (contract.Simulator, error) {
		return atvremote.Start(atvremote.Options{Host: cast.Host(), Paired: []*x509.Certificate{known}})
	})
	sim := tv.Simulator.(*atvremote.Sim)
	must(t, os.MkdirAll(h.Path("config/rimokon/keys"), 0o700))
	h.File("config/rimokon/keys/androidtv-cert.pem", string(cert), 0o600)
	h.File("config/rimokon/keys/androidtv-key.pem", string(key), 0o600)
	h.ConfigTOML(fmt.Sprintf("default = 'den'\n[cast]\ndlna_port = 0\n[tv.den]\nkind = 'androidtv'\ncast = 'yes'\nhost = '%s'\napi_port = %d\npair_port = %d\nmac = '%s'\n",
		sim.Host(), sim.APIPort(), sim.PairPort(), sim.MAC()))
	tv.Set(map[string]any{"app": "com.google.android.youtube.tv"})
	return h.With("NO_PROXY="+cast.Host(), "no_proxy="+cast.Host()), cast, tv
}

// castComesUp has the Android TV show the message as a real one does: its Cast app comes to the front while
// the video loads.
func castComesUp(t *testing.T, h *contract.Home, p *contract.Process, cast, tv *contract.Sim) {
	t.Helper()
	h.Within(30*time.Second, "the load", func() bool { return p.Ended() || len(seen(cast).touched()) >= 2 })
	if p.Ended() {
		t.Fatalf("no message: %+v", p.Wait())
	}
	tv.Set(map[string]any{"app": androidCastApp})
	cast.Set(map[string]any{"hold_load_reply": false})
	waitScreen(t, h, p, "Showing message")
}

func androidState(tv *contract.Sim) (st atvremote.State) {
	tv.State(&st)
	return st
}

// The TV's own protocol says that it's in standby, and its Cast says nothing of that.
func TestMessageDoesNotWakeAnAndroidTV(t *testing.T) {
	h, cast, tv := androidMessageHome(t)
	cast.Set(map[string]any{"no_cec": true})
	tv.Set(map[string]any{"power": "standby"})
	h.ForbidTools("ffmpeg")
	r := h.Rimokon("message", "Dinner")
	if r.Code != 3 || r.Out != "" || !strings.HasSuffix(r.Err, "the den TV is off, so the message wasn't shown. To turn it on: rimokon -t den on\n") {
		t.Errorf("%+v", r)
	}
	if st := androidState(tv); st.Power != "standby" || len(st.Keys)+len(st.Launches) != 0 || len(seen(cast).touched()) != 0 {
		t.Errorf("the TV was sent keys %v, links %v and %q", st.Keys, st.Launches, seen(cast).touched())
	}
}

// What was open comes back after the message, unless the viewer has gone on to something else.
func TestMessageOnAnAndroidTVBringsBackItsApp(t *testing.T) {
	for _, meanwhile := range []string{"nothing", "another app", "Ctrl-C"} {
		t.Run(meanwhile, func(t *testing.T) {
			h, cast, tv := androidMessageHome(t)
			messageRenderer(t, h)
			cast.Set(map[string]any{"hold_load_reply": true})
			p := h.Start("message", "--for", "1m", "Dinner")
			castComesUp(t, h, p, cast, tv)
			want, code := []string{"market://launch?id=com.google.android.youtube.tv"}, 0
			switch meanwhile {
			case "another app":
				tv.Set(map[string]any{"app": "com.netflix.ninja"})
				want = nil
			case "Ctrl-C":
				p.Signal(syscall.SIGINT)
				code = -int(syscall.SIGINT)
			}
			if meanwhile != "Ctrl-C" {
				h.Rimokon("message", "--clear").Want(0, "", "")
			}
			if r := p.Wait(); r.Code != code || r.Err != "" {
				t.Errorf("%+v", r)
			}
			if st := androidState(tv); fmt.Sprint(st.Launches) != fmt.Sprint(want) || len(st.Keys) != 0 {
				t.Errorf("the TV was asked to open %q, not %q, and sent keys %v", st.Launches, want, st.Keys)
			}
		})
	}
}

// Somebody turned it off while the message was on. Opening what was on before could turn it on again.
func TestMessageLeavesAnAndroidTVOff(t *testing.T) {
	h, cast, tv := androidMessageHome(t)
	messageRenderer(t, h)
	cast.Set(map[string]any{"hold_load_reply": true, "no_cec": true})
	p := h.Start("message", "--for", "1m", "Dinner")
	castComesUp(t, h, p, cast, tv)
	tv.Set(map[string]any{"power": "standby"})
	h.Rimokon("message", "--clear").Want(0, "", "")
	if r := p.Wait(); r.Code != 0 || r.Err != "" {
		t.Errorf("%+v", r)
	}
	if st, on := androidState(tv), seen(cast); len(st.Launches)+len(st.Keys) != 0 || on.Media.State != "" {
		t.Errorf("asked to open %q, sent keys %v; the message is %q", st.Launches, st.Keys, on.Media.State)
	}
}
