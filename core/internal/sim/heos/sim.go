//go:build linux || darwin

// Package heos simulates a HEOS speaker for tests of the HEOS CLI over TCP.
//
//	sim, err := heos.Start(heos.Options{})            // on an address of its own, port 1255
//	sim.Set(map[string]any{"mode": "chatty"})          // as POST /_sim/set
//	sim.State().Calls                                  // as GET /_sim/state
//	sim.Close()
//
// The CLI (Denon/Sound United, "HEOS CLI Protocol Specification" 1.10, sections 3.1-3.2 and
// 4.2): a command is one line, heos://group/command?attr=value&..., and each answer one JSON
// object on a line, {"heos": {"command", "result", "message"}, "payload"}. The command name is
// padded as the spec's own examples are (" player/ get_volume "), and a player's pid is a JSON
// number, as a real one sends it (-1265838431, say). It answers get_players, get_volume,
// set_volume, volume_up, volume_down (step 1-10), get_mute, set_mute and get_play_state; a pid
// it doesn't know is refused with eid 2, "ID Not Valid", as a real one does, and any other
// command with eid 1.
//
// With Set's "groups" its players can be grouped (4.3): get_groups, and set_group, whose first pid leads. A
// player in a group has the leader's pid as its gid in get_players. What the document doesn't say is refused:
// a player that's taken from another group, and a leader's group handed on.
//
// For tests, over plain HTTP on a port of its own: GET /_sim/state (State) and POST /_sim/set
// (Set), which can have it answer as other firmware does, or not as HEOS at all.
//
// The recordings in testdata give the expected replies. See parity_test.go for exceptions.
package heos

