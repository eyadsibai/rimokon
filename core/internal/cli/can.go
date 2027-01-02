package cli

import (
	"cmp"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// tvKind is what's known of a kind of TV. No kind is an LG TV: with none set up, Rimokon looks for one.
func tvKind(kind string) device.Kind { return device.About(cmp.Or(kind, config.DefaultKind)) }

// parseTV is what rimokon tv <words> does (words past "tv") on a TV of this kind: the same for every
// kind, but for a kind's own commands. What its TVs can't do is cant's to say. (rimokon tv on and off are
// parse's, as rimokon on and off.)
func parseTV(kind string, words []string) (op, []string) {
	if len(words) == 0 {
		return opTVHelp, nil
	}
	if slices.Contains(tvKind(kind).Commands, words[0]) {
		return opOwnCommand, words
	}
	rest := words[1:]
	switch words[0] {
	case "-h", "--help", "help":
		return opTVHelp, nil
	case "status":
		return opTVStatus, rest
	case "sound-mode", "picture-mode":
		return parse(words)
	case "vol", "volume":
		return opVol, rest
	case "mute":
		return opMute, rest
	case "unmute":
		return opUnmute, rest
	case "pipe":
		return opPipe, rest
	case "remote":
		return opRemote, rest
	case "app", "launch":
		return opApp, rest
	case "close":
		return opClose, rest
	case "input", "hdmi":
		return opInput, rest
	case "key":
		return opKey, rest
	case "notify":
		return opNotify, rest
	case "open":
		return opOpen, rest
	case "type":
		return opType, rest
	case "gridtype":
		return opGridType, rest
	case "voice":
		return opTalk, rest
	case "shot":
		return opShot, rest
	case "peek":
		return opPeek, rest
	case "play", "pause", "stop", "ff", "rew", "next", "prev":
		return opMedia, words // the action first
	case "pair":
		return opPair, rest
	case "devmode":
		return opTVDevmode, rest
	case "youtube", "yt":
		return opYoutube, rest
	case "ytsearch":
		return opTVYtsearch, rest
	case "apps":
		return opTVApps, rest
	case "foreground":
		return opTVForeground, rest
	case "playing":
		return opTVPlaying, rest
	case "seek":
		return opTVSeek, rest
	case "screen":
		return opTVScreen, rest
	case "host":
		return opTVHost, rest
	}
	return opTVUnknown, words
}

// ability is what a command asks of a TV: what it is, as "the den (cec) can't <it>" has it, and whether a
// kind of TV has it.
type ability struct {
	what string
	has  func(device.Kind) bool
}

// abilities are those that not every kind of TV has, by the command that asks for them. What a kind
// registers of itself decides (device.Kind): so a command is refused before anything is asked of the TV,
// rimokon explain says the same, and a new kind of TV needs nothing here. A TV of a kind that can may
// still say that it can't.
var abilities = map[op]ability{
	opOff:          {"turn off", func(k device.Kind) bool { return k.Remote }},
	opInput:        {"switch inputs", func(k device.Kind) bool { return k.Remote && !k.NoInputs }},
	opKey:          {"press keys", func(k device.Kind) bool { return k.Remote }},
	opRemote:       {"run a remote", func(k device.Kind) bool { return k.Remote }},
	opPipe:         {"run a pipe", func(k device.Kind) bool { return k.QuickPipe }},
	opPair:         {"pair; it works without", func(k device.Kind) bool { return k.Key != "" || len(k.SharedKeys) > 0 }},
	opApp:          {"open apps", func(k device.Kind) bool { return k.OpensApps }},
	opClose:        {"close apps", func(k device.Kind) bool { return k.ClosesApps }},
	opTVApps:       {"list its apps", func(k device.Kind) bool { return k.OpensApps }},
	opAppsAll:      {"list its apps", func(k device.Kind) bool { return k.OpensApps }},
	opTVForeground: {"say which app is on screen", func(k device.Kind) bool { return k.SaysApp }},
	opTVPlaying:    {"say what's playing", func(k device.Kind) bool { return k.Seeks }},
	opTVSeek:       {"seek", func(k device.Kind) bool { return k.Seeks }},
	opOpen:         {"open a link", func(k device.Kind) bool { return k.OpensLinks }},
	opYoutube:      {"play a YouTube video", func(k device.Kind) bool { return k.YouTube }},
	opType:         {"type", func(k device.Kind) bool { return k.TypesText }},
	opGridType:     {"type on an app's letter grid", func(k device.Kind) bool { return k.GridTypes }},
	opTalk:         {"listen to what you say", func(k device.Kind) bool { return k.Listens }},
	opNotify:       {"show a message", func(k device.Kind) bool { return k.Messages }},
	opShot:         {"take a screenshot", func(k device.Kind) bool { return k.Screenshots }},
	opPeek:         {"take a screenshot", func(k device.Kind) bool { return k.Screenshots }},
	opTVScreen:     {"turn its screen off or on", func(k device.Kind) bool { return k.Blanks }},
	opTVDevmode:    {"use LG's Developer Mode", func(k device.Kind) bool { return k.DevMode }},
}

// mediaAbility is what the media key called action asks for.
func mediaAbility(action string) ability {
	switch action {
	case "ff", "rew":
		return ability{"wind what's on it", func(k device.Kind) bool { return k.Winds }}
	case "stop":
		return ability{"stop what's on it", func(k device.Kind) bool { return k.Stops }}
	case "next", "prev":
		return ability{"skip to another track", func(k device.Kind) bool { return k.Skips }}
	}
	return ability{"play or pause what's on it", func(k device.Kind) bool { return k.MediaKeys }}
}

// cant is what a TV of this kind can't do of what o with these arguments asks for: "" when it can.
func cant(kind string, o op, args []string) string {
	a, needs := abilities[o]
	if o == opMedia {
		a, needs = mediaAbility(args[0]), true
	}
	if !needs || a.has(tvKind(kind)) {
		return ""
	}
	return a.what
}

// alone are the commands that take no words but these options, by what their usage line says. Any other word is a
// mistake, said before anything is asked of a device: "rimokon off --at 23:00" isn't to turn the TV off at once.
var alone = map[op]struct {
	usage   string
	options []string
}{
	opStatus:       {"status [--json]", nil},
	opStatusJSON:   {"status [--json]", []string{"--json", "--target", "--remote-controls"}},
	opOn:           {"on", nil},
	opOff:          {"off [--in <time> | --cancel]", nil},
	opMute:         {"mute", nil},
	opUnmute:       {"unmute", nil},
	opTalk:         {"voice   (then talk. Enter ends it)", nil},
	opRemote:       {"remote [--window]", nil},
	opPipe:         {"pipe", []string{"--target", "--wake-target", "--wake-on-open"}},
	opAppsAll:      {"apps --all [--json]", []string{"--all", "--json"}},
	opTVStatus:     {"tv status", nil},
	opTVHost:       {"tv host", nil},
	opTVForeground: {"tv foreground", nil},
	opTVApps:       {"tv apps [--json]", []string{"--json"}},
	opTVPlaying:    {"tv playing [--json]", []string{"--json"}},
}

// spare is o's usage line when args has a word that o doesn't take, else "".
func spare(o op, args []string) string {
	takes, is := alone[o]
	if o == opMedia { // (the action first)
		takes.usage, is, args = args[0], true, args[1:]
		if takes.usage == "next" || takes.usage == "prev" {
			takes.usage = "tv " + takes.usage
		}
	}
	if !is || !slices.ContainsFunc(args, func(arg string) bool {
		option, _, _ := strings.Cut(arg, "=")
		return !slices.Contains(takes.options, option)
	}) {
		return ""
	}
	return "usage: " + naming.New + " " + takes.usage
}

// asksTV says whether o asks something of the TV that it's for. Help, a search listed here and LG's
// server for the developer mode don't, and a status says itself what the TV didn't answer.
func asksTV(o op) bool {
	return !slices.Contains([]op{opStatus, opStatusJSON, opTVHelp, opYoutubeSearch, opDevmode}, o)
}
