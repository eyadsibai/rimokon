// Package bluetooth sends this computer's sound to a Bluetooth speaker, or to a TV that takes it, on
// Linux. It finds the device that a person named, pairs and connects it, and makes its output the default
// one. At the end it puts back what it changed, also after a crash (note.go, undo.go).
//
// It pairs with and connects to nothing else, and never switches the adapter on or takes a pairing away.
package bluetooth

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// Plan is what a person asked for.
type Plan struct {
	Name  string                             // the device's, as Bluetooth shows it, or its address; "" for the TV's own
	TV    TV                                 // has to be told to wait for a connection; nil when the person sees to that
	Limit func() (percent int, limited bool) // the loudest that it may start
}

// TV is one that takes sound over Bluetooth while it shows a screen of its own for that.
type TV interface {
	Label() string  // what the person calls it
	Screen() string // the screen's name
	// Showing is what's on the TV, which it turns on when it's off: "" when the TV doesn't say. open is
	// whether it shows the screen already.
	Showing(ctx context.Context) (was string, open bool, err error)
	Open(ctx context.Context) error
	Name(ctx context.Context) (string, error) // what it's called over Bluetooth
	Leave(ctx context.Context, was string) error
}

// Step is how far a route is.
type Step string

// The steps of a route, in their order; the first four may come again, or not at all.
const (
	Opening    Step = "opening"
	Looking    Step = "looking"
	Pairing    Step = "pairing"
	Connecting Step = "connecting"
	Playing    Step = "playing"
	Ending     Step = "ending"
	Ended      Step = "ended"
)

// State is a route as it is now.
type State struct {
	Step    Step
	Device  string // its name, once it's known
	Volume  int    // percent, once it plays there
	Message string // what a person has to do or to know; "" when it just plays
	Err     error  // why it ended by itself
}

// Route is this computer's sound on its way to one device.
type Route struct {
	plan  Plan
	sound Sound
	file  string
	pace  pace
	tell  func(State)
	stop  context.CancelCauseFunc
	done  chan struct{}

	// What only the route's own goroutine uses
	note  note
	letGo func() // the lock that the computer's sleep waits for

	mu    sync.Mutex
	state State
}

// Why a route ends other than by a fault.
var (
	errAsked = errors.New("somebody ended it")
	ErrSlept = errors.New("this computer went to sleep, and its sound goes where it went before")
)

// Already is a route that isn't needed: a person has chosen the device as this computer's output.
type Already struct{ Name string }

func (a *Already) Error() string {
	return "this computer's sound goes to " + a.Name + " already. Rimokon didn't choose it, and leaves it as it is"
}

// Start has this computer's sound go where plan says. file is for what has to be put back: nothing of a
// route before may be left in it (Undo). tell has every change of the state, on a goroutine of its own; it
// mustn't wait for the route.
func Start(plan Plan, sound Sound, file string, tell func(State)) *Route {
	return start(plan, sound, file, tell, asked())
}

func start(plan Plan, sound Sound, file string, tell func(State), p pace) *Route {
	ctx, stop := context.WithCancelCause(context.Background())
	r := &Route{plan: plan, sound: sound, file: file, pace: p, tell: tell, stop: stop, done: make(chan struct{}), letGo: func() {}}
	r.state = State{Step: Opening, Device: plan.Name}
	go r.run(ctx)
	return r
}

// End ends it. Done closes once everything is put back.
func (r *Route) End() { r.stop(errAsked) }

// Done is closed when nothing of the route is left.
func (r *Route) Done() <-chan struct{} { return r.done }

// State is how far it is.
func (r *Route) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

func (r *Route) say(step Step, message string, why error) {
	r.is(func(s *State) { s.Step, s.Message, s.Err = step, message, why })
}

// is changes the state, and tells it if that made a difference.
func (r *Route) is(change func(*State)) {
	r.mu.Lock()
	before := r.state
	change(&r.state)
	now := r.state
	r.mu.Unlock()
	if now.Step != before.Step || now.Device != before.Device || now.Volume != before.Volume || now.Message != before.Message {
		r.tell(now)
	}
}

func (r *Route) run(ctx context.Context) {
	defer close(r.done)
	why := r.play(ctx)
	if ctx.Err() != nil { // whatever broke then broke because of that
		if why = context.Cause(ctx); why == errAsked {
			why = nil
		}
	}
	if r.note.changed() {
		r.say(Ending, "putting this computer's sound back", nil)
	}
	if err := undo(r.note, r.sound, r.plan.TV, why == ErrSlept); err != nil {
		why = err
	} else if err := dropNote(r.file); err != nil {
		why = fmt.Errorf("couldn't remove the note of this computer's sound output: %w", err)
	}
	r.letGo()
	message := ""
	if why != nil {
		message = why.Error()
	}
	r.say(Ended, message, why)
}

