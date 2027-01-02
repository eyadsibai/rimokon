package firetv

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidkeys"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/wol"
)

// The keys, which a program on the TV presses ("input keyevent"). It takes up to a second to start on a stick, so keys
// that wait for each other go in one line.

// Android's numbers for the keys that are more than a number here.
const (
	homeKey    = 3
	volumeUp   = 24
	volumeDown = 25
	powerKey   = 26
	enterKey   = 66
	deleteKey  = 67
	menuKey    = 82
	muteKey    = 164
	sleepKey   = 223 // only ever off
	wakeKey    = 224 // only ever on
)

// mostKeys go in one line at most.
const mostKeys = 30

// keyCode is the number of a key by its name. INFO is the Menu key, as a Fire TV's own remote has no other one that
// shows more about what's selected.
func keyCode(name string) (int, error) {
	if androidkeys.IsInfo(name) {
		return menuKey, nil
	}
	code, ok := androidkeys.Named(name)
	if !ok {
		return 0, androidkeys.Unknown(name)
	}
	return code, nil
}

// CheckKeys checks each key's name before the TV is asked anything (device.KeyChecker).
func (d *Driver) CheckKeys(keys []device.Key) error {
	for _, k := range keys {
		if _, err := keyCode(string(k)); err != nil {
			return err
		}
	}
	return nil
}

// Key presses a key.
func (s *session) Key(ctx context.Context, key device.Key) error {
	code, err := keyCode(string(key))
	if err != nil {
		return err
	}
	return s.press(ctx, code)
}

// PacesKeys: a key has been pressed once Key returns, so nothing has to wait between two (device.KeyPacer).
func (s *session) PacesKeys() {}

// press presses a key by its number, within the volume limits.
func (s *session) press(ctx context.Context, code int) error {
	switch code {
	case volumeUp:
		return s.SetVolume(ctx, device.VolumeChange{Step: 1})
	case volumeDown:
		return s.SetVolume(ctx, device.VolumeChange{Step: -1})
	case muteKey:
		return s.toggleMute(ctx)
	}
	return s.send(ctx, code)
}

// send presses keys, one after another, and waits until the app on the TV's screen has taken them.
func (s *session) send(ctx context.Context, codes ...int) error { return s.pressWith(ctx, s.do, codes) }

// also presses keys that belong to the one that send pressed: once that has gone, they aren't late any more.
func (s *session) also(ctx context.Context, codes ...int) error {
	return s.pressWith(ctx, s.ask, codes)
}

func (s *session) pressWith(ctx context.Context, run func(context.Context, string, time.Duration) (adb.Reply, error), codes []int) error {
	line := []string{"input", "keyevent"}
	for _, code := range codes {
		line = append(line, strconv.Itoa(code))
	}
	r, err := run(ctx, strings.Join(line, " "), commandWait)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return device.Errorf(device.ErrRefused, "the Fire TV didn't take the key")
	}
	return nil
}

// ---------- keys that were pressed while the TV was busy ----------

// mostTogether is how many keys that came while the TV was busy go in one line. That's few enough that a volume key
// held down for a while, with the TV slow, doesn't make it very loud at once.
const mostTogether = 10

// pressed is a press on a remote, a line in the pipe or a key of the terminal, with the keys that it presses on the TV.
type pressed[P interface {
	In(ctx context.Context) context.Context
}] struct {
	by    P
	codes []int
}

// together presses the keys of a few presses in one go, without those that are too late by now.
func together[P interface {
	In(ctx context.Context) context.Context
}](ctx context.Context, s *session, group []pressed[P]) (sent, late []pressed[P], err error) {
	if n := len(group); n > 0 {
		_ = s.conn.Answers(group[n-1].by.In(ctx)) // without an answer they're all too late now, or the connection is gone
	}
	var codes []int
	var oldest time.Time
	var first int
	for _, k := range group {
		if in := k.by.In(ctx); keypress.Go(in) != nil {
			late = append(late, k)
		} else {
			if made, ok := keypress.Made(in); ok && (oldest.IsZero() || made.Before(oldest)) {
				oldest, first = made, len(sent)
			}
			sent, codes = append(sent, k), append(codes, k.codes...)
		}
	}
	if len(sent) > 0 {
		// Check the oldest at the write. Only ErrLate means no part of the
		// line went out, so the other keys can still go without it.
		err = s.send(sent[first].by.In(ctx), codes...)
		if errors.Is(err, keypress.ErrLate) && ctx.Err() == nil && len(sent) > 1 {
			late = append(late, sent[first])
			kept, dropped, err := together(ctx, s, slices.Delete(sent, first, first+1))
			return kept, append(late, dropped...), err
		}
	}
	return sent, late, err
}

