package androidtv

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// session is one remote connection to the TV, as androidtv's TV(): it says what the TV
// said, presses keys and opens links.
type session struct {
	d             *Driver
	host          string
	r             *remotev2.Remote
	ev            events
	pressed       atomic.Bool // keys went out: wait longer before closing
	audioSettings *device.AudioPolicySettings
}

// ConnectedEndpoint is the address of the TV that answered, which can be another than the saved one.
func (s *session) ConnectedEndpoint() string {
	if addr := s.r.RemoteAddr(); addr != nil {
		return addr.String()
	}
	return ""
}

// event takes in what the TV says as it says it (the connection's reader goroutine).
func (s *session) event(e remotev2.Event) {
	if e.Kind == remotev2.EventPower || e.Kind == remotev2.EventApp {
		s.ev.mu.Lock()
		on := s.ev.on
		s.ev.mu.Unlock()
		if on != nil {
			on(e)
		}
		return
	}
	if e.Kind != remotev2.EventError && e.Kind != remotev2.EventUnsupported {
		return
	}
	s.ev.mu.Lock()
	defer s.ev.mu.Unlock()
	if e.RefusedLink() {
		s.ev.refused++
		return
	}
	for _, text := range e.Unsupported {
		s.ev.errs = append(s.ev.errs, ": "+text)
	}
	switch {
	case e.Kind != remotev2.EventError:
	case len(e.Refused) > 0:
		s.ev.errs = append(s.ev.errs, " (it refused "+strings.Join(e.Refused, ", ")+")")
	default:
		s.ev.errs = append(s.ev.errs, "") // nothing Beam knows the name of
	}
	if s.ev.live {
		s.tell()
	}
}

// tell says what the TV reported as an error so far, with s.ev.mu held.
func (s *session) tell() {
	if s.ev.refused > 0 { // a link (launch has taken the one it waited for)
		s.ev.errs = append(s.ev.errs, " (it refused remote_app_link_launch_request)")
	}
	if s.d.stderr != nil {
		for _, e := range s.ev.errs {
			fmt.Fprintf(s.d.stderr, "%s: the TV reported an error%s\n", naming.Command(), e)
		}
	}
	s.ev.refused, s.ev.errs = 0, nil
}

// Close waits for the TV to take what was sent, closes the connection, then says what
// else the TV reported as an error: by the refused request's fields alone, never what
// was in it (androidtvremote2's log line, which androidtv printed, carried a link or the
// text typed).
func (s *session) Close() error {
	wait := closeQuiet
	if s.pressed.Load() {
		wait = closeAfter
	}
	time.Sleep(wait)
	s.r.Close()
	s.ev.mu.Lock()
	defer s.ev.mu.Unlock()
	s.tell()
	return nil
}

// arrived is err, how sending a key went, or that the TV never had it, when it's a press's. (A single
// command's isn't waited for.)
func (s *session) arrived(ctx context.Context, err error) error {
	if err != nil || !keypress.IsPress(ctx) {
		return err
	}
	if err := s.r.Link().Arrived(ctx); err != nil {
		return s.lost(err)
	}
	return nil
}

// send presses a key.
func (s *session) send(code remotev2.KeyCode) error {
	s.pressed.Store(true)
	if err := s.r.SendKey(code, remotev2.Short); err != nil {
		return s.lost(err)
	}
	return nil
}

// text puts text in the TV's focused text field.
func (s *session) text(ctx context.Context, text string) error {
	return s.r.Link().Send(ctx, func() error {
		s.pressed.Store(true) // text too is input the TV drops if the connection closes first
		if err := s.r.SendText(text); err != nil {
			return s.lost(err)
		}
		return nil
	})
}

// lost is a connection that went away under a request.
func (s *session) lost(err error) error {
	return device.Wrap(device.ErrUnreachable, "the connection to the TV closed", err)
}

// gone is the connection lost, nil while it's there. The volume limits refuse a key whose TV
// didn't say its level, also when it went away meanwhile.
func (s *session) gone() error {
	select {
	case <-s.r.Done():
		return s.lost(s.r.Err())
	default:
		return nil
	}
}