// save notes what's about to be changed.
func (r *Route) save(change func(*note)) error {
	n := r.note
	change(&n)
	if err := n.save(r.file); err != nil {
		return err
	}
	r.note = n
	return nil
}

// play does it all, and returns when it has to end.
func (r *Route) play(ctx context.Context) error {
	radio, err := openRadio(ctx, r.plan.Name, func() { r.stop(ErrSlept) })
	if err != nil {
		return err
	}
	defer radio.Close()
	if err := radio.takesSound(ctx, r.pace); err != nil {
		return err
	}
	old, err := soundNow(ctx, r.sound)
	if err != nil {
		return err
	}
	if err := r.already(ctx, radio, old.sink); err != nil {
		return err
	}
	r.letGo = holdSleep()
	r.note = note{Boot: bootID(), Before: old.sink}
	name, err := r.prepare(ctx)
	if err != nil {
		return err
	}
	d, err := radio.find(ctx, name, r.pace, func() { r.say(Looking, r.lookingFor(name), nil) })
	if err != nil {
		return r.notFound(err)
	}
	r.is(func(s *State) { s.Device = d.shown() })
	if err := r.link(ctx, radio, d); err != nil {
		return err
	}
	percent, err := r.switchTo(ctx, radio, d, old)
	if err != nil {
		return err
	}
	now := there{percent: percent, muted: old.muted}
	r.plays(now)
	return r.watch(ctx, radio, d, now)
}

// there is this computer's sound on the device, as it is there or was last.
type there struct {
	percent   int
	muted     bool
	elsewhere bool // somebody has chosen another output on this computer since
}

// plays is the state once the sound goes to the device.
func (r *Route) plays(now there) {
	r.is(func(s *State) {
		s.Step, s.Volume, s.Message = Playing, now.percent, ""
		switch {
		case now.elsewhere:
			s.Message = "another sound output was chosen on this computer. " + s.Device + " stays connected until you end it"
		case now.muted:
			s.Message = "it's muted on this computer"
		}
	})
}

// already is the error for a device that a person has chosen as the output.
func (r *Route) already(ctx context.Context, radio *radio, sink string) error {
	if !overBluetooth(sink) {
		return nil
	}
	all, err := radio.devices(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(d device) bool { return strings.Contains(digits(sink), digits(d.address)) })
	if at < 0 {
		return nil
	}
	name := r.plan.Name
	if name == "" {
		name, _ = r.plan.TV.Name(ctx) // (a TV that's off isn't it)
	}
	if len(named(all[at:at+1], name)) == 0 {
		return nil
	}
	return &Already{all[at].shown()}
}

// prepare has the TV wait for a connection, and is the name to look for.
func (r *Route) prepare(ctx context.Context) (name string, err error) {
	tv := r.plan.TV
	if tv == nil {
		return r.plan.Name, nil
	}
	r.say(Opening, fmt.Sprintf("opening %s on %s", tv.Screen(), tv.Label()), nil)
	was, open, err := tv.Showing(ctx)
	if err != nil {
		return "", err
	}
	if !open {
		if err := r.save(func(n *note) { n.TV, n.Was = tv.Label(), was }); err != nil {
			return "", err
		}
		if err := tv.Open(ctx); err != nil {
			return "", err
		}
	}
	if r.plan.Name != "" {
		return r.plan.Name, nil
	}
	if name, err = tv.Name(ctx); err != nil || name == "" {
		return "", fmt.Errorf("%s didn't say what it's called over Bluetooth. Give the name that it shows in %s: %s", tv.Label(), tv.Screen(), ByName(tv.Label()))
	}
	return name, nil
}

func (r *Route) lookingFor(name string) string {
	if r.plan.TV != nil {
		return "looking for " + name + " over Bluetooth"
	}
	return "looking for " + name + " over Bluetooth. Put it into pairing mode now, if it isn't"
}

// notFound adds to a search's error what a person can do about a TV's.
func (r *Route) notFound(err error) error {
	var none *notThere
	if r.plan.TV == nil || !errors.As(err, &none) {
		return err
	}
	none.tv, none.screen, none.asked = r.plan.TV.Label(), r.plan.TV.Screen(), r.plan.Name != ""
	return none
}

