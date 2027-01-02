//go:build linux || darwin

package androidtv

// Talking to the TV: rimokon voice (#188). What records is a stand-in (sim/recorder), and no microphone is touched.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/installhint"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/recorder"
)

const listening = "The TV is listening. Press Enter when you're done.\r\n"

// atLast is when what somebody ended is over on a slow computer too. By itself it would be over after half a minute.
const atLast = 15 * time.Second

// spokenFile has what's said: the simulator's sound, made by a formula.
func spokenFile() string {
	return contract.Repo("core/internal/sim/atvremote/testdata/voice-synthetic.pcm")
}

// newListener is a home whose TV listens to what's said to this computer, which has these recorders.
func newListener(t *testing.T, recorders ...string) *home {
	t.Helper()
	h := newTV(t)
	h.sim.Set(to{"features": features | 0x8, "voice_mode": "accept"})
	for _, name := range recorders {
		h.Install(name)
	}
	return h.with("MIC_STUB_SOUND="+spokenFile(), "MIC_STUB_LOG="+h.Path("recorders"))
}

// hears waits until the TV has some of the sound.
func (h *home) hears() {
	h.t.Helper()
	h.Until("the TV to hear something", func() bool { v := h.state().Voice; return v != nil && v.Bytes > 0 })
}

// wantHeard is that the TV heard all that was said, and then nothing but the silence that fills up the last piece. The
// rest is as for over.
func (h *home) wantHeard(others int) {
	h.t.Helper()
	v := h.over(others)
	said, err := os.ReadFile(spokenFile())
	must(h.t, err)
	if v.Bytes < len(said) {
		h.t.Errorf("the TV heard %d bytes of %d", v.Bytes, len(said))
		return
	}
	if sum := sha256.Sum256(append(said, make([]byte, v.Bytes-len(said))...)); v.SHA256 != hex.EncodeToString(sum[:]) {
		h.t.Errorf("the TV heard something else: %+v", v)
	}
}

// over is what the TV had heard when it was told that it's over. By then no recorder goes on, and only the connections
// that others need: a pipe's or a remote's.
func (h *home) over(others int) atvremote.VoiceState {
	h.t.Helper()
	h.Until("the end of what the TV hears", func() bool {
		s := h.state()
		return s.Voice != nil && s.Voice.Phase != "offered" && s.Voice.Phase != "streaming" && s.Open == others
	})
	h.wantQuiet()
	v := *h.state().Voice
	if v.Phase != "ended" {
		h.t.Errorf("the TV wasn't told that it's over: %+v", v)
	}
	return v
}

// records are the recorders' log so far.
func (h *home) records() []recorder.Entry {
	h.t.Helper()
	log, err := recorder.ReadLog(h.Path("recorders"))
	must(h.t, err)
	return log
}

// recorded are the recorders that recorded, in turn.
func (h *home) recorded() (names []string) {
	for _, e := range h.records() {
		if e.Argv != nil {
			names = append(names, e.Name)
		}
	}
	return names
}

// wantQuiet is that no recorder goes on.
func (h *home) wantQuiet() {
	h.t.Helper()
	for _, e := range h.records() {
		h.Until(e.Name+" to end", func() bool { return !runs(e.PID) })
	}
}

// noRecorder is what's said where there's none.
func noRecorder() string {
	if runtime.GOOS == "darwin" {
		return "recording what you say needs pw-record or arecord, which a Mac doesn't have. It works on Linux"
	}
	return "recording what you say needs pw-record (PipeWire) or arecord (ALSA). Install one: " + installhint.Recorder.Hint()
}

// runs says whether a process does: one that has ended is still there until its parent takes note.
func runs(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)) // (a Mac has none)
	_, state, _ := strings.Cut(string(stat), ") ")
	return err != nil && runtime.GOOS != "linux" || err == nil && !strings.HasPrefix(state, "Z")
}

