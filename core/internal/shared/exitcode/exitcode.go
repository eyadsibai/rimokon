// Package exitcode is what Rimokon's commands end with: 0 once it's done, 1 when it was tried and failed, and 2 when the
// command itself is the mistake, or asks for what that kind of TV can't do at all. A command that a signal ends has the
// shell's 128 and the signal's number, and a message for a TV that's off has 3 (cli's notify). So has a cast that would
// change something in the speakers, when nobody is there to say yes to that: nothing was done, and it can be given again.
package exitcode

import (
	"errors"
	"fmt"
	"strings"
)

const (
	Failed     = 1
	Mistake    = 2
	Unanswered = 3
)

// mistake is an error that the command itself is: Wrong's.
type mistake string

func (m mistake) Error() string { return string(m) }
func (m mistake) Mistake() bool { return true }

// Wrong is an error that says what's wrong with the command itself: words that don't go together, one that's missing, a
// name that's nowhere. Trying again can't help.
func Wrong(format string, a ...any) error { return mistake(fmt.Sprintf(format, a...)) }

// Of is what a command ends with after err: Mistake when err says it is one (Wrong, config.LookupError) or is a usage
// line or a word that's no command, else Failed.
func Of(err error) int {
	var m interface{ Mistake() bool }
	if errors.As(err, &m) && m.Mistake() {
		return Mistake
	}
	return OfText(err.Error())
}

// OfText is Of for a message alone.
func OfText(msg string) int {
	if strings.HasPrefix(msg, "usage: ") || strings.HasPrefix(msg, "unknown command ") {
		return Mistake
	}
	return Failed
}
