// Package androidkeys has the keys of a TV that runs Android: Android's own names and numbers for them, and the names
// that Rimokon has for a key on every TV.
package androidkeys

import (
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

const prefix = "KEYCODE_"

// Code is the number of a key by Android's name for it, in any case, with or without "KEYCODE_" in front
// ("power", "POWER" and "KEYCODE_POWER" are all 26). ok is false for a name that Android hasn't got.
func Code(name string) (code int, ok bool) {
	name = strings.ToUpper(name)
	if !strings.HasPrefix(name, prefix) {
		name = prefix + name
	}
	code, ok = codes[name]
	return code, ok
}

// Names is every name that Android has, KEYCODE_ and all.
func Names() []string {
	out := make([]string, 0, len(codes))
	for name := range codes {
		out = append(out, name)
	}
	return out
}

// ours are the key names that every TV's driver takes (and the remotes send), as Android's. POWER toggles
// (TV_POWER, STB_POWER and AVR_POWER do nothing on a real TV): rimokon on and off press it only knowing the TV is
// the other way, and rimokon key POWER presses it as asked.
var ours = map[string]string{
	"UP": "DPAD_UP", "DOWN": "DPAD_DOWN", "LEFT": "DPAD_LEFT", "RIGHT": "DPAD_RIGHT",
	"ENTER": "DPAD_CENTER", "OK": "DPAD_CENTER", "SELECT": "DPAD_CENTER",
	"BACK": "BACK", "RETURN": "BACK", "EXIT": "BACK", "HOME": "HOME", "MENU": "MENU", "INFO": "INFO",
	"VOLUMEUP": "VOLUME_UP", "VOLUMEDOWN": "VOLUME_DOWN", "MUTE": "VOLUME_MUTE",
	"PLAY": "MEDIA_PLAY", "PAUSE": "MEDIA_PAUSE", "PLAYPAUSE": "MEDIA_PLAY_PAUSE", "STOP": "MEDIA_STOP",
	"FF": "MEDIA_FAST_FORWARD", "FASTFORWARD": "MEDIA_FAST_FORWARD", "REW": "MEDIA_REWIND",
	"REWIND": "MEDIA_REWIND", "NEXT": "MEDIA_NEXT", "PREV": "MEDIA_PREVIOUS", "PREVIOUS": "MEDIA_PREVIOUS",
	"CHANNELUP": "CHANNEL_UP", "CHANNELDOWN": "CHANNEL_DOWN", "SOURCE": "TV_INPUT", "INPUT": "TV_INPUT",
	"POWER": "POWER", "SEARCH": "SEARCH", "SETTINGS": "SETTINGS", "GUIDE": "GUIDE",
	"RED": "PROG_RED", "GREEN": "PROG_GREEN", "YELLOW": "PROG_YELLOW", "BLUE": "PROG_BLUE",
	"0": "0", "1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8", "9": "9",
}

// Named is the number of the key that a name stands for: Rimokon's name (in any case, with or without _), else
// Android's own (KEYCODE_ optional). ok is false for a name that neither has.
func Named(name string) (code int, ok bool) {
	n, _ := read(name)
	if k, ok := ours[strings.ReplaceAll(n, "_", "")]; ok {
		n = k
	} else if k, ok := ours[n]; ok {
		n = k
	}
	return Code(n)
}

// read is a key's name in upper case, without the spaces around it, and without KEYCODE_, which android says it had
// (it's Android's own name, then).
func read(name string) (n string, android bool) {
	return strings.CutPrefix(strings.ToUpper(textfmt.Strip(name)), prefix)
}

// IsInfo says whether a name is Rimokon's INFO, in any case, and not Android's own KEYCODE_INFO. No remote of these
// TVs has such a key, and few apps do anything for Android's, so each driver has another way to show what it means.
func IsInfo(name string) bool {
	n, android := read(name)
	return !android && strings.ReplaceAll(n, "_", "") == "INFO"
}

// media are the media commands, as key names.
var media = map[string]string{"play": "PLAY", "pause": "PAUSE", "stop": "STOP", "ff": "FF", "rew": "REW",
	"next": "NEXT", "prev": "PREV"}

// Media is the key of a media command (play, pause, stop, ff, rew, next or prev).
func Media(command string) (code int, ok bool) {
	name, ok := media[command]
	if !ok {
		return 0, false
	}
	return Named(name)
}

// Unknown says that there's no key called name. Other tools type what follows text: (it may be a password), however
// it's spelled: " text:", KEYCODE_text:. So that's never repeated.
func Unknown(name string) error {
	if strings.Contains(strings.ToLower(name), "text:") {
		name = "text:..."
	}
	return device.Errorf(device.ErrCantDo, "unknown key "+textfmt.Repr(name))
}
