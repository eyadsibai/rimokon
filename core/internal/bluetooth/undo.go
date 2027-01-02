package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// How long each part of the end may take. The program that runs it has about 7 s when it's told to end.
const (
	soundWait = 3 * time.Second
	restWait  = 4 * time.Second
)

// undo puts back what n says was changed: first this computer's sound, as a player whose output goes away
// is paused; then the connection, and the TV's screen. Before the computer sleeps the TV can't wait for
// that: the network goes at the same time. An error is that the sound isn't back.
func undo(n note, s Sound, tv TV, sleeping bool) error {
	var others sync.WaitGroup
	beside := func(part func()) {
		others.Add(1)
		go func() { defer others.Done(); part() }()
	}
	leave := func() {
		if tv == nil || n.TV == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), restWait)
		defer cancel()
		_ = tv.Leave(ctx, n.Was) // a TV that's off has left it too
	}
	if sleeping {
		beside(leave)
	}
	ctx, cancel := context.WithTimeout(context.Background(), soundWait)
	err := n.soundBack(ctx, s)
	cancel()
	beside(func() {
		ctx, cancel := context.WithTimeout(context.Background(), restWait)
		defer cancel()
		disconnect(ctx, n)
	})
	if !sleeping {
		beside(leave)
	}
	others.Wait()
	if err != nil { // with the device gone, the sound server may be able to now
		ctx, cancel := context.WithTimeout(context.Background(), soundWait/3)
		defer cancel()
		err = n.soundBack(ctx, s)
	}
	if err != nil {
		return fmt.Errorf("this computer's sound may still go to %s: %w. Try again with: rimokon cast stop", called(n.Name), err)
	}
	return nil
}

// soundBack makes the output from before the default one again, unless somebody has chosen another since.
func (n note) soundBack(ctx context.Context, s Sound) error {
	if !n.Taken {
		return nil
	}
	now, err := s.DefaultSink(ctx)
	if err != nil {
		return err
	}
	sinks, err := s.Sinks(ctx)
	if err != nil {
		return err
	}
	ours, there := output(sinks, n.Address)
	// With the device gone its output is too, and the sound server has taken the one from before by itself.
	// Chosen again it stays there, also when the device comes back
	if here := there && now == ours.Name || !there && now == n.Before; here && has(sinks, n.Before) {
		if s.SetDefault(ctx, n.Before) != nil {
			return errors.New("the sound server didn't take the output from before (pactl)")
		}
		now = n.Before
	}
	if !there || now == ours.Name {
		return nil
	}
	streams, err := on(ctx, s, ours)
	if err != nil {
		return err
	}
	for _, id := range streams {
		if slices.Contains(n.Stay, id) {
			continue
		}
		if s.Move(ctx, id, now) != nil {
			return errors.New("something that plays couldn't be moved back (pactl)")
		}
	}
	if n.Muted {
		return s.Mute(ctx, ours.Name, false) // the sound server remembers it for the next time that the device connects
	}
	return nil
}

// Undo puts back what a Rimokon that crashed has left changed, as its note in file has it. tv finds the TV
// of that name, nil for one that isn't set up any more.
func Undo(file string, s Sound, tv func(label string) TV) error {
	n, left := readNote(file)
	if !left {
		return nil
	}
	var its TV
	if n.Boot != bootID() {
		n.Link, n.TV = "", "" // the connection ended with the computer, and the TV has shown other things since
	} else if n.TV != "" {
		its = tv(n.TV)
	}
	if err := undo(n, s, its, false); err != nil {
		return err
	}
	return dropNote(file)
}
