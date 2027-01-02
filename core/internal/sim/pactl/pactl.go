// Package pactl stands in for pactl, for the tests of what pauses for a call. Which apps record is in a file
// that a test writes, and what it says of them has the form of pactl 17 with PipeWire 1.6's sound server,
// asked on a computer without any devices. With PulseAudio, what these tests need is the same.
//
// It's one of a test's own programs, called pactl: it runs the test binary again (Main).
package pactl

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// StateVariable names the file with the State. (Rimokon would give a variable with its own name another one.)
const StateVariable = "PACTL_STUB"

// State is what the sound server knows.
type State struct {
	Streams []Stream `json:"streams"`
	Silent  bool     `json:"silent,omitempty"` // it tells of no change: as for a stream that's only paused
	Gone    bool     `json:"gone,omitempty"`   // the sound server isn't there
	Old     bool     `json:"old,omitempty"`    // this pactl is from before 16, which writes no JSON
}

// Stream is an app's recording.
type Stream struct {
	Name    string `json:"name"`
	Program string `json:"program,omitempty"`
	ID      string `json:"id,omitempty"`
	Paused  bool   `json:"paused,omitempty"`  // it has the microphone, and takes nothing from it now
	Sound   bool   `json:"sound,omitempty"`   // it records what the computer plays, not the microphone
	Nothing bool   `json:"nothing,omitempty"` // there's no microphone for it
	Server  bool   `json:"server,omitempty"`  // it's no app's: a loopback or a filter of the sound server's own, which names none
}

// The sources: what the computer plays, and a microphone.
const (
	monitorIndex    = 37
	microphoneIndex = 40
	noSource        = 4294967295 // PA_INVALID_INDEX
)

// Server is the stand-in's sound server, as a test has it.
type Server struct {
	t    testing.TB
	file string
}

// Use makes the sound server in dir. Env is what the program that's tested needs for it.
func Use(t testing.TB, dir string) Server {
	s := Server{t, filepath.Join(dir, "pactl.json")}
	s.Set(State{})
	return s
}

// Env tells a program of it.
func (s Server) Env() string { return StateVariable + "=" + s.file }

// Set changes what the sound server knows, at once.
func (s Server) Set(st State) {
	s.t.Helper()
	said, err := json.Marshal(st)
	if err == nil {
		err = os.WriteFile(s.file+".new", said, 0o600)
	}
	if err == nil {
		err = os.Rename(s.file+".new", s.file)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

// Records is Set with these streams alone; none for a microphone that nobody uses.
func (s Server) Records(streams ...Stream) { s.t.Helper(); s.Set(State{Streams: streams}) }

// Asked is how often pactl has listed what (source-outputs, sources), or listened (subscribe).
func (s Server) Asked(what string) int {
	said, _ := os.ReadFile(s.file + ".runs")
	return strings.Count(string(said), " "+what+"\n")
}

// Main is pactl.
func Main(args []string) int {
	file := os.Getenv(StateVariable)
	if file == "" {
		fmt.Fprintln(os.Stderr, "the test's pactl has no "+StateVariable)
		return 2
	}
	if runs, err := os.OpenFile(file+".runs", os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600); err == nil {
		fmt.Fprintln(runs, "pactl "+strings.Join(args, " "))
		runs.Close()
	}
	now := load(file)
	if now.Gone {
		fmt.Fprintln(os.Stderr, "Connection failure: Connection refused\npa_context_connect() failed: Connection refused")
		return 1
	}
	switch strings.Join(args, " ") {
	case "subscribe":
		return subscribe(file, now)
	case "-f json list source-outputs", "-f json list sources":
		if now.Old {
			fmt.Fprintln(os.Stderr, "pactl: invalid option -- 'f'")
			return 1
		}
		list := sources()
		if args[3] == "source-outputs" {
			list = outputs(now)
		}
		said, _ := json.Marshal(list)
		if !inEnglish() { // it writes 0,00 in a language that does: no JSON
			said = []byte(strings.ReplaceAll(string(said), `"balance":0`, `"balance":0,00`))
		}
		os.Stdout.Write(append(said, '\n'))
		return 0
	}
	fmt.Fprintln(os.Stderr, "No valid command specified.")
	return 1
}

func inEnglish() bool { return os.Getenv("LC_ALL") == "C" }

func load(file string) State {
	var st State
	said, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(said, &st)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "the test's pactl:", err)
		return State{Gone: true}
	}
	return st
}

// object is a JSON object, its names in alphabetical order.
type object = map[string]any

func outputs(now State) []object {
	list := []object{}
	for i, s := range now.Streams {
		source := microphoneIndex
		if s.Sound {
			source = monitorIndex
		}
		if s.Nothing {
			source = noSource
		}
		about := object{"application.name": s.Name, "media.name": "something private", "media.class": "Stream/Input/Audio",
			"application.process.id": "27", "application.language": "C"}
		if s.Program != "" {
			about["application.process.binary"] = s.Program
		}
		if s.ID != "" {
			about["application.id"] = s.ID
		}
		var client, module any = "43", nil
		if s.Server { // as pactl 17 lists pactl load-module module-loopback; pw-loopback and a filter chain have no module either
			client, module = nil, "536870916"
			about = object{"media.name": "loopback-12-12 input", "media.class": "Stream/Input/Audio", "node.name": "input.loopback-12-12"}
		}
		list = append(list, object{"index": 44 + i, "driver": "PipeWire", "owner_module": module, "client": client, "source": source,
			"sample_specification": "s16le 2ch 44100Hz", "corked": s.Paused, "mute": false, "balance": 0, "properties": about})
	}
	return list
}

func sources() []object {
	source := func(index int, name, of string) object {
		class := "sound"
		if of != "" {
			class = "monitor"
		}
		return object{"index": index, "state": "RUNNING", "name": name, "driver": "PipeWire", "mute": false, "balance": 0,
			"monitor_source": of, "properties": object{"device.class": class}}
	}
	return []object{source(monitorIndex, "speakers.monitor", "speakers"), source(microphoneIndex, "microphone", "")}
}

// subscribe says what changes, until it's killed or the sound server goes.
func subscribe(file string, was State) int {
	event := "Event '%s' on %s #%d\n"
	if !inEnglish() {
		event = "Ereignis »%[1]s« auf Nr. %[3]d\n"
	}
	for ; ; time.Sleep(10 * time.Millisecond) {
		now := load(file)
		if now.Gone {
			fmt.Fprintln(os.Stderr, "Connection failure: Connection terminated")
			return 1
		}
		same := func(a, b Stream) bool { a.Paused, b.Paused = false, false; return a == b }
		for i := range max(len(now.Streams), len(was.Streams)) {
			var said string
			switch {
			case i >= len(was.Streams):
				said = "new"
			case i >= len(now.Streams):
				said = "remove"
			case !same(now.Streams[i], was.Streams[i]):
				said = "change"
			default:
				continue
			}
			if !now.Silent {
				if _, err := fmt.Printf(event, said, "source-output", 44+i); err != nil {
					return 1
				}
			}
		}
		was = now
	}
}
