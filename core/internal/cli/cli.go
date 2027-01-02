// Package cli implements rimokon's command line, device selection and output.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/androidtv"  // registers the androidtv driver
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/cec"        // registers the cec driver
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/chromecast" // registers the chromecast driver
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/dlnatv"     // registers the dlna driver
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/firetv"     // registers the firetv driver
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/lg"         // registers the lg driver
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/roku"       // registers the Roku ECP driver
	_ "github.com/eyadsibai/rimokon/core/internal/drivers/samsung"    // registers the samsung driver
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/sleeptimer"
	"github.com/eyadsibai/rimokon/core/internal/version"
)

// commandWords contains every public command, so a command is never taken for a TV name.
var commandWords = []string{"", "-h", "--help", "help", "version", "--version", "settings", "setup", "discover", "tvs", "speakers", "scenes", "activity", "schedule",
	"use", "link", "forget", "status", "explain", "tv", "on", "off", "apps", "sonos", "speaker", "sound-mode", "picture-mode", "vol", "volume", "mute", "unmute",
	"pipe", "remote", "app", "show", "shows", "close", "input", "key", "notify", "alert", "open", "type", "gridtype", "voice", "shot", "peek",
	"play", "pause", "stop", "ff", "rew", "pair", "cast", "seek", "videos", "library", "plex", "palette", "gui", "screen", "headless", "devmode", "wait-tv", "firewall",
	"mpris", "mqtt", "menu", "omarchy", "web", "doctor", "agents", "mcp", "youtube", "logs", "log", "adapters", "test-screen", "demo", "message", "present", "move"}

func isCommand(word string) bool {
	for _, c := range commandWords {
		if c == word {
			return true
		}
	}
	return false
}

// rimokon is one run of the Go rimokon.
type rimokon struct {
	env            []string // the original environment, for independent scene commands
	executable     string   // resolved path of the program running rimokon
	startedAs      string   // invocation path, which may be a symlink that survives upgrades
	serves         bool     // it runs until it's stopped: a signal is how it ends, and no error
	stdout, stderr io.Writer
	warn           io.Writer // where it says that an app opened without its startup volume, when it says nothing else (nil: stderr)
	wantTV, wantSp string
	windowKind     string // the kind of the TV a window command names (window.go)
	windowDefault  string // the default TV a new window app starts on, when none is named
	// The speaker a remote's window is asked to control, and its kind
	windowSpeaker, windowSpeakerKind string
	explicitTV                       string // the literal TV selector passed on the command line, before prefix matching
	explicitTVSet                    bool   // an explicit selector may be empty
	explicitSpSet                    bool   // -s or --speaker, even if empty
	// A scene's line for the scene's TV (RIMOKON_SCENE_TV, from sceneLine): sceneTV is the TV the
	// scene was told, none for the current one, which its commands go by once RIMOKON_TV's found
	inScene bool
	sceneTV string
	scenes  []string // the scenes this runs in, outermost first: RIMOKON_SCENES

	settings *config.Dict
	words    []string       // the command, past the options and a TV's name: for the log's line
	logErr   string         // the error for the log's line, when stderr's names what mustn't be logged
	endBy    syscall.Signal // the signal Main ends this process by, when one stopped the command
	logAs    string         // "-": no line in the log
	left     *config.Left   // what stops every command since an older version (run): nothing is logged then
	undo     *undoable      // rimokon setup's, while a TV is half set up
	byItself bool           // nobody typed it, so the TV doesn't ask whether to pair (nobodyTyped)
	times    int            // how often a volume key was pressed, for rimokon web's vol up or down (0: once)

	scheduleClock func() time.Time // optional clock for the recurring schedule worker
}

// Main runs rimokon with its arguments (without the program name) and returns the exit code.
func Main(args []string) int { return MainContext(context.Background(), args) }

