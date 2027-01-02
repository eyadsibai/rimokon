package device

import "context"

// SpeakerGrouper has speakers of one kind play the same together (#264). A driver has it only when all of it is
// documented, and SpeakerKind.Groups says so. The others are always speakers of the same kind.
type SpeakerGrouper interface {
	// Group says who plays along with this one.
	Group(ctx context.Context, others []Speaker) (SpeakerGroup, error)
	// Join has this one play what the other one plays, along with all that do so already. It leaves the group
	// that it was in. Nothing is sent when they play together as it is.
	Join(ctx context.Context, other Speaker) error
	// Leave has this one play on its own. When it's the one that leads the group, the others play on where the
	// kind can hand a group on, and otherwise the group ends.
	Leave(ctx context.Context) error
}

// SpeakerGroup is who plays along with a speaker.
type SpeakerGroup struct {
	Places []GroupPlace // where each of the others is, in their order
	More   []string     // the names of those that play along too, and weren't asked about
}

// GroupPlace is where another speaker is, as one sees it.
type GroupPlace int

const (
	Elsewhere  GroupPlace = iota // off, or in another system: it can't join
	Apart                        // it could play along, and doesn't
	Along                        // it plays along
	PartOfRoom                   // it's part of another one's room, as half a stereo pair is
)

// What a driver says when a group can't be as it was asked for, in one wording for every kind.

func groupError(kind error, msg string) error { return &Error{Kind: kind, Msg: msg, Named: true} }

func NotInOneSystem(this, other Speaker) error {
	return groupError(ErrCantDo, called(other, theOther)+" isn't in the same system as "+called(this, thisOne)+", or it's off")
}

func OneSpeaker(this, other Speaker) error {
	return groupError(ErrCantDo, called(this, thisOne)+" and "+called(other, theOther)+" are one speaker")
}

func IsPartOfRoom(which Speaker) error {
	return groupError(ErrCantDo, called(which, thisOne)+" is part of another speaker's room, as half a stereo pair is: group that one instead")
}

func NotJoined(this, other Speaker) error {
	return groupError(ErrBadReply, called(this, thisOne)+" said yes, and it still isn't with "+called(other, theOther))
}

func NotLeft(this Speaker) error {
	return groupError(ErrBadReply, called(this, thisOne)+" said yes, and it's still in the group")
}

// What a speaker is called that was picked by its address, and has no name.
const thisOne, theOther = "this speaker", "the other speaker"

func called(sp Speaker, unnamed string) string {
	if name := sp.Info().Name; name != "" {
		return name
	}
	return unnamed
}
