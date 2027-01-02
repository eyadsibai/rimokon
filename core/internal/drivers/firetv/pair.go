package firetv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// Pairing: this computer makes a key for the TV, and the TV asks at its screen whether to allow it. It asks for as long
// as nobody answers, also when the computer has left, and it never says that somebody chose Cancel.

// keyName is what the key's file is called (pair.Path): each TV has one of its own.
const keyName = "adb-key"

// debuggingAt is where a Fire TV has the setting. (Older ones call My Fire TV "Device".)
const debuggingAt = "Settings > My Fire TV > Developer Options > ADB Debugging"

const debuggingSteps = `ADB debugging is off on this Fire TV, so Rimokon can't control it yet. Turn it on there:
  1. Open Settings > My Fire TV > Developer Options (on some models My Fire TV is called Device).
  2. Turn on ADB Debugging.
  If there is no Developer Options: open About beside it, and press the select button 7 times on the TV's name, the
  first line. Then go back one screen.
  If there is no ADB Debugging: the newest sticks run Vega OS, which Rimokon can't control.`

const askWords = `On the TV: tick "Always allow from this computer", then choose OK.`

var pairWords = device.PairWords{
	device.PairDenied: {Try: "run it again and choose OK on the TV."},
	device.PairUnanswered: {Seen: "Nobody chose OK on the TV in time, or somebody chose Cancel: the TV doesn't say which.",
		Try: `run it again, tick "Always allow from this computer" on the TV and choose OK within 2 minutes.`},
	device.PairPortShut: {Seen: "The TV's address answers, but refuses the port of ADB debugging.",
		Likely: "ADB Debugging is off on the TV.", Try: "turn it on there: " + debuggingAt + "."},
}

// How long somebody has to answer at the TV, and to turn on debugging there while setup waits for it.
const (
	promptWait     = 2 * time.Minute
	debuggingWait  = 10 * time.Minute
	debuggingEvery = 2 * time.Second
)

// atTheTV is one of these waits, or RIMOKON_TEST_FIRETV_WAIT's seconds: the tests don't wait for somebody that long.
func atTheTV(wait time.Duration) time.Duration {
	if s, err := strconv.ParseFloat(os.Getenv(naming.Variable("RIMOKON_TEST_FIRETV_WAIT")), 64); err == nil && s > 0 {
		return min(wait, time.Duration(s*float64(time.Second)))
	}
	return wait
}

// vega are the models that run Vega OS, which isn't Android, by Amazon's table of devices:
// https://developer.amazon.com/docs/device-specs/device-specifications-comparison-table.html
var vega = map[string]string{
	"AFTCA002": "Fire TV Stick 4K Select", "AFTCL001": "Fire TV Stick HD (2026)", "AFTCR001": "Fire TV Stick 4K (2026)"}

// shutModel says why a model can't be controlled (device.Kind.ShutModel).
func shutModel(model string) string {
	if name := vega[model]; name != "" {
		return "the " + name + " runs Vega OS, which isn't Android, so Rimokon can't control it"
	}
	return ""
}

// asking is how a TV is made to ask at its screen.
type asking struct {
	words string // what somebody has to do there
	say   func(words string)
}

// errOtherKey is a key that another command made for the TV meanwhile.
var errOtherKey = errors.New("the TV has a key already")

// keyFile is where this computer's key for the TV is. A TV that RIMOKON_FIRETV_HOST names has one under no TV's name.
func (d *Driver) keyFile() string {
	if d.elsewhere() {
		return pair.Path(kind, "", keyName)
	}
	return pair.Path(kind, d.cfg.Name, keyName)
}

// loadKey is the key in a file, and its text: nil for no file, or one that has no key.
func loadKey(file string) (text string, key *adb.Key) {
	text, ok := pair.Load(file)
	if !ok {
		return "", nil
	}
	key, err := adb.ParseKey(text)
	if err != nil {
		return "", nil
	}
	return text, key
}

// dial connects with the TV's key. A TV that has none yet gets one, which is saved before the TV asks about it: an OK
// counts also once nobody waits here any more.
func (d *Driver) dial(ctx context.Context, addr, host string, wait time.Duration, ask *asking) (*adb.Conn, error) {
	file := d.keyFile()
	for range 3 {
		text, key := loadKey(file)
		conn, err := d.dialWith(ctx, addr, host, wait, ask, file, text, key)
		if !errors.Is(err, errOtherKey) {
			return conn, err
		}
	}
	return nil, errOtherKey
}

func (d *Driver) dialWith(ctx context.Context, addr, host string, wait time.Duration, ask *asking, file, text string, key *adb.Key) (*adb.Conn, error) {
	o := adb.Options{Key: key, Timeout: wait}
	if ask != nil {
		if key == nil {
			var err error
			if o.Key, err = adb.NewKey(); err != nil {
				return nil, err
			}
		}
		o.Wait = atTheTV(promptWait)
		o.Ask = func() error {
			if key == nil {
				var err error
				if text, err = d.keep(file, host, o.Key); err != nil {
					return err
				}
			}
			pair.Refused(file, text, host) // until somebody allows it
			ask.say(ask.words)
			return nil
		}
	}
	conn, err := adb.Dial(ctx, addr, o)
	switch {
	case err == nil && o.Key != nil:
		pair.Taken(file)
	case errors.Is(err, adb.ErrNotAllowed) && key != nil:
		pair.Refused(file, text, host)
	}
	return conn, err
}