// MainContext runs the command with an explicitly owned lifetime (the demo).
func MainContext(ctx context.Context, args []string) int {
	start := time.Now()
	errs := &rimokonlog.LastLine{W: os.Stderr}
	b := &rimokon{env: os.Environ(), executable: executablePath(), startedAs: invocationPath(), stdout: os.Stdout, stderr: errs}
	// A scene's line has both (sceneLine); RIMOKON_SCENE_TV alone is ignored.
	b.sceneTV, b.inScene = os.LookupEnv("RIMOKON_SCENE_TV")
	_, tvToo := os.LookupEnv("RIMOKON_TV")
	b.inScene = b.inScene && tvToo
	os.Unsetenv("RIMOKON_SCENE_TV")
	if s, ok := os.LookupEnv("RIMOKON_SCENES"); ok { // the scenes this one runs in (sceneLine)
		b.scenes = strings.Split(s, "\n")
		os.Unsetenv("RIMOKON_SCENES")
	}
	code := b.run(ctx, args)
	name, quiet := rimokonlog.Name(b.words, isScene)
	lastErr := b.logErr
	if lastErr == "" {
		lastErr = strings.TrimPrefix(errs.Last(), naming.New+": ") // redacted by rimokonlog
	}
	switch {
	case b.left != nil: // the log would be a file of a setup that isn't there yet
	case b.serves && b.endBy != 0:
		rimokonlog.Stopped(name, code, time.Since(start))
	case b.logAs != "-":
		rimokonlog.Command(name, code, time.Since(start), lastErr, quiet)
	}
	if b.endBy != 0 {
		endBySignal(b.endBy)
	}
	return code
}

// executablePath resolves the binary at startup, before its versioned directory can
// be removed during a package upgrade.
func executablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

// invocationPath keeps the user's stable entry (Homebrew's bin/rimokon, for example).
func invocationPath() string {
	path, err := exec.LookPath(os.Args[0])
	if err != nil {
		return ""
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return ""
	}
	return path
}

func (b *rimokon) rimokonPath() string {
	if b.executable != "" {
		return b.executable
	}
	return executablePath()
}

// rimokonNow is the executable a long-running server should use. A Homebrew upgrade may
// remove its original versioned directory; the stable invocation path still reaches rimokon.
func (b *rimokon) rimokonNow() string {
	self := b.rimokonPath()
	if _, err := os.Stat(self); err != nil && b.startedAs != "" {
		if _, err := os.Stat(b.startedAs); err == nil {
			return b.startedAs
		}
	}
	return self
}

// options reads global options before the command. A missing value returns false.
func (b *rimokon) options(args []string) (rest []string, ok bool) {
	b.explicitTV, b.explicitTVSet, b.explicitSpSet = "", false, false
	b.wantTV = os.Getenv("RIMOKON_TV")
	b.wantSp = os.Getenv("RIMOKON_SPEAKER")
	for len(args) > 0 {
		a := args[0]
		switch {
		case a == "-t" || a == "--tv" || a == "-s" || a == "--speaker":
			if len(args) < 2 {
				return nil, false
			}
			if a == "-t" || a == "--tv" {
				b.wantTV, b.explicitTV, b.explicitTVSet = args[1], args[1], true
			} else {
				b.wantSp, b.explicitSpSet = args[1], true
			}
			args = args[2:]
		case strings.HasPrefix(a, "--tv="):
			b.wantTV, args = a[len("--tv="):], args[1:]
			b.explicitTV, b.explicitTVSet = b.wantTV, true
		case strings.HasPrefix(a, "--speaker="):
			b.explicitSpSet = true
			b.wantSp, args = a[len("--speaker="):], args[1:]
		default:
			return args, true
		}
	}
	return args, true
}

// isScene says whether ~/.config/rimokon/scenes/<word> is a scene (a file, as [[ -f ]]).
func isScene(word string) bool {
	st, err := os.Stat(filepath.Join(scenesDir(), word))
	return err == nil && st.Mode().IsRegular()
}

// run is one command line, in four steps: which words are the command, an answer that needs no
// settings, what the settings say it's for, and doing it.
func (b *rimokon) run(ctx context.Context, args []string) int {
	ctx = b.nobodyTyped(ctx, nil) // for what is answered before the settings are read too (alert)
	words, ok := b.commandLine(args)
	if !ok {
		return 2
	}
	if b.left = config.LeftBehind(); b.left == nil {
		b.left = config.OldVariables()
	} else if slices.Equal(words, []string{"cast", "quit"}) { // settings move asks for it while a film is on
		return b.runCast(ctx, "", "quit")
	}
	if b.left != nil && !worksWithout(words, b.left.Setup) {
		b.die(b.left.What + "; " + b.left.Do)
		return 2
	}
	if code, done := b.withoutSettings(ctx, words); done {
		return code
	}
	r, code := b.settle(ctx, words)
	if r == nil {
		return code
	}
	return b.carryOut(ctx, r)
}

// worksWithout says whether the words are a command that what's left of an older version (config.Left) doesn't stop:
// help, the version, the check of everything, the move of the folders, and setup when that's the way on.
func worksWithout(words []string, setup bool) bool {
	if len(words) == 0 || helpFlag(words) != "" {
		return true
	}
	return slices.Contains([]string{"", "help", "version", "--version", "doctor"}, words[0]) || setup && words[0] == "setup" ||
		words[0] == "settings" && len(words) > 1 && words[1] == "move"
}

