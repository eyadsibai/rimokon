package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/commandlist"
	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// say writes "rimokon: <msg>" to w.
func say(w io.Writer, msg any) {
	fmt.Fprintf(w, "%s: %s\n", naming.Command(), textfmt.PrintableLines(fmt.Sprint(msg)))
}

// die says msg, and is the exit code: 2 after a usage line, as for every mistake in a command, else 1.
func (b *beam) die(msg string) int {
	say(b.stderr, msg)
	if strings.HasPrefix(msg, "usage: ") {
		return 2
	}
	return 1
}

// usage says what a command takes, or what's wrong with what it was given: exit 2.
func (b *beam) usage(msg string) int {
	say(b.stderr, msg)
	return 2
}

// A voice is what differs between the kinds of TV in the words of their commands: what each takes, and
// what it says of one that the kind hasn't.
type voice struct {
	// failedAs says how a request the TV refused or didn't answer reads: true is "<command> failed:
	// <why>", for a driver that passes on the TV's own words; false is the driver's sentence alone.
	failedAs bool
	// parse is what rimokon tv <words> does (parseTool), when that isn't what it does for any kind.
	parse func(words []string) (op, []string)
	// usages are the usage lines that differ from the shared ones (usages below), by command.
	usages map[string]string

	// wrapper is what a device that's only cast to says of a command that it doesn't take, without
	// connecting: %[1]s is the TV's name and %[2]s the command's word. wraps are the words it takes.
	wrapper string
	wraps   map[string]bool

	// verbs are the kind's own commands, when any other is refused as unknown before connecting; nil
	// when it takes whatever it's passed.
	verbs []string
	// cant are the commands refused by name, and what the TV can't do for each ("the desk (cec) can't
	// open apps", exit 2), whatever their arguments.
	cant map[string]string
	// help is rimokon tv --help (and rimokon tv alone) for the kind. "" is an LG TV's (tvHelpText).
	help string

	// discovers: rimokon tv find is rimokon discover.
	discovers bool
	// casts: rimokon tv cast is all of rimokon cast, its queue's commands too; another kind's plays what
	// it's given. castsToHost: it says first when the TV has no address.
	casts, castsToHost bool
}

// tvCommand is what hints and usage lines call a TV's own commands.
const tvCommand = naming.New + " tv"

// usages are what each command takes, as its usage line says after "usage: <tool> ".
var usages = map[string]string{
	"vol":        "vol [N|up|down]",
	"app":        "app <name|id> [--params JSON]",
	"close":      "close [--home] <name|id>",
	"key":        "key UP|DOWN|LEFT|RIGHT|ENTER|BACK|HOME|EXIT|MENU|INFO|VOLUMEUP|... (several allowed)",
	"key --hold": "key --hold <duration> <key> (for example: --hold 1s RIGHT; up to 30s)",
	"notify":     "notify [--wake] <message> | --stdin",
	"open":       "open <url> | --stdin",
	"type":       "type [--enter] <text> | --stdin   (with the TV's keyboard open)",
	"gridtype":   "gridtype [--replace] <text>   (Plex, Prime Video or Shahid, search open)",
	"peek":       "peek [seconds between frames]",
	"youtube":    "youtube <url|id> | --stdin",
}

