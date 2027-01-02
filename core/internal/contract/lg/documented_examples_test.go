//go:build linux || darwin

package lg

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestDocumentedNamedPowerCommands(t *testing.T) {
	h := newTwoTVs(t)
	h.tvs("living", tvSettings("living", "lg", h.host, "mac = '"+mac+"'"),
		tvSettings("bedroom", "lg", h.host2, "mac = '"+mac+"'"))
	h.sim.Set(to{"power": "Screen Off"})
	h.sim2.Set(to{"power": "Screen Off"})
	h.with(noWOL).Rimokon("bedroom", "on").Want(0, "the screen was off: turned it on\n", "")
	if h.state().Power != "Screen Off" || stateOf(t, h.sim2).Power != "Active" {
		t.Fatal("the named-TV command changed the wrong screen")
	}
	h.with(noWOL).Rimokon("on").Want(0, "the screen was off: turned it on\n", "")
	h.wantPower("Active")
	h.Rimokon("-t", "bedroom", "apps").WantMatch(0, `favourites \(apps\) on bedroom \(lg\)\n(?s:.*)`, "")
	r := h.Rimokon("-t", "bedroom", "apps", "--json", "--refresh")
	r.Want(0, r.Out, "")
	var listed struct {
		TV      string
		Checked bool
	}
	must(t, json.Unmarshal([]byte(r.Out), &listed))
	if listed.TV != "bedroom" || !listed.Checked {
		t.Fatal("the named TV's favourites were not refreshed")
	}
}

func TestDocumentedRemoteKeyAndTypingCommands(t *testing.T) {
	h := newTV(t)
	h.Rimokon("tv", "key", "DOWN", "ENTER").Want(0, "", "")
	if !slices.Equal(h.state().Keys, []string{"DOWN", "ENTER"}) {
		t.Fatal("the documented two-key command did not reach the TV")
	}
	h.sim.Set(to{"keyboard": true, "text": "", "clear": true})
	h.Rimokon("type", "--enter", "dune").Want(0, "", "")
	if got := h.state(); got.Text != "dune" || !slices.Equal(got.Keys, []string{"ENTER"}) {
		t.Fatal("the example did not type the word and confirm it")
	}
	h.Rimokon("tv", "vol", "20").Want(0, "", "")
	h.Rimokon("vol", "25").Want(0, "", "")
	if h.state().Volume != 25 {
		t.Fatal("the documented volume command did not change the TV")
	}
}

func TestDocumentedDebugCommands(t *testing.T) {
	h := newTV(t)
	r := h.with("RIMOKON_LG_DEBUG=1").Rimokon("tv", "status")
	if r.Code != 0 || r.Out != status || !strings.Contains(r.Err, "rimokon: debug: ") {
		t.Fatal("the RIMOKON_LG_DEBUG example did not print connection timing")
	}
	h.Stub("yt-dlp", `cat > "$HOME/yt-input"
printf '%s\n' '{"entries":[{"id":"aaaaaaaaaaa","title":"Fixture","channel":"C","duration":60}]}'
printf '%s\n' 'fixture detail' >&2`)
	r = h.with("RIMOKON_DEBUG=1").Rimokon("tv", "ytsearch", "cats")
	if r.Code != 0 || !strings.Contains(r.Out, "aaaaaaaaaaa") || r.Err != "" ||
		h.read("yt-input") != "ytsearch15:cats\n" {
		t.Fatal("the debug search command did not search through the fixture")
	}
	log := h.read("state/rimokon/rimokon.log")
	if !strings.Contains(log, "yt-dlp DEBUG") || !strings.Contains(log, "fixture detail") {
		t.Fatal("RIMOKON_DEBUG did not write the downloader's debug detail")
	}
}

// The guide's newer private-notification example pipes one line to an
// explicitly named, already paired TV. Exercise the shell pipeline as written.
func TestDocumentedNotifyCommands(t *testing.T) {
	h := newTV(t)
	h.Rimokon("notify", "Dinner is ready").Want(0, "", "")
	h.Script(`set -o pipefail; printf '%s\n' "Your attention is needed" | rimokon -t living notify --stdin`).Wait().Want(0, "", "")
	h.Rimokon("notify", "--", "-example").Want(0, "", "")
	if got := h.state().Toasts; !slices.Equal(got, []string{"Dinner is ready", "Your attention is needed", "-example"}) {
		t.Fatal("the documented notifications did not reach the selected TV")
	}
}
