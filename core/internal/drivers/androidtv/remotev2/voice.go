package remotev2

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/pbwire"
)

// Talking to the TV, as androidtvremote2 0.3.3 does it (remote.py and voice_stream.py). A client that asked for
// FeatureVoice presses SEARCH. The TV offers to listen, with a number for this time. The client takes the offer with
// the same message, sends the sound in pieces, and says when it's over. This was tried on the simulator only (#188).
//
// The sound goes to the TV and nowhere else: nothing of it is ever in an error, a log or a file.

// What a TV takes at a time, in bytes. They're 16-bit samples, the low byte first, of one channel, 8000 a second.
const (
	voiceLeast = 8 << 10  // a Shield TV took no smaller piece
	voiceMost  = 20 << 10 // a TV closes the connection on a larger one
)

var (
	// ErrNoVoice is a TV that doesn't offer to listen, or a Client that didn't ask for it (Voice).
	ErrNoVoice = errors.New("the TV doesn't offer to listen")
	// ErrVoiceRefused is a TV that said no, when it was asked to listen or later.
	ErrVoiceRefused = errors.New("the TV refused to listen")
	// ErrVoiceOver is a TV that no longer listens.
	ErrVoiceOver = errors.New("the TV has stopped listening")
)

// Voice is the TV listening to what's said here, from StartVoice until End or Cancel. Only Over, Err and Hurry may be
// called while another goroutine sends on it.
type Voice struct {
	r       *Remote
	id      int32         // the TV's number for it, once offered is closed
	offered chan struct{} // closed once the TV offers it
	over    chan struct{} // closed once the TV or the connection has ended it
	err     error         // why, once over is closed
	ended   bool          // it was ended here (r.mu): only a refusal of it can still come
	rest    []byte        // the sound that's too little for a piece so far
}

// StartVoice asks the TV to listen, and returns once it does, or did. One time has ended before the next starts. When
// ctx ends before the TV offers it, an offer that comes later is declined.
func (r *Remote) StartVoice(ctx context.Context) (*Voice, error) {
	v := &Voice{r: r, offered: make(chan struct{}), over: make(chan struct{})}
	if err := r.expectVoice(v); err != nil {
		return nil, err
	}
	if err := r.say(keyInject(KeySearch, Short)); err != nil {
		r.forgetVoice(v, err)
		return nil, err
	}
	select {
	case <-v.offered:
	case <-v.over:
	case <-ctx.Done():
		r.forgetVoice(v, ctx.Err())
		select {
		case <-v.offered: // just now
			r.say(voiceEnd(v.id)) // (if it can't go, there's no connection to listen on)
		default:
		}
		return nil, ctx.Err()
	}
	switch err := v.Err(); {
	case errors.Is(err, ErrVoiceOver):
		return v, nil // it did listen, and has heard enough already
	case err != nil:
		return nil, err
	}
	if err := r.say(voiceBegin(v.id)); err != nil {
		r.forgetVoice(v, err)
		return nil, err
	}
	return v, nil
}

// say sends msg, which is a part of talking: the connection ends when the TV's system hasn't had it for a while.
func (r *Remote) say(msg []byte) error { return r.link.Sound(func() error { return r.send(msg) }) }

func (r *Remote) expectVoice(v *Voice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st.Features&FeatureVoice == 0 {
		return ErrNoVoice
	}
	if r.voice != nil && !r.voice.ended {
		return fmt.Errorf("%w: it's listening already", ErrVoiceRefused)
	}
	r.endVoice(ErrVoiceOver)
	r.voice = v
	return nil
}

// Send adds sound, however little or much. It goes to the TV once it's enough for a piece.
func (v *Voice) Send(sound []byte) error {
	v.rest = append(v.rest, sound...)
	for len(v.rest) >= voiceLeast {
		n := min(len(v.rest), voiceMost) &^ 1 // whole samples
		if err := v.send(v.rest[:n]); err != nil {
			return err
		}
		v.rest = append(v.rest[:0], v.rest[n:]...)
	}
	return nil
}

