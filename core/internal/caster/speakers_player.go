package caster

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster/rooms"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// How a queue gets its speakers (#139), and gives them back.

// onSpeakers is the screen of a queue that has its speakers now, nil for any other.
func (t *tv) onSpeakers() *speakerScreen {
	s, _ := t.screen.(*speakerScreen)
	return s
}

// wants are the speakers that the queue is for, nil for a TV.
func (t *tv) wants() *speakers {
	if s := t.onSpeakers(); s != nil {
		return s.has()
	}
	return t.speakers
}

// rooms are the names of those that it plays on.
func (t *tv) rooms() []string {
	if s := t.onSpeakers(); s != nil {
		return s.names()
	}
	return t.speakers.names()
}

// the is what a message calls what it plays on, and The begins one.
func (t *tv) the() string {
	if t.speakers != nil {
		return "the speakers"
	}
	return "the TV"
}

func (t *tv) The() string { return "T" + t.the()[1:] }

// on has the queue be for speakers, or for a TV again with nil.
func (t *tv) on(s *speakers) {
	*t = tv{via: "dlna"}
	if s != nil {
		t.name, t.host, t.via, t.speakers = strings.Join(s.names(), ", "), s.id(), viaSpeakers, s
	}
}

// toSpeakers has the queue play on speakers from now on, in place of a TV or of the speakers that it had.
func (p *queuePlayer) toSpeakers(s *speakers) {
	stay := p.house.Arrive() // before the ones that it had are given back: these may be the same
	p.leave(p.tv.screen)
	p.tv.on(s)
	p.tv.screen = &speakerScreen{house: p.house, stay: stay, log: p.log, to: s}
}

// aims has a command start the queue where it means: on speakers, or on a TV, which start goes by next. to is nil for
// one that leaves it where it is.
func (p *queuePlayer) aims(to *jsonv.Object) {
	switch s := speakersOf(to.Get("speakers")); {
	case s != nil:
		p.toSpeakers(s.agreed(text(to.Get("yes"))))
	case p.tv.speakers == nil:
	case to != nil:
		p.leave(p.tv.screen)
		p.tv.on(nil)
	case p.tv.screen == nil: // they were given back since
		p.toSpeakers(p.tv.speakers)
	}
}

// staysThere is whether a command leaves the queue on its speakers, whichever TV it was for. What's said yes to with it
// goes with them.
func (p *queuePlayer) staysThere(cmd string, opts *jsonv.Object) bool {
	if p.tv.speakers == nil || cmd == "play" || cmd == "add" {
		return false
	}
	if yes := text(opts.Get("yes")); yes != "" && p.tv.screen == nil {
		p.tv.speakers = p.tv.speakers.agreed(yes)
	}
	return true
}

// elsewhere refuses what's to be added on speakers while the queue plays somewhere else.
func (p *queuePlayer) elsewhere(cmd string, opts *jsonv.Object) error {
	s := speakersOf(opts.Get("speakers"))
	if cmd != "add" || s == nil || resting(p.state) || p.tv.speakers != nil && p.tv.speakers.id() == s.id() {
		return nil
	}
	return refusal("the queue plays on " + p.tv.name + " now; add it without naming speakers, or start over there with rimokon cast play")
}

// getSpeakers is where they are, which comes before anything is got ready for them. They're put together after that
// (take), so that nothing changes for what can't be played.
func (p *queuePlayer) getSpeakers(ctx context.Context, was tv, note func(string)) (*tv, error) {
	s, t := was.onSpeakers(), was
	leads, all := "", []string{}
	if group := s.taken(); group != nil {
		leads, all = group.Leads(), group.Addresses()
	} else {
		note("Finding the speakers…")
		preview, err := p.previews(ctx, s.has())
		if err != nil {
			return nil, err
		}
		if !preview.Allowed(s.has().yes) {
			return nil, &rooms.Asks{Preview: preview}
		}
		leads, all = preview.Leads, preview.Addresses
	}
	facing, err := p.finder.facing(ctx, leads)
	if err != nil {
		return nil, err
	}
	t.facing, t.addresses = facing, nil
	for _, host := range all { // only the speakers that were named may fetch it
		t.addresses = append(t.addresses, p.finder.stands(ctx, host)...)
	}
	return &t, nil
}

