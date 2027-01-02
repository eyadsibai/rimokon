package caster

import (
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// A client that says no TV (an older one, or one that found none) leaves it to the service,
// which asks rimokon for the address, and says so in rimokon's words when it can't.
func TestTheServiceFindsTheTV(t *testing.T) {
	k := newTable(t)
	k.finder.where = settingsTV
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(k.dir, "no settings"))
	for _, name := range []string{"RIMOKON_TV", "RIMOKON_CAST_HOST", "RIMOKON_ANDROIDTV_HOST"} {
		t.Setenv(name, "")
	}
	bin := filepath.Join(k.dir, "bin")
	script(t, bin, "rimokon", `[ "$*" = "tv host" ] || exit 2; echo 'rimokon: no TV is set up yet' >&2; echo >&2; echo 'rimokon: run: rimokon setup' >&2; exit 1`)
	a := k.film("a.mp4")
	k.do("play", jsonv.NewObject(), a)
	k.settle()
	k.is("error", "can't find the TV: no TV is set up yet; run: rimokon setup")

	// When rimokon knows it, it plays there
	script(t, bin, "rimokon", `[ "$*" = "tv host" ] && echo 192.0.2.2`)
	t.Setenv("RIMOKON_TV", "den")
	k.do("play", jsonv.NewObject(), a)
	k.settle()
	k.is("starting", "Starting on the TV…")
	if tv := k.tvs["192.0.2.2"]; len(tv.told) == 0 || tv.told[len(tv.told)-1] != "load" {
		t.Errorf("the TV was told %q", tv.told)
	}
	if st := k.Status(); st.TV != "den" {
		t.Errorf("it plays on %q", st.TV)
	}
}