// voices are the voices by kind. A kind with none has the shared usages and "<command> failed: ...".
var voices = map[string]voice{
	"roku": {failedAs: true, help: commandlist.Text(rokuHelp), parse: parseRoku},

	"lg": {failedAs: true, parse: parseTV},
	"samsung": {parse: parseSamsung, discovers: true, help: commandlist.Text(samsungHelp), usages: map[string]string{
		"key":   "key UP|DOWN|ENTER|RETURN|HOME|... (several allowed)",
		"input": "input [N]   (N = HDMI number)",
	}},
	"chromecast": {parse: parseChromecast, casts: true, help: commandlist.Text(chromecastHelp),
		wrapper: "%[1]s is a Google Cast device (kind chromecast): rimokon cast, vol, mute, and rimokon tv play, pause, " +
			"stop, youtube work; '%[2]s' doesn't",
		wraps: map[string]bool{"status": true, "host": true, "on": true, "vol": true, "volume": true, "mute": true, "unmute": true,
			"play": true, "pause": true, "stop": true, "youtube": true},
	},
	"dlna": {parse: parseDLNA, casts: true, castsToHost: true, help: commandlist.Text(dlnaHelp),
		wrapper: "%[1]s is set up for casting only (kind dlna): rimokon cast, vol, mute work; '%[2]s' doesn't",
		wraps: map[string]bool{"status": true, "host": true, "vol": true, "volume": true, "mute": true, "unmute": true,
			"cast": true},
	},
	"cec": {
		usages: map[string]string{"key": "key UP|DOWN|LEFT|RIGHT|ENTER|BACK|HOME|... (several allowed)"},
		verbs: []string{"", "-h", "--help", "help", "find", "status", "on", "off", "input", "hdmi", "vol", "volume",
			"mute", "unmute", "key", "remote", "pipe", "host", "play", "pause", "stop", "ff", "rew", "next", "prev"},
		// What it couldn't do, said as beam says what a TV can't: exit 2 (design #102, Q3)
		cant: map[string]string{"apps": "list its apps", "app": "open apps", "launch": "open apps",
			"open": "open a link", "youtube": "play a YouTube video", "yt": "play a YouTube video",
			"ytsearch": "show a YouTube search on its screen", "type": "type", "cast": "cast",
			"notify": "show a message", "screen": "turn its screen off or on", "shot": "take a screenshot",
			"peek": "take a screenshot", "gridtype": "type on an app's letter grid", "pair": "pair",
			"close": "close apps"},
		help: commandlist.Text(cecHelp),
	},
	"androidtv": {parse: parseAndroidTV,
		usages: map[string]string{
			"key":      "key UP|DOWN|ENTER|BACK|HOME|... (several allowed)",
			"input":    "input [1-4]",
			"app":      "app <name|package|url>   (see: rimokon tv apps)",
			"close":    "close <name|package>",
			"type":     "type [--enter] [--adb] <text> | --stdin",
			"ytsearch": "ytsearch <query> | --stdin",
			"cast":     "cast <file|dir|url>...   (see: cast --help)",
			"seek":     "seek <secs|M:SS|H:MM:SS|+N|-N>",
			"apps":     "apps [--json]",
		},
		verbs: []string{"", "-h", "--help", "help", "pair", "status", "on", "off", "vol", "volume", "mute", "unmute",
			"play", "pause", "stop", "ff", "rew", "next", "prev", "input", "hdmi", "apps", "app", "launch", "foreground",
			"open", "youtube", "yt", "ytsearch", "key", "type", "remote", "pipe", "cast", "host", "adb", "shot", "peek",
			"playing", "seek", "close", "moonlight"},
		// What it couldn't do, said as beam says what a TV can't: exit 2 (design #100, Q11)
		cant: map[string]string{"notify": "show a message", "screen": "turn its screen off or on",
			"gridtype": "type on an app's letter grid"},
		help: commandlist.Text(androidtvHelp),
	},
}