import (
	"bufio"
	"errors"
	"fmt"
	"math/big"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// DefaultPort is the CLI's, a real speaker's. ControlPort is the endpoints for tests': no
// HEOS port, but one beside it. FreePort, in Options, is one nobody has.
const (
	DefaultPort = 1255
	ControlPort = 1256
	FreePort    = -1
)

// Modes are how it answers: "ok"; "chatty" (an event and a "command under process" before
// each answer); "terse" (as real firmware answers: command names unpadded, and an event, with
// no "result", before each answer); "silent" (reads the command, never answers); "garbled" (a
// line that isn't JSON); "not-an-object" (a JSON list); "huge" (a line past any sane size,
// without its end); "hangup" (reads the command and hangs up); "nan" (a NaN beside each
// answer, making the line invalid JSON).
var Modes = []string{"ok", "chatty", "terse", "silent", "garbled", "not-an-object", "huge", "hangup", "nan"}

var playStates = []string{"play", "pause", "stop"}

const (
	newVolume = 20         // a player Set adds starts here
	huge      = 300 * 1024 // past the driver's 256 KiB line cap
)

// Options: where. The zero value is on 1255 and 1256, on an address of its own.
type Options struct {
	Host        string // "": on Linux an address of its own in 127.0.0.0/8, elsewhere 127.0.0.1
	Port        int    // the CLI's (0: 1255; FreePort: one nobody has, which Port says)
	ControlPort int    // /_sim/'s (0: 1256; FreePort: one nobody has, which ControlPort says)
	Network     bool   // Host may be in 192.0.2.0/24, which a lab has on a network of its own
}

// Player is one of the players get_players lists.
type Player struct {
	Name, Model, IP string // "" when not given
	PID             string // The player ID as text, including the sign.
}

// State is the simulated speaker, and what clients sent it.
type State struct {
	Host       string
	Players    []Player
	Volume     map[string]int  // by pid
	Muted      map[string]bool // by pid
	Play       string          // play, pause or stop: every player's
	Mode       string          // one of Modes
	Refuse     map[string]string
	StringPIDs bool       // get_players sends each pid as a string
	Groups     [][]string // the pids in each group, the leader's first
	Calls      []string   // every CLI line received, stripped
}

// Sim is a running simulated HEOS speaker.
type Sim struct {
	host        string
	cli         net.Listener
	control     simkit.Server
	controlPort int
	wg          sync.WaitGroup

	mu         sync.Mutex
	closed     bool
	closing    func()        // a test's: run by the first Close, after its lock
	done       chan struct{} // closed once the first Close has freed the ports
	conns      map[net.Conn]bool
	players    []*jsonv.Object // each as given, its pid a jsonv.Number or a string
	volume     *jsonv.Object   // pid: jsonv.Number, in the players' order
	muted      *jsonv.Object   // pid: bool
	play, mode string
	refuse     *jsonv.Object // nil: none
	stringPIDs bool
	grouping   bool       // they can be grouped
	groups     [][]string // the pids in each group, the leader's first
	groupStuck bool       // set_group says yes, and leaves the last one out
	calls      []string
}

// Start starts the speaker; it's listening once Start returns.
func Start(opts Options) (*Sim, error) {
	for _, p := range []int{opts.Port, opts.ControlPort} {
		if p < FreePort || p > 65535 {
			return nil, fmt.Errorf("%d isn't a port", p)
		}
	}
	if opts.Host != "" {
		if err := simkit.CheckHost(opts.Host, opts.Network); err != nil {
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
	cli, err := simkit.Listen(opts.Host, port(opts.Port, DefaultPort))
	if err != nil {
		return nil, err
	}
	control, err := simkit.Listen(opts.Host, port(opts.ControlPort, ControlPort))
	if err != nil {
		cli.Close()
		return nil, err
	}
	s := &Sim{host: opts.Host, cli: cli, controlPort: control.Addr().(*net.TCPAddr).Port, conns: map[net.Conn]bool{}, done: make(chan struct{})}
	s.reset()
	s.control.ServeHandler(control, nil, s)
	s.wg.Add(1)
	go s.serveCLI()
	return s, nil
}

// Host is the address it serves on.
func (s *Sim) Host() string { return s.host }

// Port is the CLI's port.
func (s *Sim) Port() int { return s.cli.Addr().(*net.TCPAddr).Port }

// ControlPort is the port of /_sim/state and /_sim/set.
func (s *Sim) ControlPort() int { return s.controlPort }

// Close ends every connection, and returns once its ports are free.
func (s *Sim) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		<-s.done // another Close is at it: returns once it has freed them
		return nil
	}
	s.closed = true
	s.cli.Close()
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
	if s.closing != nil {
		s.closing()
	}
	s.control.Close()
	s.wg.Wait()
	close(s.done)
	return nil
}

// reset is the speaker as it started (s.mu held, or not yet shared).
func (s *Sim) reset() {
	s.players = []*jsonv.Object{
		simkit.Dict("name", "Den", "pid", jsonv.Number("-1234"), "model", "HEOS 1", "ip", s.host),
		simkit.Dict("name", "Kitchen", "pid", jsonv.Number("77"), "model", "HEOS 3", "ip", "192.0.2.77")}
	s.volume = simkit.Dict("-1234", jsonv.Number("30"), "77", jsonv.Number("10"))
	s.muted = simkit.Dict("-1234", false, "77", false)
	s.play, s.mode, s.refuse, s.calls = "play", "ok", nil, []string{}
	s.stringPIDs = false
	s.grouping, s.groups, s.groupStuck = false, nil, false
}

// State is a copy of its state.
func (s *Sim) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := State{Host: s.host, Volume: map[string]int{}, Muted: map[string]bool{}, Play: s.play, Mode: s.mode,
		StringPIDs: s.stringPIDs, Calls: slices.Clone(s.calls)}
	for _, g := range s.groups {
		st.Groups = append(st.Groups, slices.Clone(g))
	}
	for _, p := range s.players {
		text := func(k string) string {
			if v, ok := p.Get(k).(string); ok {
				return v
			}
			return ""
		}
		st.Players = append(st.Players, Player{Name: text("name"), Model: text("model"), IP: text("ip"), PID: jsonv.Str(p.Get("pid"))})
	}
	for _, k := range s.volume.Keys {
		st.Volume[k], _ = strconv.Atoi(string(s.volume.Get(k).(jsonv.Number)))
	}
	for _, k := range s.muted.Keys {
		st.Muted[k] = s.muted.Get(k).(bool)
	}
	if s.refuse != nil {
		st.Refuse = map[string]string{}
		for _, k := range s.refuse.Keys {
			st.Refuse[k] = jsonv.Str(s.refuse.Get(k))
		}
	}
	return st
}

