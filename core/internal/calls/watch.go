package calls

import (
	"bufio"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// How long an app has to record before that's a call, and how long none may before it's over. An app tries
// the microphone for a moment as it starts, and lets go of it for a moment to take another. (The tests
// shorten them.)
var (
	beginsAfter = 2 * time.Second
	endsAfter   = 4 * time.Second
)

// How often to look while an app that counts has a stream: the sound server doesn't tell of each pause of
// one. Nothing looks while there's none: the sound server says when one comes.
var lookEvery = 5 * time.Second

// How long to wait before listening to the sound server again, when it's gone.
var firstRetry, lastRetry = time.Second, time.Minute

// Watch says when a call begins (true) and when it's over (false), until ctx ends. What goes wrong goes to
// note, each thing once. An app counts as the settings have it.
func Watch(ctx context.Context, settings *config.Calls, note func(string), call func(on bool)) {
	said := map[string]bool{}
	once := func(why string) {
		if !said[why] {
			said[why] = true
			note(why)
		}
	}
	if _, err := exec.LookPath(Tool); err != nil {
		once(Tool + " isn't here, and only that says when this computer is on a call")
		return
	}
	heard := make(chan struct{}, 1)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		listen(ctx, heard)
	}()
	defer func() { <-ended }() // it ends with ctx

	var c spell
	var next <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-heard:
		case <-next:
		}
		apps, maybe, err := Recording(ctx, settings.Counts)
		if ctx.Err() != nil {
			return
		}
		next = nil
		if err != nil { // nobody knows: it stays as it is
			once("can't see which apps record: " + err.Error())
			if c.on || c.found {
				next = time.After(lookEvery)
			}
			continue
		}
		if c.look(len(apps) > 0, time.Now()) {
			call(c.on)
		}
		if left := c.left(time.Now()); left > 0 {
			next = time.After(left)
		} else if maybe {
			next = time.After(lookEvery)
		}
	}
}

// spell is whether a call is on, from what looks found.
type spell struct {
	on    bool
	found bool      // what the last look found
	since time.Time // since when they all found that
}

func (c *spell) needs() time.Duration {
	if c.found {
		return beginsAfter
	}
	return endsAfter
}

// look takes what one found, and says whether the call began or ended with it.
func (c *spell) look(found bool, now time.Time) bool {
	if found != c.found {
		c.found, c.since = found, now
	}
	if c.found == c.on || now.Sub(c.since) < c.needs() {
		return false
	}
	c.on = c.found
	return true
}

// left is how long until the call begins or is over, if looks go on finding what the last one did: 0 for never.
func (c *spell) left(now time.Time) time.Duration {
	if c.found == c.on {
		return 0
	}
	return max(time.Millisecond, c.needs()-now.Sub(c.since))
}

// listen tells heard each time that an app begins or ends to record, until ctx ends.
func listen(ctx context.Context, heard chan<- struct{}) {
	tell := func() {
		select {
		case heard <- struct{}{}:
		default: // it has yet to look, and sees this too
		}
	}
	for retry := firstRetry; ctx.Err() == nil; retry = min(2*retry, lastRetry) {
		began := time.Now()
		tell() // what has changed while nobody listened
		soon := time.AfterFunc(beginsAfter, tell)
		err := subscribe(ctx, tell)
		soon.Stop()
		if errors.Is(err, exec.ErrNotFound) {
			return
		}
		if time.Since(began) > lastRetry {
			retry = firstRetry
		}
		select {
		case <-ctx.Done():
		case <-time.After(retry):
		}
	}
}

// subscribe follows what the sound server tells, as long as it does.
func subscribe(ctx context.Context, tell func()) error {
	cmd := run(ctx, "subscribe")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	for lines := bufio.NewScanner(out); lines.Scan(); {
		if strings.Contains(lines.Text(), "source-output") { // Event 'new' on source-output #44
			tell()
		}
	}
	return cmd.Wait()
}
