//go:build linux || darwin

// Package firetv is a simulated Fire TV whose "ADB Debugging" is on, for testing Rimokon's Fire TV support
// without one. Test-only: nothing shipped uses it.
//
//	tv, err := firetv.Start(firetv.Options{})       // on an address of its own
//	tv.Set(map[string]any{"prompt": "allowed"})     // as POST /_sim/set
//	tv.State().Keys                                 // as GET /_sim/state
//	tv.Close()
//
// It has the device's side of ADB over TCP (protocol.go), a small shell (shell.go) with the commands of Android
// that Rimokon uses (commands.go, media.go, sound.go), and it answers a search for DIAL (dial.go), which is how
// a Fire TV shows itself on a network. It never runs anything on this computer. README.md says where each
// answer is known from.
package firetv

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// Its ports, a Fire TV's own. FreePort, in Options, is one nobody has.
const (
	DefaultPort     = 5555  // ADB
	DefaultDIALPort = 60000 // the description that DIAL's answer points to
	DefaultSSDPPort = 1900
	FreePort        = -1
)

const maxClients = 16

// Options: where it listens, and the TV it starts as. The zero value is a Fire TV Stick with Fire OS 7, on its
// usual ports and an address of its own, that shows its prompt and gets no answer to it.
type Options struct {
	Host     string // "": on Linux an address of its own in 127.0.0.0/8, elsewhere 127.0.0.1
	Join     string // the interface address to hear SSDP's multicast on ("": unicast only)
	Port     int    // ADB's (0: 5555; FreePort: one nobody has, which Port says)
	DIALPort int    // the description's (0: 60000; FreePort)
	SSDPPort int    // SSDP's (0: 1900; FreePort)
	Gate     *simkit.Gate
	TV       map[string]any // what it starts as, as Set takes it
}

// What becomes of "Allow USB debugging?" on the TV.
const (
	Ignored     = "ignored"        // nobody answers, or Cancel was chosen: the TV says neither
	Allowed     = "allowed"        // OK, with "Always allow from this computer"
	AllowedOnce = "allowed once"   // OK without it: the next connection asks again
	AllowedMute = "allowed unsaid" // OK, and the connection that asked isn't told: an older TV tells only the first
	HungUp      = "hung up"        // the connection ends while the TV asks
)

var prompts = []string{Ignored, Allowed, AllowedOnce, AllowedMute, HungUp}

// App is one that's installed. Its categories are those of its launcher entry: what a Fire TV's launcher shows
// has LAUNCHER, LEANBACK_LAUNCHER or both.
type App struct {
	Package    string   `json:"package"`
	Activity   string   `json:"activity"`
	Categories []string `json:"categories"`
	System     bool     `json:"system"` // it came with the TV: `pm list packages -3` leaves it out
}

// Playing is the media session of the app on screen.
type Playing struct {
	Package  string  `json:"package"`
	Title    string  `json:"title"`
	Subtitle string  `json:"subtitle"`
	State    int     `json:"state"`    // PlaybackState's: 3 plays, 2 is paused
	Position float64 `json:"position"` // seconds, when it was last said
	Jump     float64 `json:"jump"`     // how far a rewind or fast-forward key goes, in seconds
	since    time.Time
}

// TV is what the simulated TV is, how it is now and how it behaves. Set changes it by these names.
type TV struct {
	// What it is
	FireOS  int    `json:"fire_os"` // 5, 6, 7, 8 or 14
	Kind    string `json:"kind"`    // "stick", which plays on another TV's HDMI, or "set", a TV itself
	Model   string `json:"model"`   // "": one that Amazon lists for the kind and the version
	Name    string `json:"name"`    // what its owner calls it
	MAC     string `json:"mac"`
	Serial  string `json:"serial"`
	FireTV  bool   `json:"fire_tv"` // it has the feature every Fire TV has; false: another device with Android
	Vega    bool   `json:"vega"`    // it runs Vega OS, which has none of Android's commands
	Apps    []App  `json:"apps"`
	MaxLoud int    `json:"max_volume"`

	// How it is
	Power     string   `json:"power"` // Android's mWakefulness: "Awake", "Asleep", "Dreaming" or "Dozing"
	App       string   `json:"app"`   // the package on screen
	Volume    int      `json:"volume"`
	Muted     bool     `json:"muted"`
	Text      string   `json:"text"`      // what was typed
	VideoURL  string   `json:"video_url"` // the link the app on screen was opened with
	Playing   *Playing `json:"playing"`
	OtherOn   bool     `json:"other_on"`     // a stick's: the TV it's plugged into is on
	OtherLoud int      `json:"other_volume"` // and its volume, which the stick passes keys on to

	// How it behaves
	Debugging   bool     `json:"debugging"`    // "ADB Debugging": its port is closed when that's off
	Prompt      string   `json:"prompt"`       // what becomes of "Allow USB debugging?"
	NoPrompt    bool     `json:"no_prompt"`    // it lets anyone in, as some old boxes do
	SecondToken bool     `json:"second_token"` // it answers the first key with a token again, as while it starts
	TLS         bool     `json:"tls"`          // the port is "Wireless debugging"'s, which wants TLS
	SlowMS      int      `json:"slow_ms"`      // what each command takes
	Breaks      string   `json:"breaks"`       // the next command's output: "half" is cut, and the TV is silent; "gone" ends the connection there
	Leaves      string   `json:"leaves"`       // it's off the network while it sleeps: "closed" ends a connection that asks it something, "silent" gives no answer
	Missing     []string `json:"missing"`      // commands that fail, by how they start ("dumpsys audio")
	Ignores     []int    `json:"ignores"`      // keys that do nothing
	NoPicture   bool     `json:"no_picture"`   // screencap says an error, not a picture
}

