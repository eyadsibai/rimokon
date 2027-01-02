//go:build linux || darwin

package caster

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/ownfile"
)

// Another rimokon first on the PATH, an older one that can't read these settings, say, isn't asked for
// the TV's address or for the videos: the caster runs the program it is (#685).
func TestTheCasterRunsItselfNotThePathsFirst(t *testing.T) {
	f := newFixture(t)
	f.Home = f.Home.Without(ownfile.OnPathVariable)
	f.Stub("rimokon", `printf '%s\n' "$*" >> "$HOME/other-runs"; echo 'another rimokon' >&2; exit 1`)
	f.File("film.mp4", "video", 0o600)
	f.play(f.Path("film.mp4"))
	f.cast("videos").Want(0, "[]\n", "")
	if runs := f.read("other-runs"); runs != "" {
		t.Errorf("it ran the PATH's first rimokon: %q", runs)
	}
}
