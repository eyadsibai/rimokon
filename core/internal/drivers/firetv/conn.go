package firetv

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/image"
	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// session is a connection to the TV's shell.
type session struct {
	d             *Driver
	conn          *adb.Conn
	host          string
	audioSettings *device.AudioPolicySettings

	mu  sync.Mutex
	api int // Android's API level, 0 until it was asked
}

// Connect has the TV ask at its screen when it doesn't know this computer, unless mode or ctx says not to. To pair again
// (device.PairAgain) is the same: a TV that knows this computer has nothing to ask.
func (d *Driver) Connect(ctx context.Context, mode device.PairMode) (device.Session, error) {
	host, err := d.where(ctx, true)
	if err != nil {
		return nil, err
	}
	var ask *asking
	if mode != device.PairNever && pair.MayAsk(ctx) {
		ask = &asking{words: askWords, say: d.say}
	}
	return d.session(d.openAt(ctx, host, connectWait, ask))
}

// ConnectForStatus is Connect for what's asked every few seconds: the TV isn't looked for, and never asks.
func (d *Driver) ConnectForStatus(ctx context.Context) (device.Session, error) {
	host, err := d.where(ctx, false)
	if err != nil {
		return nil, err
	}
	return d.session(d.openAt(ctx, host, statusWait, nil))
}

// session is s as a device.Session: none when there's an error.
func (d *Driver) session(s *session, err error) (device.Session, error) {
	if err != nil {
		return nil, err
	}
	return s, nil
}

// openAt connects to the Fire TV at host. With ask it has a TV that doesn't know this computer ask at its screen. One
// that's away from home has longer than wait (route.Wait), and so for each of its answers.
func (d *Driver) openAt(ctx context.Context, host string, wait time.Duration, ask *asking) (*session, error) {
	addr, err := d.at(host)
	if err != nil {
		return nil, err
	}
	conn, err := d.dial(ctx, addr, host, route.Wait(host, wait), ask)
	if err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		rimokonlog.LogSafe("rimokon", "INFO", "firetv: no connection: "+reason(err), "")
		return nil, d.cant(err, host)
	}
	s := &session{d: d, conn: conn, host: host, audioSettings: device.KeptAudioSettings()}
	if why := shutModel(conn.Model); why != "" {
		conn.Close()
		return nil, device.Errorf(device.ErrCantDo, why)
	}
	return s, nil
}

// reason is an error of the connection for the log, without the address.
func reason(err error) string {
	for _, known := range []error{adb.ErrOff, adb.ErrNotADB, adb.ErrWireless, adb.ErrNotAllowed, adb.ErrUnanswered, adb.ErrHungUp,
		adb.ErrSilent, adb.ErrClosed} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "the TV can't be reached"
}

// cant is why there's no connection, for a person.
func (d *Driver) cant(err error, host string) error {
	var mine *device.Error
	switch {
	case errors.As(err, &mine):
		return err
	case errors.Is(err, adb.ErrOff):
		return device.Wrap(device.ErrUnreachable, route.Lost(host, "ADB debugging is off on the Fire TV at "+host+
			" (or that isn't the Fire TV any more). Turn it on there: "+debuggingAt), err)
	case errors.Is(err, adb.ErrWireless):
		return device.Wrap(device.ErrCantDo, "that is the port of the TV's wireless debugging, which Rimokon doesn't use. "+
			"Turn on ADB debugging there ("+debuggingAt+"), and take api_port out of its settings", err)
	case errors.Is(err, adb.ErrNotADB):
		return device.Wrap(device.ErrBadReply, "what answers at "+host+" isn't a Fire TV's ADB debugging", err)
	case errors.Is(err, adb.ErrNotAllowed):
		return device.Wrap(device.ErrNotPaired, "the Fire TV hasn't allowed this computer yet. Run: "+d.run("pair"), err)
	case errors.Is(err, adb.ErrUnanswered):
		return device.Wrap(device.ErrNotPaired, "nobody allowed this computer on the Fire TV", errors.Join(device.ErrPairPromptTimeout, err))
	case errors.Is(err, adb.ErrHungUp):
		return device.Wrap(device.ErrRefused, "the Fire TV refused this computer", errors.Join(device.ErrPairDenied, err))
	}
	return device.Wrap(device.ErrUnreachable, route.Lost(host, "the Fire TV at "+host+" didn't answer"), err)
}

// ---------- commands ----------

// errSlow is a command that took longer than it may.
var errSlow = errors.New("too slow")

// do runs a line that does what a press or typed text is for, for at most wait. A press goes only to a TV that answers.
// Keys that are pressed after that wait for a program to start, which isn't a TV that doesn't answer.
func (s *session) do(ctx context.Context, line string, wait time.Duration) (adb.Reply, error) {
	return s.run(ctx, line, wait, func(ctx context.Context, line string) (adb.Reply, error) {
		if err := s.conn.Answers(ctx); err != nil {
			return adb.Reply{}, err
		}
		defer keypress.Opening(ctx)()
		return s.conn.Shell(ctx, line)
	})
}

