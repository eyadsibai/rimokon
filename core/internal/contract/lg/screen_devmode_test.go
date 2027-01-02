//go:build linux || darwin

package lg

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

const (
	screenDevToken   = "abcdEFGH1234_-"
	screenDevNoToken = "rimokon: no Developer Mode token saved; run `rimokon tv devmode fetch` (after adding the TV in " +
		"`rimokon tv devmode gui`) or `rimokon tv devmode set <token>`\n"
	screenDevStatus  = "Developer Mode session: 512:00:00 remaining\n"
	screenDevRenewed = "Developer Mode session renewed (512:00:00 remaining)\n"
	screenDevRefused = "rimokon: LG refused the Developer Mode token (Invalid session token)\n"
)

func screenDevTokenFile(name string) string {
	return "config/rimokon/keys/" + name + ".lg-devmode-token"
}

func (h *home) devmode() *home {
	return h.with("RIMOKON_LG_DEVMODE_URL=http://" + h.host + ":1817")
}

func (h *home) wantDevMode(checks, resets int) {
	h.t.Helper()
	want := lg.DevModeState{Checks: checks, Resets: resets}
	if got := h.state().DevMode; got != want {
		h.t.Errorf("Developer Mode simulator state = %+v, want %+v", got, want)
	}
}

func TestScreenDevModeStatusAndRenew(t *testing.T) {
	h := newTV(t).devmode()
	h.sim.Set(to{"devmode_token": screenDevToken})
	token := h.with("RIMOKON_LG_DEVMODE_TOKEN=" + screenDevToken)
	token.Rimokon("devmode", "status").Want(0, screenDevStatus, "")
	h.wantDevMode(1, 0)
	token.Rimokon("devmode", "renew").Want(0, screenDevRenewed, "")
	token.Rimokon("devmode").Want(0, screenDevRenewed, "")
	h.wantDevMode(3, 2)
	h.with("RIMOKON_LG_DEVMODE_TOKEN=otherToken123").Rimokon("devmode", "status").Want(1, "", screenDevRefused)
}

func TestScreenDevModeSavesToken(t *testing.T) {
	h := newTV(t).devmode()
	h.sim.Set(to{"devmode_token": screenDevToken})
	h.Rimokon("devmode", "set", screenDevToken).Want(0, screenDevRenewed, "")
	tokenFile := screenDevTokenFile("living")
	if got := h.read(tokenFile); got != screenDevToken+"\n" {
		t.Error("devmode set did not save the supplied token")
	}
	info, err := os.Stat(h.Path(tokenFile))
	must(t, err)
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("token file mode = %04o, want 0600", got)
	}
	h.Rimokon("devmode", "status").Want(0, screenDevStatus, "")
}

func TestScreenDevModeHangup(t *testing.T) {
	h := newTV(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	t.Cleanup(srv.Close)
	dev := h.with("RIMOKON_LG_DEVMODE_URL="+srv.URL, "RIMOKON_LG_DEVMODE_TOKEN="+screenDevToken)
	for _, cmd := range []string{"status", "renew"} {
		dev.Rimokon("devmode", cmd).Want(1, "", "rimokon: couldn't reach developer.lge.com (Remote end closed connection without response)\n")
	}
}

func TestScreenDevModeRenewsAllLGTVs(t *testing.T) {
	h := newTV(t).devmode()
	h.tvs("", tvSettings("den", "lg", nowhere), tvSettings("living", "lg", h.host), tvSettings("box", "samsung", nowhere), tvSettings("attic", "lg", "127.0.0.8"))
	h.File(screenDevTokenFile("den"), "denToken1234\n", 0o600)
	h.File(screenDevTokenFile("living"), screenDevToken+"\n", 0o600)
	h.File(screenDevTokenFile("box"), "boxToken1234\n", 0o600)
	h.File(screenDevTokenFile("attic"), "", 0o600)
	h.sim.Set(to{"devmode_token": screenDevToken})
	refused := "rimokon: den: " + strings.TrimPrefix(screenDevRefused, "rimokon: ")
	h.Home.Rimokon("devmode", "renew").Want(1, screenDevRenewed, refused)
	h.wantDevMode(1, 1)
	h.Rimokon("living", "devmode", "renew").Want(0, screenDevRenewed, "")
	h.Rimokon("-t", "den", "devmode", "renew").Want(1, "", refused)
	h.with("RIMOKON_TV=attic").Home.Rimokon("devmode", "renew", "--quiet").Want(0, "", "")
	h.wantDevMode(2, 2)
}