// settle waits for the TV's first word of something after connecting (up to settleWait, and while
// it's connected), as androidtv's settle: true once it's said.
func (s *session) settle(ctx context.Context, said func(remotev2.State) bool) bool {
	end := time.Now().Add(settleWait)
	for {
		if said(s.r.State()) {
			return true
		}
		if !time.Now().Before(end) || ctx.Err() != nil || s.gone() != nil {
			return false
		}
		sleep(ctx, pollEvery)
	}
}

func hasVolume(st remotev2.State) bool { return st.Volume != nil }

// volume is the TV's volume once it has said it (up to settleWait), nil if it hasn't.
func (s *session) volume(ctx context.Context) *remotev2.Volume {
	s.settle(ctx, hasVolume)
	return s.r.State().Volume
}

// Status is androidtv status's: the vendor and model (or the address), the power, the
// app (or "?") and the volume (once they're said; else no line for the volume). A TV in
// standby answers with its lines and ErrOff. The address is saved.
func (s *session) Status(ctx context.Context) (device.Status, error) {
	s.settleStatus(ctx)
	st := s.r.State()
	var name []string
	for _, w := range []string{st.Device.Vendor, st.Device.Model} {
		if w != "" {
			name = append(name, w)
		}
	}
	out := device.Status{Name: strings.Join(name, " "), Power: "Standby", App: st.App,
		Answered: device.Answered{Power: true, App: true}}
	if out.Name == "" {
		out.Name = s.host
	}
	if st.On {
		out.Power = "Active"
	}
	if v := st.Volume; v != nil {
		out.Volume = device.Volume{Level: v.Level, Known: true, Muted: v.Muted}
		out.Answered.Volume = true
	}
	if st.On && s.d.adb() {
		out.Playing = s.d.statusPlaying(ctx).InFront(st.App)
	}
	s.d.remember(s.host)
	if !st.On {
		return out, device.Errorf(device.ErrOff, "the TV is in standby")
	}
	return out, nil
}

// Power presses POWER, which toggles: only knowing the TV is the other way.
func (s *session) Power(ctx context.Context, on bool) error {
	if s.r.State().On == on {
		return nil
	}
	return s.send(remotev2.KeyPower)
}

// Volume is the volume the TV says, unknown when it hasn't said it.
func (s *session) Volume(ctx context.Context) (device.Volume, error) {
	v := s.volume(ctx)
	if v == nil {
		return device.Volume{}, nil
	}
	return device.Volume{Level: v.Level, Known: true, Muted: v.Muted}, nil
}

// policyVolume is Volume for the volume limits: a connection that went before the TV said its
// level is why it isn't known.
func (s *session) policyVolume(ctx context.Context) (device.Volume, error) {
	vol, err := s.Volume(ctx)
	if err == nil && !vol.Known {
		err = s.gone()
	}
	return vol, err
}

// SetVolume steps it once (the protocol has only the volume keys), or to a level.
func (s *session) SetVolume(ctx context.Context, change device.VolumeChange) error {
	switch {
	case change.Step > 0:
		return s.arrived(ctx, s.policyKey(ctx, remotev2.KeyVolumeUp))
	case change.Step < 0:
		return s.arrived(ctx, s.policyKey(ctx, remotev2.KeyVolumeDown))
	}
	_, err := s.SetLevel(ctx, change.To)
	return err
}

// Volume steps, for vol N: 60 ms between keys, then 600 ms for the TV to say where it got to,
// up to three times: a TV may drop some of them.
var (
	stepGap   = 60 * time.Millisecond
	roundWait = 600 * time.Millisecond
)

const (
	rounds     = 3
	firstTries = 2 // of the press that shows how far a key goes
)

// SetLevel steps the volume to a level (no more than the TV's most), then returns the
// level it says it got to (device.Leveler).
func (s *session) SetLevel(ctx context.Context, to int) (int, error) {
	var level int
	reached, err := s.AudioDestination().ChangeVolumeByKeys(ctx, device.VolumeChange{To: to}, s.policyVolume, s.volumeKeys, func(ch device.VolumeChange, _ int, active bool) error {
		var err error
		level, err = s.setLevel(ctx, ch.To, active)
		return err
	})
	return max(level, reached), err
}