// Each recorder records what's said, and the TV hears all of it, until Enter. One that doesn't work is no trouble as
// long as the other does.
func TestVoice(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		have []string
		env  string
		args []string
		used string
	}{
		{"PipeWire", []string{"pw-record", "arecord"}, "", []string{"voice"}, "pw-record"},
		{"PipeWire before 1.4", []string{"pw-record"}, "MIC_STUB_PIPEWIRE=1.2", []string{"living", "voice"}, "pw-record"},
		{"ALSA", []string{"arecord"}, "", []string{"tv", "voice"}, "arecord"},
		{"PipeWire that isn't running", []string{"pw-record", "arecord"}, "MIC_STUB_FAILS=pw-record", []string{"voice"}, "arecord"},
		{"PipeWire that only records to files", []string{"pw-record", "arecord"}, "MIC_STUB_PIPEWIRE=0.3.48", []string{"voice"}, "arecord"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newListener(t, c.have...)
			if c.env != "" {
				h = h.with(c.env)
			}
			tm := h.Terminal(c.args...)
			tm.WaitFor(listening)
			tm.Type("\r")
			tm.WantEnd(0)
			h.wantHeard(0)
			if got := h.recorded(); !slices.Equal(got, []string{c.used}) {
				t.Errorf("%q recorded, want %s", got, c.used)
			}
			if got := tm.Screen(); got != listening+"\r\n" {
				t.Errorf("the terminal shows %q", got)
			}
			h.wantKeys("SEARCH")
		})
	}
}

// Whatever ends it, the TV is told that it's over, and the microphone is let go.
func TestVoice_TheEnd(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		end  func(*contract.Terminal)
		code int
	}{
		{"Enter", func(tm *contract.Terminal) { tm.Type("\r") }, 0},
		{"the end of the input", func(tm *contract.Terminal) { tm.Type("\x04") }, 0},
		{"Ctrl-C", func(tm *contract.Terminal) { tm.CtrlC() }, -int(syscall.SIGINT)},
		{"kill", func(tm *contract.Terminal) { tm.Signal(syscall.SIGTERM) }, -int(syscall.SIGTERM)},
		{"the terminal closes", func(tm *contract.Terminal) { tm.SignalGroup(syscall.SIGHUP) }, -int(syscall.SIGHUP)},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise") // (it goes on for as long as it's let)
			tm := h.Terminal("voice")
			tm.WaitFor(listening)
			h.hears()
			asked := time.Now()
			c.end(tm)
			tm.WantEnd(c.code)
			h.over(0)
			if took := time.Since(asked); took > atLast {
				t.Errorf("it ended only after %v", took)
			}
		})
	}
}

// Nothing else may leave the microphone on.
func TestVoice_Killed(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_SOUND=") // (no sound comes, and nothing would tell it that nobody takes it)
	tm := h.Terminal("voice")
	h.Until("the recorder to begin", func() bool { return len(h.recorded()) == 1 })
	// With Ctrl-Z the recorder stops too: it's in the same process group
	if group, err := syscall.Getpgid(h.records()[0].PID); err != nil || group != tm.PID() {
		t.Errorf("the recorder is in the process group %d (%v), not in Rimokon's, %d", group, err, tm.PID())
	}
	if runtime.GOOS != "linux" {
		return // (a Mac has no recorder but this stand-in)
	}
	tm.Signal(syscall.SIGKILL)
	tm.WantEnd(-int(syscall.SIGKILL))
	h.wantQuiet()
}

// From a key of the desktop, say, there's nobody to press Enter.
func TestVoice_WithoutATerminal(t *testing.T) {
	h := newListener(t, "pw-record")
	p := h.Start("voice")
	p.CloseInput()
	h.hears()
	p.Signal(syscall.SIGTERM)
	p.Wait().Want(-int(syscall.SIGTERM), "The TV is listening, for half a minute at most.\n", "")
	h.over(0)
}

// A TV may hear by itself when a sentence is over.
func TestVoice_TheTVHasHeardEnough(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
	h.sim.Set(to{"voice_enough": 1})
	tm := h.Terminal("voice")
	tm.WantEnd(0)
	if got, want := tm.Screen(), listening+"The TV has stopped listening.\r\n"; got != want {
		t.Errorf("the terminal shows %q, want %q", got, want)
	}
	h.over(0)
}