// keep saves a key for the TV: not when it has one by now, or once the TV is gone from the settings.
func (d *Driver) keep(file, host string, key *adb.Key) (text string, err error) {
	if text, err = key.PEM(); err != nil {
		return "", err
	}
	save := func() error {
		if _, other := loadKey(file); other != nil {
			return errOtherKey
		}
		return pair.Save(file, text)
	}
	kept := true
	if d.elsewhere() {
		err = save()
	} else {
		kept, err = config.KeepKey(config.OpenedTV{Kind: kind, Name: d.cfg.Name, Host: d.cfg.Host, MAC: d.cfg.Field("mac"), At: host}, save)
	}
	switch {
	case errors.Is(err, errOtherKey):
		return "", err
	case err != nil:
		return "", device.Wrap(device.ErrCantDo, "can't save this computer's key for the Fire TV: "+config.Describe(err), err)
	case !kept:
		return "", device.Errorf(device.ErrCantDo, "the TV was removed or changed in the settings meanwhile, so nothing was saved")
	}
	text, _ = pair.Load(file)
	return text, nil
}

// Pair has the TV ask, if it doesn't know this computer yet (device.Pairer).
func (d *Driver) Pair(ctx context.Context, out io.Writer) (string, error) {
	host, err := d.where(ctx, true)
	if err != nil {
		return "", err
	}
	return d.pairAt(ctx, host, out)
}

// PairForSetup is Pair for the TV that setup found at addr, and it waits for somebody to turn on debugging there first
// (device.SetupPairer).
func (d *Driver) PairForSetup(ctx context.Context, addr string, out io.Writer) (string, error) {
	if other := config.OtherAddress(kind); other != "" && other != addr {
		return "", device.Errorf(device.ErrCantDo, "RIMOKON_FIRETV_HOST points at a different TV; unset it")
	}
	if err := d.awaitDebugging(ctx, addr, out); err != nil {
		return "", err
	}
	return d.pairAt(ctx, addr, out)
}

// awaitDebugging waits until the port is open, and says how to get there. Anything else than a closed port, the
// connection that comes next tells better.
func (d *Driver) awaitDebugging(ctx context.Context, host string, out io.Writer) error {
	addr, err := d.at(host)
	if err != nil {
		return err
	}
	said := false
	for end := time.Now().Add(atTheTV(debuggingWait)); ; {
		_, err := adb.Greet(ctx, addr, route.Wait(host, connectWait))
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil || !said && !errors.Is(err, adb.ErrOff):
			return nil
		case !time.Now().Before(end):
			return d.cant(err, host)
		}
		if !said {
			said = true
			fmt.Fprintln(out, debuggingSteps)
			fmt.Fprintln(out, "Waiting for it. Ctrl+C stops.")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(debuggingEvery):
		}
	}
}

// pairAt pairs with the TV at host, and sees to it that the TV doesn't ask each time.
func (d *Driver) pairAt(ctx context.Context, host string, out io.Writer) (string, error) {
	ask := &asking{words: askWords, say: func(words string) { fmt.Fprintln(out, words) }}
	s, err := d.openAt(ctx, host, connectWait, ask)
	if err != nil {
		if errors.Is(err, adb.ErrOff) { // the steps say more than the words for a closed port
			fmt.Fprintln(out, debuggingSteps)
			return "", device.Errorf(device.ErrCantDo, "turn on ADB Debugging on the TV, then run it again")
		}
		return "", err
	}
	defer func() { s.Close() }()
	if err := s.isFireTV(ctx); err != nil {
		return "", err
	}
	s.learn(ctx)
	if d.remembered(ctx, host) {
		return "paired.", nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// The next command would have the TV ask once more
	ask.words = `The TV allowed this computer for this one time only. It asks again now: tick "Always allow from this computer" ` +
		"first, then choose OK."
	if again, err := d.openAt(ctx, host, connectWait, ask); err == nil {
		again.Close()
	}
	if d.remembered(ctx, host) {
		return "paired.", nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return `paired, but "Always allow from this computer" wasn't ticked, so the TV will ask each time. To change that, run: ` +
		d.run("pair"), nil
}

// remembered says whether the TV lets this computer in without asking.
func (d *Driver) remembered(ctx context.Context, host string) bool {
	s, err := d.openAt(ctx, host, connectWait, nil)
	if err != nil {
		return !errors.Is(err, device.ErrNotPaired) // it isn't known: there's nothing to say about it
	}
	s.Close()
	return true
}

// isFireTV says what's wrong when the device isn't a Fire TV with Fire OS. Each of those has the feature asked for:
// https://developer.amazon.com/docs/device-specs/identify-fire-tv-devices.html
func (s *session) isFireTV(ctx context.Context) error {
	r, err := s.ask(ctx, "getprop ro.build.version.sdk; echo '"+cut+"'; pm list features | grep -F amazon.hardware.fire_tv", commandWait)
	if err != nil {
		return err
	}
	api, feature, _ := strings.Cut(textfmt.DecodeReplace(r.Out), cut)
	switch {
	case number(strings.TrimSpace(api)) <= 0:
		return device.Errorf(device.ErrCantDo, "this device isn't Android, so Rimokon can't control it (the newest Fire TV sticks run Vega OS)")
	case !strings.Contains(feature, "amazon.hardware.fire_tv"):
		return device.Errorf(device.ErrCantDo, "what answers there is an Android device, but not a Fire TV")
	}
	return nil
}
