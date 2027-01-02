package device

import (
	"context"
	"errors"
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

// SoundModes are the IDs a speaker takes, as the speaker writes them.
type SoundModes struct {
	IDs []string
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

// ErrAmbiguousMode means the short name fits two different IDs.
var ErrAmbiguousMode = errors.New("more than one sound mode has that name")

// ModeNamed picks one ID only. Two copies of one ID still mean one program.
func ModeNamed(name string, ids []string) (string, error) {
	short := ModeName(name)
	found := ""
	for _, id := range ids {
		if short == "" || ModeName(id) != short {
			continue
		}
		if found != "" && found != id {
			return "", ErrAmbiguousMode
		}
		found = id
	}
	if found == "" {
		return "", ErrNoSuchMode
	}
	return found, nil
}