// setLevel presses the volume keys until the TV is at the level, or as near below it as they go. One press goes first: a key
// may go further than 1, and only the TV says how far.
func (s *session) setLevel(ctx context.Context, to int, limited bool) (int, error) {
	v := s.volume(ctx)
	if v == nil {
		return 0, device.Errorf(device.ErrCantDo, "the TV didn't say its volume, so it can't be set to a number; use vol up / down")
	}
	if to > v.Max && device.MustBeExact(ctx) { // at its loudest it still wouldn't be there
		return 0, device.Errorf(device.ErrCantDo, fmt.Sprintf("the TV's volume ends at %d", v.Max))
	}
	level, want := v.Level, max(0, min(to, v.Max))
	hasQuietHours, err := s.AudioDestination().HasQuietHours(ctx)
	if err != nil {
		return 0, err
	}
	allowed := func() error { // for each press: a quiet time may begin meanwhile
		if hasQuietHours && level < want {
			return s.AudioDestination().CheckVolumeRetry(ctx, device.VolumeChange{Step: 1})
		}
		return nil
	}

	step, answer := 0, roundWait
	for range firstTries {
		if level == want || limited && level < want {
			return level, nil
		}
		if err := allowed(); err != nil {
			return 0, err
		}
		start := time.Now()
		vol, err := volumeKeys{s}.VolumeKey(ctx, level, level < want)
		if err != nil {
			return 0, err
		}
		if vol.Known {
			step, level = max(vol.Level-level, level-vol.Level), vol.Level
			answer = max(answer, 2*time.Since(start))
			break
		}
	}
	if step == 0 { // it says nothing, as a TV may whose sound comes from a receiver: no more blindly
		return level, nil
	}
	if (want-level)%step != 0 && device.MustBeExact(ctx) {
		return level, device.Errorf(device.ErrCantDo, fmt.Sprintf("the TV's volume keys go by %d, and don't stop at %d", step, want))
	}
	for range rounds {
		n := presses(level, want, step)
		if n == 0 || limited && n > 0 {
			break
		}
		k, goal := remotev2.KeyVolumeUp, min(level+n*step, v.Max)
		if n < 0 {
			k, n, goal = remotev2.KeyVolumeDown, -n, max(level+n*step, 0)
		}
		sent, from := 0, level
		for sent < n {
			if err := allowed(); err != nil {
				return 0, err
			}
			if err := s.send(k); err != nil {
				return 0, err
			}
			sent++
			sleep(ctx, stepGap)
			if ctx.Err() != nil { // no more waits: don't rush the rest of the keys out
				return 0, ctx.Err()
			}
			if s.r.State().Volume.Level > max(from, from+sent*step) { // a key goes further than it seemed: too loud, with the rest
				break
			}
		}
		if level = s.landed(ctx, goal, answer); sent < n {
			step = max(step, (level-from+sent-1)/sent)
		}
	}
	return level, nil
}

// presses is how many presses, each by step, take the volume from level to want or the nearest below it: less than 0 for down.
func presses(level, want, step int) int {
	if level > want {
		return -((level - want + step - 1) / step)
	}
	return (want - level) / step
}

// landed is the level that the keys got the TV to: goal, or what it says once it has said nothing new for a while.
func (s *session) landed(ctx context.Context, goal int, wait time.Duration) int {
	seen, since := s.r.State().VolumeReports, time.Now()
	for {
		st := s.r.State()
		if st.VolumeReports != seen {
			seen, since = st.VolumeReports, time.Now()
		}
		if quiet := time.Since(since); quiet >= wait || quiet >= reportQuiet && st.Volume.Level == goal || ctx.Err() != nil {
			return st.Volume.Level
		}
		sleep(ctx, pollEvery)
	}
}

