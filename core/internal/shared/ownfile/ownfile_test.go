package ownfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathIsThisProgramsFile(t *testing.T) {
	was := files
	t.Cleanup(func() { files = was })
	t.Setenv(OnPathVariable, "")
	dir := t.TempDir()
	own, started, gone := filepath.Join(dir, "own"), filepath.Join(dir, "started"), filepath.Join(dir, "gone")
	for _, p := range []string{own, started} {
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		what  string
		files []string
		name  string
		want  string
	}{
		{"its own file", []string{own, started}, "cast", own},
		{"its own file, as tv-screen", []string{own, started}, "tv-screen", own},
		{"its file gone in an upgrade", []string{gone, started}, "cast", started},
		{"both gone", []string{gone, gone}, "cast", "cast"},
		{"a unit test, which isn't the program", nil, "cast", "cast"},
		{"another program", []string{own}, "ffmpeg", "ffmpeg"},
	} {
		files = c.files
		if got := Path(c.name); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
	files = []string{own}
	if cmd := Command(t.Context(), "cast", "status"); cmd.Path != own || len(cmd.Args) != 2 || cmd.Args[0] != "cast" {
		t.Errorf("runs %s as %q, want %s as cast status", cmd.Path, cmd.Args, own)
	}
	t.Setenv(OnPathVariable, "1")
	if got := Path("cast"); got != "cast" {
		t.Errorf("with the tests' stand-ins: %s", got)
	}
}
