// Package ownfile runs this program again, as itself (rimokon) or as one of the programs inside it
// (cast, tv-screen), from its own file. None of them has to be on the PATH: cast there is another
// project's program, and rimokon can be another version.
package ownfile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// files are where this program is: its own file, and what it was started by (Homebrew's bin/rimokon,
// say), which is still there after an upgrade has taken the first away.
var files []string

// OnPathVariable puts programs of these names on the PATH first again: the contract tests' stand-ins.
const OnPathVariable = "BEAM_TEST_TOOLS_ON_PATH"

// Use notes this program's file. Only its main does: in a unit test the program is the test.
func Use(file string) {
	files = nil
	if file != "" {
		files = append(files, file)
	}
	if started, err := exec.LookPath(os.Args[0]); err == nil {
		if started, err = filepath.Abs(started); err == nil {
			files = append(files, started)
		}
	}
}

// Path is the file to run for name: this program's for one of its own, else name. An upgrade can take
// both of this program's files away while it runs: then it's the PATH's rimokon.
func Path(name string) string {
	if !slices.Contains([]string{naming.New, "cast", "tv-screen"}, name) || files == nil {
		return name
	}
	if os.Getenv(OnPathVariable) != "" {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	for _, file := range files {
		if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
			return file
		}
	}
	return naming.New
}

// Command is exec.CommandContext for argv, by this program where argv[0] is one of its names.
func Command(ctx context.Context, argv ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, Path(argv[0]), argv[1:]...)
	c.Args[0] = argv[0] // the program goes by the name it's run as
	return c
}
