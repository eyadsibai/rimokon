// Package recorder is a stand-in for the programs that record a microphone, for the tests of talking to a TV:
// PipeWire's pw-record and ALSA's arecord, and on a Mac Rimokon Sound, which macOS's open starts. No microphone is
// touched.
//
// The first two take the arguments and give the sound as the real ones do, read from their sources: pw-cat.c of PipeWire
// 0.3.48, 0.3.65, 1.0.5, 1.2.7, 1.4.2 and 1.6.0 (https://github.com/PipeWire/pipewire, src/tools) and
// aplay.c of alsa-utils 1.2.9 (https://github.com/alsa-project/alsa-utils). pw-record gives its sound in blocks of
// 4096 bytes, and what's left of it when it's asked to end. Both then end with exit code 1.
//
// What they record is set by the environment:
//
//	MIC_STUB_SOUND     the file with what's said, 16-bit samples of one channel, 8000 a second. It comes at once. None:
//	                   nothing ever comes, as with no microphone
//	MIC_STUB_THEN      what comes after that: nothing (""), noise, silence, or gone (it ends by itself, as when the
//	                   microphone is pulled out). noise and silence come as fast as from a real microphone. Of Rimokon
//	                   Sound also crash (it breaks down in the middle of a part) and odd (something else comes)
//	MIC_STUB_FAILS     the names of those that end at once with an error, as without PipeWire or without a sound card.
//	                   open starts nothing then, and RimokonSound breaks down without a word
//	MIC_STUB_WHY       what Rimokon Sound says in place of any sound, as when it may not use the microphone
//	MIC_STUB_PIPEWIRE  pw-record's version, default 1.6. Before 1.4 it has no --raw, and gives plain samples without
//	                   it; 0.3.48 only writes files
//	MIC_STUB_STUBBORN  1: it goes on when it's asked to end
//	MIC_STUB_SLOW      how long pw-record takes to say what it can, and Rimokon Sound to start, as on a busy computer
//	                   (150ms, say)
//	MIC_STUB_LOG       the file to which each adds an Entry when it starts to record, and one when it's asked to end
package recorder

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Rate is how many samples a second are in MIC_STUB_SOUND: the only rate they record at.
const Rate = 8000

// Entry is a line of the log.
type Entry struct {
	Name string    `json:"name"`
	Argv []string  `json:"argv,omitempty"` // it starts to record
	PID  int       `json:"pid"`
	End  string    `json:"end,omitempty"` // the signal that asked it to end
	At   time.Time `json:"at"`
}