// Mute presses VOLUME_MUTE, which toggles: unless the TV said it's that way already.
func (s *session) Mute(ctx context.Context, on bool) error {
	return s.withFreshSession(ctx, func(ctx context.Context, current *session, hasQuietHours bool) error {
		return current.AudioDestination().MuteVolumeWithFallback(ctx, on, current.policyVolume, func(cap int, active bool) error {
			return current.mute(ctx, on, cap, active, hasQuietHours)
		}, nil)
	})
}

func (s *session) mute(ctx context.Context, on bool, cap int, active, hasQuietHours bool) error {
	v := s.volume(ctx)
	if v != nil && v.Muted == on {
		return nil
	}
	if err := s.requireFreshMutePolicy(ctx, hasQuietHours); err != nil {
		return err
	}
	if hasQuietHours {
		// Recheck after waiting for the fresh session's report. A quiet
		// window may start while that read is blocked. An unknown toggle
		// can unmute even when the caller requested mute.
		return s.AudioDestination().MuteVolume(ctx, on && v != nil, func(context.Context) (device.Volume, error) {
			if v == nil {
				return device.Volume{}, s.gone()
			}
			return device.Volume{Level: v.Level, Known: true, Muted: v.Muted}, nil
		}, func(_ int, active bool) error {
			return s.toggleMute(ctx, on, active)
		})
	}
	if active && (v == nil || !on && v.Level > cap) {
		return device.Wrap(device.ErrCantDo, fmt.Sprintf("volume limit is %d right now; can't safely toggle mute", cap), device.ErrVolumePolicy)
	}
	return s.toggleMute(ctx, on, active)
}

func (s *session) toggleMute(ctx context.Context, on, confirm bool) error {
	if err := s.r.Link().Send(ctx, func() error { return s.send(remotev2.KeyVolumeMute) }); err != nil {
		return err
	}
	if !confirm {
		return nil
	}
	// With a cap, keep the audio lock until a toggle has been confirmed.
	// A successful socket write alone does not establish the mute state.
	if !s.settle(ctx, func(state remotev2.State) bool {
		return state.Volume != nil && state.Volume.Muted == on
	}) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return device.Errorf(device.ErrNoAnswer, "the TV didn't confirm the mute state")
	}
	return nil
}

// keyGap is the wait after every key, the last included, as androidtv key's.
var keyGap = 120 * time.Millisecond

// infoHold is how long Info holds OK down: longer than Android's long-press timeout (400 ms;
// 500 before Android 12).
var infoHold = 700 * time.Millisecond

// PacesKeys: Key waits keyGap itself (device.KeyPacer).
func (s *session) PacesKeys() {}

// Key presses a key by beam's name for it, or Android's (keyCode), then waits keyGap.
func (s *session) Key(ctx context.Context, k device.Key) error {
	if err := s.arrived(ctx, s.press(ctx, string(k))); err != nil {
		return err
	}
	sleep(ctx, keyGap)
	return nil
}

// press presses a key by name, and waits for nothing but a long press's hold.
func (s *session) press(ctx context.Context, name string) error {
	if isInfo(name) {
		return s.longPress(ctx, remotev2.KeyDpadCenter)
	}
	code, ok := keyCode(name)
	if !ok {
		return unknownKey(name)
	}
	return s.policyKey(ctx, code)
}

// unknownKey says that there's no key called name. Other tools type what follows text: (it may be a password), however
// it's spelled: " text:", KEYCODE_text:. So that's never repeated.
func unknownKey(name string) error {
	if strings.Contains(strings.ToLower(name), "text:") {
		name = "text:..."
	}
	return device.Errorf(device.ErrCantDo, "unknown key "+textfmt.Repr(name))
}

// CheckKeys checks every key's name before the TV is asked anything (device.KeyChecker).
func (d *Driver) CheckKeys(keys []device.Key) error {
	for _, k := range keys {
		if _, ok := keyCode(string(k)); !ok && !isInfo(string(k)) {
			return unknownKey(string(k))
		}
	}
	return nil
}

// isInfo says whether a key name is beam's INFO (any case, spaces around), which is a long
// press of OK: Google's own remotes have no Info key, and their help says "Long press the
// select button to view details and actions"; few apps act on KEYCODE_INFO, which is still
// sent by that name (KEYCODE_INFO). On a real TV, not yet checked.
func isInfo(name string) bool {
	n, android := keyName(name)
	return !android && strings.ReplaceAll(n, "_", "") == "INFO"
}

