package cli

import (
	"fmt"
	"io"

	"github.com/eyadsibai/rimokon/core/internal/commandlist"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// say writes "rimokon: <msg>" to w, with what msg is about in between (naming.Front).
func say(w io.Writer, msg any, about ...string) {
	fmt.Fprintln(w, naming.Front(about...)+textfmt.PrintableLines(fmt.Sprint(msg)))
}

// calledTV is what messages call the TV of this name: its name when more than one is set up, and "" when there's no other
// to tell it from. A command that has another address for TVs of its kind (RIMOKON_LG_HOST, say) isn't about that TV.
func (b *rimokon) calledTV(name, kind string) string {
	if b == nil || b.settings == nil {
		return ""
	}
	names, all := config.TVs(b.settings)
	if len(names) < 2 || all[name] == nil {
		return ""
	}
	if at := config.OtherAddress(or(kind, config.DefaultKind)); at != "" && at != all[name].Value("host") {
		return ""
	}
	return name
}

// calledFor is what messages call the TV that the command is for.
func (b *rimokon) calledFor(r *request) string {
	if r.tv == nil {
		return ""
	}
	return b.calledTV(r.tv.Value("name"), r.kind)
}

// calledSpeaker is calledTV for a speaker. One that was picked by its address is nothing but that address.
func (b *rimokon) calledSpeaker(cfg device.SpeakerConfig) string {
	if b == nil || b.settings == nil || cfg.Given {
		return ""
	}
	if names, all := config.Speakers(b.settings); len(names) < 2 || all[cfg.Name] == nil {
		return ""
	}
	return cfg.Name
}

// die says msg, and is the exit code.
func (b *rimokon) die(msg string) int {
	say(b.stderr, msg)
	return exitcode.OfText(msg)
}

// usage says what a command takes, or what's wrong with what it was given: exit 2.
func (b *rimokon) usage(msg string) int {
	say(b.stderr, msg)
	return exitcode.Mistake
}

// A wording is what differs between the kinds of TV in the words of their commands: what each takes, and
// how a request reads that failed.
type wording struct {
	// failedAs says how a request the TV refused or didn't answer reads: true is "<command> failed:
	// <why>", for a driver that passes on the TV's own words; false is the driver's sentence alone.
	failedAs bool
	// usages are the usage lines that differ from the shared ones (usages below), by command.
	usages map[string]string

	// help is rimokon tv --help (and rimokon tv alone) for the kind. "" is an LG TV's (tvHelpText).
	help string
}

// tvCommand is what hints and usage lines call a TV's own commands.
const tvCommand = naming.New + " tv"

// usages are what each command takes, as its usage line says after "usage: rimokon tv ".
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
	"ytsearch":   "ytsearch [--on-tv] <query> | --stdin",
	"apps":       "apps [--json]",
	"input":      "input [N|<name>] | --exact <id> | --json",
	"screen":     "screen off|on",
	"shot":       "shot [file.png|file.jpg|-]",
	"seek":       "seek <secs|M:SS|H:MM:SS|+N|-N>",
}

// wordings are by kind. A kind with none has the shared usages and "<command> failed: ...".
var wordings = map[string]wording{
	"lg":   {failedAs: true},
	"roku": {failedAs: true, help: commandlist.Text(rokuHelp)},
	"samsung": {help: commandlist.Text(samsungHelp), usages: map[string]string{
		"key":   "key UP|DOWN|ENTER|RETURN|HOME|... (several allowed)",
		"input": "input [N]   (N = HDMI number)",
	}},
	"chromecast": {help: commandlist.Text(chromecastHelp)},
	"dlna":       {help: commandlist.Text(dlnaHelp)},
	"cec": {help: commandlist.Text(cecHelp), usages: map[string]string{
		"key": "key UP|DOWN|LEFT|RIGHT|ENTER|BACK|HOME|... (several allowed)",
	}},
	"androidtv": {help: commandlist.Text(androidtvHelp), usages: map[string]string{
		"key":   "key UP|DOWN|ENTER|BACK|HOME|... (several allowed)",
		"input": "input [1-4]",
		"app":   "app <name|package|url>   (see: rimokon tv apps)",
		"close": "close <name|package>",
		"type":  "type [--enter] [--adb] <text> | --stdin",
	}},
	"firetv": {help: commandlist.Text(firetvHelp), usages: map[string]string{
		"key":   "key UP|DOWN|ENTER|BACK|HOME|... (several allowed)",
		"app":   "app <name|package>   (see: rimokon tv apps)",
		"close": "close <name|package>",
	}},
}

// androidtvHelp is androidtv --help, with rimokon tv's name for each command.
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
                               --hold <duration> <KEY> holds one (e.g. --hold 1s ENTER)
= type: type into the text field on screen
  rimokon tv type [--enter] [--adb] <text>
                               type into the text field on screen (a search box, say); with
                               ADB, a field the remote's keyboard can't reach gets key presses
= voice: talk to the TV
  rimokon tv voice             talk to a TV that listens, and press Enter when you're done.
                               On Linux it needs pw-record or arecord, and on a Mac the
                               Rimokon app. Nothing of the sound is kept. It was only tried
                               on a simulator
= remote: interactive remote in this terminal
  rimokon tv remote            interactive remote in this terminal (v: talk to a TV that listens)
= pipe: drive one connection from stdin
  rimokon tv pipe              one connection driven from stdin, for the bar widget:
                               key NAME · hold NAME · release NAME · text STR · enter ·
                               del [N] · wake · move DX DY · click · scroll N (the touchpad,
                               as arrows and OK) · seek SECS (ADB); prints
                               {"ready", "pad": "dpad"}, {"power"}, {"app"} and, with ADB,
                               {"playing"} each second something plays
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
RIMOKON_ANDROIDTV_HOST overrides the address (ADB stays with the configured TV). The remote's ports
are 6466 and 6467; the TV's api_port and pair_port fields change them (for an emulator, say).`

// cecHelp is rimokon tv --help for an HDMI-CEC TV.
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
apps, app, open, youtube, ytsearch, type, voice, cast, notify, screen, shot, peek and gridtype
aren't available. A TV takes the keys it chooses to: power, volume and input work on most, the
arrows and OK on many. RIMOKON_CEC_ADAPTER overrides the TV's adapter (a port from ` + "`" + `rimokon adapters` + "`" + `,
or auto).`

// wordingOf is a kind's wording. No kind is an LG TV: with none set up, rimokon looks for an LG one.
func wordingOf(kind string) wording {
	if kind == "" {
		kind = config.DefaultKind
	}
	if v, ok := wordings[kind]; ok {
		return v
	}
	return wording{failedAs: true}
}

// usage is cmd's usage line: "usage: rimokon tv <what it takes>".
func (v wording) usage(cmd string) string {
	u, ok := v.usages[cmd]
	if !ok {
		u, ok = usages[cmd]
	}
	if !ok {
		u = cmd
	}
	return "usage: " + tvCommand + " " + u
}

// failed writes that cmd's request failed (failedAs), on the TV that's called this.
func (v wording) failed(w io.Writer, cmd string, err error, tv string) {
	if v.failedAs {
		say(w, fmt.Sprintf("%s failed: %v", cmd, err), tv)
		return
	}
	say(w, err, tv)
}
