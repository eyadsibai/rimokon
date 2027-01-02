//go:build linux || darwin

package e2e

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

var ErrYTDLPInterpreterUnavailable = errors.New("the installed yt-dlp needs a resolved regular executable python3 interpreter")

// YTDLPInterpreter resolves the interpreter for an env shebang. A native binary
// or a script with an absolute interpreter path needs no extra tool on PATH.
func YTDLPInterpreter(tool, searchPath string) (string, error) {
	f, err := os.OpenFile(tool, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Mode().Perm()&0o111 == 0 {
		return "", errors.Join(errors.New("the installed yt-dlp must be a regular executable"), err, f.Close())
	}
	var header [256]byte
	n, err := f.Read(header[:])
	closeErr := f.Close()
	if errors.Is(err, io.EOF) {
		err = nil
	}
	if err = errors.Join(err, closeErr); err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(header[:n]), "\n")
	if !strings.HasPrefix(line, "#!") {
		return "", nil
	}
	words := strings.FieldsFunc(strings.TrimPrefix(line, "#!"), func(r rune) bool {
		return r == ' ' || r == '\t'
	})
	if len(words) == 0 {
		return "", nil
	}
	viaEnv := filepath.Base(words[0]) == "env"
	if viaEnv {
		words = words[1:]
		if len(words) > 0 && words[0] == "-S" {
			words = words[1:]
			// GNU env -S has its own quoting and expansion rules. Only
			// literal tokens can be validated here without evaluating them.
			if strings.ContainsAny(strings.Join(words, " "), "'\"\\$#\r\v\f") {
				return "", errors.New("the installed yt-dlp uses an unsupported env shebang: use literal split arguments without quoting, escapes, expansion or comments")
			}
		}
		// env options and assignments can replace the private PATH or
		// remove the bytecode guard before the interpreter starts.
		if len(words) > 0 && (strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=")) {
			return "", errors.New("the installed yt-dlp uses an unsupported env shebang: options and assignments before the interpreter are unsupported")
		}
	}
	if len(words) == 0 {
		return "", nil
	}
	// An absolute interpreter, including one selected through env -S,
	// bypasses the scratch PATH wrapper. Refuse flags that defeat the
	// bytecode environment guard without their own explicit -B.
	if filepath.IsAbs(words[0]) && strings.HasPrefix(filepath.Base(words[0]), "python") &&
		absolutePythonIgnoresBytecodeGuard(words[1:]) {
		return "", errors.New("the installed yt-dlp uses an absolute Python shebang that ignores the bytecode environment guard without -B")
	}
	if !viaEnv || words[0] != "python3" {
		return "", nil
	}
	// A version-manager shim may be first on PATH. Resolve an actual
	// regular executable in an absolute directory instead.
	for _, dir := range filepath.SplitList(searchPath) {
		if !filepath.IsAbs(dir) {
			continue
		}
		resolved, err := filepath.EvalSymlinks(filepath.Join(dir, "python3"))
		if err != nil || !strings.HasPrefix(filepath.Base(resolved), "python3") {
			continue
		}
		stat, err := os.Stat(resolved)
		if err != nil || !stat.Mode().IsRegular() {
			continue
		}
		if _, err := exec.LookPath(resolved); err == nil {
			return resolved, nil
		}
	}
	return "", ErrYTDLPInterpreterUnavailable
}

// Short flags can be combined. An option that takes an argument consumes
// the rest of its word or the next word. Its value may look like a flag.
func absolutePythonIgnoresBytecodeGuard(args []string) bool {
	ignores, protected, consume := false, false, false
	for _, arg := range args {
		if consume {
			consume = false
			continue
		}
		if arg == "--" {
			break
		}
		if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
			continue
		}
		options := arg[1:]
	flags:
		for i, option := range options {
			switch option {
			case 'I', 'E':
				ignores = true
			case 'B':
				protected = true
			case 'X', 'W':
				consume = i == len(options)-1
				break flags
			case 'c', 'm':
				// Program/module selection ends interpreter option parsing.
				return ignores && !protected
			}
		}
	}
	return ignores && !protected
}

// This wrapper applies only to the interpreter in the private PATH.
// Include -B because -E and -I ignore environment variables.
func PythonInterpreterCommand(interpreter string) string {
	return "export PYTHONDONTWRITEBYTECODE=1\nexec " + textfmt.ShellQuote(interpreter) + ` -B "$@"`
}
