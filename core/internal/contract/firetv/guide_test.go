//go:build linux || darwin

package firetv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/adb"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

// guide is what docs/testing-on-a-real-tv.md has a person do with a real Fire TV (#15), in a home with the simulated
// one.
type guide struct {
	*home
	text  string
	tried map[string]bool // its commands: whether the test has used them
}

func openGuide(t *testing.T, as map[string]any) *guide {
	t.Helper()
	page, err := os.ReadFile(contract.Repo("docs/testing-on-a-real-tv.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, text, _ := strings.Cut(string(page), "\n### An Amazon Fire TV\n")
	text, _, _ = strings.Cut(text, "\n### ")
	g := &guide{home: newHouse(t, as), text: text, tried: map[string]bool{}}
	for _, code := range regexp.MustCompile("`(rimokon [^`\n]*)`").FindAllStringSubmatch(text, -1) {
		g.tried[code[1]] = false
	}
	return g
}

// has is a command as the guide has it.
func (g *guide) has(command string) string {
	g.t.Helper()
	if _, ok := g.tried[command]; !ok {
		g.t.Errorf("the guide has no %q", command)
	}
	g.tried[command] = true
	return command
}

// try types a command of the guide's, with name where the guide has <...>.
func (g *guide) try(command, name string, code int, says string) {
	g.t.Helper()
	g.in(g.Home, command, name, code, says)
}

func (g *guide) in(h *contract.Home, command, name string, code int, says string) {
	g.t.Helper()
	p := h.Script(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(g.has(command), name))
	p.CloseInput()
	if r := p.Wait(); r.Code != code || !strings.Contains(r.Out+r.Err, says) {
		g.t.Errorf("$ %s\nexit %d, %q, %q; want exit %d and %q", command, r.Code, r.Out, r.Err, code, says)
	}
}

// shows says whether the TV is awake with this app on its screen.
func (g *guide) shows(app string) {
	g.t.Helper()
	if st := g.tv.State(); st.App != app || st.Power != "Awake" {
		g.t.Errorf("the TV is %s and shows %s, want %s", st.Power, st.App, app)
	}
}

// The guide's checks, in its order: each command works as it's written there, and none is left out here.
func TestChecksForARealTV(t *testing.T) {
	const launcher = "com.amazon.tv.launcher"
	g := openGuide(t, map[string]any{"debugging": false})

	// Setup
	g.has("rimokon discover") // (contract/discover has a Fire TV with its debugging off)
	p := g.Script(g.has("rimokon setup") + " " + g.tv.Host())
	p.CloseInput()
	g.Until("setup to wait for the debugging", func() bool { return strings.Contains(p.Err(), "Waiting for it.") })
	g.set(map[string]any{"debugging": true})
	g.Until("the TV to ask", func() bool { return g.tv.State().Prompts == 1 })
	g.set(map[string]any{"prompt": sim.Allowed})
	g.ends(p, 0, "paired.\n")
	g.isSetUp()
	g.prompts(1)
	g.try("rimokon use <name>", "firetv", 0, "")
	g.try("rimokon status", "", 0, "power:   Active\n")

	// What the TV remembers
	kept := g.Path("firetv.firetv-adb-key")
	if err := os.Rename(g.Path(setupKey), kept); err != nil {
		t.Fatal(err)
	}
	g.set(map[string]any{"prompt": sim.Ignored, "clear": true})
	g.in(g.shortly(), "rimokon pair", "", 1, "nobody allowed this computer on the Fire TV")
	g.prompts(1)
	if err := os.Rename(kept, g.Path(setupKey)); err != nil {
		t.Fatal(err)
	}
	g.set(map[string]any{"clear": true})
	g.try("rimokon key right", "", 0, "")
	g.set(map[string]any{"drop": true}) // the nearest to a TV that was without power
	g.try("rimokon key left", "", 0, "")
	g.prompts(0)
	g.keys(22, 21)

	// Keys, and a remote that stays open
	g.try("rimokon key home", "", 0, "")
	g.try("rimokon key right right down", "", 0, "")
	g.try("rimokon key menu", "", 0, "")
	g.try("rimokon key back", "", 0, "")
	g.keys(3, 22, 22, 20, 82, 4)
	tm := g.ScriptInTerminal(g.has("rimokon remote"))
	tm.WaitFor("q quit\r\n")
	tm.WaitRaw()
	tm.Type(strings.Repeat("\x1b[C", 5))
	g.pressed(5)
	tm.Type("q")
	tm.WantEnd(0)
	g.keys(22, 22, 22, 22, 22)

	// Sleep, and the TV that a stick is plugged into
	g.try("rimokon off", "", 0, "")
	if st := g.tv.State(); st.Power != "Asleep" {
		t.Errorf("after off it's %s", st.Power)
	}
	g.try("rimokon on", "", 0, "turned on the Fire TV\n")
	g.shows(launcher)
	g.set(map[string]any{"power": "Dreaming"})
	g.try("rimokon status", "", 0, "power:   Active\n")
	g.try("rimokon on", "", 0, "turned on the Fire TV\n")
	g.shows(launcher)
	g.set(map[string]any{"other_on": false})
	g.try("rimokon key home", "", 0, "")
	if !g.tv.State().OtherOn {
		t.Error("the TV that the stick is plugged into stays off")
	}

	// Volume
	loud := func(other, own int) {
		t.Helper()
		if st := g.tv.State(); st.OtherLoud != other || st.Volume != own {
			t.Errorf("the other TV is at %d, and the set at %d, want %d and %d", st.OtherLoud, st.Volume, other, own)
		}
	}
	g.set(map[string]any{"volume": 7, "other_volume": 20})
	g.try("rimokon vol up", "", 0, "")
	loud(21, 7)
	g.try("rimokon vol down", "", 0, "")
	loud(20, 7)
	g.try("rimokon mute", "", 0, "")
	if !g.tv.State().Muted {
		t.Error("it isn't muted")
	}
	g.try("rimokon unmute", "", 0, "")
	if g.tv.State().Muted {
		t.Error("it's still muted")
	}
	g.try("rimokon vol", "", 1, "the Fire TV doesn't know the volume")
	g.set(map[string]any{"kind": "set"})
	g.try("rimokon vol", "", 0, "7\n")
	g.try("rimokon vol 5", "", 0, "")
	loud(20, 5)
	g.try("rimokon status", "", 0, "volume:  5\n")

	// Apps
	g.try("rimokon apps --all", "", 0, "Disney+")
	g.try("rimokon app netflix", "", 0, "launched Netflix\n")
	g.try("rimokon tv foreground", "", 0, "com.netflix.ninja")
	g.try("rimokon off", "", 0, "")
	g.try("rimokon app youtube", "", 0, "launched YouTube\n")
	g.shows(sim.YouTube)
	g.try("rimokon youtube <a link>", "https://youtu.be/dQw4w9WgXcQ", 0, "")
	if st := g.tv.State(); !strings.HasSuffix(st.VideoURL, "v=dQw4w9WgXcQ") {
		t.Errorf("the TV was given %q", st.VideoURL)
	}
	g.set(map[string]any{"playing": map[string]any{"package": sim.YouTube, "title": "A Short Film", "state": 3, "position": 60, "jump": 10}})
	g.try("rimokon tv playing", "", 0, "A Short Film")
	g.try("rimokon pause", "", 0, "")
	g.try("rimokon tv playing", "", 0, "paused")
	g.try("rimokon play", "", 0, "")
	g.try("rimokon tv seek 120", "", 0, "2:0")
	if p := g.tv.State().Playing; p.State != 3 || p.Position < 115 || p.Position > 130 {
		t.Errorf("after the seek it's in state %d at %v s", p.State, p.Position)
	}
	g.try("rimokon tv close youtube", "", 0, "")
	g.shows(launcher)
	g.try("rimokon type 'big buck'", "", 0, "")
	if got := g.tv.State().Text; got != "big buck" {
		t.Errorf("the field has %q", got)
	}
	g.try("rimokon shot", "", 0, ".png\n")
	pictures, _ := filepath.Glob(g.Path("Pictures", "tv-*.png"))
	if len(pictures) != 1 {
		t.Errorf("the pictures are %q", pictures)
	}
	for _, name := range pictures {
		if b, err := os.ReadFile(name); err != nil {
			t.Error(err)
		} else if _, err := png.Decode(bytes.NewReader(b)); err != nil {
			t.Errorf("the picture: %v", err)
		}
	}

	g.asksForItself()

	g.try("rimokon logs --bundle", "", 0, "")
	files, _ := filepath.Glob(g.Path("*.txt"))
	if len(files) != 1 {
		t.Fatalf("the bundle is %q", files)
	}
	if b, err := os.ReadFile(files[0]); err != nil || strings.Contains(string(b), g.tv.Host()) || strings.Contains(string(b), "Den's") {
		t.Errorf("the TV's name or address is in the bundle: %v, %s", err, b)
	}
	for command, tried := range g.tried {
		if !tried {
			t.Errorf("the guide has %q, which isn't tried here", command)
		}
	}
}

// asksForItself runs the guide's block with the adb program, for what the TV says in its own words.
func (g *guide) asksForItself() {
	g.t.Helper()
	g.set(map[string]any{"prompt": sim.Allowed, "app": "com.netflix.ninja",
		"playing": map[string]any{"package": "com.netflix.ninja", "title": "A Film", "state": 2, "position": 60}})
	_, script, _ := strings.Cut(g.text, "\n```sh\n")
	script, _, _ = strings.Cut(script, "\n```\n")
	g.Install("adb")
	p := g.Script("set -eo pipefail\n" + script)
	p.CloseInput()
	r := p.Wait()
	rest := r.Out
	for _, says := range []string{"connected to " + g.tv.Host() + ":5555\n", "28\n", "mWakefulness=Awake\n", "com.netflix.ninja/", "- STREAM_MUSIC:\n", "A Film"} {
		_, after, found := strings.Cut(rest, says)
		if !found {
			g.t.Errorf("the block doesn't say %q there: exit %d, %q, %q", says, r.Code, r.Out, r.Err)
			break
		}
		rest = after
	}
}

// platformTools stands in for the adb program: connect has the TV let it in by a key of its own, and shell runs a
// line there.
func platformTools(args []string) int {
	if err := platformTool(args); err != nil {
		fmt.Fprintln(os.Stderr, "adb:", err)
		return 1
	}
	return 0
}

func platformTool(args []string) error {
	keyFile, tvFile := filepath.Join(os.Getenv("HOME"), "adbkey"), filepath.Join(os.Getenv("HOME"), "adb-tv")
	connect := len(args) == 2 && args[0] == "connect"
	if !connect && (len(args) < 2 || args[0] != "shell") {
		return errors.New("only connect and shell are here")
	}
	o := adb.Options{Timeout: 20 * time.Second, Wait: 20 * time.Second, Ask: func() error { return nil }}
	addr := ""
	if connect {
		key, err := adb.NewKey()
		if err != nil {
			return err
		}
		text, err := key.PEM()
		if err != nil {
			return err
		}
		o.Key, addr = key, net.JoinHostPort(args[1], "5555")
		if err := errors.Join(os.WriteFile(keyFile, []byte(text), 0o600), os.WriteFile(tvFile, []byte(addr), 0o600)); err != nil {
			return err
		}
	} else {
		text, err := os.ReadFile(keyFile)
		if err != nil {
			return err
		}
		tv, err := os.ReadFile(tvFile)
		if err != nil {
			return err
		}
		if o.Key, err = adb.ParseKey(string(text)); err != nil {
			return err
		}
		addr = string(tv)
	}
	conn, err := adb.Dial(context.Background(), addr, o)
	if err != nil {
		return err
	}
	defer conn.Close()
	if connect {
		fmt.Println("connected to " + addr)
		return nil
	}
	r, err := conn.Shell(context.Background(), strings.Join(args[1:], " "))
	if err != nil {
		return err
	}
	os.Stdout.Write(r.Out)
	os.Stderr.Write(r.Err)
	if r.Code != 0 {
		return fmt.Errorf("exit %d", r.Code)
	}
	return nil
}
