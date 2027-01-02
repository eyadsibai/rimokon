package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/term"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// errNobody is the end of the input where an answer should be.
var errNobody = errors.New("stopped: no answer (the input ended)")

// onTerminal says whether f is a terminal: there's somebody to ask.
func onTerminal(f *os.File) bool {
	_, err := term.Get(f.Fd())
	return err == nil
}

// yes asks a question with a default, which is the answer when there's nobody to ask.
func (b *rimokon) yes(ctx context.Context, question string, def bool) (bool, error) {
	if !onTerminal(os.Stdin) {
		return def, nil
	}
	hint := " [y/N] "
	if def {
		hint = " [Y/n] "
	}
	answer, err := b.ask(ctx, question+hint)
	if answer == "" {
		return def && err == nil, err
	}
	return strings.HasPrefix(strings.ToLower(answer), "y"), err
}

// ask asks the user something, and is the line they answer. It reads no further: what setup
// runs (a pairing, sudo) asks its own questions on the same terminal.
func (b *rimokon) ask(ctx context.Context, question string) (string, error) {
	fmt.Fprint(b.stderr, question)
	line, err := term.ReadLine(ctx, os.Stdin)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		fmt.Fprintln(b.stderr)
		return "", exitCode(b.die(errNobody.Error()))
	}
	return strings.Trim(line, " \t\r"), nil
}

// choice is which of n the answer picks, from 0; -1 for none.
func choice(answer string, n int) int {
	if i, err := strconv.Atoi(answer); err == nil && textfmt.IsDigits(answer) && i >= 1 && i <= n {
		return i - 1
	}
	return -1
}
