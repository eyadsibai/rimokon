// Package ownfile runs this program again under another of its names (cast, tv-screen), from its
// own file: a program of that name on the PATH can be an older Rimokon's, or another project's.
package ownfile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

// files are where this program is: its own file, and what it was started by (Homebrew's bin/rimokon,
// say), which is still there after an upgrade has taken the first away.
var files []string

// OnPathVariable makes the names the PATH's again, where the contract tests put their stand-ins.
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

// Path is the file to run for name: this program's, else (in a unit test) name.
func Path(name string) string {
	if name != "cast" && name != "tv-screen" || os.Getenv(OnPathVariable) != "" {
		return name
	}
	for _, file := range files {
		if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
			return file
		}
	}
	return name
}

// Command is exec.CommandContext for argv, by this program where argv[0] is one of its names.
func Command(ctx context.Context, argv ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, Path(argv[0]), argv[1:]...)
	c.Args[0] = argv[0] // the program goes by the name it's run as
	return c
}