// link pairs with the device, if it isn't yet, and connects its sound.
func (r *Route) link(ctx context.Context, radio *radio, d device) error {
	if r.plan.TV == nil && d.mayNot() {
		return errNoSpeaker(d)
	}
	// From here on a connection may put the new output before the others. It mustn't play before its volume is right
	if r.note.Before != "" {
		if err := r.sound.SetDefault(ctx, r.note.Before); err != nil {
			return errors.New("the sound server didn't keep its default output (pactl)")
		}
	}
	if !d.paired {
		r.say(Pairing, "pairing with "+d.shown()+". If it asks, allow this computer there", nil)
		if err := r.save(func(n *note) { n.Name, n.Address, n.Link = d.shown(), d.address, wholeDevice }); err != nil {
			return err
		}
		if err := radio.pair(ctx, d, r.pace); err != nil {
			return err
		}
	}
	r.say(Connecting, "connecting to "+d.shown(), nil)
	sinks, err := r.sound.Sinks(ctx)
	if err != nil {
		return err
	}
	link := r.note.Link
	out, there := output(sinks, d.address)
	switch {
	case link != "": // just paired, by this
	case there && d.connected:
	case d.connected:
		link = onlySound
	default:
		link = wholeDevice
	}
	var stay []string
	if there {
		if stay, err = on(ctx, r.sound, out); err != nil {
			return err
		}
	}
	if err := r.save(func(n *note) { n.Name, n.Address, n.Link, n.Stay = d.shown(), d.address, link, stay }); err != nil {
		return err
	}
	return radio.connect(ctx, d, r.pace)
}

// switchTo has the sound go to the connected device, no louder than it was and may be.
func (r *Route) switchTo(ctx context.Context, radio *radio, d device, old before) (percent int, err error) {
	sink, err := r.awaitOutput(ctx, radio, d)
	if err != nil {
		return 0, err
	}
	most := math.MaxInt
	if old.sink != "" {
		most = old.percent
	}
	return r.give(ctx, sink, old.sink, most, old.muted)
}

// give makes the device's output the default one, and moves there what plays on the one before: once it's no
// louder than most and than the limit, and muted if this computer is.
func (r *Route) give(ctx context.Context, sink, from string, most int, muted bool) (percent int, err error) {
	if r.plan.Limit != nil {
		if limit, limited := r.plan.Limit(); limited {
			most = min(most, limit)
		}
	}
	if _, err = quiet(ctx, r.sound, sink, most); err != nil {
		return 0, err
	}
	// A device may tell its own volume right after it has connected
	if percent, err = r.settled(ctx, sink, most); err != nil {
		return 0, err
	}
	is, err := r.sound.Muted(ctx, sink)
	if err != nil {
		return 0, err
	}
	mute := muted && !is
	if err := r.save(func(n *note) { n.Taken, n.Muted = true, n.Muted || mute }); err != nil {
		return 0, err
	}
	if mute {
		if err := r.sound.Mute(ctx, sink, true); err != nil {
			return 0, err
		}
	}
	if err := take(ctx, r.sound, sink, from); err != nil {
		return 0, err
	}
	return r.settled(ctx, sink, most) // or once it has something to play
}

// settled looks at the volume again a moment later.
func (r *Route) settled(ctx context.Context, sink string, most int) (percent int, err error) {
	if !pause(ctx, r.pace.settle) {
		return 0, ctx.Err()
	}
	return quiet(ctx, r.sound, sink, most)
}

// awaitOutput waits for the sound server's output for a device that has just connected.
func (r *Route) awaitOutput(ctx context.Context, radio *radio, d device) (string, error) {
	for end := time.Now().Add(r.pace.output); ; {
		sinks, err := r.sound.Sinks(ctx)
		if err != nil {
			return "", err
		}
		if out, there := output(sinks, d.address); there {
			return out.Name, nil
		}
		if time.Now().After(end) {
			now, known, err := radio.now(ctx, d)
			if err == nil && (!known || !now.connected) {
				return "", errWentAway(d)
			}
			return "", fmt.Errorf("%s is connected, but this computer's sound server has no output for it. Look at it in the computer's sound settings, then try again", d.called())
		}
		if !pause(ctx, r.pace.look) {
			return "", ctx.Err()
		}
	}
}