// commandLine is the command's words, past the options; false when an option has no value, which
// it says.
func (b *rimokon) commandLine(args []string) (words []string, ok bool) {
	words, ok = b.options(args)
	b.words = words
	if !ok {
		option := args[len(args)-1]
		target := "speaker"
		if option == "-t" || option == "--tv" {
			target = "TV"
		}
		fmt.Fprintf(b.stderr, "%s: %s needs a %s name\n", naming.New, option, target)
		return nil, false
	}
	return helpWords(words), true
}

// withoutSettings answers what doesn't depend on the TV or the speaker: help, the version, windows,
// and the commands that read the settings themselves, so that they can say what's wrong with them.
func (b *rimokon) withoutSettings(ctx context.Context, words []string) (code int, done bool) {
	if len(words) > 0 && words[0] == "palette" {
		if len(words) == 2 && (words[1] == "--help" || words[1] == "-h") {
			return b.helpWithUsage("palette"), true
		}
		return b.palette(ctx, words[1:]), true
	}
	if len(words) > 0 && words[0] == "agents" {
		return b.agents(words[1:]), true
	}
	if len(words) > 0 && words[0] == "omarchy" {
		return b.omarchy(ctx, words[1:]), true
	}
	if len(words) > 0 && words[0] == "move" {
		return b.movePlayback(ctx, words[1:]), true
	}
	if len(words) > 0 && words[0] == "message" {
		return b.messagePicture(ctx, words[1:], nil), true
	}
	if len(words) > 1 && !isCommand(words[0]) && helpFlag(words[1:]) != "" && isScene(words[0]) {
		return b.sceneHelp(), true
	}
	if code, done := b.castPlanRequest(ctx, words); done {
		return code, true
	}
	if len(words) > 1 && words[0] == "cast" && words[1] == "history" && helpFlag(words[2:]) == "" {
		if err := caster.History(words[2:], b.stdout); err != nil {
			return b.failed(err), true
		}
		return 0, true
	}
	if castForWindows(words) {
		b.logAs = "-" // the caster has its own line
		return caster.MainContext(ctx, words[1:]), true
	}
	if args, ok, err := b.alertWords(words, isScene); ok {
		return b.alertCommand(ctx, args, err), true
	}
	if len(words) > 0 && words[0] == "explain" {
		return b.explain(words[1:], ""), true
	}
	if len(words) > 1 && words[1] == "explain" && !isCommand(words[0]) {
		return b.explain(words[2:], words[0]), true
	}
	if len(words) == 1 && (words[0] == "version" || words[0] == "--version") {
		fmt.Fprintln(b.stdout, "Rimokon "+version.Current())
		return 0, true
	}
	if code, done := b.commandHelp(words); done {
		return code, true
	}
	if code, done := b.windowForm(ctx, words); done {
		return code, true
	}
	if len(words) == 1 && words[0] == "--widget-status" {
		return b.widgetStatus(ctx), true
	}
	if adaptersForm(words) {
		return b.adapters(ctx, words[1:]), true
	}
	if b.mcpForm(words) {
		return b.mcp(ctx), true
	}
	if len(words) > 0 && words[0] == "schedule" {
		return b.scheduleCommand(ctx, words[1:]), true
	}
	if len(words) > 0 && words[0] == sleeptimer.Hidden {
		return b.sleepHidden(ctx, words[1:]), true
	}
	if len(words) > 0 && words[0] == "mqtt" {
		return b.mqttCommand(ctx, words[1:]), true
	}
	if len(words) > 0 && words[0] == "mpris" {
		return b.mpris(words[1:]), true
	}
	if len(words) == 2 && words[0] == "--complete" {
		return b.complete(words[1]), true
	}
	return b.own(words) // the settings and the log (settings.go, logs.go)
}

// alertCommand is rimokon alert <args>; wrong is what's the matter with them.
func (b *rimokon) alertCommand(ctx context.Context, args []string, wrong error) int {
	if alertHelpRequested(args) {
		fmt.Fprint(b.stdout, helpDetails("alert"))
		return 0
	}
	if wrong != nil {
		fmt.Fprintln(b.stderr, naming.New+": "+wrong.Error())
		return 2
	}
	snapshot, err := config.ReadDispatchSettings()
	if err != nil {
		return b.failed(err)
	}
	return b.alert(ctx, args, snapshot)
}
