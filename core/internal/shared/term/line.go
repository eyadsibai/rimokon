package term

import (
	"io"
	"strings"
	"unicode"
)

// TypeLine reads a line in a raw terminal and shows it as it's typed. Enter ends it; Esc cancels it, and it's "" then;
// Ctrl-C and Ctrl-D quit. When next fails it gives what was typed until then. The end of the line is the caller's to
// show, once what was typed has been sent.
func TypeLine(next func() (key string, err error), out io.Writer) (text string, quit bool, err error) {
	io.WriteString(out, "\r\ntype (Enter sends, Esc cancels): ")
	var line []rune
	for {
		k, err := next()
		switch {
		case err != nil:
			return string(line), false, err
		case k == "\x03" || k == "\x04":
			return "", true, nil
		case k == "\x1b":
			return "", false, nil
		case k == "\r" || k == "\n":
			return string(line), false, nil
		case k == "\x7f" || k == "\x08":
			if len(line) > 0 {
				line = line[:len(line)-1]
				io.WriteString(out, "\b \b")
			}
		case !strings.ContainsFunc(k, func(r rune) bool { return !unicode.IsPrint(r) }):
			line = append(line, []rune(k)...)
			io.WriteString(out, k)
		}
	}
}