// androidtvHelp is androidtv --help, with beam tv's name for each command.
const androidtvHelp = `rimokon tv — the TV's own commands, whatever speaker is linked (rimokon tv vol is the
TV's volume, rimokon vol the speaker's). On an Android TV or Google TV:

Works with Google TV and Android TV sets and boxes (Sony, Philips, TCL, Hisense, Sharp,
Chromecast with Google TV, Nvidia Shield, ...) over the protocol Google's own phone remote
uses: no developer mode, no ADB. Pair once; the TV shows a code to type here.

= pair: pair; type the code the TV shows
  rimokon tv pair [ip]         pair; type the code the TV shows. With an address: the TV
                               there, which becomes the current one once it's paired
= status: power state, app on screen, volume
  rimokon tv status            power state, foreground app, volume (with ADB: what's playing)
= on: turn the TV on
= off: standby
  rimokon tv on | off          power on / standby
= vol: show or set the volume
  rimokon tv vol [N|up|down]   show or set volume
= mute: mute | zsh:
= unmute: unmute | zsh:
  rimokon tv mute | unmute
= play: play
= pause: pause
= stop: stop
= ff: fast forward
= rew: rewind
= next: next
= prev: previous
  rimokon tv play|pause|stop|ff|rew|next|prev
= input: input menu, or HDMI N
  rimokon tv input [N]         open the input menu, or switch to HDMI N
= apps: apps known by name
  rimokon tv apps [--json]     the apps installed (with ADB), or the ones ` + "`" + `app` + "`" + ` knows by name
= app: launch an app or open a link
  rimokon tv app <name|package|url>
                               launch an app (e.g. rimokon tv app netflix), or open a link in
                               the app that handles it; with ADB, any app on the home screen by name
= foreground: the app on screen
  rimokon tv foreground        the app on screen (its package)
= open: open a link on the TV
  rimokon tv open <url>        open a link on the TV
= youtube: play a YouTube video
  rimokon tv youtube <url|id>  play a video in the YouTube app
= ytsearch: search YouTube
  rimokon tv ytsearch <query>  search YouTube; one JSON line per video (id, title, channel, ...)
                               open, youtube and ytsearch take --stdin instead: the link or
                               search on stdin's first line, kept out of the process list
= key: press remote keys
  rimokon tv key <KEY>...      press remote keys (UP DOWN LEFT RIGHT ENTER BACK HOME MENU ...
                               or any Android key name, e.g. SETTINGS, CHANNEL_UP)
= type: type into the text field on screen
  rimokon tv type [--enter] [--adb] <text>
                               type into the text field on screen (a search box, say); with
                               ADB, a field the remote's keyboard can't reach gets key presses
= remote: interactive remote in this terminal
  rimokon tv remote            interactive remote in this terminal
= pipe: drive one connection from stdin
  rimokon tv pipe              one connection driven from stdin, for the bar widget:
                               key NAME · text STR · enter · del [N] · wake · move DX DY ·
                               click · scroll N (the touchpad, as arrows and OK) · seek SECS
                               (ADB); prints {"ready", "pad": "dpad"}, {"power"}, {"app"} and,
                               with ADB, {"playing"} each second something plays
= cast: play videos on the TV
  rimokon tv cast <file|url>...  play videos on the TV (rimokon cast: Google Cast when the TV's
                               cast field enables it, which rimokon setup adds; else DLNA)
= host: the TV's address
  rimokon tv host              print the TV's address

With network debugging (ADB) on the TV, set up once with ` + "`" + `rimokon tv adb setup` + "`" + `:
= adb: network debugging (ADB): set up, check, stop
  rimokon tv adb [status|setup|pair|connect|off]
                               set up, check or stop using network debugging (see below)
= shot: save a screenshot of the TV (ADB)
  rimokon tv shot [file|-]     save a screenshot of the TV (PNG; default ~/Pictures/tv-<time>.png,
                               - writes it to stdout). Protected video (Netflix, live TV) is black
= peek: watch the TV's screen in a window (ADB)
  rimokon tv peek [secs]       watch the TV's screen in a window (mpv), a new frame every
                               secs (default 1)
= playing: what's playing and where (ADB)
  rimokon tv playing [--json]  what's playing in any app that says so: title, state, position
= seek: jump in what's playing (ADB) | zsh: jump in what is playing (ADB)
  rimokon tv seek <secs|H:MM:SS>  jump there in what's playing, in the app's fast-forward and
                               rewind steps (Android has no seek command)
= close: stop an app (ADB)
  rimokon tv close <app>       stop an app (force-stop)
= moonlight: open Moonlight (rimokon screen uses it)
  rimokon tv moonlight [<host-uuid> <app-id>]
                               open Moonlight (rimokon screen uses it): with ADB and a host,
                               straight into that host's app

Network debugging is Android's developer interface over Wi-Fi. Turn on Developer options
(Settings > System > About: press OK on "Build" 7 times), then in Developer options
"USB debugging" and "Network debugging" (Android 9/10, Shield) or "Wireless debugging"
(Android 11+). ` + "`" + `rimokon tv adb setup` + "`" + ` walks through it: Android 11+ pairs with a code
(adb pair), older TVs connect on port 5555 and show "Allow USB debugging?", which you accept.
It needs adb (platform-tools). Rimokon keeps adb = true in the TV's table; adb keeps its key in ~/.android.

Not available on Android TV: notify (Android TV shows no pop-up for a notification posted
from outside an app), screen on/off, gridtype. Works on the current TV in ~/.config/rimokon/config.toml
(RIMOKON_TV=<name> picks another); the pairing certificate is in ~/.config/rimokon/keys/.
ANDROIDTV_HOST overrides the address (ADB stays with the configured TV). The remote's ports
are 6466 and 6467; the TV's api_port and pair_port fields change them (for an emulator, say).`

