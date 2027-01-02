package remotev2

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/pbwire"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
)

// spoken is the simulator's sound, made by a formula.
func spoken(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "sim", "atvremote", "testdata", "voice-synthetic.pcm"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// talking is a connection to a simulated TV that was asked for voice.
func talking(t *testing.T, tv map[string]any) (*Remote, *atvremote.Sim) {
	t.Helper()
	s := startSim(t, atvremote.Options{})
	set(t, s, map[string]any{"voice_mode": "accept"})
	set(t, s, tv)
	c := newClient(t)
	pairWith(t, s, c)
	c.Voice = true
	r, err := c.Connect(ctx(t), addr(s, s.APIPort()), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, s
}

// heard waits until the session on the TV is over, and is what it was.
func heard(t *testing.T, s *atvremote.Sim) atvremote.VoiceState {
	t.Helper()
	waitFor(t, "the session's end", func() bool {
		v := s.State().Voice
		return v != nil && (v.Phase == "ended" || v.Phase == "cancelled")
	})
	return *s.State().Voice
}

func wantHeard(t *testing.T, s *atvremote.Sim, phase string, sound []byte) {
	t.Helper()
	sum := ""
	if len(sound) > 0 {
		digest := sha256.Sum256(sound)
		sum = hex.EncodeToString(digest[:])
	}
	if got := heard(t, s); got.Phase != phase || got.Bytes != len(sound) || got.SHA256 != sum {
		t.Errorf("the TV heard %+v, want %s with %d bytes, %s", got, phase, len(sound), sum)
	}
}

// Every byte that was recorded arrives, in pieces that a TV takes, however few came at a time. What's left at the end
// is filled up with silence, as the library does, and half a sample is dropped.
func TestTheTVHearsWhatIsSaid(t *testing.T) {
	all := spoken(t)
	if all[1002] == 0 {
		t.Fatal("half a sample that's silence wouldn't be seen")
	}
	for _, c := range []struct {
		name  string
		each  int // bytes at a time
		sound []byte
	}{
		{"all at once", len(all), all},
		{"a little at a time", 640, all},
		{"an odd number at a time", 333, all},
		{"one word", 1000, all[:1000]},
		{"half a sample at the end", 1003, all[:1003]},
		{"nothing", 1, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, s := talking(t, nil)
			v, err := r.StartVoice(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			for rest := c.sound; len(rest) > 0; {
				n := min(c.each, len(rest))
				said := bytes.Clone(rest[:n])
				if err := v.Send(said); err != nil {
					t.Fatal(err)
				}
				clear(said) // it's the caller's again
				rest = rest[n:]
			}
			if err := v.End(); err != nil {
				t.Fatal(err)
			}
			whole := c.sound[:len(c.sound)&^1]
			silence := heard(t, s).Bytes - len(whole)
			if silence < 0 || silence >= voiceLeast {
				t.Fatalf("the TV heard %+v of %d bytes", heard(t, s), len(whole))
			}
			wantHeard(t, s, "ended", append(bytes.Clone(whole), make([]byte, silence)...))
		})
	}
}

// One session after the other, on one connection, and never two at once.
func TestTheTVListensAgain(t *testing.T) {
	r, s := talking(t, nil)
	for range 2 {
		v, err := r.StartVoice(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.StartVoice(ctx(t)); !errors.Is(err, ErrVoiceRefused) {
			t.Errorf("while it listens already: %v", err)
		}
		if err := v.Send(spoken(t)); err != nil {
			t.Fatal(err)
		}
		if err := v.End(); err != nil {
			t.Fatal(err)
		}
		wantHeard(t, s, "ended", spoken(t))
	}
}

// What the TV can do is known to every client, also to one that doesn't talk: the remotes show the key by that. A TV
// that offers no voice search isn't asked, and its SEARCH isn't pressed.
func TestWhetherTheTVOffersVoice(t *testing.T) {
	s := startSim(t, atvremote.Options{})
	c := newClient(t)
	pairWith(t, s, c)
	for _, offers := range []bool{true, false} {
		has := FeaturePing | FeatureKey | FeaturePower | FeatureVolume | FeatureAppLink
		if offers {
			has |= FeatureVoice
		}
		set(t, s, map[string]any{"features": has, "clear": true})
		for _, talk := range []bool{true, false} {
			c.Voice = talk
			r, err := c.Connect(ctx(t), addr(s, s.APIPort()), nil)
			if err != nil {
				t.Fatal(err)
			}
			if st := r.State(); st.Offers != has || st.Features&FeatureVoice != 0 != (talk && offers) {
				t.Errorf("offers voice %t, asked for it %t: %+v", offers, talk, st)
			}
			if !talk || !offers {
				if _, err := r.StartVoice(ctx(t)); !errors.Is(err, ErrNoVoice) {
					t.Errorf("offers voice %t, asked for it %t: %v", offers, talk, err)
				}
			}
			r.Close()
		}
	}
	if keys := s.State().Keys; len(keys) != 0 {
		t.Errorf("keys %+v", keys)
	}
}

// A TV that doesn't start to listen: it says nothing, or no.
func TestATVThatDoesntListen(t *testing.T) {
	quiet, _ := talking(t, map[string]any{"voice_mode": "silent"})
	short, cancel := context.WithTimeout(ctx(t), 100*time.Millisecond)
	defer cancel()
	if _, err := quiet.StartVoice(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a TV that says nothing: %v", err)
	}
	unwilling, _ := talking(t, map[string]any{"voice_mode": "refuse"})
	if _, err := unwilling.StartVoice(ctx(t)); !errors.Is(err, ErrVoiceRefused) {
		t.Errorf("a TV that says no: %v", err)
	}
}

// An offer that comes when nobody waits for it any more is declined, so that the TV doesn't go on listening.
func TestALateOfferIsDeclined(t *testing.T) {
	r, s := talking(t, map[string]any{"voice_delay": 0.4})
	short, cancel := context.WithTimeout(ctx(t), 50*time.Millisecond)
	defer cancel()
	if _, err := r.StartVoice(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	wantHeard(t, s, "cancelled", nil)
}

// The TV goes away in the middle.
func TestATVThatGoesAwayWhileItListens(t *testing.T) {
	r, s := talking(t, nil)
	v, err := r.StartVoice(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	set(t, s, map[string]any{"forget_client": true})
	<-r.Done()
	if err := v.Send(spoken(t)); !errors.Is(err, ErrClosed) {
		t.Errorf("more sound: %v", err)
	}
	if err := v.End(); !errors.Is(err, ErrClosed) {
		t.Errorf("the end: %v", err)
	}
	wantHeard(t, s, "cancelled", nil)
	if _, err := r.StartVoice(ctx(t)); !errors.Is(err, ErrClosed) {
		t.Errorf("another session: %v", err)
	}
}

// RemoteVoiceBegin{session_id 1, package_name 2}, RemoteVoicePayload{session_id 1, samples 2} and
// RemoteVoiceEnd{session_id 1} are fields 30, 31 and 32 of RemoteMessage (remotemessage.proto), worked out by hand.
func TestVoiceMessagesBuiltByHand(t *testing.T) {
	for name, c := range map[string]struct{ got, want []byte }{
		"begin":                             {voiceBegin(5), handHex(t, "f2 01", "02", "08 05")}, // 30<<3|2 = 242, a varint of two bytes
		"payload":                           {voicePayload(300, []byte{1, 2, 3, 4}), handHex(t, "fa 01", "09", "08 ac 02", "12 04 01 02 03 04")},
		"end":                               {voiceEnd(5), handHex(t, "82 02", "02", "08 05")},
		"number 0, which proto3 leaves out": {voiceBegin(0), handHex(t, "f2 01", "00")},
	} {
		if !bytes.Equal(c.got, c.want) {
			t.Errorf("%s: %x, want %x", name, c.got, c.want)
		}
	}
}

// askedForVoice makes r a connection that both sides agreed to talk on.
func askedForVoice(r *Remote) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Features |= FeatureVoice
}

// listening is a session with a scripted TV, which gave it this number.
func listening(t *testing.T, id int32) (*Voice, *tv) {
	t.Helper()
	r, v := pipeRemote(t, nil)
	askedForVoice(r)
	type started struct {
		v   *Voice
		err error
	}
	got := make(chan started, 1)
	go func() {
		v, err := r.StartVoice(ctx(t))
		got <- started{v, err}
	}()
	if key := v.hear(); !bytes.Equal(key, keyInject(KeySearch, Short)) {
		t.Fatalf("it starts with %x, want the SEARCH key", key)
	}
	v.say(remote(rmVoiceBegin, pbwire.AppendString3(pbwire.AppendInt3(nil, 1, int64(id)), 2, "com.example.search")))
	if took := v.hear(); !bytes.Equal(took, voiceBegin(id)) {
		t.Fatalf("it takes the offer with %x, want %x", took, voiceBegin(id))
	}
	s := <-got
	if s.err != nil {
		t.Fatal(s.err)
	}
	return s.v, v
}

// A TV that offers to listen and says that it's over in the same breath, when nobody here has noticed the first yet.
// That's a TV that has heard enough, and no failure.
func TestAnOfferThatsOverAtOnce(t *testing.T) {
	search := pbwire.AppendFrame(nil, keyInject(KeySearch, Short))
	for range 20 { // (of two things that have both happened, Go takes either)
		r, tv := pipeRemote(t, nil)
		askedForVoice(r)
		got := make(chan error, 1)
		go func() {
			v, err := r.StartVoice(ctx(t))
			if err == nil {
				if err = v.Send(make([]byte, voiceLeast)); errors.Is(err, ErrVoiceOver) {
					err = nil
				} else {
					err = fmt.Errorf("the sound: %v", err)
				}
			}
			got <- err
		}()
		if _, err := io.ReadFull(tv.c, search[:len(search)-1]); err != nil { // it still sends the SEARCH key
			t.Fatal(err)
		}
		tv.say(voiceBegin(7), voiceEnd(7))
		waitFor(t, "both to be taken in", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.voice == nil })
		go io.Copy(io.Discard, tv.c)
		if err := <-got; err != nil {
			t.Fatal(err)
		}
	}
}

// The library takes a session's number whatever it is, 0 too.
func TestASessionNumberedZero(t *testing.T) {
	v, tv := listening(t, 0)
	done := make(chan error, 1)
	go func() { done <- v.End() }()
	if end := tv.hear(); !bytes.Equal(end, voiceEnd(0)) {
		t.Errorf("the end is %x", end)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// A TV may say no without saying to what. SEARCH is all that it was asked.
func TestANoToNothingInParticular(t *testing.T) {
	r, tv := pipeRemote(t, nil)
	askedForVoice(r)
	got := make(chan error, 1)
	go func() { _, err := r.StartVoice(ctx(t)); got <- err }()
	tv.hear()
	tv.say(remote(rmError, pbwire.AppendBool3(nil, 1, true)))
	if err := <-got; !errors.Is(err, ErrVoiceRefused) {
		t.Error(err)
	}
}

// An offer that comes just as nobody waits for it any longer is either taken or declined. Or the TV would go on
// listening to nobody.
func TestAnOfferAtTheLastMoment(t *testing.T) {
	search := pbwire.AppendFrame(nil, keyInject(KeySearch, Short))
	for range 20 { // (of two things that have both happened, Go takes either)
		r, tv := pipeRemote(t, nil)
		askedForVoice(r)
		waits, giveUp := context.WithCancel(ctx(t))
		defer giveUp()
		go r.StartVoice(waits)
		if _, err := io.ReadFull(tv.c, search[:len(search)-1]); err != nil { // it still sends the SEARCH key
			t.Fatal(err)
		}
		tv.say(voiceBegin(7))
		waitFor(t, "the offer to be taken in", func() bool {
			r.mu.Lock()
			defer r.mu.Unlock()
			select {
			case <-r.voice.offered:
				return true
			default:
				return false
			}
		})
		giveUp()
		if _, err := io.ReadFull(tv.c, search[:1]); err != nil {
			t.Fatal(err)
		}
		if answer := tv.hear(); !bytes.Equal(answer, voiceBegin(7)) && !bytes.Equal(answer, voiceEnd(7)) {
			t.Fatalf("it answers %x", answer)
		}
	}
}

// What a TV might say while it listens. None of it is known to happen: the library passes over it.
func TestWhatATVSaysWhileItListens(t *testing.T) {
	refused := func(what []byte) []byte {
		return remote(rmError, pbwire.AppendBytes(pbwire.AppendBool3(nil, 1, true), 2, what))
	}
	for _, c := range []struct {
		name   string
		says   []byte
		answer []byte // nil: none
		over   error
	}{
		{"its offer again", voiceBegin(7), nil, nil},
		{"another offer", voiceBegin(9), voiceEnd(9), nil},
		{"the end of another session", voiceEnd(8), nil, nil},
		{"no to a link", refused(appLinkLaunch("market://launch?id=x")), nil, nil},
		{"no to nothing in particular", remote(rmError, pbwire.AppendBool3(nil, 1, true)), nil, nil},
		{"the end", voiceEnd(7), nil, ErrVoiceOver},
		{"no to the sound", refused(remote(rmVoicePayload, nil)), nil, ErrVoiceRefused},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, tv := listening(t, 7)
			tv.say(c.says)
			if c.answer != nil {
				if got := tv.hear(); !bytes.Equal(got, c.answer) {
					t.Errorf("it answered %x, want %x", got, c.answer)
				}
			}
			tv.say(golden(t, "tv-ping"))
			if answer := tv.hear(); !bytes.Equal(answer, golden(t, "client-ping-response")) { // all before it is dealt with
				t.Fatalf("it answered %x", answer)
			}
			select {
			case <-v.Over():
				if c.over == nil {
					t.Fatal("the session is over")
				}
			default:
				if c.over != nil {
					t.Fatal("the session goes on")
				}
			}
			if c.over == nil {
				return
			}
			if err := v.Send(make([]byte, voiceLeast)); !errors.Is(err, c.over) {
				t.Errorf("more sound: %v, want %v", err, c.over)
			}
			if err := v.End(); !errors.Is(err, c.over) {
				t.Errorf("the end: %v, want %v", err, c.over)
			}
		})
	}
}

// A TV that says only after the end that it took none of it.
func TestARefusalAfterTheEnd(t *testing.T) {
	v, tv := listening(t, 7)
	done := make(chan error, 1)
	go func() { done <- v.End() }()
	tv.hear()
	if err := <-done; err != nil || v.Err() != nil {
		t.Fatalf("the end: %v, and then %v", err, v.Err())
	}
	tv.say(remote(rmError, pbwire.AppendBytes(pbwire.AppendBool3(nil, 1, true), 2, remote(rmVoicePayload, nil))))
	<-v.Over()
	if !errors.Is(v.Err(), ErrVoiceRefused) {
		t.Errorf("it's over because of %v", v.Err())
	}
}

// An offer that nobody waits for is declined where voice was asked for. Elsewhere it's left alone, as the library
// does: it can only be meant for another remote.
func TestAnOfferNobodyAskedFor(t *testing.T) {
	r, v := pipeRemote(t, nil)
	v.say(voiceBegin(3), golden(t, "tv-ping"))
	v.expect("client-ping-response")
	askedForVoice(r)
	v.say(voiceBegin(3))
	if got := v.hear(); !bytes.Equal(got, voiceEnd(3)) {
		t.Errorf("it answered %x, want %x", got, voiceEnd(3))
	}
}

// A TV that takes nothing more holds the sound up, until the person has had enough. That goes for what's on its way, and
// for what comes after it.
func TestSoundThatCantGoIsHurried(t *testing.T) {
	for _, sending := range []bool{true, false} {
		v, _ := listening(t, 1) // the scripted TV reads no more
		sent := make(chan error, 1)
		send := func() { sent <- v.Send(make([]byte, voiceLeast)) }
		if sending {
			go send()
			select {
			case err := <-sent:
				t.Fatalf("a TV that reads nothing took the sound: %v", err)
			case <-time.After(50 * time.Millisecond):
			}
		}
		began := time.Now()
		v.Hurry(50 * time.Millisecond)
		if !sending {
			go send()
		}
		if err := <-sent; !errors.Is(err, ErrClosed) || time.Since(began) > 3*time.Second {
			t.Errorf("sent before that %t: after %s: %v", sending, time.Since(began), err)
		}
	}
}
