//go:build linux || darwin

package screensetup

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// A video that waited for an account, as YouTube asked who's watching (#152): the next setup offers to have Rimokon
// choose one from then on, and saves which.
func TestAsks_TheAccount(t *testing.T) {
	h := newHome(t)
	const ask, which = "YouTube on the TV asked who's watching. Should Rimokon choose the account from now on? [Y/n] ",
		"which one (1 is the first from the left), or guest? "
	h.sim.Set(to{"youtube_accounts": to{"accounts": 3}})
	video := h.With("RIMOKON_TEST_NO_WOL=1", "RIMOKON_TEST_LOUNGE_URL="+lg.LoungeURL(h.sim.Host()), "RIMOKON_TEST_YOUTUBE_PACE=0.1").
		Program("rimokon", "youtube", "dQw4w9WgXcQ")
	const waits = "if it asks who's watching, pick an account"
	h.Until("the question to be noted", func() bool {
		_, err := os.Stat(h.Path("config/rimokon/keys/living.lg-asked-who"))
		return err == nil && strings.Contains(video.Out(), waits) || video.Ended()
	})
	h.sim.Set(to{"remote": []string{"ENTER"}})
	if r := video.Wait(); r.Code != 0 || !strings.Contains(r.Out, waits) {
		t.Fatalf("the video: exit %d, %q, %q", r.Code, r.Out, r.Err)
	}

	code, out := h.typed([]answer{a(ask, "n"), a(try, "n")}, "setup")
	if want := strings.Replace(says(nil), everything[accounts], ask+"n\n"+everything[accounts], 1) + try + "n\n" + allSet; code != 0 || out != want {
		t.Errorf("after a no: exit %d, the terminal shows\n%q\nwant\n%q", code, out, want)
	}
	code, out = h.typed([]answer{a(ask, "y"), a(which, "0"), a(which, " Guest"), a(try, "n")}, "setup")
	const set = "  ✓ youtube's accounts: when YouTube asks who's watching, Rimokon chooses \"Watch as guest\"\n"
	if want := strings.Replace(says(nil), everything[accounts], ask+"y\n"+which+"0\ntype the account's number in the row, or guest\n"+
		which+" Guest\n"+set, 1) + try + "n\n" + allSet; code != 0 || out != want {
		t.Errorf("after a yes: exit %d, the terminal shows\n%q\nwant\n%q", code, out, want)
	}
	if b, err := os.ReadFile(h.Path("config/rimokon/config.toml")); err != nil || !strings.Contains(string(b), "youtube_account = 'guest'") {
		t.Errorf("the settings are (%v)\n%s", err, b)
	}
	h.setupSays(0, says(map[line]string{accounts: set})+allSet) // it isn't asked again

	h.ConfigTOML(strings.Join(h.config, "\n") + "\n")
	code, out = h.typed([]answer{a(ask, "y"), a(which, "+02"), a(try, "n")}, "setup")
	if b, err := os.ReadFile(h.Path("config/rimokon/config.toml")); code != 0 || !strings.Contains(out, "Rimokon chooses account 2\n") ||
		err != nil || !strings.Contains(string(b), "youtube_account = 2\n") {
		t.Errorf("after +02: exit %d, the terminal shows\n%s\nand the settings are (%v)\n%s", code, out, err, b)
	}
}
