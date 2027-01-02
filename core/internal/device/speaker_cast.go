package device

import (
	"context"
	"time"
)

// SpeakerCaster has the speakers of one kind play an address together (#139): a group plays what the speaker that
// leads it was given. A driver has it only when all of it is documented, and SpeakerKind.Casts says so.
type SpeakerCaster interface {
	SpeakerGrouper
	// System is who plays along with whom in the whole system that this speaker is in, and which of its rooms these
	// speakers are.
	System(ctx context.Context, speakers []Speaker) (SpeakerSystem, error)

	// The rest is for the speaker that leads a group, and for all that play along with it. One that follows another
	// speaker refuses it.

	// Hand gives it something to play, in place of what it had. Play starts it.
	Hand(ctx context.Context, s Sound) error
	Play(ctx context.Context) error
	Pause(ctx context.Context) error
	Stop(ctx context.Context) error
	Seek(ctx context.Context, to time.Duration) error
	// Playing is what it plays, and how far it is.
	Playing(ctx context.Context) (SpeakerPlaying, error)
	// Given is the address that it was given to play, or what its maker has instead of one (a list, say): "" for
	// nothing at all.
	Given(ctx context.Context) (string, error)
}

// SpeakerFormats are the sound files that speakers of a kind play as they are. Any other sound is converted for them.
type SpeakerFormats struct {
	Types    []string // as they're called over HTTP
	Rate     int      // the most samples in a second
	Channels int      // and the most channels
}

// Sound is something to play, at an address that the speakers fetch it from.
type Sound struct {
	URL, Title, MIME string
	Length           time.Duration // 0: not known
	Live             bool          // it has no end, and no place to jump to
}

// SpeakerPlaying is what a speaker that leads a group says of what they all play.
type SpeakerPlaying struct {
	State      string        // PLAYING, PAUSED_PLAYBACK, TRANSITIONING or STOPPED
	Address    string        // of what plays: "" when it doesn't say
	At, Length time.Duration // less than 0: it doesn't say
	Follows    bool          // it plays what another speaker was given: nothing else here is its own
}

// SpeakerSystem is who plays along with whom in a whole system of speakers.
type SpeakerSystem struct {
	Groups [][]Room    // the rooms that play together, the one that leads them first
	Places []RoomPlace // where the speakers that were asked about are, in their order
}

// Room is a room of a system, which may not be set up here.
type Room struct {
	ID      string // its own, for good
	Name    string // as the maker's app calls it
	Speaker Speaker
}

// RoomPlace is which room of a system a speaker is.
type RoomPlace struct {
	ID   string // "": it's off, or in another system
	Part bool   // it's part of another one's room, as half a stereo pair is
}
