package device

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// Sound modes: a receiver's surround modes, a MusicCast's sound programs, a Sonos's night sound.
// Listing them, saying which is on and setting one are an ability each, and a driver has one only
// when all of it is documented. SpeakerKind says which a kind has.
type (
	SoundModeLister interface {
		SoundModes(context.Context) (SoundModes, error)
	}
	SoundModeTeller interface {
		SoundMode(context.Context) (string, error)
	}
	// SoundModeSetter sets one of the modes listed: ErrNoSuchMode for any other, and nothing is
	// changed then. Its answer is the mode the speaker says it's at afterwards, which is another
	// one only where the speaker itself picks one of that sort.
	SoundModeSetter interface {
		SetSoundMode(ctx context.Context, name string) (now string, err error)
	}
)

// SoundModes are the names a speaker takes, each as ModeName writes it.
type SoundModes struct {
	Names []string
	// FromSpeaker: this speaker said that it has them. Otherwise they're the ones in its maker's
	// document, and a model may have fewer.
	FromSpeaker bool
}

// ErrNoSuchMode is a sound mode that the speaker doesn't have.
var ErrNoSuchMode = errors.New("no such sound mode")

// ModeName is a sound mode's name as Rimokon writes it: lower case, with underscores for spaces and
// hyphens.
func ModeName(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == ' ' || r == '-' || r == '_'
	}), "_")
}

// ModeNamed is the one of a speaker's own names that ModeName writes as name.
func ModeNamed(name string, own []string) (string, bool) {
	i := slices.IndexFunc(own, func(o string) bool { return ModeName(o) == ModeName(name) })
	if i < 0 || ModeName(name) == "" {
		return "", false
	}
	return own[i], true
}

// ModeNames are a speaker's own names as ModeName writes them.
func ModeNames(own []string) []string {
	names := make([]string, 0, len(own))
	for _, o := range own {
		if n := ModeName(o); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}