// stateJSON builds the reply to GET /_sim/state. The caller holds s.mu.
func (s *Sim) stateJSON() string {
	players, calls := []any{}, []any{}
	for _, p := range s.players {
		players = append(players, p)
	}
	for _, c := range s.calls {
		calls = append(calls, c)
	}
	var refuse any
	if s.refuse != nil {
		refuse = s.refuse
	}
	return jsonv.Dumps(simkit.Dict("host", s.host, "players", players, "volume", s.volume, "muted", s.muted,
		"play", s.play, "mode", s.mode, "refuse", refuse, "string_pids", s.stringPIDs, "calls", calls), true)
}

// Set changes the speaker, as POST /_sim/set does: all of it, or, when a value is wrong, none
// (but reset). It takes:
//   - "players": [{"name", "pid", "model", "ip"?}, ...] (a player without "ip", as an older CLI
//     lists it; pid a whole number, kept as given). These are the players that answer: one
//     left out is refused (eid 2) and loses its volume and mute, one added starts at 20;
//   - "string_pids": true: get_players sends each pid as a string ("-1234"), as some firmware
//     does;
//   - "groups": [["<pid>", "<pid>", ...], ...], the leader's first: they're grouped so, and can be
//     grouped from then on ([]: none is yet); nil: they can't be, as it starts;
//   - "group_stuck": true: set_group says yes, and leaves the last player out;
//   - "volume": {"<pid>": 0-100}, "muted": {"<pid>": true|false}, of a player there is;
//   - "play": "play", "pause" or "stop" (every player's state);
//   - "mode": how it answers, one of Modes;
//   - "refuse": nil, or {"eid": N, "text": "..."}: every player command is refused with that;
//   - "reset": true: as it started (applied first, so the rest changes that);
//   - "clear": true: the calls go.
func (s *Sim) Set(changes map[string]any) error {
	o, err := simkit.Changes(changes)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set(o)
}