// ask runs any other line: a question, or what comes after a press's key. A press that waits for the answer is given up
// once it's too late.
func (s *session) ask(ctx context.Context, line string, wait time.Duration) (adb.Reply, error) {
	if keypress.IsPress(ctx) {
		defer keypress.Opening(ctx)()
	}
	return s.run(ctx, line, wait, s.conn.Ask)
}

// run runs a line. What was sent is never in an error.
func (s *session) run(ctx context.Context, line string, wait time.Duration, how func(context.Context, string) (adb.Reply, error)) (adb.Reply, error) {
	limited, cancel := context.WithTimeoutCause(ctx, route.Wait(s.host, wait), errSlow)
	defer cancel()
	r, err := how(limited, line)
	return r, s.why(ctx, err)
}

// why is a command's error, for a person.
func (s *session) why(ctx context.Context, err error) error {
	switch {
	case err == nil, errors.Is(err, keypress.ErrLate):
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errSlow):
		return device.Wrap(device.ErrNoAnswer, "the Fire TV took too long to answer", err)
	case errors.Is(err, adb.ErrNoService):
		return device.Wrap(device.ErrBadReply, "the Fire TV doesn't run commands over ADB", err)
	case errors.Is(err, adb.ErrCut), errors.Is(err, adb.ErrTooMuch):
		return device.Wrap(device.ErrBadReply, "the Fire TV's answer broke off", err)
	}
	return s.lost(err)
}

// lost is a connection that has ended.
func (s *session) lost(err error) error {
	return device.Wrap(device.ErrUnreachable, "the connection to the Fire TV closed", err)
}

// gone is lost, once the connection has ended: nil while it's there.
func (s *session) gone() error {
	select {
	case <-s.conn.Done():
		return s.lost(s.conn.Err())
	default:
		return nil
	}
}

// Close ends the connection.
func (s *session) Close() error { return s.conn.Close() }

// tv is the session for what Android's TVs share (androidshell.TV).
func (s *session) tv() shellTV { return shellTV{s, commandWait} }

type shellTV struct {
	s    *session
	wait time.Duration
}

func (t shellTV) Shell(ctx context.Context, line string) (out, errs string, err error) {
	r, err := t.s.ask(ctx, line, t.wait)
	return textfmt.DecodeReplace(r.Out), textfmt.DecodeReplace(r.Err), err
}

// Private is for what somebody typed, and links. Nothing that goes over this connection is in a command line on this
// computer.
func (t shellTV) Private(ctx context.Context, line string) (out, errs string, err error) {
	r, err := t.s.do(ctx, line, t.wait)
	return textfmt.DecodeReplace(r.Out), textfmt.DecodeReplace(r.Err), err
}

func (t shellTV) Bytes(ctx context.Context, line string) ([]byte, error) {
	limited, cancel := context.WithTimeoutCause(ctx, route.Wait(t.s.host, pictureWait), errSlow)
	defer cancel()
	b, err := t.s.conn.Exec(limited, line, image.MaxFile)
	return b, t.s.why(ctx, err)
}

// ConnectedEndpoint is the address of the TV that answered (device.EndpointReporter).
func (s *session) ConnectedEndpoint() string { return s.conn.RemoteAddr().String() }

// reached is ConnectedEndpoint without the port.
func (s *session) reached() string {
	host, _, _ := net.SplitHostPort(s.ConnectedEndpoint())
	return host
}

// mac is the MAC address of the interface that has the address reached, as the TV says it, "" when it doesn't.
func (s *session) mac(ctx context.Context) string {
	r, err := s.ask(ctx, "ip addr show", commandWait)
	if err != nil {
		return ""
	}
	return macWith(textfmt.DecodeReplace(r.Out), s.reached())
}

// learn saves the TV's MAC address in its settings, if none is there: it's known by that at another address.
func (s *session) learn(ctx context.Context) {
	d := s.d
	if d.cfg.Name == "" || d.elsewhere() || d.cfg.Field("mac") != "" {
		return
	}
	mac := s.mac(ctx)
	if mac == "" || ctx.Err() != nil {
		return
	}
	if err := config.SaveEndpointMAC(kind, d.cfg.Name, d.cfg.Host, d.cfg.Field("api_port"), mac); err != nil {
		rimokonlog.LogSafe("rimokon", "DEBUG", "firetv: couldn't save the TV's MAC address", "")
	}
}

// ---------- which Android it is ----------

// The API levels that matter here: what sets the volume differs.
const (
	android9  = 28 // Fire OS 7
	android11 = 30 // Fire OS 8 (its first had Android 10)
	android14 = 34 // Fire OS 14
)

// level is the TV's API level, 0 when it doesn't say.
func (s *session) level(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.api == 0 {
		r, err := s.ask(ctx, "getprop ro.build.version.sdk", commandWait)
		if err != nil {
			return 0, err
		}
		s.api = number(strings.TrimSpace(string(r.Out)))
	}
	return max(0, s.api), nil
}

// name is what the TV is called: "Fire TV (AFTMM)".
func (s *session) name() string {
	model := textfmt.Printable(s.conn.Model)
	if model == "" {
		return "Fire TV"
	}
	return "Fire TV (" + model + ")"
}