// longPress holds a key down for infoHold. Beam ended meanwhile (Ctrl-C, SIGTERM as the Mac
// remote ends its pipe, SIGHUP from a closed terminal) lets go of the key first, so the TV isn't
// left with it held: the signal is held back until then, and then ends beam as it would have.
// The hold isn't cut short, which the TV would take for a press of the key.
func (s *session) longPress(ctx context.Context, code remotev2.KeyCode) error {
	defer device.HoldSignals()() // (let go of after the signal held back is sent again)
	caught := make(chan os.Signal, len(holdSignals))
	signal.Notify(caught, holdSignals...)
	defer func() {
		signal.Stop(caught)
		for {
			select {
			case sig := <-caught:
				raise(sig.(syscall.Signal))
			default:
				return
			}
		}
	}()
	end, err := s.beginNativeHold(ctx, code)
	if err != nil {
		return err
	}
	time.Sleep(infoHold)
	return end()
}

// holdSignals are those held back while a key is held down.
var holdSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}

// raise sends this process a signal held back while a key was held down.
func raise(sig syscall.Signal) { _ = syscall.Kill(os.Getpid(), sig) } // (it can't fail for itself)

// Media presses a media key: play, pause, stop, ff, rew, next or prev (device.MediaKeys).
func (s *session) Media(ctx context.Context, action string) error {
	name, ok := mediaVerbs[action]
	if !ok {
		return device.Unsupported(action)
	}
	code, _ := keyCode(name)
	return s.arrived(ctx, s.r.Link().Send(ctx, func() error { return s.send(code) }))
}

// Apps: the remote can't list what's installed (Driver.ListApps does, over adb).
func (s *session) Apps(ctx context.Context) ([]device.App, error) {
	return nil, device.Unsupported("list its apps")
}

// Launch opens an app by package, or a link, and fails when the TV says it can't
// (Driver.OpenApp finds the app first).
func (s *session) Launch(ctx context.Context, a device.App, _ device.Params) error {
	return s.launch(ctx, a.ID, a.Name, nil)
}

// Quit: the remote can't close an app (Driver.CloseApp does, over adb).
func (s *session) Quit(ctx context.Context, a device.App) error {
	return device.Unsupported("close an app")
}

// Foreground is the app the TV says is in front ("" when it hasn't said, in settleWait).
func (s *session) Foreground(ctx context.Context) (device.App, error) {
	s.settle(ctx, func(st remotev2.State) bool { return st.App != "" })
	app := s.r.State().App
	if app != "" {
		os.Remove(s.silentNote()) // a status may wait for it again
	}
	return device.App{ID: app, Name: textfmt.Printable(app)}, nil
}

// Inputs: the remote can't list them; input alone opens the TV's own menu (InputMenu).
func (s *session) Inputs(ctx context.Context) ([]device.Input, error) {
	return nil, device.Unsupported("list its inputs")
}

// InputMenu opens the TV's menu of inputs (TV_INPUT).
func (s *session) InputMenu(ctx context.Context) error {
	code, _ := keyCode("TV_INPUT")
	return s.send(code)
}

// inputUsage is what androidtv input said for an input it can't switch to.
const inputUsage = "usage: rimokon tv input [1-4]"

// SetInput switches to HDMI 1 to 4, those the remote has a key for: in.ID is HDMI_1 to HDMI_4.
func (s *session) SetInput(ctx context.Context, in device.Input) error {
	code, ok := keyCode("TV_INPUT_" + in.ID)
	if !ok || !hdmiInput.MatchString(in.ID) {
		return device.Errorf(device.ErrCantDo, inputUsage)
	}
	return s.send(code)
}

var hdmiInput = lazy.Pattern(`^HDMI_[1-4]$`)

// Open opens a link (device.Opener), never quoting it when the TV can't: it may carry a
// token.
func (s *session) Open(ctx context.Context, link string) error {
	return s.launch(ctx, link, "the link", nil)
}
