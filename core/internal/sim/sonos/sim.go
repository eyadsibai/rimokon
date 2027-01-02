//go:build linux || darwin

// Package sonos is a simulated Sonos speaker: the UPnP/SOAP side of one Sonos player, for
// testing Rimokon's Sonos client (and soco-cli's sonos) without one. Test-only: nothing shipped
// uses it.
//
//	sim, err := sonos.Start(sonos.Options{})            // on an address of its own, port 1400
//	sim.Set(map[string]any{"errors": map[string]any{"GetVolume": 501}}) // as POST /_sim/set
//	sim.State().Actions                                 // as GET /_sim/state
//	sim.Close()
//
// A Sonos serves UPnP over plain HTTP on port 1400, with no pairing. It serves what Rimokon
// reaches, and what SoCo asks before it acts:
//   - GET /xml/device_description.xml: a ZonePlayer, its room name, serial and UDN
//     (RINCON_...), and the MediaRenderer's services;
//   - POST /MediaRenderer/RenderingControl/Control: GetVolume, SetVolume, SetRelativeVolume
//     (answers NewVolume), GetMute, SetMute (Channel Master; the volume is held to 0-100);
//   - POST /MediaRenderer/AVTransport/Control: Play, Pause, Stop, GetTransportInfo,
//     GetPositionInfo, GetMediaInfo (one track, always loaded). Pause when nothing plays is
//     refused with UPnP error 701, as a Sonos does;
//   - POST /ZoneGroupTopology/Control: GetZoneGroupState (alone by default, or a group fixture) and GetZoneGroupAttributes;
//   - POST /DeviceProperties/Control: GetHouseholdID, GetZoneAttributes, GetZoneInfo;
//   - GET /xml/<Service>1.xml: each service's SCPD, the actions above and their arguments.
//
// In a House the rooms group and ungroup as they're asked to, and a group's coordinator fetches and plays an address:
// SetAVTransportURI, BecomeCoordinatorOfStandaloneGroup and Seek (play.go).
//
// With Set's "eq" it's a home theatre player: GetEQ and SetEQ, for night sound and speech
// enhancement. An EQType it hasn't is refused with 402. What a real one says to that isn't
// written down anywhere, so a client may go by the refusal only, and not by its number.
//
// As a real one, it refuses (UPnP error 402, Invalid Args) an InstanceID that's missing or not
// 0, a Channel other than Master, and a DesiredVolume out of 0-100, rather than clamp it;
// SetRelativeVolume takes any whole Adjustment and holds the result to 0-100. Any other action
// answers UPnP error 401 (Invalid Action) and is noted in the state's Unknown. There is no
// SSDP: Rimokon finds a speaker by the address in its config.
//
// And for tests, on the same port: GET /_sim/state (State) and POST /_sim/set (Set), which can
// have an action refused, never answered, or answered with something that isn't SOAP.
//
// This tests a client's side, after SoCo's expectations and Sonos's published UPnP service
// descriptions; it isn't Sonos firmware. It was Python first (tests/sim/sonos_sim.py), and
// answers as that did: testdata has the Python one's replies, and parity_test.go says where
// this one differs on purpose.
package sonos

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// DefaultPort is a Sonos's UPnP port. FreePort, in Options, is one nobody has.
const (
	DefaultPort = 1400
	FreePort    = -1
)

const (
	server    = "Linux UPnP/1.0 Sonos/80.1-55014 (ZPS27)"
	household = "Sonos_simulatedhousehold0000"
)

// Playback states, as AVTransport says them.
var playbackStates = []string{"PLAYING", "PAUSED_PLAYBACK", "STOPPED", "TRANSITIONING"}

// garbled are the answers that aren't SOAP: what the body is (or, for those that aren't
// HTTP, all that's sent).
var garbled = sync.OnceValue(func() map[string]string {
	return map[string]string{
		"junk": "<html>\x1b[2J\x1b]0;owned\x07not a Sonos</html>",
		// The answer past 128 KiB of padding: a client that reads at most 64 KiB never sees it
		"huge":       "<Padding>" + strings.Repeat(" ", 128*1024) + "</Padding><CurrentVolume>25</CurrentVolume>",
		"http503":    "Service Unavailable",
		"badstatus":  "\x1b[2J\x1b]0;owned\x07 device nonsense\r\n\r\n",
		"badversion": "HTTP/1.1 abc OK\r\n\r\n", // HTTP, but a status that isn't a number
		"hangup":     "",                        // the request is read, and the connection closed with no answer
	}
})

