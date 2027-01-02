package samsung

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// What beam's own pipe needs (cli/pipe.go), which holds a session open for as long as a remote is shown.

const (
	pollEvery = 2 * time.Second
	// comeOnWait is how long a TV that has just come on may take to open the remote control, while the pipe
	// does nothing else. One that's still starting takes longer, and the next key tries again.
	comeOnWait = 3 * time.Second
)

// PollEvery is how often the pipe asks whether the TV is on (device.PowerPoller).
func (s *session) PollEvery() time.Duration { return pollEvery }

// PowerOn says whether the TV is on, from REST. Once it is, the remote control's connection is opened, so
// that the first key goes as quickly as those after it, and a TV that isn't paired asks at once. One that
// comes on later doesn't ask by itself, as nobody here did anything: a key has it ask.
func (s *session) PowerOn(ctx context.Context) (bool, error) {
	first := !s.polled
	h := s.d.now()
	var err error
	if first { // as for a key, the TV is looked for if another is at its address
		h, err = s.d.where(ctx)
	} else if h == "" {
		_, err = s.d.address()
	}
	if err != nil {
		return false, err
	}
	in, ok := s.d.deviceInfo(ctx, h, 3*time.Second)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !ok {
		return false, notReachable(h)
	}
	if s.d.anotherAt(h, in) {
		return false, follow.ErrAnother
	}
	was := s.on
	s.polled, s.on = true, poweredOn(in.dev)
	switch {
	case !s.on:
		s.drop() // it takes no keys now, whether or not the TV has said goodbye
		s.held = ""
	case first:
		if _, err := s.open(ctx); err != nil {
			return false, s.d.openErr(h, err)
		}
	case !was || s.held != "":
		ctx, cancel := route.WithTimeout(pair.ByItself(ctx), h, comeOnWait)
		defer cancel()
		s.open(ctx)
	}
	return s.on, nil
}

// openErr is a remote control that didn't open.
func (d *Driver) openErr(h string, err error) error {
	var re *remoteErr
	if !errors.As(err, &re) {
		return err
	}
	return device.Wrap(re.kind, fmt.Sprintf("can't open the remote control of the TV at %s (%s). %s", h, re.why, d.toDo(err)), err)
}

// WarnOnInvalidConfig has the pipe told when config.toml can't be read (device.SettingsWarner).
func (s *session) WarnOnInvalidConfig(w io.Writer, prefix string) {
	s.audioSettings.WarnOnInvalidConfig(w, prefix)
}

// drop hangs up without a goodbye. The next request connects again.
func (s *session) drop() {
	if s.ch != nil {
		s.ch.conn.Abort()
		s.ch = nil
	}
}

// dropEnded forgets a connection that has ended.
func (s *session) dropEnded() {
	if s.ch == nil {
		return
	}
	select {
	case <-s.ch.done:
		s.drop()
	default:
	}
}