// What goes wrong is said, with what to do about it, and nothing is left behind.
func TestVoice_Trouble(t *testing.T) {
	t.Parallel()
	arecord := installhint.Recorder.Hint()
	for _, c := range []struct {
		name string
		have []string
		env  string
		tv   to
		want string
	}{
		{"no recorder", nil, "", nil, noRecorder()},
		{"a PipeWire that only records to files", []string{"pw-record"}, "MIC_STUB_PIPEWIRE=0.3.48", nil,
			"this pw-record is too old, as it can only record to a file. arecord (ALSA) may do it: " + arecord},
		{"a PipeWire that isn't running", []string{"pw-record"}, "MIC_STUB_FAILS=pw-record", nil,
			"pw-record failed: error: pw_context_connect() failed: Host is down. arecord (ALSA) may do it: " + arecord},
		{"a recorder that fails", []string{"arecord"}, "MIC_STUB_FAILS=arecord", nil,
			"arecord failed: main:852: audio open error: No such file or directory"},
		{"no microphone", []string{"pw-record"}, "MIC_STUB_SOUND=", nil, "no sound came from the microphone. Is one connected?"},
		{"a microphone that's pulled out", []string{"pw-record"}, "MIC_STUB_THEN=gone", nil,
			"the recording ended early: pw-record failed: stream node 57 error: no target node available"},
		{"a TV in standby", []string{"pw-record"}, "", to{"power": "standby"}, "the TV is in standby. Turn it on first: rimokon -t living on"},
		{"a TV that refuses", []string{"pw-record"}, "", to{"voice_mode": "refuse"}, "the TV refused to listen. Is another remote talking to it?"},
		{"a TV that says nothing", []string{"pw-record"}, "", to{"voice_mode": "silent"},
			"the TV didn't start to listen. Try again, or try the microphone of its own remote"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newListener(t, c.have...)
			if c.env != "" {
				h = h.with(c.env)
			}
			if c.tv != nil {
				h.sim.Set(c.tv)
			}
			r := h.Beam("voice")
			if r.Code != 1 || r.Err != errf("%s", c.want) {
				t.Errorf("exit %d, stderr %q, want exit 1 and %q", r.Code, r.Err, errf("%s", c.want))
			}
			h.wantQuiet()
		})
	}
}

// Not every Android TV listens, and that's known once it's asked, whether or not there's a recorder here.
func TestVoice_ATVThatDoesntListen(t *testing.T) {
	h := newListener(t, "pw-record")
	h.sim.Set(to{"features": features})
	const said = "beam: the living (androidtv) can't listen to what you say\n"
	h.Beam("voice").Want(2, "", said)
	h.wantQuiet()
	must(t, os.Remove(h.Path("bin/pw-record")))
	h.Beam("tv", "voice").Want(2, "", said)
	h.wantKeys()
}

func TestVoice_TakesNoWords(t *testing.T) {
	h := newListener(t, "pw-record")
	h.Beam("voice", "play", "music").Want(2, "", errf("usage: rimokon voice   (then talk. Enter ends it)"))
	if h.state().Connections != 0 || h.recorded() != nil {
		t.Error("it talked to the TV all the same")
	}
}

func TestVoice_TheTVGoesAway(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
	tm := h.Terminal("voice")
	tm.WaitFor(listening)
	h.hears()
	h.sim.Set(to{"forget_client": true})
	tm.WantEnd(1)
	if got := strings.TrimPrefix(tm.Screen(), listening); got != "rimokon: the connection to the TV closed\r\n" {
		t.Errorf("the terminal shows %q", got)
	}
	h.wantQuiet()
}

// It's over before the TV listens, which a slow one does a while later. After Enter that still hears all that was said,
// and nobody is told that it listens now. A Ctrl-C doesn't wait for it, nor for a TV that says nothing at all.
func TestVoice_TheEndBeforeTheTVListens(t *testing.T) {
	t.Parallel()
	t.Run("Enter", func(t *testing.T) {
		h := newListener(t, "pw-record")
		h.sim.Set(to{"voice_delay": 1})
		tm := h.Terminal("voice")
		h.Until("the TV to be asked", func() bool { return slices.Contains(h.keys(), "SEARCH") })
		tm.Type("\r")
		tm.WantEnd(0)
		h.wantHeard(0)
		if got := tm.Screen(); got != "\r\n" {
			t.Errorf("the terminal shows %q", got)
		}
	})
	for name, c := range map[string]struct {
		tv    to
		there func(*home) bool
	}{
		"Ctrl-C, and the TV hasn't offered to": {to{"voice_mode": "silent"}, func(h *home) bool { return slices.Contains(h.keys(), "SEARCH") }},
		"Ctrl-C, and the TV says nothing":      {to{"silent": []string{"api"}}, func(h *home) bool { return h.state().Admitted == 1 }},
	} {
		t.Run(name, func(t *testing.T) {
			h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
			h.sim.Set(c.tv)
			tm := h.Terminal("voice")
			h.Until("the TV to be asked", func() bool { return c.there(h) && len(h.recorded()) == 1 })
			asked := time.Now()
			tm.CtrlC()
			tm.WantEnd(-int(syscall.SIGINT))
			if took := time.Since(asked); took > 2*time.Second { // (without it the TV has 3, or more)
				t.Errorf("it ended after %v", took)
			}
			h.wantQuiet()
			h.Until("the end of the connections", func() bool { s := h.state(); return s.Open == 0 && s.Admitted == 0 })
			if got := tm.Screen(); strings.Contains(got, "listening") || strings.Contains(got, "rimokon:") {
				t.Errorf("the terminal shows %q", got)
			}
		})
	}
}

