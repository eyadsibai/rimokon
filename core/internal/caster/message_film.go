package caster

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// With no service we reserve its lock as test-screen does. With a service,
// only its action goroutine can interrupt playback. Never start, replace or
// quit a service to show a message.
type messageSlot struct {
	dir, token string
	url        string // the message's own, once it's on its way to the TV
	target     MessageTarget
	over, film bool // film: it holds one, paused
	waited     bool // a film waited before the message, so there's none of it on the TV to hold
}

const (
	messageCheck   = "message-check"
	messageHold    = "message-hold"
	messageReturn  = "message-return"
	messageTimeout = "message-timeout"
)

var (
	errMessageResume = errors.New("couldn't resume the film; it is paused at its place. Try rimokon cast resume")
	errMessageOff    = errors.New("the TV or its picture was turned off, so the film stays paused at its place. To play on: rimokon cast resume")
)

// unsure is for a TV that's asked about the message at its end, and doesn't say whether it still has it.
func (m *messageSlot) unsure() error {
	return m.stays("the TV doesn't say whether the message is still on it", "If it is, end it with the TV's remote")
}

// stays is an error for a message that may stay on the TV: why, and what to do about it. A film that it holds waits then.
func (m *messageSlot) stays(why, todo string) error {
	if m.film {
		return errors.New(why + ", so the film stays paused at its place. To play on: rimokon cast resume")
	}
	return errors.New(why + ". " + todo)
}

func reserveMessage(dir string, t MessageTarget, over bool) (*messageSlot, func(), error) {
	slot := &messageSlot{dir: dir, target: t, over: over}
	unlock, err := (&Service{dir: dir}).claim(0)
	if err == nil {
		noteForeground(dir)
		return slot, unlock, nil
	}
	if !errors.Is(err, errAnother) {
		return nil, nil, errors.New("another casting session is using the TV")
	}
	slot.token = secret(18)
	st, err := slot.send(messageCheck)
	if err != nil {
		return nil, nil, err
	}
	slot.waited = st.Get("waiting") == true
	return slot, func() {}, nil
}

// send gives the caster a command. more are options of the command's own, each of them true.
func (m *messageSlot) send(cmd string, more ...string) (*jsonv.Object, error) {
	c, err := connect(m.dir, time.Second)
	if err != nil || c == nil {
		return nil, errors.New("lost the caster connection")
	}
	end := time.Now().Add(20 * time.Second)
	c.SetDeadline(end)
	opts := jsonv.NewObject().Set("name", m.target.Name).Set("host", m.target.Host).Set("cast", m.target.Cast).Set("over", m.over).Set("token", m.token).Set("url", m.url).Set("by", int(end.UnixMilli()))
	for _, option := range more {
		opts.Set(option, true)
	}
	reply, err := ask(c, request(cmd, nil, opts))
	if err != nil || !jsonv.Truthy(reply.Get("ok")) {
		if problem := text(reply.Get("error")); strings.HasPrefix(problem, "message: ") {
			return nil, errors.New(strings.TrimPrefix(problem, "message: "))
		}
		return nil, errors.New("the caster didn't confirm the request; check rimokon cast status")
	}
	return jsonv.AsObject(reply.Get("state")), nil
}

func (m *messageSlot) begin() error {
	if m.token == "" {
		return nil
	}
	st, err := m.send(messageHold)
	if err != nil {
		return err
	}
	m.film = st.Get("waiting") == true && !m.waited
	return nil
}

// finish has the film go on if resume. With off it's told that the TV has been turned off, which the film
// would turn on again: then it stays paused.
func (m *messageSlot) finish(resume, off bool) error {
	if m.token == "" {
		return nil
	}
	var how []string
	if resume {
		how = append(how, "resume")
	}
	if off {
		how = append(how, "off")
	}
	st, err := m.send(messageReturn, how...)
	if err != nil {
		return err
	}
	if !resume || !m.film {
		return nil
	}
	end := time.Now().Add(60 * time.Second)
	for text(st.Get("state")) == "preparing" || text(st.Get("state")) == "starting" {
		if time.Now().After(end) {
			if _, err = m.send(messageTimeout); err != nil {
				return err
			}
			return errMessageResume
		}
		time.Sleep(200 * time.Millisecond)
		st, err = m.send("status")
		if err != nil {
			return err
		}
	}
	if text(st.Get("message")) == errMessageResume.Error() {
		return errMessageResume
	}
	return nil
}

// Rendering can take seconds. A second play of even the very same file
// must not inherit permission to interrupt the first one.
type checkedFilm struct {
	token   string
	attempt *attempt
}

// A hold belongs to exactly one request.
type heldFilm struct {
	name              string
	token             string
	on                queueOn
	at                float64
	jump              queueAsked // one that waits
	playing, resuming bool
}

