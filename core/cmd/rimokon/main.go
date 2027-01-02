// Rimokon is one program, with one command: rimokon.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/cli"
	"github.com/eyadsibai/rimokon/core/internal/qthost"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/ownfile"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/sleeptimer"
)

// toolName is what the program is run as.
func toolName(path string) string { return strings.TrimSuffix(filepath.Base(path), ".exe") }

// caught runs do, whose panic is one line on the terminal and one in the log.
func caught(do func() int) (code int) {
	defer func() {
		if failure := recover(); failure != nil {
			// Panic values can contain arbitrary unquoted user input. The
			// panicking Go function is useful evidence without that value.
			message := "panic: unexpected internal error"
			var pcs [1]uintptr
			if n := runtime.Callers(3, pcs[:]); n > 0 {
				frame, _ := runtime.CallersFrames(pcs[:n]).Next()
				if frame.Function != "" {
					message += " in " + frame.Function
				}
			}
			rimokonlog.LogSafe("rimokon", "ERROR", message, "")
			fmt.Fprintln(os.Stderr, naming.Command()+": unexpected internal error; see rimokon logs")
			code = 1
		}
	}()
	return do()
}

func run(argv []string) int {
	name, args := toolName(argv[0]), argv[1:]
	if handled, code := checkoutInstaller(name, args); handled {
		return code
	}
	switch {
	case naming.IsCommand(name):
		return cli.Main(args)
	case name == "cast" && naming.OwnChild(): // the caster, as a process of its own
		return caster.Main(args)
	case name == qthost.Name && naming.OwnChild(): // the Linux windows, on a desktop without Quickshell
		return qthost.Main(args, cli.IsScene)
	}
	fmt.Fprintf(os.Stderr, "%s: this is Rimokon, and its command is rimokon (see: rimokon --help)\n", name)
	return 127
}

func main() {
	os.Args = append(os.Args[:1:1], cli.SceneWords(os.Args[1:])...)
	if code, handled := demoEntry(os.Args); handled {
		os.Exit(code)
	}
	naming.Start(toolName(os.Args[0])) // first: it settles the variables
	if exe, err := os.Executable(); err == nil {
		ownfile.Use(exe)
		sleeptimer.Self = []string{exe} // as it was started: Homebrew's link in bin outlives an upgrade
	}
	os.Exit(caught(func() int { return run(os.Args) }))
}