// Two at once: the TV listens to the first, and the second is told.
func TestVoice_TwoAtOnce(t *testing.T) {
	h := newListener(t, "pw-record")
	tm := h.Terminal("voice")
	tm.WaitFor(listening)
	h.Beam("voice").Want(1, "", errf("the TV refused to listen. Is another remote talking to it?"))
	tm.Type("\r")
	tm.WantEnd(0)
	h.wantHeard(0)
}

// The phone's page and AI apps can start a scene. So no scene turns the microphone on, and that's said before its first
// line runs.
func TestVoice_NotInAScene(t *testing.T) {
	h := newListener(t, "pw-record")
	must(t, os.MkdirAll(h.Path("config/beam/scenes"), 0o700))
	for _, line := range []string{"voice", "tv voice", "-t living voice", "--tv=living tv voice"} {
		h.File("config/beam/scenes/talk", "key home\n"+line+"\n", 0o600)
		h.File("config/beam/scenes/evening", "key home\ntalk\n", 0o600)
		for _, scene := range []string{"talk", "evening"} {
			h.Beam(scene).Want(1, "", "beam: "+h.Path("config/beam/scenes/talk")+
				":2: a scene can't turn the microphone on (run rimokon voice yourself); nothing in the scene ran\n")
		}
	}
	h.wantKeys()
	if got := h.recorded(); got != nil {
		t.Errorf("%q recorded", got)
	}
}

// Nothing of what was said is anywhere but on its way to the TV: not in the log, and not in a file, whatever happens.
func TestVoice_NothingIsKept(t *testing.T) {
	h := newListener(t, "pw-record", "arecord").with("BEAM_LOG_DEBUG=1")
	sound, err := os.ReadFile(spokenFile())
	must(t, err)
	tm := h.with("MIC_STUB_THEN=noise").Terminal("voice")
	tm.WaitFor(listening)
	h.Until("the TV to hear what's said while it listens", func() bool { return h.state().Voice.Bytes > len(sound)+recorder.Rate })
	tm.Type("\r")
	tm.WantEnd(0)
	h.over(0)
	h.with("MIC_STUB_THEN=gone").Beam("voice")
	h.sim.Set(to{"voice_mode": "refuse"})
	h.Beam("voice")

	var forms [][]byte
	for at, sound := 0, append(sound[6000:6048:6048], recorder.Noise()...); at+48 <= len(sound); at += 48 {
		part := sound[at : at+48]
		forms = append(forms, part, []byte(hex.EncodeToString(part)), []byte(strings.Trim(fmt.Sprint(part), "[]")))
		for skip := range 3 { // (where base64's groups of three begin isn't known)
			forms = append(forms, []byte(base64.StdEncoding.EncodeToString(part[skip:skip+45])))
		}
	}
	files := 0
	must(t, filepath.WalkDir(h.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		for _, f := range forms {
			if bytes.Contains(b, f) {
				t.Errorf("%s has some of what was said", path)
			}
		}
		return nil
	}))
	if files == 0 {
		t.Error("there's nothing in the home")
	}
	log := said(h.read("state/beam/beam.log"))
	for _, want := range []string{"voice: exit 0 in ", "voice: exit 1 in "} {
		if !strings.Contains(log, want) {
			t.Errorf("the log has no %q: %q", want, log)
		}
	}
}

// ---------- the pipe ----------

const (
	readyToListen = `{"ready": true, "keyboard": true, "pad": "dpad", "hold_keys": ["UP", "DOWN", "LEFT", "RIGHT", "ENTER", "HOME", "BACK", "VOICE"]}`
	talking       = `{"talk": "listening"}`
	talkedOut     = `{"talk": "over"}`
	tappedOut     = `{"talk": "tapped"}`
)

// pipeThatTalks is the app's pipe to a TV that listens, ready.
func (h *home) pipeThatTalks() *pipe {
	h.t.Helper()
	p := h.pipe()
	p.expect(readyToListen, active, onLauncher)
	return p
}