// alone says whether a key mustn't go with others: one that the volume limits may be about, or that turns the TV on or
// off.
func (s *session) alone(ctx context.Context, code int) bool {
	switch code {
	case volumeUp, volumeDown, muteKey:
		return s.limited(ctx)
	case powerKey, sleepKey, wakeKey:
		return true
	}
	return false
}

// Media presses a media key (device.MediaKeys).
func (s *session) Media(ctx context.Context, action string) error {
	code, ok := androidkeys.Media(action)
	if !ok {
		return device.Unsupported(action)
	}
	return s.send(ctx, code)
}

// ---------- power ----------

// Power turns the TV on or off. Neither key toggles: one that's that way already stays so.
func (s *session) Power(ctx context.Context, on bool) error {
	if on {
		_, err := s.wake(ctx)
		return err
	}
	now, err := s.awake(ctx, commandWait)
	if err != nil || !now.on() {
		return err
	}
	if err := s.send(ctx, sleepKey); err != nil {
		return err
	}
	// It took the key. One that says nothing more has left the network as it went to sleep
	if err := s.untilOn(ctx, false, statusAnswer); !errors.Is(err, device.ErrUnreachable) && !errors.Is(err, device.ErrNoAnswer) {
		return err
	}
	return nil
}

// wake turns on a TV that sleeps, or ends its screensaver, and says whether it had to. Home comes after that: with it a
// stick turns on the TV that it's plugged into as well (HDMI-CEC). While nobody is there, a TV that's off is only turned
// on by an `on` (wol.Unasked).
func (s *session) wake(ctx context.Context) (slept bool, err error) {
	now, err := s.awake(ctx, commandWait)
	switch {
	case err != nil || now.power == "Awake":
		return false, err
	case !now.on() && wol.Unasked(ctx):
		return false, device.Wrap(device.ErrOff, wol.ErrUnasked.Error(), wol.ErrUnasked)
	}
	if err := s.send(ctx, wakeKey); err != nil || now.on() {
		return true, err
	}
	if err := s.untilOn(ctx, true, commandWait); errors.Is(err, errNotYet) {
		if err := s.also(ctx, powerKey); err != nil {
			return true, err
		}
		if err := s.untilOn(ctx, true, commandWait); err != nil {
			return true, err
		}
	} else if err != nil {
		return true, err
	}
	return true, s.also(ctx, homeKey)
}

// errNotYet is a TV that answers, and isn't as its key should have made it.
var errNotYet = errors.New("the TV stayed as it was")

// untilOn waits for the TV to be on, or off. It has as long as wait for each answer.
func (s *session) untilOn(ctx context.Context, on bool, wait time.Duration) error {
	for range 10 {
		now, err := s.awake(ctx, wait)
		if err != nil || now.on() == on {
			return err
		}
		if !sleep(ctx, lookAgain) {
			return ctx.Err()
		}
	}
	what := "off"
	if on {
		what = "on"
	}
	return device.Wrap(device.ErrRefused, "the Fire TV didn't turn "+what, errNotYet)
}

// Wake turns the TV on (device.Waker). One that doesn't answer gets a wake packet, if its MAC address is known: by
// Amazon's page about DIAL, a TV set may have that, and a stick doesn't.
func (d *Driver) Wake(ctx context.Context) (string, error) {
	opened, err := d.Connect(ctx, device.PairIfNeeded)
	if err == nil {
		defer opened.Close()
		slept, err := opened.(*session).wake(ctx)
		switch {
		case err != nil:
			return "", err
		case slept:
			return "turned on the Fire TV", nil
		}
		return "the Fire TV is on already (if the TV that a stick is plugged into is off, this turns it on: " + d.run("key HOME") + ")", nil
	}
	if !errors.Is(err, device.ErrUnreachable) || errors.Is(err, adb.ErrOff) || ctx.Err() != nil {
		return "", err
	}
	return d.wakePacket(ctx, err)
}

func (d *Driver) wakePacket(ctx context.Context, silent error) (string, error) {
	mac := validMAC(d.cfg.Field("mac"))
	host := d.cfg.Host
	switch {
	case d.elsewhere():
		return "", silent
	case route.Remote(host): // also when no MAC address is saved: that wouldn't help there
		return "", route.ErrWake
	case mac == "" || onThisComputer(host): // (nothing here wakes by a packet)
		return "", silent
	}
	if err := wol.Send(ctx, mac, host); err != nil {
		return "", device.Wrap(device.ErrCantDo, err.Error(), err)
	}
	return "the Fire TV doesn't answer; sent it a wake packet (a TV set may turn on by that, a stick doesn't)", nil
}

// onThisComputer says whether a host is this computer: a tunnel, say.
func onThisComputer(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.IsLoopback()
}
