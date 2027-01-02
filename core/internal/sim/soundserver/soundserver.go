//go:build linux || darwin

// Package soundserver is a stand-in for this computer's sound server, PipeWire with WirePlumber, as far
// as pactl shows it. A test has it in its own process (Start); the pactl that Rimokon runs (Pactl, one of
// a suite's Programs) asks it over the socket where the real server has its own. Test-only.
//
// What it does by itself is as WirePlumber 0.5's scripts have it (read on 2 January 2027 in
// /usr/share/wireplumber/scripts):
//   - The default output is the newest of those ever chosen that's there. With none of them it's the one
//     with the highest priority: a Bluetooth one (1010, monitors/bluez/name-node.lua) comes before a
//     sound card's (1009 for its analog output, monitors/alsa.lua).
//   - What plays follows the default output. What was moved to another output stays there, and goes to
//     the default one while that isn't there (linking.follow-default-target). Moved to the default
//     output, it follows that again.
//   - A player whose output goes away is paused (linking.pause-playback, linking/mpris-pause.lua).
package soundserver

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
)

// The priorities of outputs that nobody chose.
const (
	SoundCard = 1009
	Bluetooth = 1010
)

// Output is one of the outputs.
type Output struct {
	Name     string
	Priority int
	Volume   int // in percent
	Muted    bool
	index    int
}

// stream is something that plays.
type stream struct {
	to    string // the output it was moved to, "" while it follows the default one
	on    string // the one it plays on, "" for none
	stays bool   // on that one, whatever the default is (Stays)
}

// State is the server now.
type State struct {
	Default string
	Chosen  []string // as the default, the newest first
	Streams map[string]string
	Paused  []string       // what was playing on an output that went away
	Loudest map[string]int // the highest volume that anything has played with on each output
	Changes []string       // what pactl was told to change, in order
}

// Server is a running sound server.
type Server struct {
	// Stays has what plays stay on its output when another becomes the default one, as with PulseAudio
	// before version 14. Set it before anything plays.
	Stays bool
	// Before is told of each pactl before it's done, and may hold it up (nil: nobody is).
	Before func(args []string)

	mu       sync.Mutex
	listener net.Listener
	outputs  []*Output
	chosen   []string
	streams  map[string]*stream
	state    State // Paused, Loudest and Changes
	next     int
	refuses  map[string]bool
}

// Socket is where the server of a home with this runtime folder is.
func Socket(runtimeDir string) string { return filepath.Join(runtimeDir, "pulse", "native") }

// Start starts a server for the home with this runtime folder, with a sound card's output and one player
// on it. Close ends it.
func Start(runtimeDir string) (*Server, error) {
	socket := Socket(runtimeDir)
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, err
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		return nil, err
	}
	s := New()
	s.listener = l
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s, nil
}

// Speakers is the output that a server starts with, and Player what plays on it.
const (
	Speakers = "alsa_output.pci-0000_00_1f.3.analog-stereo"
	Player   = "71"
)

// New is a server that only Run reaches.
func New() *Server {
	s := &Server{streams: map[string]*stream{}, next: 50, refuses: map[string]bool{}}
	s.state.Loudest = map[string]int{}
	s.Plug(Output{Name: Speakers, Priority: SoundCard, Volume: 60})
	s.Play(Player)
	return s
}

// Close ends the server: pactl finds none from then on.
func (s *Server) Close() { s.listener.Close() }

// Plug adds an output.
func (s *Server) Plug(o Output) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	o.index = s.next
	s.outputs = append(s.outputs, &o)
	s.settle()
}

// Unplug takes one away. What played on it is paused, and goes to the default one.
func (s *Server) Unplug(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outputs = slices.DeleteFunc(s.outputs, func(o *Output) bool { return o.Name == name })
	for _, id := range slices.Sorted(maps.Keys(s.streams)) {
		if st := s.streams[id]; st.on == name {
			s.state.Paused = append(s.state.Paused, id)
			st.on = ""
		}
	}
	s.settle()
}

// Play starts something on the default output.
func (s *Server) Play(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.streams[id] = &stream{stays: s.Stays}
	s.settle()
}

// Ends is the end of something that plays.
func (s *Server) Ends(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.streams, id)
}

// Turn sets an output's volume, as its own buttons do.
func (s *Server) Turn(name string, percent int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.output(name); o != nil {
		o.Volume = percent
	}
	s.settle()
}

// Refuse has pactl fail with this command from now on, or not any more.
func (s *Server) Refuse(command string, refuses bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuses[command] = refuses
}

// Output is an output as it is now, and whether it's there.
func (s *Server) Output(name string) (Output, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.output(name); o != nil {
		return *o, true
	}
	return Output{}, false
}

// State is the server as it is now.
func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := State{Default: s.defaultOutput(), Chosen: slices.Clone(s.chosen), Streams: map[string]string{},
		Paused: slices.Clone(s.state.Paused), Loudest: maps.Clone(s.state.Loudest), Changes: slices.Clone(s.state.Changes)}
	for id, stream := range s.streams {
		st.Streams[id] = stream.on
	}
	return st
}

// output is the one of this name or number.
func (s *Server) output(name string) *Output {
	for _, o := range s.outputs {
		if o.Name == name || strconv.Itoa(o.index) == name {
			return o
		}
	}
	return nil
}

func (s *Server) defaultOutput() string {
	for _, name := range s.chosen {
		if s.output(name) != nil {
			return name
		}
	}
	var best *Output
	for _, o := range s.outputs {
		if best == nil || o.Priority > best.Priority {
			best = o
		}
	}
	if best == nil {
		return ""
	}
	return best.Name
}