// A key of the app is held to talk: the TV hears what's said until it's let go, or until anything else is pressed.
func TestPipe_Voice(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]string{"let go": "release VOICE", "another key": "key HOME"} {
		t.Run(name, func(t *testing.T) {
			h := newListener(t, "pw-record")
			p := h.pipeThatTalks()
			p.send("hold VOICE")
			p.expect(talking)
			p.send(end)
			h.wantHeard(1)
			p.send("key BACK")
			h.Until("the last key", func() bool { return slices.Contains(h.keys(), "BACK") })
			// Again, as often as one likes
			h.sim.Set(to{"clear": true})
			p.send("hold VOICE")
			p.expect(talking)
			p.send("release VOICE")
			h.wantHeard(1)
			if e := p.finish(); e != "" {
				t.Errorf("stderr %q", e)
			}
		})
	}
}

// A release that comes late is another key's: it doesn't cut what's being said.
func TestPipe_ALateReleaseDoesntEndIt(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
	p := h.pipeThatTalks()
	p.send("hold HOME", "hold VOICE", "release HOME")
	p.expect(talking)
	h.hears()
	had := h.state().Voice.Bytes
	h.Until("more sound", func() bool { return h.state().Voice.Bytes > had })
	p.send("release VOICE")
	h.over(1)
	p.finish()
	h.wantKeys("HOME/1", "HOME/2", "SEARCH")
}

// One that's only tapped is too short for a word. The TV isn't asked, and the app is told, as it says what to do.
func TestPipe_VoiceTapped(t *testing.T) {
	h := newListener(t, "pw-record")
	p := h.pipeThatTalks()
	p.send("hold VOICE", "release VOICE")
	p.expect(tappedOut)
	if e := p.finish(); e != "" {
		t.Errorf("stderr %q", e)
	}
	h.wantKeys()
	h.wantQuiet()
}

// When it's over by itself, the app is told while its key is still down, and why, if something went wrong. The pipe goes
// on.
func TestPipe_VoiceEndsByItself(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		have string
		env  string
		tv   to
		says []string
		why  string
	}{
		{"the TV has heard enough", "pw-record", "MIC_STUB_THEN=noise", to{"voice_enough": 1}, []string{talking, talkedOut}, ""},
		{"the TV refuses", "pw-record", "", to{"voice_mode": "refuse"}, []string{talkedOut}, "the TV refused to listen. Is another remote talking to it?"},
		{"the microphone is pulled out", "pw-record", "MIC_STUB_THEN=gone", nil, []string{talking, talkedOut},
			"the recording ended early: pw-record failed: stream node 57 error: no target node available"},
		{"the recorder fails", "arecord", "MIC_STUB_FAILS=arecord", nil, []string{talkedOut},
			"arecord failed: main:852: audio open error: No such file or directory"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newListener(t, c.have)
			if c.env != "" {
				h = h.with(c.env)
			}
			if c.tv != nil {
				h.sim.Set(c.tv)
			}
			p := h.pipeThatTalks()
			p.send("hold VOICE")
			p.expect(c.says...)
			p.send("release VOICE", "key HOME") // (it's let go at last)
			h.Until("the next key", func() bool { return slices.Contains(h.keys(), "HOME") })
			want := ""
			if c.why != "" {
				want = "beam: pipe: voice: " + c.why + "\n"
			}
			if e := p.finish(); e != want {
				t.Errorf("stderr %q, want %q", e, want)
			}
			h.wantQuiet()
		})
	}
}

// The app closes, or is killed, or the TV goes, while the key is down.
func TestPipe_TheEndWhileTalking(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		end  func(*home, *pipe)
		code int
	}{
		{"its input ends", func(_ *home, p *pipe) { p.CloseInput() }, 0},
		{"SIGTERM", func(_ *home, p *pipe) { p.Signal(syscall.SIGTERM) }, -int(syscall.SIGTERM)},
		{"the TV goes", func(h *home, _ *pipe) { h.sim.Set(to{"forget_client": true}) }, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
			p := h.pipeThatTalks()
			p.send("hold VOICE")
			p.expect(talking)
			h.hears()
			asked := time.Now()
			c.end(h, p)
			if r := p.Wait(); r.Code != c.code {
				t.Errorf("exit %d, want %d; stderr %q", r.Code, c.code, r.Err)
			}
			h.wantQuiet()
			if took := time.Since(asked); took > atLast {
				t.Errorf("it ended only after %v", took)
			}
			h.Until("the end of the connections", func() bool { return h.state().Open == 0 })
			if v := h.state().Voice; c.code != 1 && v.Phase != "ended" {
				t.Errorf("the TV wasn't told that it's over: %+v", v)
			}
		})
	}
}