// cecHelp is beam tv --help for an HDMI-CEC TV.
const cecHelp = `rimokon tv — the TV this computer is plugged into, over HDMI-CEC. No network needed.

= status: power state and volume
  rimokon tv status            the TV's power, and the volume when an audio system reports it
= on: turn the TV on
= off: standby
  rimokon tv on | off          turn the TV on / put it in standby
= input: switch the TV to this computer
  rimokon tv input             switch the TV to this computer (make it the active source)
= vol: show or set the volume
  rimokon tv vol [N|up|down]   show or set the volume (through the audio system, else the TV)
= mute: mute | zsh:
= unmute: unmute | zsh:
  rimokon tv mute | unmute
= play: play
= pause: pause
= stop: stop
= ff: fast forward
= rew: rewind
= next: next
= prev: previous
  rimokon tv play|pause|stop|ff|rew|next|prev
= key: press remote keys
  rimokon tv key <KEY>...      press remote keys (UP DOWN LEFT RIGHT ENTER BACK HOME MENU INFO ...)
= remote: interactive remote in this terminal
  rimokon tv remote            interactive remote in this terminal
= pipe: drive one connection from stdin
  rimokon tv pipe              one connection driven from stdin, for the bar widget:
                               key NAME · enter · wake
= find: list the CEC adapters on this computer
  rimokon tv find [--json]     list the CEC adapters on this computer (rimokon adapters)
= host: the TV's adapter
  rimokon tv host              print the TV's adapter ("auto": the first one found)

Linux only: it drives libcec's cec-client. HDMI-CEC has no apps, casting or typing, so
apps, app, open, youtube, ytsearch, type, cast, notify, screen, shot, peek and gridtype aren't
available. A TV takes the keys it chooses to: power, volume and input work on most, the
arrows and OK on many. CECTV_ADAPTER overrides the TV's adapter (a port from ` + "`" + `rimokon adapters` + "`" + `,
or auto).`

// voiceOf is kind's voice. No kind is an LG TV: with none set up, beam looks for an LG
// one, as the bash beam does.
func voiceOf(kind string) voice {
	if kind == "" {
		kind = config.DefaultKind
	}
	if v, ok := voices[kind]; ok {
		return v
	}
	return voice{failedAs: true}
}

// usage is cmd's usage line: "usage: <named> <what it takes>".
func (v voice) usage(cmd string) string {
	u, ok := v.usages[cmd]
	if !ok {
		u, ok = usages[cmd]
	}
	if !ok {
		u = cmd
	}
	return "usage: " + tvCommand + " " + u
}

// refuses says what the TV can't do (what, for cantDo), or what its tool said (msg, exit 1),
// for a command the tool didn't do, by the command's name alone: one it couldn't (cant),
// or one it didn't know (verbs). ok is false for one it took.
func (v voice) refuses(verb string) (what, msg string, ok bool) {
	if what, ok := v.cant[verb]; ok {
		return what, "", true
	}
	if v.verbs != nil && !slices.Contains(v.verbs, verb) {
		return "", "unknown command " + py.Repr(verb) + "; see: " + tvCommand + " --help", true
	}
	return "", "", false
}

// failed writes that cmd's request failed, as this kind's tool wrote it.
func (v voice) failed(w io.Writer, cmd string, err error) {
	if v.failedAs {
		say(w, fmt.Sprintf("%s failed: %v", cmd, err))
		return
	}
	say(w, err)
}
