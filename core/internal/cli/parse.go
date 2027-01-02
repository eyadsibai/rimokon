package cli

import (
	"strings"
)

// op is a command Go does.
type op int

const (
	opNone op = iota
	opStatus
	opStatusJSON
	opOn
	opOff
	opVol
	opMute
	opUnmute
	opPipe
	opRemote
	opApp
	opShow
	opClose
	opInput
	opKey
	opNotify
	opAppsAll
	opOpen
	opType
	opGridType
	opTalk
	opShot
	opPeek
	opTestScreen
	opMedia
	opPair
	opDevmode
	opYoutube
	opYoutubeSearch
	opSonos
	opReceiver
	opSoundMode
	opPictureMode
	// rimokon tv <command>: the TV's own, whatever speaker is linked (parseTV)
	opTVStatus
	opTVDevmode
	opTVApps
	opTVYtsearch
	opTVForeground
	opTVScreen
	opTVHost
	opTVHelp
	opTVUnknown
	opTVPlaying // what plays in the TV's own apps (device.Seeker)
	opTVSeek
	opOwnCommand // a command of this kind of TV alone: find, adb, ... (device.OwnCommander)
)

// sleepTimer says whether off's arguments set or cancel a sleep timer (sleep.go).
func sleepTimer(args []string) bool {
	return len(args) > 0 && (args[0] == "--in" || args[0] == "--cancel" || strings.HasPrefix(args[0], "--in="))
}

// parse is the command Go does for these words (after the options), or opNone.
func parse(words []string) (op, []string) {
	if len(words) == 0 {
		return opNone, nil
	}
	cmd, args := words[0], words[1:]
	if cmd == "tv" { // rimokon tv on and off; any other rimokon tv <command> is parseTV's
		if !tvOnOff(words) {
			return opNone, nil
		}
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "status":
		if len(args) > 0 && args[0] == "--json" {
			return opStatusJSON, args
		}
		return opStatus, args
	case "on":
		return opOn, args
	case "off":
		if sleepTimer(args) {
			return opNone, nil
		}
		return opOff, args
	case "vol", "volume":
		return opVol, args
	case "mute":
		return opMute, args
	case "unmute":
		return opUnmute, args
	case "pipe":
		return opPipe, args
	case "remote":
		return opRemote, args
	case "show":
		return opShow, args
	case "app":
		return opApp, args
	case "close":
		return opClose, args
	case "input":
		return opInput, args
	case "key":
		return opKey, args
	case "notify":
		return opNotify, args
	case "open":
		return opOpen, args
	case "type":
		return opType, args
	case "gridtype":
		return opGridType, args
	case "voice":
		return opTalk, args
	case "shot":
		return opShot, args
	case "peek":
		return opPeek, args
	case "test-screen":
		return opTestScreen, args
	case "play", "pause", "stop", "ff", "rew":
		return opMedia, words // the action first
	case "pair":
		return opPair, args
	case "devmode":
		return opDevmode, args
	case "youtube":
		if len(args) > 0 && args[0] == "search" {
			return opYoutubeSearch, args[1:]
		}
		if len(args) == 0 && isScene("youtube") { // a scene from before this was a command: it runs (run)
			return opNone, nil
		}
		return opYoutube, args
	case "sound-mode":
		return opSoundMode, args
	case "picture-mode":
		return opPictureMode, args
	case "speaker":
		return opReceiver, args
	case "sonos":
		return opSonos, args
	case "apps": // only --all: plain rimokon apps is the favourites (favourites.go), an own command
		if allApps(args) {
			return opAppsAll, args
		}
	}
	return opNone, nil
}