// The app closes as soon as the key is let go: the TV still hears the last words.
func TestPipe_TheLastWordsAsItCloses(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*pipe){
		"its input ends": func(p *pipe) { p.CloseInput() },
		"SIGTERM":        func(p *pipe) { p.Signal(syscall.SIGTERM) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newListener(t, "pw-record")
			p := h.pipeThatTalks()
			p.send("hold VOICE")
			p.expect(talking)
			p.send("release VOICE")
			end(p)
			h.hearsItOut()
			p.Wait()
		})
	}
}

// hearsItOut is that the TV heard all that was said, and had a while to make it out before the connection went.
func (h *home) hearsItOut() {
	h.t.Helper()
	h.Until("the TV to be told that it's over", func() bool { return h.state().Voice.Phase == "ended" })
	told := time.Now()
	h.wantHeard(0)
	if had := time.Since(told); had < 500*time.Millisecond {
		h.t.Errorf("the TV had only %v to make it out", had)
	}
}

// The key is up again before a slow TV listens: it hears all that was said all the same. The app, whose key is up, is
// told nothing.
func TestPipe_VoiceLetGoBeforeTheTVListens(t *testing.T) {
	h := newListener(t, "pw-record")
	h.sim.Set(to{"voice_delay": 1})
	p := h.pipeThatTalks()
	p.send("hold VOICE")
	h.Until("the TV to be asked", func() bool { return slices.Contains(h.keys(), "SEARCH") })
	p.send("release VOICE")
	h.wantHeard(1)
	if e := p.finish(); e != "" {
		t.Errorf("stderr %q", e)
	}
}

// Held again as soon as it's up, while the TV still makes out what was said before: it hears that too.
func TestPipe_VoiceAgainAtOnce(t *testing.T) {
	h := newListener(t, "pw-record")
	p := h.pipeThatTalks()
	for range 3 {
		p.send("hold VOICE")
		p.expect(talking)
		p.send("release VOICE")
	}
	h.wantHeard(1)
	if v := h.state().Voice; v.SessionID != 3 {
		t.Errorf("the TV heard %d times what was said, want 3", v.SessionID)
	}
	if e := p.finish(); e != "" {
		t.Errorf("stderr %q", e)
	}
	h.wantKeys("SEARCH", "SEARCH", "SEARCH")
}

// The TV takes the connection for what's said and then says nothing on it. The remote's other keys go on, and it closes
// without waiting for the TV to be given up.
func TestPipe_VoiceOnATVThatHalfAnswers(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
	h.sim.Set(to{"api_budget": 1})
	p := h.pipeThatTalks()
	p.send("hold VOICE")
	h.Until("the other connection", func() bool { return h.state().Admitted == 2 && len(h.recorded()) == 1 })
	p.send("key HOME")
	h.Until("the next key", func() bool { return slices.Contains(h.keys(), "HOME") })
	p.send("hold VOICE")
	h.Until("the connection after that", func() bool { return h.state().Admitted == 3 && len(h.recorded()) == 2 })
	closes := time.Now()
	p.CloseInput()
	if r := p.Wait(); r.Code != 0 || r.Err != "" {
		t.Errorf("exit %d, stderr %q", r.Code, r.Err)
	}
	if took := time.Since(closes); took > 8*time.Second { // (four, and it's given up after ten)
		t.Errorf("it closed after %v", took)
	}
	h.wantQuiet()
	h.wantKeys("HOME")
}

// Where nothing is installed the key is there all the same on Linux, and says what to install.
func TestPipe_VoiceWithoutARecorder(t *testing.T) {
	h := newListener(t)
	p := h.pipe()
	if runtime.GOOS == "darwin" {
		p.expect(ready, active, onLauncher)
		p.finish()
		return
	}
	p.expect(readyToListen, active, onLauncher)
	p.send("hold VOICE")
	p.expect(talkedOut)
	if e, want := p.finish(), "beam: pipe: voice: "+noRecorder(); e != want+"\n" {
		t.Errorf("stderr %q, want %q", e, want)
	}
	h.wantKeys()
}

// ---------- the remote in a terminal ----------

// remoteThatTalks is the remote in a terminal, whose TV listens: how says how v is used there.
func (h *home) remoteThatTalks(how string) *contract.Terminal {
	h.t.Helper()
	tm := h.Terminal("remote")
	tm.WaitFor(remoteHelp)
	tm.WaitFor("        v talk to the TV (" + how + ")\r\n")
	tm.WaitRaw()
	return tm
}