// set applies changes in order. The caller holds s.mu.
func (s *Sim) set(changes *jsonv.Object) error {
	if changes == nil {
		return errNotJSON
	}
	if jsonv.Truthy(changes.Get("reset")) { // first: the other changes apply to a speaker as it starts
		s.reset()
	}
	// Check everything before changing anything else
	var players []*jsonv.Object
	if changes.Has("players") {
		list, ok := changes.Get("players").([]any)
		for _, p := range list {
			o := jsonv.AsObject(p)
			ok = ok && o.Has("pid")
			players = append(players, o)
		}
		if !ok {
			return errors.New(`players: [{"name", "pid", "model", "ip"}, ...]`)
		}
		for _, p := range players {
			_, isText := p.Get("pid").(string)
			if _, whole := wholeNumber(p.Get("pid")); !isText && !whole {
				return errors.New("players: each pid a whole number")
			}
		}
	} else {
		players = s.players
	}
	volume, muted := jsonv.AsObject(changes.Get("volume")), jsonv.AsObject(changes.Get("muted"))
	for _, k := range []string{"volume", "muted"} {
		if changes.Has(k) && jsonv.AsObject(changes.Get(k)) == nil {
			return fmt.Errorf(`%s: {"<pid>": value}`, k)
		}
	}
	for _, k := range keys(volume) {
		if n, ok := wholeNumber(volume.Get(k)); !ok || n.Sign() < 0 || n.Cmp(big.NewInt(100)) > 0 {
			return errors.New("volume: 0-100")
		}
	}
	for _, k := range keys(muted) {
		if _, ok := muted.Get(k).(bool); !ok {
			return errors.New("muted: true or false")
		}
	}
	var pids []string
	for _, p := range players {
		pids = append(pids, pid(p))
	}
	var unknown []string
	for _, k := range append(keys(volume), keys(muted)...) {
		if !slices.Contains(pids, k) && !slices.Contains(unknown, k) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("volume, muted: no player with pid %s", strings.Join(unknown, ", "))
	}
	groups, err := groupsOf(changes.Get("groups"), pids)
	if err != nil {
		return err
	}
	play, mode := s.play, s.mode
	if changes.Has("play") {
		if play, _ = changes.Get("play").(string); !slices.Contains(playStates, play) {
			return fmt.Errorf("play: one of %s", strings.Join(playStates, ", "))
		}
	}
	if changes.Has("mode") {
		if mode, _ = changes.Get("mode").(string); !slices.Contains(Modes, mode) {
			return fmt.Errorf("mode: one of %s", strings.Join(Modes, ", "))
		}
	}
	refuse := s.refuse
	if changes.Has("refuse") {
		v := changes.Get("refuse")
		refuse = jsonv.AsObject(v)
		ok := v == nil || refuse != nil
		for _, k := range keys(refuse) {
			ok = ok && (k == "eid" || k == "text")
		}
		if !ok {
			return errors.New(`refuse: null or {"eid": N, "text": "..."}`)
		}
	}
	if changes.Has("players") {
		// The players are who answers: a player gone takes its state with it, a new one starts
		// at volume 20, unmuted
		s.players = nil
		for _, p := range players {
			c := jsonv.NewObject()
			for _, k := range p.Keys {
				c.Set(k, p.Get(k))
			}
			if n, ok := wholeNumber(c.Get("pid")); ok {
				c.Set("pid", jsonv.Number(n.String()))
			}
			s.players = append(s.players, c)
		}
		v, m := jsonv.NewObject(), jsonv.NewObject()
		for _, id := range pids {
			v.Set(id, jsonv.Number(strconv.Itoa(newVolume)))
			if s.volume.Has(id) {
				v.Set(id, s.volume.Get(id))
			}
			m.Set(id, s.muted.Has(id) && s.muted.Get(id).(bool))
		}
		s.volume, s.muted = v, m
	}
	for _, k := range keys(volume) {
		n, _ := wholeNumber(volume.Get(k))
		s.volume.Set(k, jsonv.Number(n.String()))
	}
	for _, k := range keys(muted) {
		s.muted.Set(k, muted.Get(k))
	}
	s.play, s.mode, s.refuse = play, mode, refuse
	if changes.Has("groups") {
		s.grouping, s.groups = changes.Get("groups") != nil, groups
	}
	if changes.Has("group_stuck") {
		s.groupStuck = jsonv.Truthy(changes.Get("group_stuck"))
	}
	if changes.Has("string_pids") {
		s.stringPIDs = jsonv.Truthy(changes.Get("string_pids"))
	}
	if jsonv.Truthy(changes.Get("clear")) {
		s.calls = []string{}
	}
	return nil
}

// pid returns the text used for a player ID in command replies.
func pid(p *jsonv.Object) string { return jsonv.Str(p.Get("pid")) }

func keys(o *jsonv.Object) []string {
	if o == nil {
		return nil
	}
	return o.Keys
}

// wholeNumber accepts only JSON integers. A boolean or a number with a decimal point fails.
func wholeNumber(v any) (*big.Int, bool) {
	n, ok := v.(jsonv.Number)
	if !ok || n.IsFloat() {
		return nil, false
	}
	return new(big.Int).SetString(string(n), 10)
}

// serveCLI takes CLI connections until Close.
func (s *Sim) serveCLI() {
	defer s.wg.Done()
	for {
		conn, err := s.cli.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			conn.Close()
			return
		}
		s.conns[conn] = true
		s.wg.Add(1)
		s.mu.Unlock()
		go s.serveConn(conn)
	}
}

// serveConn handles one command per line until the client or speaker hangs up.
func (s *Sim) serveConn(conn net.Conn) {
	defer s.wg.Done()
	defer func() {
		conn.Close()
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
	}()
	br := bufio.NewReader(conn)
	for {
		raw, err := br.ReadString('\n')
		if raw == "" {
			return
		}
		out, how := s.answer(textfmt.Strip(textfmt.DecodeReplace([]byte(raw))))
		switch how {
		case silent: // hold the connection open, never answer
			br.WriteTo(discard{})
			return
		case hangUp:
			return
		}
		if _, werr := conn.Write(out); werr != nil || err != nil {
			return
		}
	}
}

type discard struct{}

func (discard) Write(b []byte) (int, error) { return len(b), nil }
