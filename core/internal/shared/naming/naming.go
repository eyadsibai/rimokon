// Package naming is the bridge from Beam's name to its new one, Rimokon: the one place that
// says what the command, the folders and the variables are called, and which of the old names
// still work. (docs/design/rename-rimokon.md: for two releases and 60 days at least. What TVs
// have paired with stays "Beam", and isn't here.)
package naming

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// The command's name, and its folders', now and before.
const (
	New = "rimokon"
	Old = "beam"
)

// The variables' prefixes. The code reads BEAM_X alone: Start makes it of a RIMOKON_X.
const (
	newPrefix = "RIMOKON_"
	oldPrefix = "BEAM_"
)

// started is set for whatever this program runs: one that has it was started by another, not by a person
// or their scripts.
const started = "BEAM_STARTED"

var child = os.Getenv(started) != "" // before Start sets it

// IsCommand says whether a program of this name is the command. (By the old name only the tests run it, until
// the last of the renaming.)
func IsCommand(name string) bool { return name == New || name == Old && OwnChild() }

// OwnChild says whether Rimokon started this program, and not a person or their scripts.
func OwnChild() bool { return child }

// Path is what Beam has in base by its own name (its folder in ~/.config, say, or its program
// in a bin folder): the new name's when it's there, else the old one's when that is, else the
// new one's, to be made. An empty folder by the new name isn't there while the old one is: a
// stray mkdir would hide every setting. It's asked each time, never kept: at any moment every
// process then has the same answer, however long it has run, and so the same locks. The new
// one is looked at first, so a move between the two looks changes nothing.
func Path(base string) string {
	now, before := filepath.Join(base, New), filepath.Join(base, Old)
	if !InUse(now) && There(before) && !Same(before, now) {
		return before
	}
	return now
}

// InUse says whether something has this path, other than an empty folder. A folder that can't
// be read is in use, and so is a link, wherever it leads.
func InUse(path string) bool {
	if !There(path) {
		return false
	}
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() {
		return true
	}
	dir, err := os.Open(path)
	if err != nil {
		return true
	}
	defer dir.Close()
	_, err = dir.Readdirnames(1)
	return !errors.Is(err, io.EOF)
}

// Same says whether two paths lead to the same file or folder.
func Same(a, b string) bool {
	inA, errA := os.Stat(a)
	inB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(inA, inB)
}

// There says whether something has this path, if only a link that leads nowhere. A link to
// itself is nothing: `settings move` makes one of the new name just before it swaps the two.
func There(path string) bool {
	if to, err := os.Readlink(path); err == nil && to == filepath.Base(path) {
		return false
	}
	_, err := os.Lstat(path)
	return err == nil || !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
}

// Variable is the name the code reads a variable by: BEAM_X for RIMOKON_X, else its own.
func Variable(name string) string {
	if rest, ok := strings.CutPrefix(name, newPrefix); ok && rest != "" {
		return oldPrefix + rest
	}
	return name
}

// used are the variables that the person, or their script, still sets by the old name: BEAM_X, with no
// RIMOKON_X beside it.
var used []string

// command is the name the whole command was run as.
var command = New

// Command is what a message of this program's begins with: the name it was run as.
func Command() string { return command }

// OldVariables are those that Start found.
func OldVariables() []string { return used }

// Start is the first thing the program does, before anything reads a variable: name is what it was run as.
// It settles the variables.
func Start(name string) {
	if IsCommand(name) {
		command = name
	}
	old := settle()
	if !child {
		os.Setenv(started, "1")
		used = old
	}
}

// settle makes RIMOKON_X the value of BEAM_X, whatever that had: set to nothing counts, as it
// does for BEAM_X. RIMOKON_X then goes. Were it kept, it would win again in the programs this
// one runs, over the BEAM_TV that they're told. It returns the old names set without a new one.
func settle() (old []string) {
	replaced := map[string]bool{}
	all := os.Environ()
	for _, kv := range all {
		name, value, _ := strings.Cut(kv, "=")
		if as := Variable(name); as != name {
			os.Setenv(as, value)
			os.Unsetenv(name)
			replaced[as] = true
		}
	}
	for _, kv := range all {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, oldPrefix) && !replaced[name] {
			old = append(old, name)
		}
	}
	slices.Sort(old)
	return old
}

// NewVariable is what an old variable is called now; "" for one that isn't old.
func NewVariable(old string) string {
	if rest, ok := strings.CutPrefix(old, oldPrefix); ok {
		return newPrefix + rest
	}
	return ""
}