// previews is what a cast to these speakers would change.
func (p *queuePlayer) previews(ctx context.Context, to *speakers) (*rooms.Preview, error) {
	w, err := to.wish()
	if err != nil {
		return nil, err
	}
	return p.house.Preview(ctx, w)
}

// rests gives speakers back once nothing plays on them any more: their groups are put back. The queue is still for them.
func (p *queuePlayer) rests() {
	if s := p.tv.onSpeakers(); s != nil && resting(p.state) {
		p.tv.speakers, p.tv.screen = s.has(), nil
		p.leave(s)
	}
}

// putsBack does that for what an earlier service has left, or what didn't work the last time.
func (p *queuePlayer) putsBack(now bool) {
	if p.house != nil && p.returning == 0 && (now && p.house.Owes() || p.house.Due(time.Now())) {
		p.givesBack(p.house.Return)
	}
}

// givesBack has groups put back, and then says what came of it.
func (p *queuePlayer) givesBack(do func(ctx context.Context) *rooms.Back) {
	p.returning++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), leaveWait)
		defer cancel()
		back := do(ctx)
		p.post("speakers", func() { p.gaveBack(back) })
	}()
}

func (p *queuePlayer) gaveBack(back *rooms.Back) {
	p.returning--
	if p.message == p.owed.with { // that was of the try before
		p.message = p.owed.without
	}
	for _, line := range back.Words {
		p.tells(line)
	}
	if back.Err != nil && !errors.Is(back.Err, context.Canceled) { // (another cast came, which sees to it)
		p.owed.without = p.message
		p.tells("The speakers' groups aren't all back yet (" + back.Err.Error() + "). It's tried again; to try now, run: rimokon cast stop")
		p.owed.with = p.message
	}
}

// tells has the log, and status while nothing plays, say a sentence about them.
func (p *queuePlayer) tells(line string) {
	p.log("INFO", line)
	switch {
	case p.group != nil || active(p.state):
	case p.message == "":
		p.message = line
	default:
		p.message = strings.TrimSuffix(p.message, ".") + ". " + line
	}
}

// endSpeakers is the service's end: what isn't back by then is put back by the next one.
func (p *queuePlayer) endSpeakers(wait time.Duration) {
	if p.house == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if s := p.tv.onSpeakers(); s != nil {
		p.tv.screen = nil
		p.house.Leave(ctx, s.stay)
	}
	p.house.Return(ctx)
}

// startsOver is for what a speaker takes for a station though it has an end: resumed, it would begin where its address
// says. So it gets another address, for where it was.
func (p *queuePlayer) startsOver() bool {
	return p.tv.speakers != nil && p.on.mode == "stream" && p.attempt != nil && !p.attempt.video.live()
}

// unheard is why speakers that took a sound aren't playing it in time.
func (s *speakers) unheard(fetched, silent bool) error {
	switch {
	case silent:
		return errors.New("The speakers took the sound, then stopped answering")
	case fetched:
		return errors.New("The speakers fetched the start of the sound but didn't play it")
	}
	return errors.New("The speakers never fetched the sound from this computer. If it has a firewall, run: rimokon firewall --speakers " +
		strings.Join(s.names(), ","))
}

// stoppedEarly is for speakers that say they're stopped while they're to start, since seconds after they took it.
func (p *queuePlayer) stoppedEarly(l looked, since float64) {
	switch {
	case l.taken:
		p.takenOver()
	case p.on.length > 0 && p.on.length <= since && p.attempt.sent.Reached(): // over between two looks
		p.finished()
	case !p.converts(true):
		p.fail(p.unplayed(false))
	}
}

// takenOver is for speakers that play something else by now: that goes on, and ours is over.
func (p *queuePlayer) takenOver() {
	p.takeBack()
	p.set("stopped", "Something else was started on the speakers")
}

// refusedBy is why what it plays on didn't take a sound or a video.
func (t *tv) refusedBy(err error) error {
	if t.speakers == nil {
		return err
	}
	if errors.Is(err, device.ErrRefused) {
		return fmt.Errorf("The speakers refused the sound: %w", err)
	}
	return fmt.Errorf("The speakers didn't take the sound: %w", err)
}

// roomsIn is the file that has which speakers' groups are changed for a cast, until they're back.
func roomsIn(stateDir string) string { return filepath.Join(stateDir, "rooms.json") }
