//go:build linux || darwin

package config

import (
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// The plain settings file of v0.10 and older isn't read any more (#621): with it alone there, every
// command answers as it does with no settings at all, and leaves it as it was. Only doctor says that
// it's there.
func TestAnOldSettingsFileIsIgnored(t *testing.T) {
	const old, text = "config/beam/config", "BEAM_TV=desk\nBEAM_TV_desk='cec auto'\n"
	without, with := contract.New(t), contract.New(t)
	with.File(old, text, 0o600)
	same := func(said string) string { return strings.ReplaceAll(said, with.Path(""), without.Path("")) }
	for _, args := range [][]string{{"--help"}, {"tvs"}, {"status"}, {"on"}, {"--complete", "tvs"}, {"logs", "--path"},
		{"cast", "status"}, {"explain", "on"}, {"desk", "off"}, {"settings", "migrate"}, {"settings", "migrate", "--print"}} {
		want, got := without.Beam(args...), with.Beam(args...)
		if got.Code != want.Code || same(got.Out) != want.Out || same(got.Err) != want.Err {
			t.Errorf("%v: exit %d, %q, %q; with no settings exit %d, %q, %q", args, got.Code, got.Out, got.Err, want.Code, want.Out, want.Err)
		}
	}
	with.Beam("settings", "migrate").WantMatch(2, "", `(?s)rimokon settings move\n.*`)

	said := with.Beam("doctor").Out
	if n := strings.Count(said, with.Path(old)+" "); n != 1 || !strings.Contains(said, "v0.10") {
		t.Errorf("doctor names the old file %d times:\n%s", n, said)
	}
	with.ConfigTOML("default = 'tv'\n[tv.tv]\nkind = 'cec'\nhost = 'auto'\n")
	if said := with.Beam("doctor").Out; strings.Contains(said, with.Path(old)+" ") {
		t.Errorf("doctor names a backup beside the settings:\n%s", said)
	}
	if got, err := os.ReadFile(with.Path(old)); err != nil || string(got) != text {
		t.Errorf("the old file is %q now (%v)", got, err)
	}
}