// watch returns when the sound can't go to the device any more.
func (r *Route) watch(ctx context.Context, radio *radio, d device, now there) error {
	// Without BlueZ's word, a look finds it a moment later
	_ = radio.watch(ctx, d)
	looks := time.NewTicker(r.pace.watch)
	defer looks.Stop()
	for {
		lost := false
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-radio.lost:
			lost = true
		case <-looks.C:
		}
		sink, err := r.sound.DefaultSink(ctx)
		if err != nil && !lost {
			continue // the sound server is being restarted, say
		}
		sinks, err := r.sound.Sinks(ctx)
		if err != nil && !lost {
			continue
		}
		out, listed := output(sinks, d.address)
		if listed && sink != "" {
			now.elsewhere = sink != out.Name
		}
		if lost || !listed {
			if now, err = r.comesBack(ctx, radio, d, now); err != nil {
				return err
			}
			continue
		}
		percent, err := r.sound.Volume(ctx, out.Name)
		if err != nil {
			continue
		}
		now.percent = percent // as the person has it
		now.muted, _ = r.sound.Muted(ctx, out.Name)
		r.plays(now)
	}
}

// comesBack waits for a device whose connection was lost: BlueZ connects one that was only out of reach
// for a moment again by itself. The sound goes where it went before meanwhile, and the device gets it again
// unless somebody has chosen another output.
func (r *Route) comesBack(ctx context.Context, radio *radio, d device, last there) (there, error) {
	// Chosen, it keeps the sound when the device comes back: that may be at full volume
	rest := r.note.Before
	if !last.elsewhere && rest != "" && r.sound.SetDefault(ctx, rest) != nil {
		rest = ""
	}
	r.say(Connecting, "lost the connection to "+d.shown()+". Waiting for it to come back", nil)
	for end := time.Now().Add(r.pace.back); time.Now().Before(end); {
		if sinks, err := r.sound.Sinks(ctx); err == nil && !last.elsewhere && !has(sinks, rest) { // it has gone too
			rest = r.chosenNow(ctx)
		}
		if !pause(ctx, r.pace.look) {
			return last, ctx.Err()
		}
		now, _, err := radio.now(ctx, d)
		if err != nil || !now.connected {
			continue
		}
		sinks, err := r.sound.Sinks(ctx)
		if err != nil {
			continue
		}
		out, listed := output(sinks, d.address)
		if !listed {
			continue
		}
		sink, err := r.sound.DefaultSink(ctx)
		if err != nil {
			continue
		}
		if last.elsewhere = last.elsewhere || sink != rest && sink != out.Name && has(sinks, rest); last.elsewhere {
			last.percent, err = quiet(ctx, r.sound, out.Name, last.percent)
		} else {
			last.percent, err = r.give(ctx, out.Name, rest, last.percent, last.muted)
		}
		if err != nil {
			return last, err
		}
		r.plays(last)
		return last, nil
	}
	return last, errWentAway(d)
}

// chosenNow makes what the sound server has taken for its default output one that's chosen, and says which; "" for none.
func (r *Route) chosenNow(ctx context.Context) string {
	now, err := r.sound.DefaultSink(ctx)
	if err != nil || r.sound.SetDefault(ctx, now) != nil {
		return ""
	}
	return now
}

func errWentAway(d device) error {
	return fmt.Errorf("the Bluetooth connection to %s ended. This computer's sound doesn't go there any more", d.called())
}

// pace is how long a route waits for what.
type pace struct {
	look    time.Duration // between two looks at what's there
	search  time.Duration // for a device that isn't paired
	twins   time.Duration // after it was heard, for another of its name
	pair    time.Duration // somebody may have to allow it on the device
	connect time.Duration
	output  time.Duration // for the sound server's output of a connected device
	settle  time.Duration
	watch   time.Duration // between two looks while it plays
	back    time.Duration // for a device that was lost
	sound   time.Duration // for the sound server to take part in Bluetooth, which it does a moment after it's switched on
}

var usual = pace{look: 500 * time.Millisecond, search: time.Minute, twins: 3 * time.Second, pair: time.Minute, connect: 30 * time.Second,
	output: 15 * time.Second, settle: 300 * time.Millisecond, watch: 5 * time.Second, back: 20 * time.Second, sound: 3 * time.Second}

// asked is the usual pace, or a test's: so much of it.
func asked() pace {
	part, err := strconv.ParseFloat(os.Getenv(naming.Variable("RIMOKON_TEST_BLUETOOTH_PACE")), 64)
	if err != nil || part <= 0 {
		return usual
	}
	of := func(d time.Duration) time.Duration { return time.Duration(float64(d) * part) }
	return pace{of(usual.look), of(usual.search), of(usual.twins), of(usual.pair), of(usual.connect), of(usual.output), of(usual.settle),
		of(usual.watch), of(usual.back), of(usual.sound)}
}