// Options: which speaker, and where. The zero value is Den, at volume 25, on 1400, on an
// address of its own.
type Options struct {
	Demo    bool   // use a free port and omit test routes and event callbacks
	Host    string // "": on Linux an address of its own in 127.0.0.0/8, elsewhere 127.0.0.1
	Port    int    // 0: 1400; FreePort: one nobody has, which Port says
	Name    string // the room's ("": Den)
	Volume  *int   // the volume it starts at, 0-100 (nil: 25)
	UID     string // RINCON_ and more ("": one made from its address)
	Network bool   // Host may be in 192.0.2.0/24, which a lab has on a network of its own
}

// Arg is one argument of a SOAP action.
type Arg struct{ Name, Value string }

// Args are an action's arguments, in the order they came; a name sent twice has its last
// value, in its first place.
type Args []Arg

// Get is name's value ("" if it wasn't sent).
func (as Args) Get(name string) string {
	v, _ := as.lookup(name)
	return v
}

func (as Args) lookup(name string) (string, bool) {
	for _, a := range as {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

func (as Args) object() *jsonv.Object {
	o := jsonv.NewObject()
	for _, a := range as {
		o.Set(a.Name, a.Value)
	}
	return o
}

// Action is a SOAP action a client asked for.
type Action struct {
	Service string // "RenderingControl"
	Action  string // "GetVolume"
	Args    Args
	Agent   string // the client's User-Agent
}

// State is the simulated speaker, and what clients did to it.
type State struct {
	Name     string
	Host     string
	UID      string // RINCON_...
	Volume   int
	Muted    bool
	Playback string            // PLAYING, PAUSED_PLAYBACK, STOPPED or TRANSITIONING
	Errors   map[string]string // the actions refused, and the UPnP error code each gets
	Silent   []string          // the actions never answered ("*": all)
	Garbled  map[string]string // the actions answered with something that isn't SOAP, and how
	Actions  []Action          // every one asked for
	Unknown  []string          // those it doesn't have: "AVTransport#Seek"
	EQ       map[string]int    // each EQType it has, and what it's at (Set's "eq")
	Fetches  []Fetch           // what it asked for, to play it (in a House)
}

// Sim is a running simulated Sonos.
type Sim struct {
	demo   bool
	host   string
	port   int
	uid    string
	serial string
	server simkit.Server
	done   chan struct{}   // closed by Close: a silent answer waits no more
	ctx    context.Context // done then too: for what it fetches
	cancel context.CancelFunc
	close  sync.Once

	mu                       sync.Mutex
	name                     string
	volume                   int
	muted                    bool
	playback                 string
	group                    []groupMember
	house                    *Household
	track                    *Track
	subscribed, unsubscribed int
	errors                   *jsonv.Object // action: its code (jsonv.Number), in the order given
	silent                   []string
	garbled                  *jsonv.Object // action: how (a string), in the order given
	actions                  []Action
	unknown                  []string
	eq                       map[string]int
	eqRefused                []string
	eqStuck, blocked         bool
	fetches                  []*Fetch
}

// Start starts the speaker; it's listening once Start returns.
func Start(opts Options) (*Sim, error) {
	if opts.Demo {
		if opts.Host == "" {
			opts.Host = "127.0.0.1"
		}
		if err := simkit.CheckDemoHost(opts.Host); err != nil {
			return nil, err
		}
		opts.Port = FreePort
	}
	if opts.Name == "" {
		opts.Name = "Den"
	}
	volume := 25
	if opts.Volume != nil {
		volume = *opts.Volume
	}
	if volume < 0 || volume > 100 {
		return nil, errors.New("the volume is 0-100")
	}
	if opts.Port < FreePort || opts.Port > 65535 {
		return nil, fmt.Errorf("%d isn't a port", opts.Port)
	}
	if opts.Host != "" {
		if err := simkit.CheckHost(opts.Host, opts.Network); err != nil {
			return nil, err
		}
		return start(opts, volume)
	}
	var s *Sim
	err := simkit.OwnHost(func(host string) (err error) {
		opts.Host = host
		s, err = start(opts, volume)
		return err
	})
	return s, err
}

func start(opts Options, volume int) (*Sim, error) {
	port := opts.Port
	switch port {
	case 0:
		port = DefaultPort
	case FreePort:
		port = 0
	}
	l, err := simkit.Listen(opts.Host, port)
	if err != nil {
		return nil, err
	}
	s := &Sim{demo: opts.Demo, host: opts.Host, port: l.Addr().(*net.TCPAddr).Port, done: make(chan struct{}), name: opts.Name,
		volume: volume, playback: "PLAYING", errors: jsonv.NewObject(), silent: []string{}, garbled: jsonv.NewObject(),
		actions: []Action{}, unknown: []string{}}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	mac := s.mac()
	s.serial = strings.ReplaceAll(mac, ":", "-") + ":9"
	s.uid = fmt.Sprintf("RINCON_%s0%d", strings.ReplaceAll(mac, ":", ""), s.port)
	if opts.UID != "" {
		s.uid = opts.UID
	}
	s.server.ServeHandler(l, nil, s)
	return s, nil
}

// mac is the speaker's, made from its address as the Python one made it: 02:00:00 and the
// first three bytes of uuid5(NAMESPACE_URL, host).
func (s *Sim) mac() string {
	namespaceURL := []byte{0x6b, 0xa7, 0xb8, 0x11, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}
	sum := sha1.Sum(append(namespaceURL, s.host...))
	return fmt.Sprintf("02:00:00:%02X:%02X:%02X", sum[0], sum[1], sum[2])
}

// Host is the address it serves on.
func (s *Sim) Host() string { return s.host }

// Port is its UPnP port, and the endpoints for tests'.
func (s *Sim) Port() int { return s.port }

// Close ends every connection, and returns once its port is free.
func (s *Sim) Close() error {
	s.close.Do(func() {
		close(s.done)
		s.cancel()
		s.server.Close()
	})
	return nil
}

// State is a copy of its state.
func (s *Sim) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := State{Name: s.name, Host: s.host, UID: s.uid, Volume: s.volume, Muted: s.muted, Playback: s.playing(),
		Errors: map[string]string{}, Silent: slices.Clone(s.silent), Garbled: map[string]string{},
		Actions: make([]Action, len(s.actions)), Unknown: slices.Clone(s.unknown), EQ: maps.Clone(s.eq)}
	for _, k := range s.errors.Keys {
		st.Errors[k] = string(s.errors.Get(k).(jsonv.Number))
	}
	for _, k := range s.garbled.Keys {
		st.Garbled[k] = s.garbled.Get(k).(string)
	}
	for i, a := range s.actions {
		a.Args = slices.Clone(a.Args)
		st.Actions[i] = a
	}
	for _, f := range s.fetches {
		st.Fetches = append(st.Fetches, *f)
	}
	return st
}

// playing is the state of its transport, or of its group's (s.mu held).
func (s *Sim) playing() string {
	if s.house != nil {
		return s.house.state(s.uid)
	}
	return s.playback
}

// stateJSON is GET /_sim/state's answer, as the Python one wrote it (s.mu held).
func (s *Sim) stateJSON() string {
	strs := func(l []string) []any {
		out := []any{}
		for _, x := range l {
			out = append(out, x)
		}
		return out
	}
	actions := []any{}
	for _, a := range s.actions {
		actions = append(actions, simkit.Dict("service", a.Service, "action", a.Action, "args", a.Args.object(), "agent", a.Agent))
	}
	return jsonv.Dumps(simkit.Dict("name", s.name, "host", s.host, "uid", s.uid, "volume", s.volume, "muted", s.muted,
		"playback", s.playing(), "errors", s.errors, "silent", strs(s.silent), "garbled", s.garbled,
		"actions", actions, "unknown", strs(s.unknown)), true)
}

// Set changes the speaker, as POST /_sim/set does: all of it, or, when a value is wrong, none.
// It takes State's volume (0-100), muted, playback and name, and:
//   - "errors": {"<action>": <UPnP error code>}: that action is refused with it ({} clears them);
//   - "silent": ["<action>", ...], or ["*"] for every one: the request is read and never
//     answered, so a client's timeout is what ends it;
//   - "garbled": {"<action>": how}: "junk", a 200 whose body isn't SOAP and holds a terminal's
//     escapes; "huge", one whose answer comes after more padding than any client reads;
//     "http503", HTTP 503 with no UPnP fault in it; "badstatus", a status line that isn't
//     HTTP, holding a terminal's escapes; "badversion", an HTTP status line whose status isn't
//     a number; "hangup", no answer, the connection closed;
//   - "eq": {"NightMode": 0 or 1, "DialogLevel": 0-4, "SpeechEnhanceEnabled": 0 or 1}: the EQTypes
//     it has and their values, as a home theatre player ({}: none, as it starts);
//   - "eq_refused": ["<EQType>", ...]: SetEQ of these is refused, and GetEQ isn't;
//   - "eq_stuck": true: SetEQ is answered, and changes nothing;
//   - "blocked": true: it reaches nobody that it asks for sound, as with a firewall on that computer;
//   - "clear": true: the actions asked for, and the unknown ones, go.
func (s *Sim) Set(changes map[string]any) error {
	o, err := simkit.Changes(changes)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set(o)
}

// set is Set, in the order the Python one checked things (s.mu held).
func (s *Sim) set(changes *jsonv.Object) error {
	if changes == nil {
		return errNotJSON
	}
	var volume int64
	if changes.Has("volume") {
		n, ok := wholeNumber(changes.Get("volume"))
		if !ok || n.Sign() < 0 || n.Cmp(big.NewInt(100)) > 0 {
			return errors.New("volume: 0-100")
		}
		volume = n.Int64()
	}
	if _, ok := changes.Get("muted").(bool); changes.Has("muted") && !ok {
		return errors.New("muted: true or false")
	}
	if p, ok := changes.Get("playback").(string); changes.Has("playback") && (!ok || !slices.Contains(playbackStates, p)) {
		return fmt.Errorf("playback: one of %s", strings.Join(playbackStates, ", "))
	}
	codes := jsonv.AsObject(changes.Get("errors"))
	if changes.Has("errors") {
		ok := codes != nil
		for _, k := range keys(codes) {
			_, whole := wholeNumber(codes.Get(k))
			ok = ok && whole
		}
		if !ok {
			return errors.New(`errors: {"<action>": <UPnP error code>}`)
		}
	}
	if _, ok := changes.Get("name").(string); changes.Has("name") && !ok {
		return errors.New("name: a string")
	}
	var silent []string
	if changes.Has("silent") {
		list, ok := changes.Get("silent").([]any)
		for _, a := range list {
			name, isStr := a.(string)
			ok = ok && isStr
			silent = append(silent, name)
		}
		if !ok {
			return errors.New(`silent: ["<action>", ...] or ["*"]`)
		}
	}
	how := jsonv.AsObject(changes.Get("garbled"))
	if changes.Has("garbled") {
		ok := how != nil
		for _, k := range keys(how) {
			kind, isStr := how.Get(k).(string)
			_, known := garbled()[kind]
			ok = ok && isStr && known
		}
		if !ok {
			return errors.New(`garbled: {"<action>": "junk", "huge", "http503", "badstatus", "badversion" or "hangup"}`)
		}
	}
	eq := map[string]int{}
	for _, k := range keys(jsonv.AsObject(changes.Get("eq"))) {
		n, ok := wholeNumber(jsonv.AsObject(changes.Get("eq")).Get(k))
		most, known := eqTypes[k]
		if !ok || !known || n.Sign() < 0 || n.Cmp(big.NewInt(int64(most))) > 0 {
			return errors.New(`eq: {"NightMode": 0-1, "DialogLevel": 0-4, "SpeechEnhanceEnabled": 0-1}`)
		}
		eq[k] = int(n.Int64())
	}
	if changes.Has("eq") {
		s.eq = eq
	}
	if changes.Has("eq_refused") {
		list, _ := changes.Get("eq_refused").([]any)
		s.eqRefused = nil
		for _, v := range list {
			name, _ := v.(string)
			s.eqRefused = append(s.eqRefused, name)
		}
	}
	if changes.Has("eq_stuck") {
		s.eqStuck = jsonv.Truthy(changes.Get("eq_stuck"))
	}
	if changes.Has("blocked") {
		s.blocked = jsonv.Truthy(changes.Get("blocked"))
	}
	if changes.Has("volume") {
		s.volume = int(volume)
	}
	if changes.Has("muted") {
		s.muted = changes.Get("muted").(bool)
	}
	if changes.Has("playback") {
		s.playback = changes.Get("playback").(string)
		if s.house != nil {
			s.house.playback(s.uid, s.playback)
		}
	}
	if changes.Has("name") {
		s.name = changes.Get("name").(string)
	}
	if changes.Has("errors") {
		s.errors = jsonv.NewObject()
		for _, k := range codes.Keys {
			n, _ := wholeNumber(codes.Get(k))
			s.errors.Set(k, jsonv.Number(n.String()))
		}
	}
	if changes.Has("silent") {
		s.silent = append([]string{}, silent...)
	}
	if changes.Has("garbled") {
		s.garbled = jsonv.NewObject()
		for _, k := range how.Keys {
			s.garbled.Set(k, how.Get(k))
		}
	}
	if jsonv.Truthy(changes.Get("clear")) {
		s.actions, s.unknown, s.fetches = []Action{}, []string{}, nil
	}
	return nil
}

func keys(o *jsonv.Object) []string {
	if o == nil {
		return nil
	}
	return o.Keys
}

// wholeNumber is v when it's an int to Python, but for true and false.
func wholeNumber(v any) (*big.Int, bool) {
	n, ok := v.(jsonv.Number)
	if !ok || n.IsFloat() {
		return nil, false
	}
	return new(big.Int).SetString(string(n), 10)
}