// ReadLog is the log so far, and nothing when there's none. A line still being written isn't in it yet.
func ReadLog(file string) ([]Entry, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	lines := bytes.Split(b, []byte("\n"))
	var out []Entry
	for _, line := range lines[:len(lines)-1] {
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (e Entry) write() {
	f, err := os.OpenFile(os.Getenv("MIC_STUB_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return // nobody asked for a log
	}
	defer f.Close()
	e.PID, e.At = os.Getpid(), time.Now()
	b, _ := json.Marshal(e)
	f.Write(append(b, '\n'))
}

// Programs are all of them, by name.
var Programs = map[string]func(args []string) int{"pw-record": PipeWire, "arecord": ALSA, "open": Open, RimokonSound: Microphone}

// Main is a test binary's start: run under one of the names, it's that program, and doesn't return.
func Main() {
	if p := Programs[filepath.Base(os.Args[0])]; p != nil {
		os.Exit(p(os.Args[1:]))
	}
}

// PipeWire is pw-record.
func PipeWire(args []string) int {
	version := os.Getenv("MIC_STUB_PIPEWIRE")
	if version == "" {
		version = "1.6"
	}
	hasRaw, hasPipe := !slices.Contains([]string{"0.3.48", "0.3.65", "1.0", "1.2"}, version), version != "0.3.48"
	usage := "pw-record [options] [<file>|-]\n  -h, --help                            Show this help\n"
	if !hasPipe {
		usage = "pw-record [options] <file>\n  -h, --help                            Show this help\n"
	}
	usage += "      --rate                            Sample rate (req. for rec) (default 48000)\n"
	if hasRaw {
		usage += "  -a, --raw                             RAW mode\n"
	}
	settings, raw, to := map[string]string{"--rate": "48000", "--channels": "2", "--format": "s16"}, false, ""
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		_, known := settings[name]
		switch {
		case name == "--help":
			slow, _ := time.ParseDuration(os.Getenv("MIC_STUB_SLOW"))
			time.Sleep(slow)
			fmt.Print(usage)
			return 0
		case name == "--raw" && hasRaw:
			raw = true
		case known && joined:
			settings[name] = value
		case known && i+1 < len(args):
			i++
			settings[name] = args[i]
		case strings.HasPrefix(name, "--"):
			fmt.Fprintf(os.Stderr, "pw-record: unrecognized option '%s'\n%s", name, usage)
			return 1
		default:
			to = args[i]
		}
	}
	if fails("pw-record") {
		fmt.Fprintln(os.Stderr, "error: pw_context_connect() failed: Host is down")
		return 1
	}
	if to != "-" || !hasPipe {
		return refuse("pw-record", "it would write the sound to a file")
	}
	if settings["--rate"] != "8000" || settings["--channels"] != "1" || settings["--format"] != "s16" {
		return refuse("pw-record", fmt.Sprintf("there's only sound of 8000 Hz, one channel and s16, not of %v", settings))
	}
	out := bufio.NewWriterSize(os.Stdout, 4096) // as C's stdout is for a pipe
	if hasRaw && !raw {
		// From 1.4 on, - is a Sun audio file: its header, then samples with the high byte first
		header := append([]byte(".snd"), 0, 0, 0, 24, 255, 255, 255, 255, 0, 0, 0, 3)
		header = binary.BigEndian.AppendUint32(header, Rate)
		out.Write(binary.BigEndian.AppendUint32(header, 1))
		return record("pw-record", args, swapped{out}, out.Flush)
	}
	return record("pw-record", args, out, out.Flush)
}

// ALSA is arecord.
func ALSA(args []string) int {
	settings, quiet := map[string]string{"-t": "wav", "-f": "U8", "-r": "8000", "-c": "1"}, false
	for i := 0; i < len(args); i++ {
		_, known := settings[args[i]]
		switch {
		case args[i] == "-q":
			quiet = true
		case known && i+1 < len(args):
			i++
			settings[args[i-1]] = args[i]
		default:
			return refuse("arecord", "it would write the sound to "+args[i])
		}
	}
	if fails("arecord") {
		fmt.Fprintln(os.Stderr, "arecord: main:852: audio open error: No such file or directory")
		return 1
	}
	if settings["-f"] != "S16_LE" || settings["-r"] != "8000" || settings["-c"] != "1" {
		return refuse("arecord", fmt.Sprintf("there's only sound of 8000 Hz, one channel and S16_LE, not of %v", settings))
	}
	if settings["-t"] != "raw" {
		os.Stdout.WriteString("RIFF\xff\xff\xff\xffWAVEfmt ")
	}
	if !quiet {
		fmt.Fprintln(os.Stderr, "Recording raw data 'stdout' : Signed 16 bit Little Endian, Rate 8000 Hz, Mono")
	}
	return record("arecord", args, os.Stdout, func() error { return nil })
}

// refuse is for arguments that this stand-in has no sound for, and that would be a mistake in Rimokon.
func refuse(name, why string) int {
	fmt.Fprintf(os.Stderr, "%s stand-in: %s\n", name, why)
	return 3
}

func fails(name string) bool {
	return slices.Contains(strings.Fields(os.Getenv("MIC_STUB_FAILS")), name)
}

// record gives the sound to out until it's asked to end. atEnd gives what's still held back.
func record(name string, args []string, out io.Writer, atEnd func() error) int {
	asked := make(chan os.Signal, 2)
	signal.Notify(asked, syscall.SIGTERM, syscall.SIGINT)
	Entry{Name: name, Argv: args}.write()
	gone := sounds(name, out, asked)
	atEnd()
	if gone {
		fmt.Fprintln(os.Stderr, "stream node 57 error: no target node available")
	}
	return 1
}

// sounds gives the sound to out until it's asked to end, or nobody takes it any more. gone is whether the microphone was
// before that.
func sounds(name string, out io.Writer, asked <-chan os.Signal) (gone bool) {
	if said, err := os.ReadFile(os.Getenv("MIC_STUB_SOUND")); err == nil {
		out.Write(said)
	}
	then := os.Getenv("MIC_STUB_THEN")
	if slices.Contains([]string{"gone", "crash", "odd"}, then) {
		return true
	}
	more := Noise()
	if then != "noise" {
		clear(more)
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case s := <-asked:
			Entry{Name: name, End: s.String()}.write()
			if os.Getenv("MIC_STUB_STUBBORN") == "" {
				return false
			}
		case <-tick.C:
			if then == "noise" || then == "silence" {
				if _, err := out.Write(more); err != nil {
					return false
				}
			}
		}
	}
}

// Noise is what comes every tenth of a second with MIC_STUB_THEN=noise.
func Noise() []byte {
	b := make([]byte, 2*Rate/10)
	for i := range b {
		b[i] = byte(i * 7 % 251)
	}
	return b
}

// swapped writes samples with the high byte first.
type swapped struct{ to io.Writer }

func (s swapped) Write(b []byte) (int, error) {
	other := make([]byte, len(b))
	for i := range b {
		other[i] = b[i^1]
	}
	return s.to.Write(other)
}
