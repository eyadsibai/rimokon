package caster

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster/rooms"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// A cast to speakers (#139) is a queue that plays, as sound only, in all the rooms that were named, in place of one TV.
// A group of them acts as one player (speakerScreen). How their groups change for it, and go back, is rooms.House's.

// viaSpeakers is how such a queue gets there, where a TV's is dlna or chromecast.
const viaSpeakers = "speakers"

// speakers are the ones that a queue plays on.
type speakers struct {
	named []speaker
	all   bool   // all that are set up, but for those that are off
	yes   string // to what somebody has said yes: the Key of a rooms.Preview, or rooms.Anything
}

// speaker is one of them. The settings have the one with a name; one without is at an address that somebody gave.
type speaker struct{ name, kind, host string }

func (s *speakers) names() []string {
	names := []string{}
	for _, one := range s.named {
		names = append(names, cmp.Or(one.name, one.host))
	}
	return names
}

// id tells them from any others, and from every TV's address. In whichever order they were named, they're the same ones.
func (s *speakers) id() string {
	return viaSpeakers + ":" + strings.Join(slices.Sorted(slices.Values(s.names())), ",")
}

func (s *speakers) agreed(yes string) *speakers {
	also := *s
	also.yes = yes
	return &also
}

// key is what was said yes to, for the next time: a yes to anything was only for the change that came then.
func (s *speakers) key() string {
	if s.yes == rooms.Anything {
		return ""
	}
	return s.yes
}

// object is how a command and the queue's file have them.
func (s *speakers) object() *jsonv.Object {
	named := []any{}
	for _, one := range s.named {
		if one.name != "" {
			named = append(named, jsonv.NewObject().Set("name", one.name))
		} else {
			named = append(named, jsonv.NewObject().Set("kind", one.kind).Set("host", one.host))
		}
	}
	return jsonv.NewObject().Set("named", named).Set("all", s.all)
}

// speakersOf reads that: nil for none.
func speakersOf(v any) *speakers {
	o := jsonv.AsObject(v)
	s := &speakers{all: o.Get("all") == true}
	for _, x := range listed(o.Get("named")) {
		x := jsonv.AsObject(x)
		if one := (speaker{text(x.Get("name")), text(x.Get("kind")), text(x.Get("host"))}); one.name != "" || one.host != "" {
			s.named = append(s.named, one)
		}
	}
	if len(s.named) == 0 {
		return nil
	}
	return s
}

// casts is whether speakers of a kind can play what's cast.
func casts(kind device.SpeakerKind) bool { return kind.Casts != nil }

const wantsSpeakers = "--speakers takes the speakers' names, with commas between them: --speakers kitchen,bath"

// chosen are the speakers of --speakers, or of --all-speakers when that's nil.
func chosen(names *string) (*speakers, error) {
	settings, err := config.Settings()
	if err != nil {
		return nil, err
	}
	s := &speakers{all: names == nil}
	which := device.SpeakerBrands(casts)
	if s.all {
		known, lines := config.Speakers(settings)
		for _, name := range known {
			if c, ok := device.SpeakerOf(lines[name]); ok && casts(device.AboutSpeaker(c.Kind)) {
				s.named = append(s.named, speaker{name: name})
			}
		}
		switch {
		case len(known) == 0:
			return nil, errors.New("no speakers are set up yet; run: rimokon setup")
		case len(s.named) == 0:
			return nil, exitcode.Wrong("none of the speakers that are set up can play this: a cast plays on %s speakers", which)
		}
		return s, nil
	}
	for _, word := range strings.Split(*names, ",") {
		if word = textfmt.Strip(word); word == "" {
			continue
		}
		line, err := config.ResolveSpeaker(word, nil, settings, false)
		if err != nil {
			return nil, err
		}
		c, ok := device.SpeakerOf(line)
		called := cmp.Or(line.Value("name"), line.Value("host"))
		switch {
		case !ok:
			return nil, fmt.Errorf("speaker '%s' has no address; set host in its [speaker.%s] table", called, called)
		case !casts(device.AboutSpeaker(c.Kind)):
			return nil, exitcode.Wrong("Rimokon can't play this on %s: a cast plays on %s speakers", called, which)
		}
		one := speaker{name: c.Name}
		if c.Name == "" {
			one = speaker{kind: c.Kind, host: c.Host}
		}
		if !slices.Contains(s.named, one) {
			s.named = append(s.named, one)
		}
	}
	if len(s.named) == 0 {
		return nil, exitcode.Wrong(wantsSpeakers)
	}
	return s, nil
}

// speakersInstead is what to do in a home without a TV that has speakers which play a cast, nil in any other.
func speakersInstead() error {
	settings, err := config.Settings()
	if err != nil {
		return nil
	}
	if tvs, _ := config.TVs(settings); len(tvs) > 0 {
		return nil
	}
	s, err := chosen(nil)
	if err != nil {
		return nil
	}
	return errors.New("no TV is set up yet. To hear it on speakers, run: rimokon cast --speakers " + strings.Join(s.names(), ",") + " <file>")
}