// settle puts what plays where it belongs, and notes how loud it is there.
func (s *Server) settle() {
	def := s.defaultOutput()
	for _, st := range s.streams {
		switch {
		case st.to != "" && s.output(st.to) != nil:
			st.on = st.to
		case st.stays && st.on != "" && s.output(st.on) != nil:
		default:
			st.on = def
		}
		if o := s.output(st.on); o != nil && !o.Muted {
			s.state.Loudest[o.Name] = max(s.state.Loudest[o.Name], o.Volume)
		}
	}
}

// ---------- pactl ----------

// Answer is what pactl says, and its exit code.
type Answer struct {
	Code     int
	Out, Err string
}

// Pactl is the program: it asks the server of the home it's run in.
func Pactl(args []string) int {
	c, err := netdial.Dialer{}.DialContext(context.Background(), "unix", Socket(os.Getenv("XDG_RUNTIME_DIR")))
	if err != nil {
		fmt.Fprint(os.Stderr, "Connection failure: Connection refused\npa_context_connect() failed: Connection refused\n")
		return 1
	}
	defer c.Close()
	// The real one's answers are in the desktop's language
	line, _ := json.Marshal(append([]string{os.Getenv("LC_ALL")}, args...))
	fmt.Fprintf(c, "%s\n", line)
	var a Answer
	if json.NewDecoder(c).Decode(&a) != nil {
		fmt.Fprintln(os.Stderr, "Connection failure: Connection terminated")
		return 1
	}
	fmt.Print(a.Out)
	fmt.Fprint(os.Stderr, a.Err)
	return a.Code
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	line, _ := bufio.NewReader(c).ReadBytes('\n')
	var args []string
	if json.Unmarshal(line, &args) != nil || len(args) == 0 {
		return
	}
	a := s.Run(args[1:]...)
	if args[0] != "C" {
		a.Out = strings.NewReplacer("Volume:", "Lautstärke:", "Mute: yes", "Stumm: ja", "Mute: no", "Stumm: nein").Replace(a.Out)
	}
	json.NewEncoder(c).Encode(a)
}

var noSuch = Answer{1, "", "Failure: No such entity\n"}

// Run does what pactl with these arguments does.
func (s *Server) Run(args ...string) Answer {
	if s.Before != nil {
		s.Before(args)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(args) == 0 {
		return Answer{1, "", "No valid command specified.\n"}
	}
	if s.refuses[args[0]] {
		return Answer{1, "", "Failure: Input/Output error\n"}
	}
	command, args := args[0], args[1:]
	switch command {
	case "info":
		return Answer{Out: "Server Name: PulseAudio (on PipeWire, a stand-in)\n"}
	case "get-default-sink":
		return Answer{Out: cmp.Or(s.defaultOutput(), "@DEFAULT_SINK@") + "\n"}
	case "list":
		return s.list(args)
	}
	if strings.HasPrefix(command, "set-") || command == "move-sink-input" {
		s.state.Changes = append(s.state.Changes, strings.Join(append([]string{command}, args...), " "))
	}
	defer s.settle()
	if command == "move-sink-input" && len(args) == 2 {
		st, to := s.streams[args[0]], s.output(args[1])
		if st == nil || to == nil {
			return noSuch
		}
		if st.to, st.stays = to.Name, false; to.Name == s.defaultOutput() {
			st.to, st.on, st.stays = "", to.Name, s.Stays
		}
		return Answer{}
	}
	if len(args) == 0 || s.output(args[0]) == nil {
		return noSuch
	}
	return s.change(s.output(args[0]), command, args[1:])
}

func (s *Server) list(args []string) Answer {
	if len(args) != 2 || args[0] != "short" {
		return Answer{1, "", "Specify nothing, or one of: modules, sinks, sources, sink-inputs, source-outputs, clients, samples, cards\n"}
	}
	var b strings.Builder
	switch args[1] {
	case "sinks":
		for _, o := range s.outputs {
			fmt.Fprintf(&b, "%d\t%s\tPipeWire\ts16le 2ch 48000Hz\tSUSPENDED\n", o.index, o.Name)
		}
	case "sink-inputs":
		for _, id := range slices.Sorted(maps.Keys(s.streams)) {
			index := 4294967295 // what PulseAudio has for none
			if o := s.output(s.streams[id].on); o != nil {
				index = o.index
			}
			fmt.Fprintf(&b, "%s\t%d\t70\tPipeWire\tfloat32le 2ch 48000Hz\n", id, index)
		}
	}
	return Answer{Out: b.String()}
}

// change does a command with one output.
func (s *Server) change(o *Output, command string, args []string) Answer {
	switch {
	case command == "set-default-sink":
		s.chosen = append([]string{o.Name}, slices.DeleteFunc(s.chosen, func(name string) bool { return name == o.Name })...)
	case command == "get-sink-volume":
		raw := o.Volume * 65536 / 100
		return Answer{Out: fmt.Sprintf("Volume: front-left: %[1]d / %3[2]d%% / -1.00 dB,   front-right: %[1]d / %3[2]d%% / -1.00 dB\n        balance 0.00\n", raw, o.Volume)}
	case command == "get-sink-mute":
		return Answer{Out: map[bool]string{true: "Mute: yes\n", false: "Mute: no\n"}[o.Muted]}
	case command == "set-sink-volume" && len(args) == 1:
		n, err := strconv.Atoi(strings.TrimSuffix(args[0], "%"))
		if err != nil || !strings.HasSuffix(args[0], "%") {
			return Answer{1, "", "Invalid volume specification\n"}
		}
		o.Volume = n
	case command == "set-sink-mute" && len(args) == 1:
		o.Muted = args[0] == "1"
	default:
		return Answer{1, "", "No valid command specified.\n"}
	}
	return Answer{}
}
