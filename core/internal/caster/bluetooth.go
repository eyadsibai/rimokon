package caster

import (
	"cmp"
	"crypto/rand"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eyadsibai/rimokon/core/internal/bluetooth"
	"github.com/eyadsibai/rimokon/core/internal/py"
	tvscreen "github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// This computer's sound over Bluetooth, in the service (internal/bluetooth does it). It takes the queue's
// place, as a broadcast does: the queue waits, stopped, until something is played or added.

// byBluetooth is how the sound goes there, for status: its mode, its via, and the field with the rest.
const byBluetooth = "bluetooth"

// bluetoothAlready is the step, in that field, of a device that a person has chosen for this computer's sound.
const bluetoothAlready = "already"

// queueBluetooth is the player's part in it.
type queueBluetooth struct {
	on   *bluetoothCast // nil for none
	file string         // what has to be put back at its end
	left *putBack       // what a service that was killed has left; nil for nothing
}

// bluetoothCast is one device that gets the sound. One that has ended by itself stays, for status, until the
// next command.
type bluetoothCast struct {
	to    bluetoothTarget
	id    string // for the command that waits for it
	route *bluetooth.Route
	now   bluetooth.State
}

// bluetoothTarget is what a command asks for: the device's name, or the TV that takes the sound, or both.
type bluetoothTarget struct{ name, tv string }

// putBack is the undoing of what was left, which takes a moment.
type putBack struct {
	done chan struct{}
	err  error // once it's done
}

func (b *putBack) failed() bool {
	if b == nil {
		return false
	}
	select {
	case <-b.done:
		return b.err != nil
	default:
		return false
	}
}

func (b *bluetoothCast) over() bool { return b.now.Step == bluetooth.Ended }

// does is whether the sound is on its way there, or plays there. It doesn't once it ends, nor when the person has
// chosen another output.
func (b *bluetoothCast) does() bool {
	now := b.route.State()
	return now.Step != bluetooth.Ending && now.Step != bluetooth.Ended && !now.Elsewhere
}

func bluetoothNote(stateDir string) string { return filepath.Join(stateDir, "bluetooth.json") }

// soundLeft is the device that a service that was killed may have left playing this computer's sound.
func soundLeft(stateDir string) (name string, left bool) {
	return bluetooth.Left(bluetoothNote(stateDir))
}

const (
	onlyStops        = refusal("this computer's sound over Bluetooth can only be stopped: rimokon cast stop. To pause it, pause what plays here")
	stillPuttingBack = refusal("this computer's sound is still being put back; see: rimokon cast status")
)

// bluetoothEndWait is how long this computer's sound may take to come back when the service is ending: it's
// killed about a second later (client.stop).
const bluetoothEndWait = 7 * time.Second

// overBluetooth does a command that's for the sound over Bluetooth, or starts it. done is false for what's
// the queue's or a broadcast's.
func (p *queuePlayer) overBluetooth(cmd string, opts *py.Object) (done bool, err error) {
	asked := py.AsObject(opts.Get(byBluetooth))
	if b := p.blue.on; b != nil && b.over() { // why it ended has been seen
		p.blue.on = nil
		if cmd == "resume" || cmd == "toggle" {
			return true, p.startBluetooth(b.to)
		}
	}
	b := p.blue.on
	switch {
	case cmd == "play" && asked != nil:
		return true, p.startBluetooth(bluetoothTarget{text(asked.Get("name")), text(asked.Get("tv"))})
	case cmd == "stop" && asked != nil && (b == nil || b.id != text(asked.Get("id"))): // for one that's gone
		return true, nil
	case cmd == "stop" && b != nil:
		return true, p.endBluetooth(p.pace.command)
	case cmd == "stop":
		if err := p.leftPutBack(p.pace.command); err != nil {
			p.stopQueue()
			return true, err
		}
		return false, nil
	case b == nil:
		return false, nil
	case cmd == "play" || cmd == "add" || cmd == "clear": // the queue takes over
		if err := p.endBluetooth(p.pace.command); err != nil {
			p.note = err.Error()
		}
		return false, nil
	}
	return true, onlyStops
}

func (p *queuePlayer) startBluetooth(to bluetoothTarget) error {
	if b := p.blue.on; b != nil && b.to == to && b.does() {
		return nil
	}
	plan := bluetooth.Plan{Name: to.name, Limit: bluetoothLimit(to.tv)}
	if to.tv != "" {
		if plan.TV = bluetoothTVOf(to.tv); plan.TV == nil {
			return refusal(to.tv + " has no screen of its own for sound over Bluetooth")
		}
	}
	// One route at a time: each notes how this computer's sound was
	if err := errors.Join(p.endBluetooth(p.pace.command), p.leftPutBack(p.pace.command)); err != nil {
		return refusal(err.Error())
	}
	p.stopQueue()
	b := &bluetoothCast{to: to, id: rand.Text(), now: bluetooth.State{Step: bluetooth.Opening, Device: textfmt.Printable(to.name)}}
	p.blue.on = b
	b.route = bluetooth.Start(plan, tvscreen.Pactl{}, p.blue.file, func(now bluetooth.State) {
		p.post(byBluetooth, func() { p.bluetoothIs(b, now) })
	})
	return nil
}

// bluetoothIs has the route's news. The log gets its steps, never a device's name.
func (p *queuePlayer) bluetoothIs(b *bluetoothCast, now bluetooth.State) {
	if p.blue.on != b {
		return // it was ended, or another has its place
	}
	if now.Step != b.now.Step {
		level := "INFO"
		if now.Err != nil {
			level = "WARN"
		}
		rimokonlog.LogSafe("cast", level, "this computer's sound over Bluetooth: "+string(now.Step), "")
	}
	b.now = now
}

// endBluetooth ends it, and waits until this computer has its sound back. An error is that it hasn't.
func (p *queuePlayer) endBluetooth(limit time.Duration) error {
	b := p.blue.on
	if b == nil {
		return nil
	}
	b.route.End()
	select {
	case <-b.route.Done():
	case <-time.After(limit):
		return stillPuttingBack
	}
	p.blue.on = nil
	rimokonlog.LogSafe("cast", "INFO", "this computer's sound over Bluetooth: stopped", "")
	if _, left := bluetooth.Left(p.blue.file); left { // it's tried again at the next stop
		return refusal(b.route.State().Message)
	}
	return nil
}

// putsSoundBack begins to undo what a service that was killed has left, if it has. The player goes on meanwhile.
func (p *queuePlayer) putsSoundBack() {
	if p.blue.file == "" {
		return
	}
	if _, left := bluetooth.Left(p.blue.file); !left {
		return
	}
	back := &putBack{done: make(chan struct{})}
	p.blue.left = back
	go func() {
		defer close(back.done)
		if back.err = bluetooth.Undo(p.blue.file, tvscreen.Pactl{}, bluetoothTVOf); back.err != nil {
			rimokonlog.LogSafe("cast", "WARN", "couldn't put this computer's sound back after Bluetooth", "")
		}
	}()
}

// leftPutBack waits until that's undone, and tries it again if it couldn't be before.
func (p *queuePlayer) leftPutBack(limit time.Duration) error {
	if p.blue.left.failed() {
		p.blue.left = nil
	}
	if p.blue.left == nil {
		p.putsSoundBack()
	}
	back := p.blue.left
	if back == nil {
		return nil
	}
	select {
	case <-back.done:
	case <-time.After(limit):
		return stillPuttingBack
	}
	p.blue.left = nil
	if back.err != nil {
		return refusal(back.err.Error())
	}
	return nil
}

// stopQueue stops what the queue or a broadcast plays, for what takes its place. The queue stays, for later.
func (p *queuePlayer) stopQueue() {
	p.endBroadcast(p.pace.command)
	p.savePosition()
	p.halt()
	if p.state = "idle"; len(p.items) > 0 {
		p.state = "stopped"
	}
	p.rests()
	p.message = ""
	if p.asked.waits { // no longer: it's as one that was stopped
		p.asked.waits = false
		p.saveQueue()
	}
}

func (b *bluetoothCast) status() status {
	state, step := "preparing", string(b.now.Step)
	var already *bluetooth.Already
	switch {
	case b.now.Step == bluetooth.Playing:
		state = "playing"
	case errors.As(b.now.Err, &already):
		state, step = "stopped", bluetoothAlready
	case errors.Is(b.now.Err, bluetooth.ErrSlept):
		state = "stopped"
	case b.now.Err != nil:
		state = "error"
	case b.over():
		state = "stopped"
	}
	to := py.NewObject().Set("name", cmp.Or(b.to.tv, b.now.Device)).Set("step", step).Set("id", b.id)
	if state == "playing" {
		to.Set("volume", b.now.Volume)
	}
	row := func() *py.Object {
		return py.NewObject().Set("title", computerSoundTitle).Set("src", computerSound).Set("kind", computerSound).Set("duration", 0)
	}
	message := b.now.Message
	if state != "error" { // an error is as the queue's are, and the command says it after its own name
		message = sentence(message, b.now.Device)
	}
	st := row().Set("state", state).Set("message", message).Set("waiting", false).Set("index", 0).
		Set("position", 0).Set("mode", byBluetooth).Set("subtitles", false).Set("resumed_from", 0).Set("via", byBluetooth).Set("live", true).
		Set("stop_only", true). // overBluetooth refuses a pause, so the remotes offer none
		Set("queue", []any{row()}).Set(byBluetooth, to)
	if b.to.tv != "" {
		st.Set("tv", b.to.tv)
	}
	return status{TV: b.to.tv, Via: byBluetooth, State: st}
}

// sentence has a text begin with a capital letter, unless it begins with a name.
func sentence(text, name string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 || name != "" && strings.HasPrefix(text, name) {
		return text
	}
	return string(unicode.ToUpper(first)) + text[size:]
}