// A terminal says when a key is pressed, and again and again while it's held, but not when it's let go. So Enter is the
// end, and it isn't an OK for the TV.
func TestRemote_Voice(t *testing.T) {
	h := newListener(t, "pw-record")
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("\r\nThe TV is listening. Press Enter when you're done.\r\n")
	tm.Type("vvv")
	h.hears()
	tm.Type("\r")
	h.wantHeard(1)
	tm.Type("h")
	h.Until("the next key", func() bool { return slices.Contains(h.keys(), "HOME") })
	h.wantKeys("SEARCH", "HOME")
	tm.Type("q")
	tm.WantEnd(0)
}

// A v that waited, while the remote connected say, would turn the microphone on when nobody expects it any more.
func TestRemote_ALateKeyTurnsNothingOn(t *testing.T) {
	h := newListener(t, "pw-record").with("BEAM_TEST_KEY_WAIT=0")
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("\r\nnot sent, the TV is taking too long\r\n")
	tm.Type("q")
	tm.WantEnd(0)
	if got := h.recorded(); len(got) != 0 {
		t.Errorf("recorded with %q", got)
	}
	h.wantKeys()
}

// Any other key ends it too, and does what it does.
func TestRemote_AnotherKeyEndsIt(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("The TV is listening.")
	h.hears()
	tm.Type("m")
	h.over(1)
	h.wantKeys("SEARCH", "VOLUME_MUTE")
	tm.Type("v")
	h.Until("the TV to listen again", func() bool { return strings.Count(tm.Screen(), "The TV is listening.") == 2 })
	tm.Type("q")
	tm.WantEnd(0)
	h.over(0)
}

const stillHears = "\r\nThe TV still hears what you said last. Ctrl-C ends it at once.\r\n"

// q, right after the last word. The terminal says why it isn't back at once.
func TestRemote_TheLastWordsAsItCloses(t *testing.T) {
	h := newListener(t, "pw-record")
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("The TV is listening.")
	tm.Type("q")
	tm.WaitFor(stillHears)
	h.hearsItOut()
	tm.WantEnd(0)
}

// By then the terminal is the person's again: what they type is for their shell.
func TestRemote_TypedWhileTheTVStillHears(t *testing.T) {
	h := newListener(t, "pw-record")
	tm := h.ScriptInTerminal("rimokon remote; read -r line; echo \"the shell has $line\"")
	tm.WaitFor("v talk to the TV")
	tm.WaitRaw()
	tm.Type("v")
	tm.WaitFor("The TV is listening.")
	tm.Type("q")
	tm.WaitFor(stillHears)
	tm.Type("the next command\r")
	tm.WaitFor("the shell has the next command\r\n")
	h.wantHeard(0)
	h.wantKeys("SEARCH")
}

func TestRemote_CtrlCDoesntWaitForTheLastWords(t *testing.T) {
	h := newListener(t, "pw-record")
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("The TV is listening.")
	tm.Type("q")
	tm.WaitFor(stillHears)
	asked := time.Now()
	tm.CtrlC()
	tm.WantEnd(-int(syscall.SIGINT))
	if took := time.Since(asked); took > 1500*time.Millisecond { // (the TV has 2 seconds without it)
		t.Errorf("it ended after %v", took)
	}
	h.over(0)
}

// What went wrong with talking is said at the end too.
func TestRemote_AMutedMicrophoneAsItCloses(t *testing.T) {
	h := newListener(t, "pw-record")
	h.File("muted.pcm", strings.Repeat("\x00", 20000), 0o600)
	tm := h.with("MIC_STUB_SOUND=" + h.Path("muted.pcm")).remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("The TV is listening.")
	tm.Type("q")
	tm.WaitFor("\r\nonly silence came from the microphone. Is it muted?\r\n")
	tm.WantEnd(0)
}

// A TV that's gone hears nothing more, so nothing is waited for.
func TestRemote_TheTVGoesWhileTalking(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("The TV is listening.")
	h.hears()
	h.sim.Set(to{"forget_client": true})
	tm.WantEnd(1)
	if s := tm.Screen(); strings.Contains(s, "still hears") || !strings.HasSuffix(s, "rimokon: the connection to the TV closed\r\n") {
		t.Errorf("the terminal shows %q", s)
	}
	h.wantQuiet()
}