// State is the TV, and what clients did to it.
type State struct {
	TV
	Keys          []int    `json:"keys"`
	Launches      []string `json:"launches"`
	Lines         []string `json:"lines"`   // each line its shell was given
	Unknown       []string `json:"unknown"` // what it was asked and doesn't know: a test wants none
	Prompts       int      `json:"prompts"`
	Paired        int      `json:"paired"`        // the keys it has saved
	Authenticated int      `json:"authenticated"` // the connections it let in
	Open          int      `json:"open"`
}

const (
	launcher        = "com.amazon.tv.launcher"
	YouTube         = "com.amazon.firetv.youtube"
	leanback        = "android.intent.category.LEANBACK_LAUNCHER"
	launcherEntry   = "android.intent.category.LAUNCHER"
	simulatedMAC    = "02:00:00:00:00:0f"
	simulatedSerial = "G0SIMULATED000F"
)

// The apps are made up, but for their package names.
var defaultApps = []App{
	{"com.amazon.firebat", "com.amazon.firebatcore.deeplink.DeepLinkRoutingActivity", []string{launcherEntry}, true},
	{YouTube, "dev.cobalt.app.MainActivity", []string{launcherEntry, leanback}, false},
	{"com.netflix.ninja", ".MainActivity", []string{launcherEntry, leanback}, false},
	{"com.disney.disneyplus", "com.bamtechmedia.dominguez.main.MainActivity", []string{leanback}, false},
	{"org.example.sideloaded", ".Main", []string{launcherEntry}, false},
	{"org.example.service", ".Hidden", nil, false}, // it has no entry in the launcher
}

// Amazon's table of devices has these, by Fire OS version. None of its sticks has Fire OS 14 yet.
var models = map[string]map[int]string{
	"stick": {5: "AFTT", 6: "AFTMM", 7: "AFTSSS", 8: "AFTKM", 14: "AFTKM"},
	"set":   {5: "AFTRS", 6: "AFTEAMR311", 7: "AFTTIFF43", 8: "AFTDEC012E", 14: "AFTFO8B359"},
}

// android is the Android version that a Fire OS version is made of.
var android = map[int]string{5: "5.1.1", 6: "7.1.2", 7: "9", 8: "11", 14: "14"}

// api is its API level.
var api = map[int]string{5: "22", 6: "25", 7: "28", 8: "30", 14: "34"}

func (tv *TV) model() string {
	if tv.Model != "" {
		return tv.Model
	}
	return models[tv.Kind][tv.FireOS]
}

func (tv *TV) check() error {
	_, known := android[tv.FireOS]
	switch {
	case !known:
		return errors.New("fire_os is one of 5, 6, 7, 8, 14")
	case models[tv.Kind] == nil:
		return errors.New("kind is one of stick, set")
	case !slices.Contains([]string{"Awake", "Asleep", "Dreaming", "Dozing"}, tv.Power):
		return errors.New("power is one of Awake, Asleep, Dreaming, Dozing")
	case !slices.Contains(prompts, tv.Prompt):
		return fmt.Errorf("prompt is one of %s", strings.Join(prompts, ", "))
	case !slices.Contains([]string{"", "half", "gone"}, tv.Breaks):
		return errors.New(`breaks is one of "", half, gone`)
	case !slices.Contains([]string{"", "closed", "silent"}, tv.Leaves):
		return errors.New(`leaves is one of "", closed, silent`)
	case tv.Volume < 0 || tv.MaxLoud < 1 || tv.Volume > tv.MaxLoud || tv.OtherLoud < 0 || tv.OtherLoud > 100:
		return errors.New("volume is from 0 to max_volume, and other_volume from 0 to 100")
	}
	return nil
}