func (v *Voice) send(samples []byte) error {
	select {
	case <-v.over:
		return v.err
	default:
		return v.r.say(voicePayload(v.id, samples))
	}
}

// End sends what's left, filled up with silence, and tells the TV that it was all: the TV then does what it heard.
func (v *Voice) End() error {
	if whole := len(v.rest) &^ 1; whole > 0 {
		last := make([]byte, voiceLeast)
		copy(last, v.rest[:whole])
		if err := v.send(last); err != nil {
			return err
		}
	}
	return v.Cancel()
}

// Cancel tells the TV that it was all, without what's left. What the TV does with what it has heard is its own affair.
func (v *Voice) Cancel() error {
	v.rest = nil
	v.r.mu.Lock()
	on := v.r.voice == v && !v.ended
	v.ended = true
	v.r.mu.Unlock()
	if !on {
		return v.Err()
	}
	return v.r.say(voiceEnd(v.id))
}

// Over is closed once the TV has ended it, or the connection has, or the TV refuses it: also what was sent before End.
// Err then says why.
func (v *Voice) Over() <-chan struct{} { return v.over }

// Err is why it's over, and nil while it isn't: ErrVoiceOver, ErrVoiceRefused, or why the connection ended.
func (v *Voice) Err() error {
	select {
	case <-v.over:
		return v.err
	default:
		return nil
	}
}

// Hurry leaves everything that's still to be sent this long to go, also what's being sent now. Nothing else is sent on
// the connection after that.
func (v *Voice) Hurry(d time.Duration) {
	r := v.r
	r.dmu.Lock()
	defer r.dmu.Unlock()
	r.sendBy = time.Now().Add(d)
	r.conn.SetWriteDeadline(r.sendBy)
}

// forgetVoice no longer waits for v to be offered.
func (r *Remote) forgetVoice(v *Voice, why error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.voice == v {
		r.endVoice(why)
	}
}

// endVoice is the end of the voice that goes on or is waited for, if there is one (r.mu held).
func (r *Remote) endVoice(why error) {
	if v := r.voice; v != nil {
		r.voice, v.err = nil, why
		close(v.over)
	}
}

// voiceOffered takes the TV's offer in, and returns the answer to one that nobody here waits for (r.mu held).
func (r *Remote) voiceOffered(id int32) (decline []byte) {
	if r.st.Features&FeatureVoice == 0 {
		return nil // another remote's
	}
	v := r.voice
	if v == nil {
		return voiceEnd(id)
	}
	select {
	case <-v.offered:
		if v.id != id {
			return voiceEnd(id)
		}
		return nil // it says so again
	default:
		v.id = id
		close(v.offered)
		return nil
	}
}

// voiceEnded takes the TV's own end in (r.mu held).
func (r *Remote) voiceEnded(id int32) {
	if v := r.voice; v != nil {
		select {
		case <-v.offered:
			if v.id == id {
				r.endVoice(ErrVoiceOver)
			}
		default:
		}
	}
}

// voiceRefused says whether what the TV refused was to listen, and ends that then (r.mu held). Before the offer that's
// the SEARCH key, the only thing that was asked, whether or not the TV names it. Once it's over, the TV may still
// refuse what was on its way.
func (r *Remote) voiceRefused(what pbwire.Message) bool {
	no := what.Has(rmVoiceBegin) || what.Has(rmVoicePayload) || what.Has(rmVoiceEnd)
	if v := r.voice; v != nil {
		select {
		case <-v.offered:
		default:
			no = no || what.Has(rmKeyInject) || len(what) == 0
		}
	}
	if no {
		r.endVoice(ErrVoiceRefused)
	}
	return no
}

func voiceBegin(id int32) []byte { return remote(rmVoiceBegin, pbwire.AppendInt3(nil, 1, int64(id))) }

func voicePayload(id int32, samples []byte) []byte {
	return remote(rmVoicePayload, pbwire.AppendBytes(pbwire.AppendInt3(nil, 1, int64(id)), 2, samples))
}

func voiceEnd(id int32) []byte { return remote(rmVoiceEnd, pbwire.AppendInt3(nil, 1, int64(id))) }