// With Kitty's key events it's held: a release is the end, and so is another window.
func TestRemote_VoiceHeld(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]string{"let go": "\x1b[118;1:3u", "another window": "\x1b[O"} {
		t.Run(name, func(t *testing.T) {
			h := newListener(t, "pw-record").with("RIMOKON_REMOTE_KEY_EVENTS=1")
			tm := h.remoteThatTalks("hold it")
			tm.Type("\x1b[118;1:1;118u\x1b[118;1:2;118u")
			tm.WaitFor("\r\nThe TV is listening. Let go of v when you're done.\r\n")
			tm.Type("\x1b[118;1:2;118u")
			h.hears()
			tm.Type(end)
			h.wantHeard(1)
			// Only tapped
			tm.Type("\x1b[118;1:1;118u\x1b[118;1:3u")
			tm.WaitFor("\r\nhold v while you talk\r\n")
			tm.Type("\x1b[113;1:1;113u")
			tm.WantEnd(0)
			h.wantKeys("SEARCH")
			h.wantQuiet()
		})
	}
}

// A TV that stops listening, while v is still held: that doesn't start it again.
func TestRemote_TheTVHasHeardEnough(t *testing.T) {
	h := newListener(t, "pw-record").with("MIC_STUB_THEN=noise")
	h.sim.Set(to{"voice_enough": 1})
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	for still := 0; still < 20 && !tm.Ended(); { // it goes on to be held, for longer than a tap
		tm.Type("v")
		time.Sleep(30 * time.Millisecond) // as a key that's held repeats
		if strings.Contains(tm.Screen(), "\r\nThe TV has stopped listening.\r\n") {
			still++
		}
	}
	tm.Type("h")
	h.Until("the next key", func() bool { return slices.Contains(h.keys(), "HOME") })
	tm.Type("q")
	tm.WantEnd(0)
	h.wantKeys("SEARCH", "HOME")
	if got := h.recorded(); len(got) != 1 {
		t.Errorf("%q recorded", got)
	}
}

// What goes wrong is said, and the remote goes on.
func TestRemote_VoiceTrouble(t *testing.T) {
	h := newListener(t, "pw-record")
	h.sim.Set(to{"voice_mode": "refuse"})
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v")
	tm.WaitFor("\r\nthe TV refused to listen. Is another remote talking to it?\r\n")
	tm.Type("h")
	h.Until("the next key", func() bool { return slices.Contains(h.keys(), "HOME") })
	tm.Type("q")
	tm.WantEnd(0)
}

// v is no key where the TV doesn't listen, and isn't spoken of.
func TestRemote_ATVThatDoesntListen(t *testing.T) {
	h := newTV(t)
	h.Install("pw-record")
	h = h.with("MIC_STUB_LOG=" + h.Path("recorders"))
	tm := h.remote()
	before := tm.Screen()
	tm.Type("vh")
	h.Until("the next key", func() bool { return len(h.keys()) > 0 })
	tm.Type("q")
	tm.WantEnd(0)
	h.wantKeys("HOME")
	if s, got := tm.Screen(), h.recorded(); strings.Contains(before, "talk") || s != before+"\r\n" || got != nil {
		t.Errorf("the terminal shows %q, and %q recorded", s, got)
	}
}

// Once something else was pressed, v is pressed anew, however soon.
func TestRemote_VoiceAgainAtOnce(t *testing.T) {
	h := newListener(t, "pw-record")
	tm := h.remoteThatTalks("Enter when you're done")
	tm.Type("v\r")
	tm.WaitFor("\r\nnothing was said\r\n")
	tm.Type("v\rv")
	tm.WaitFor("The TV is listening.")
	tm.Type("\r")
	h.wantHeard(1)
	tm.Type("q")
	tm.WantEnd(0)
	h.wantKeys("SEARCH")
}

// VOICE is a key only where the TV listens, and only to hold. Nothing is recorded for any other.
func TestPipe_NoKeyForVoice(t *testing.T) {
	h := newTV(t)
	h.Install("pw-record")
	h = h.with("MIC_STUB_LOG=" + h.Path("recorders"))
	p := h.started()
	p.send("hold VOICE", "release VOICE", "key VOICE", "key HOME")
	h.Until("the next key", func() bool { return len(h.keys()) > 0 })
	if e, want := p.finish(), "beam: pipe: hold: unknown key\nbeam: pipe: key: unknown key 'VOICE'\n"; e != want {
		t.Errorf("stderr %q, want %q", e, want)
	}
	h.wantKeys("HOME")
	if got := h.recorded(); got != nil {
		t.Errorf("%q recorded", got)
	}
}
