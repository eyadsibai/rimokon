// Package firetv drives an Amazon Fire TV: a stick, a box or a TV set with Fire OS, which is made of Android.
//
// A Fire TV takes commands from a network in one way, "ADB debugging", which its owner turns on. So all of it goes
// through the TV's own shell, over a connection that somebody has allowed at the TV's screen once (shared/adb). What
// is asked there, and how the answers are read, is shared with Android TV's network debugging (shared/androidshell).
//
// The newest sticks run Vega OS, which isn't Android and can't be controlled like this (vega).
//
// It was tried on a simulated Fire TV only (internal/sim/firetv).
package firetv

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/speaker"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidshell"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/follow"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

const kind = "firetv"

// home is the app that a Fire TV's Home key shows.
const home = "com.amazon.tv.launcher"

// How long things may take. They're variables for the tests.
var (
	connectWait = 10 * time.Second
	statusWait  = 2500 * time.Millisecond // connecting for what's asked every few seconds
	commandWait = 15 * time.Second        // a key waits until the app on screen has taken it, which a slow one may not for 5 s
	pictureWait = 30 * time.Second
)

// Driver is one Fire TV.
type Driver struct {
	cfg   device.Config
	known *follow.Known
	tell  io.Writer // what somebody has to do at the TV
}

func init() {
	device.Register(kind, device.Kind{
		New: New, PairWords: pairWords, Name: "Fire TV", SetupWords: "Fire TV: control over ADB debugging",
		ControlOnly: true, NoLevel: true, NoInputs: true, ConfirmEndpoint: true, WakeOnLAN: true,
		Ports: []int{adb.Port}, PortFields: []string{"api_port"}, Key: keyName,
		Remote: true, MediaKeys: true, Stops: true, Winds: true, Skips: true, QuickPipe: true,
		OpensApps: true, AppID: androidshell.Package, ListsApps: true, ClosesApps: true, SaysApp: true,
		Seeks: true, TypesText: true, Screenshots: true, YouTube: true, YouTubeStarts: true, TellsPlay: "in most apps",
		MissingAppList: "the Fire TV didn't list its installed apps",
		ScreenLabels:   map[string]string{home: "Home"},
		ShutModel:      shutModel,
	})
}

// New is the Fire TV set up as c.
func New(c device.Config) device.Driver { return &Driver{cfg: c, known: followed(c)} }

func (d *Driver) Info() device.Info {
	return device.Info{Kind: kind, Name: d.cfg.Name, Host: d.cfg.Host}
}

// PromptTo is where it's said that the TV asks (device.Prompter).
func (d *Driver) PromptTo(w io.Writer) { d.tell = w }

func (d *Driver) say(what string) {
	if d.tell != nil {
		fmt.Fprintln(d.tell, what)
	}
}

// run is a command to give for this TV: "rimokon -t den pair".
func (d *Driver) run(words string) string {
	if d.cfg.Name == "" || d.elsewhere() {
		return naming.Command() + " " + words
	}
	return naming.Command() + " -t " + d.cfg.Name + " " + words
}

// ---------- its address ----------

// Which Fire TV answers at the address, and where this one is when it isn't there any more, as with a Roku: it's
// known by the MAC address in its settings, which it says itself as well. It's used at another address only when this
// computer's own neighbour table has that MAC address there too.

var errAnother = follow.AnotherOf("Fire TV")

// followed is nil for a Fire TV that has no MAC address saved yet, or whose port can't be used.
func followed(c device.Config) *follow.Known {
	mac := validMAC(c.Field("mac"))
	port, err := portOf(c)
	if mac == "" || err != nil {
		return nil
	}
	return &follow.Known{Kind: kind, Name: c.Name, Host: c.Host, Port: port, MAC: mac, Another: errAnother,
		ID: func(ctx context.Context, host string) (string, bool) {
			there := &Driver{cfg: c}
			there.cfg.Host = host
			id, err := there.identity(ctx)
			if errors.Is(err, device.ErrNotPaired) {
				return follow.Stranger, true
			}
			return id, id != ""
		},
		Again: discover.FireTVAgain,
		Save:  func(from, to string) bool { return follow.Remember(kind, c.Name, from, to) }}
}

// portOf is the port of its debugging: 5555, if its settings say no other.
func portOf(c device.Config) (int, error) {
	port, err := strconv.Atoi(cmp.Or(c.Field("api_port"), strconv.Itoa(adb.Port)))
	if err != nil || port < 1 || port > 65535 {
		return 0, device.Errorf(device.ErrCantDo, "Fire TV api_port must be from 1 to 65535")
	}
	return port, nil
}

// elsewhere says whether RIMOKON_FIRETV_HOST gives another address than the one saved.
func (d *Driver) elsewhere() bool {
	other := config.OtherAddress(kind)
	return other != "" && other != d.cfg.Host
}

// where is the Fire TV's address now (follow.Known.Where). One that RIMOKON_FIRETV_HOST gives, or a pinned one, is
// never left for another.
func (d *Driver) where(ctx context.Context, look bool) (string, error) {
	host := cmp.Or(config.OtherAddress(kind), d.cfg.Host)
	if host == "" {
		return "", device.NoAddress()
	}
	host, err := speaker.CheckHost(host)
	if err != nil {
		return "", device.Errorf(device.ErrCantDo, "Fire TV host must be a plain hostname or IP address")
	}
	if d.known == nil || d.elsewhere() {
		return host, nil
	}
	return d.known.Where(ctx, look && !d.cfg.Pinned && config.OtherAddress(kind) == "")
}

// Host is its address now.
func (d *Driver) Host(ctx context.Context) (string, error) { return d.where(ctx, true) }

// at is where its debugging listens on host.
func (d *Driver) at(host string) (string, error) {
	port, err := portOf(d.cfg)
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// Is is follow.Known's (device.Recogniser).
func (d *Driver) Is(ctx context.Context, host string) (same, told bool) {
	if d.known == nil {
		return false, false
	}
	return d.known.Is(ctx, host)
}

// SameCard is follow.Known's.
func (d *Driver) SameCard(host string) (same, told bool) {
	if d.known == nil {
		return false, false
	}
	return d.known.SameCard(host)
}

// Identity is the MAC address that the TV at the address set up says it has (device.Identifier). It's "" for one that
// hasn't allowed this computer: no TV asks at its screen for it.
func (d *Driver) Identity(ctx context.Context) string {
	id, _ := d.identity(ctx)
	return id
}

func (d *Driver) identity(ctx context.Context) (string, error) {
	s, err := d.openAt(ctx, d.cfg.Host, connectWait, nil)
	if err != nil {
		return "", err
	}
	defer s.Close()
	return s.mac(ctx), nil
}
