// Package exitcode is what Rimokon's commands end with: 0 once it's done, 1 when it was tried and failed, and 2 when the
// command itself is the mistake, or asks for what that kind of TV can't do at all. A command that a signal ends has the
// shell's 128 and the signal's number, and a message for a TV that's off has 3 (cli's notify).
package exitcode

import "strings"

const (
	Failed  = 1
	Mistake = 2
)

// Of is what a command ends with after msg: Mistake after a usage line or a word that's no command, else Failed.
func Of(msg string) int {
	if strings.HasPrefix(msg, "usage: ") || strings.HasPrefix(msg, "unknown command ") {
		return Mistake
	}
	return Failed
}