// Sim is a running simulated Fire TV.
type Sim struct {
	opts    Options
	port    int
	control simkit.Server
	where   int // the control port
	dial    dialer

	mu      sync.Mutex
	st      State
	trusted []*savedKey
	asking  []question // what the screen shows
	conns   map[net.Conn]bool
	adb     net.Listener // nil while debugging is off
	shut    io.Closer    // keeps its port meanwhile
	closed  bool
	done    chan struct{}
	wg      sync.WaitGroup
}

// Start starts the TV; it's listening once Start returns.
func Start(opts Options) (*Sim, error) {
	for _, p := range []int{opts.Port, opts.DIALPort, opts.SSDPPort} {
		if p < FreePort || p > 65535 {
			return nil, fmt.Errorf("%d isn't a port", p)
		}
	}
	if opts.Host != "" {
		if err := simkit.CheckHost(opts.Host, opts.Join != ""); err != nil {
			return nil, err
		}
		return start(opts)
	}
	var s *Sim
	err := simkit.OwnHost(func(host string) (err error) {
		opts.Host = host
		s, err = start(opts)
		return err
	})
	return s, err
}

func port(p, otherwise int) int {
	switch p {
	case 0:
		return otherwise
	case FreePort:
		return 0
	}
	return p
}

func start(opts Options) (*Sim, error) {
	s := &Sim{opts: opts, port: port(opts.Port, DefaultPort), conns: map[net.Conn]bool{},
		done: make(chan struct{}), st: State{Keys: []int{}, Launches: []string{}, Lines: []string{}, Unknown: []string{},
			TV: TV{FireOS: 7, Kind: "stick", Name: "Simulated Fire TV", MAC: simulatedMAC, Serial: simulatedSerial, FireTV: true,
				Apps: slices.Clone(defaultApps), Power: "Awake", App: launcher, Volume: 10, MaxLoud: 15, OtherOn: true, OtherLoud: 20,
				Missing: []string{}, Ignores: []int{}, Debugging: true, Prompt: Ignored}}}
	l, err := simkit.Listen(opts.Host, 0)
	if err != nil {
		return nil, err
	}
	s.where = l.Addr().(*net.TCPAddr).Port
	s.control.Serve(l, nil, simkit.ControlRoutes(func() any { return s.State() }, s.set))
	if err := s.dial.open(s); err != nil {
		s.Close()
		return nil, err
	}
	// Debugging that's on, or goes on later, opens the port
	if err := s.Set(or(opts.TV, map[string]any{})); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func or(a, b map[string]any) map[string]any {
	if a != nil {
		return a
	}
	return b
}

// Host is the address it's on, Port its ADB port, and Addr both.
func (s *Sim) Host() string     { return s.opts.Host }
func (s *Sim) Port() int        { s.mu.Lock(); defer s.mu.Unlock(); return s.port }
func (s *Sim) Addr() string     { return net.JoinHostPort(s.Host(), fmt.Sprint(s.Port())) }
func (s *Sim) ControlPort() int { return s.where }

// DIALPort is the TCP port of its description, and SSDPPort the UDP port it hears searches on.
func (s *Sim) DIALPort() int { return s.dial.port }
func (s *Sim) SSDPPort() int { return s.dial.ssdp.Port() }

// State is a copy of its state.
func (s *Sim) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.Keys, st.Launches = slices.Clone(st.Keys), slices.Clone(st.Launches)
	st.Lines, st.Unknown = slices.Clone(st.Lines), slices.Clone(st.Unknown)
	st.Apps, st.Missing = slices.Clone(st.Apps), slices.Clone(st.Missing)
	if st.Playing != nil {
		p := *st.Playing
		p.Position = p.at(time.Now())
		st.Playing = &p
	}
	return st
}