func (s *Service) filmCommand(cmd string, o *jsonv.Object) error {
	p, ok := s.player.(*queuePlayer)
	if !ok || text(o.Get("token")) == "" || float64(time.Now().UnixMilli()) >= number(o.Get("by")) {
		return refusal("message: can't reach the current caster in time")
	}
	id := text(o.Get("token"))
	if cmd == messageReturn || cmd == messageTimeout {
		f := s.film
		if f == nil || f.token != id {
			return nil
		}
		if cmd == messageTimeout {
			if f.resuming {
				s.filmFailed(p, errMessageResume)
			}
			return nil
		}
		if f.resuming {
			return nil
		}
		if !f.playing || o.Get("resume") != true {
			s.film = nil
			return nil
		}
		if o.Get("off") == true {
			s.filmFailed(p, errMessageOff)
			return refusal("message: " + errMessageOff.Error())
		}
		f.resuming = true
		// getReady takes a copy of the item during this command. A later
		// manual resume may wake the TV even if this automatic one fails.
		it := p.current()
		it.afterMessage = f.resuming
		defer func() { it.afterMessage = false }()
		if url := text(o.Get("url")); url != "" { // the TV may still be ending it
			p.finder.turns.at(p.tv.host).gave.add(url, fileToken(url))
		}
		if err := p.Do("resume", nil, nil); err != nil {
			s.filmFailed(p, errMessageResume)
			return refusal("message: " + errMessageResume.Error())
		}
		return nil
	}
	if cmd == messageHold {
		checked := s.checked
		s.checked = checkedFilm{}
		if checked.token != id || checked.attempt != p.attempt {
			return refusal("message: playback changed while preparing the message; leaving the TV alone")
		}
	} else {
		s.checked = checkedFilm{token: id, attempt: p.attempt}
	}
	if b := p.blue.on; b != nil && !b.over() && b.to.tv != "" && b.to.tv == text(o.Get("name")) {
		return refusal("message: this computer's sound plays on that TV over Bluetooth, and a message would end it. End it first: rimokon cast stop")
	}
	if st := p.Status(); p.blue.on != nil || !active(st.doing()) || p.asked.waits { // nothing of ours is on the TV (sound over Bluetooth is on no other)
		// Even an idle service may get a new play command while the
		// message has its port. Give it a way to end this message first.
		if cmd == messageHold {
			s.film = &heldFilm{name: text(o.Get("name")), token: id}
		}
		return nil
	}
	if p.group != nil {
		return refusal("message: a broadcast is playing; --over would interrupt the other TVs. End the broadcast first")
	}
	if p.tv.speakers != nil {
		return refusal("message: a cast plays on the speakers; a message can't be shown until it has ended")
	}
	if p.tv.host != text(o.Get("host")) || p.tv.cast() != (o.Get("cast") == true) {
		return refusal("message: a film is playing on another TV; a message can't be shown until it has ended")
	}
	if what := p.neverHeld(); what != "" {
		return refusal("message: what's playing is " + what + " and can't be paused for a message. To end it: rimokon cast stop")
	}
	if o.Get("over") != true {
		return refusal("message: a cast is active; use --over to pause it while showing the message")
	}
	if p.state != "playing" && p.state != "paused" || p.attempt == nil || p.attempt.video == nil || !p.positionTrusted() {
		return refusal("message: wait for a film that can be resumed before using --over")
	}
	if cmd == messageCheck {
		return nil
	}
	if !p.stillOurFilm() {
		return refusal("message: couldn't confirm the film on the TV; leaving it alone")
	}
	playing := p.state == "playing"
	if err := p.Do("pause", nil, nil); err != nil {
		return err
	}
	if now := p.tv.screen.look(); now.taken || now.state != "PAUSED_PLAYBACK" {
		if !now.taken && now.state == "PLAYING" {
			p.set("playing", "")
		}
		return refusal("message: the TV didn't confirm the pause; leaving the film alone")
	}
	// Save the confirmed place, just as stop does. The TV is about to
	// receive another load, so its position no longer belongs to the film.
	p.savePosition()
	s.film = &heldFilm{name: text(o.Get("name")), token: id, playing: playing, on: p.on, at: p.sure(), jump: p.asked}
	p.takeBack()
	p.asked.waits = true
	p.saveQueue()
	return nil
}

// neverHeld is what a video is that no message can go over, however long somebody waits: it has no place to go on
// from, or Rimokon doesn't bring it back there. "" for any other, also for one that isn't known yet.
func (p *queuePlayer) neverHeld() string {
	switch {
	case p.attempt != nil && p.attempt.video.live():
		return "live"
	case p.on.mode == "app":
		return "in the TV's own YouTube app"
	}
	return ""
}

func (p *queuePlayer) stillOurFilm() bool {
	screen := bare(p.tv.screen)
	if d, ok := screen.(*dlnaScreen); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		uri, err := d.p.MediaURI(ctx)
		if err != nil || uri == "" {
			return false
		}
		a := p.attempt
		if a.video.remote != "" {
			return uri == a.video.remote
		}
		if a.sent == nil {
			return false
		}
		if a.sent.Convert != nil {
			return strings.HasPrefix(uri, a.base+"/stream/"+a.sent.token+"/")
		}
		return uri == a.base+a.sent.FilePath()
	}
	// Cast's status checks the expected receiver and content ID.
	l := screen.look()
	return !l.taken && (l.state == "PLAYING" || l.state == "PAUSED_PLAYBACK")
}

// filmFailed leaves the film paused at its place, and says why it didn't go on.
func (s *Service) filmFailed(p *queuePlayer, why error) {
	f := s.film
	s.film = nil
	p.takeBack()
	p.set("paused", why.Error())
	p.on = f.on
	p.pos.goesTo(f.at)
	p.asked.pending, p.asked.jumps = f.jump.pending, f.jump.jumps
	p.asked.waits = true
	p.saveQueue()
}

// Called only on the service's action goroutine, before a status goes out.
func (s *Service) checkFilm() {
	if s.checked.attempt != nil {
		if p, ok := s.player.(*queuePlayer); !ok || s.checked.attempt != p.attempt {
			s.checked = checkedFilm{}
		}
	}
	if s.film == nil || !s.film.resuming {
		return
	}
	p := s.player.(*queuePlayer)
	switch p.state {
	case "error", "stopped", "finished":
		s.filmFailed(p, errMessageResume)
	case "playing":
		s.film = nil
	}
}
