package screensetup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/shared/term"
)

// ErrNoAnswer: the answers ended (Ctrl-D, or the end of stdin).
var ErrNoAnswer = errors.New("no answer")

func (s *Setup) say(lines ...string) { fmt.Fprintln(s.Out, strings.Join(lines, "\n")) }

// interactive says whether there's a terminal to ask on. Without one, the answers come from
// stdin, one a line, and a yes-or-no question gets no: nothing is done unasked.
func (s *Setup) interactive() bool {
	_, err := term.Get(s.In.Fd())
	return err == nil
}

// ask asks, and is the line that's answered. It reads no further than that line.
func (s *Setup) ask(ctx context.Context, question string) (string, error) {
	fmt.Fprint(s.Out, question)
	line, err := term.ReadLine(ctx, s.In)
	if errors.Is(err, io.EOF) {
		if line == "" {
			return "", ErrNoAnswer
		}
	} else if err != nil {
		return "", err
	}
	if !s.interactive() {
		s.say("")
	}
	return strings.TrimRight(line, "\r"), nil
}

// secret is ask, with what's typed on a terminal not shown.
func (s *Setup) secret(ctx context.Context, question string) (string, error) {
	was, err := term.Get(s.In.Fd())
	if err != nil {
		return s.ask(ctx, question)
	}
	hidden := *was
	hidden.Lflag &^= syscall.ECHO
	if err := term.Set(s.In.Fd(), &hidden); err != nil {
		return "", err
	}
	defer func() {
		_ = term.Set(s.In.Fd(), was)
		s.say("") // the Enter, which wasn't shown either
	}()
	return s.ask(ctx, question)
}

func (s *Setup) yes(ctx context.Context, question string) (bool, error) {
	if !s.interactive() {
		return false, nil
	}
	answer, err := s.ask(ctx, question+" [Y/n] ")
	answer = strings.ToLower(strings.TrimSpace(answer))
	return err == nil && (answer == "" || answer[0] == 'y'), err
}