// wish is what that means by the settings of now: since it was asked for, a speaker may have another address, or be gone.
func (s *speakers) wish() (rooms.Wish, error) {
	settings, err := config.Settings()
	if err != nil {
		return rooms.Wish{}, err
	}
	w := rooms.Wish{All: s.all, Yes: s.yes}
	known, lines := config.Speakers(settings)
	for _, name := range known {
		if c, ok := device.SpeakerOf(lines[name]); ok {
			w.Known = append(w.Known, c)
		}
	}
	for _, one := range s.named {
		if one.name == "" {
			w.Named = append(w.Named, device.SpeakerConfig{Kind: one.kind, Host: one.host, Given: true})
			continue
		}
		c, ok := device.SpeakerOf(lines[one.name])
		if ok && casts(device.AboutSpeaker(c.Kind)) {
			w.Named = append(w.Named, c)
		} else if !s.all {
			return w, errors.New("the speaker " + one.name + " isn't in the settings any more; run: rimokon setup")
		}
	}
	if len(w.Named) == 0 {
		return w, errors.New("none of these speakers is in the settings any more; run: rimokon setup")
	}
	return w, nil
}

// formats are the files that they all play as they are.
func (s *speakers) formats() *device.SpeakerFormats {
	w, err := s.wish()
	if err != nil {
		return &device.SpeakerFormats{} // none: whatever comes next says why
	}
	return device.AboutSpeaker(w.Named[0].Kind).Casts // (they're all of one kind: a system has no other)
}

// ---------- asking first ----------

// asksWait is how long the speakers may take to say what would change.
const asksWait = 20 * time.Second

// startsAgain are the commands that start a queue where it was.
var startsAgain = []string{"resume", "toggle", "next", "prev", "jump", "restart"}

// asksFirst is the answer to a command that would change something in the speakers that nobody has said yes to, or that
// can't work with them. Nothing has been stopped or changed by then. nil has the command done.
func (s *Service) asksFirst(cmd string, opts *jsonv.Object) *jsonv.Object {
	st := s.last.Load()
	to := speakersOf(opts.Get("speakers"))
	rests := !active(st.doing()) || st.waits
	switch {
	case to != nil && cmd == "add" && !rests && st.group == nil && st.Via != byBluetooth: // it's for the queue that plays
		return nil
	case to != nil:
	case st.speakers != nil && rests && slices.Contains(startsAgain, cmd):
		to = st.speakers
	default:
		return nil
	}
	if yes := text(opts.Get("yes")); yes != "" {
		to = to.agreed(yes)
	}
	preview, err := s.previews(to)
	switch {
	case err != nil:
		return jsonv.NewObject().Set("error", err.Error())
	case preview.Allowed(to.yes):
		return nil
	}
	return jsonv.NewObject().Set("error", (&rooms.Asks{Preview: preview}).Error()).Set("asks", asObject(preview))
}

// previews asks the speakers, while the player goes on with what it does.
func (s *Service) previews(to *speakers) (*rooms.Preview, error) {
	p, ok := s.player.(*queuePlayer)
	if !ok || p.house == nil {
		return nil, errors.New("this cast can't play on speakers")
	}
	ctx, cancel := context.WithTimeout(context.Background(), asksWait)
	defer cancel()
	return p.previews(ctx, to)
}

// preview is the answer to rimokon cast speakers.
func (s *Service) preview(opts *jsonv.Object) *jsonv.Object {
	to := speakersOf(opts.Get("speakers"))
	if to == nil {
		return jsonv.NewObject().Set("error", "something is missing from that command; see: rimokon cast --help")
	}
	preview, err := s.previews(to)
	if err != nil {
		return jsonv.NewObject().Set("error", err.Error())
	}
	return jsonv.NewObject().Set("ok", true).Set("preview", asObject(preview))
}

// asObject is a preview with its sentences, for whoever asks somebody about it.
func asObject(p *rooms.Preview) *jsonv.Object {
	return jsonv.AsObject(asAnswer(p)).Set("lines", anys(p.Lines()))
}

// asAnswer is a struct as an answer has it. None of these has anything in it that couldn't be written.
func asAnswer(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	answer, _ := jsonv.LoadText(data)
	return answer
}

// volume is the answer to rimokon cast vol: how loud each of the cast's speakers is, once all have changed it as they're asked.
func (s *Service) volume(opts *jsonv.Object) *jsonv.Object {
	st := s.last.Load()
	switch {
	case !active(st.doing()) || st.waits:
		return jsonv.NewObject().Set("error", "nothing is playing")
	case st.Via == byBluetooth:
		return jsonv.NewObject().Set("error", "the sound goes over Bluetooth now: this computer's volume keys turn it up and down")
	case st.speakers == nil:
		return jsonv.NewObject().Set("error", "this cast isn't on speakers; for a TV's volume, run: rimokon -t NAME vol")
	case st.rooms == nil:
		return jsonv.NewObject().Set("error", "the speakers don't play together yet; try again")
	}
	var change *device.VolumeChange
	if opts.Has("to") || opts.Has("step") {
		change = &device.VolumeChange{To: int(number(opts.Get("to"))), Step: int(number(opts.Get("step")))}
	}
	ctx, cancel := context.WithTimeout(context.Background(), asksWait)
	defer cancel()
	levels, err := st.rooms.Volumes(ctx, change)
	if err != nil {
		return jsonv.NewObject().Set("error", err.Error())
	}
	return jsonv.NewObject().Set("ok", true).Set("speakers", asAnswer(levels))
}