// Set changes the TV, as POST /_sim/set does: all of it or, when a value is wrong, nothing. It takes TV's
// fields by their JSON names, and
//   - "clear": true: what clients did goes;
//   - "forget": true: so do the keys it has saved ("Revoke USB debugging authorizations");
//   - "drop": true: every connection ends, as when the TV loses the network;
//   - "hold": "answers" (the TV does as it's told, and says nothing), "both" (it doesn't hear either), or "" (it
//     goes on, with all that was held). It needs a Gate in Options.
func (s *Sim) Set(changes map[string]any) error {
	o, err := simkit.Changes(changes)
	if err != nil {
		return err
	}
	return s.set(o)
}

func (s *Sim) set(changes *jsonv.Object) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := struct {
		TV
		Clear  bool    `json:"clear"`
		Forget bool    `json:"forget"`
		Drop   bool    `json:"drop"`
		Hold   *string `json:"hold"`
	}{TV: s.st.TV}
	// Decode would write into the lists it has
	for name, empty := range map[string]func(){"playing": func() { next.Playing = nil }, "apps": func() { next.Apps = nil },
		"missing": func() { next.Missing = nil }} {
		if changes.Has(name) {
			empty()
		}
	}
	d := json.NewDecoder(strings.NewReader(simkit.JSON(changes)))
	d.DisallowUnknownFields()
	if err := d.Decode(&next); err != nil {
		return err
	}
	if err := next.check(); err != nil {
		return err
	}
	holds := map[string]simkit.Hold{"": simkit.Nothing, "answers": simkit.Answers, "both": simkit.Both}
	if next.Hold != nil {
		if _, ok := holds[*next.Hold]; !ok || s.opts.Gate == nil {
			return errors.New(`hold is one of "", answers, both, and needs a Gate`)
		}
	}
	if changes.Has("playing") && next.Playing != nil {
		next.Playing.since = time.Now()
	}
	if err := s.listen(next.Debugging); err != nil {
		return err
	}
	s.st.TV = next.TV
	if next.Clear {
		s.st.Keys, s.st.Launches, s.st.Lines, s.st.Unknown, s.st.Prompts = []int{}, []string{}, []string{}, []string{}, 0
	}
	if next.Forget {
		s.trusted, s.st.Paired = nil, 0
	}
	if next.Drop || !next.Debugging {
		s.hangUp()
	}
	if next.Hold != nil {
		if h := holds[*next.Hold]; h == simkit.Nothing {
			s.opts.Gate.Release()
		} else {
			s.opts.Gate.Hold(h)
		}
	}
	s.answer()
	return nil
}

// hangUp ends every connection (s.mu held).
func (s *Sim) hangUp() {
	if s.opts.Gate != nil {
		s.opts.Gate.Drop()
	}
	for c := range s.conns {
		c.Close()
	}
}

// listen opens ADB's port, or closes it (s.mu held).
func (s *Sim) listen(on bool) error {
	switch {
	case s.closed:
		return errors.New("the simulator is closing")
	case on && s.adb == nil:
		s.letGo()
		l, err := simkit.Listen(s.opts.Host, s.port)
		if err != nil {
			return err
		}
		s.adb, s.port = l, l.Addr().(*net.TCPAddr).Port
		s.wg.Add(1)
		go s.accept(s.opts.Gate.Listener(l))
	case !on && s.shut == nil:
		if s.adb != nil {
			s.adb.Close()
			s.adb = nil
		}
		// Nobody listens there, but it's known where: who connects to port 0 is refused on Linux only. And no other
		// simulated TV is given the port meanwhile, which would answer for this one
		shut, port, err := simkit.Reserve(s.opts.Host, s.port)
		if err != nil && s.port == 0 {
			return err
		}
		if err == nil {
			s.shut, s.port = shut, port
		}
	}
	return nil
}

func (s *Sim) letGo() {
	if s.shut != nil {
		s.shut.Close()
		s.shut = nil
	}
}

func (s *Sim) accept(l net.Listener) {
	defer s.wg.Done()
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed || len(s.conns) >= maxClients {
			s.mu.Unlock()
			conn.Close()
			continue
		}
		s.conns[conn] = true
		s.st.Open++
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			defer func() {
				conn.Close()
				s.mu.Lock()
				delete(s.conns, conn)
				s.st.Open--
				s.mu.Unlock()
			}()
			s.serve(conn)
		}()
	}
}

// Close ends every connection, and returns once its ports are free.
func (s *Sim) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.listen(false)
	s.letGo()
	s.closed = true
	close(s.done)
	s.hangUp()
	s.mu.Unlock()
	if s.opts.Gate != nil {
		s.opts.Gate.Release()
	}
	s.wg.Wait()
	s.dial.close()
	s.control.Close()
	return nil
}
