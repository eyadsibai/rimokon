// Package config reads and writes Rimokon's plain settings and merges the learned and configured TV fields.
package config

import (
	"os"
	"slices"
	"strings"
)

// Prefixes of the TV and speaker settings.
const (
	TVPrefix      = "RIMOKON_TV_"
	SonosPrefix   = "RIMOKON_SONOS_"
	SpeakerPrefix = "RIMOKON_SPEAKER_"
)

// TVKinds maps the kinds a config may name to Rimokon's own.
var TVKinds = map[string]string{"lg": "lg", "lgtv": "lg", "webos": "lg", "samsung": "samsung",
	"samsungtv": "samsung", "tizen": "samsung", "android": "androidtv", "androidtv": "androidtv",
	"googletv": "androidtv", "roku": "roku", "rokutv": "roku", "firetv": "firetv", "firestick": "firetv", "dlna": "dlna", "other": "dlna", "chromecast": "chromecast",
	"googlecast": "chromecast", "nest": "chromecast", "cec": "cec", "hdmi": "cec", "hdmicec": "cec"}

// CastAddressVariable is the one that casting goes by before the TV's own, whatever its kind.
const CastAddressVariable = "RIMOKON_CAST_HOST"

// AddressVariable is the variable that gives a TV of the kind another address for one command (or,
// for HDMI-CEC, another adapter): "" for a kind that has none.
func AddressVariable(kind string) string {
	switch kind {
	case "lg":
		return "RIMOKON_LG_HOST"
	case "samsung":
		return "RIMOKON_SAMSUNG_HOST"
	case "androidtv":
		return "RIMOKON_ANDROIDTV_HOST"
	case "roku":
		return "RIMOKON_ROKU_HOST"
	case "firetv":
		return "RIMOKON_FIRETV_HOST"
	case "chromecast", "dlna":
		return CastAddressVariable
	case "cec":
		return "RIMOKON_CEC_ADAPTER"
	}
	return ""
}

// AddressVariables are all of them, each once: what a command that goes by the saved addresses takes out of
// its environment.
func AddressVariables() []string {
	names := []string{CastAddressVariable}
	for _, kind := range TVKinds {
		if name := AddressVariable(kind); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// OtherAddress is the address that a TV of the kind has for this command instead of its own:
// what AddressVariable's variable says, "" when it says nothing.
func OtherAddress(kind string) string {
	if v := AddressVariable(kind); v != "" {
		return os.Getenv(v)
	}
	return ""
}

// SpeakerKinds maps the kinds a speaker may be written as to Rimokon's own.
var SpeakerKinds = map[string]string{"sonos": "sonos", "heos": "heos", "denon": "heos", "marantz": "heos",
	"musiccast": "musiccast", "yamaha": "musiccast", ReceiverKind: ReceiverKind}

// Omission and an explicit default must preserve the same endpoint during setup.
var defaultSpeakerPorts = map[string]string{ReceiverKind: "23"}

// IsTVKey: RIMOKON_TV_<name>, name lowercase letters, digits and _.
func IsTVKey(key string) bool {
	return strings.HasPrefix(key, TVPrefix) && isName(key[len(TVPrefix):])
}

func isName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// Setting is a setting from the environment first, then the saved settings; def when
// neither has a non-empty value.
func Setting(name, def string) (string, error) {
	if v := os.Getenv(name); v != "" {
		return v, nil
	}
	s, err := Settings()
	if err != nil {
		return "", err
	}
	if v := s.Value(name); v != "" {
		return v, nil
	}
	return def, nil
}
