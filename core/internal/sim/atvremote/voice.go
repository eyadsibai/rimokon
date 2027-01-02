package atvremote

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"math"
	"time"
)

// Talking to the TV, as androidtvremote2 0.3.3 does it (remote.py, voice_stream.py and remotemessage.proto,
// https://github.com/tronikos/androidtvremote2/tree/v0.3.3/src/androidtvremote2). Nobody has held this against a
// real TV yet (#188).
//
// A client that asked for the voice feature in both of its setup messages presses SEARCH. The TV offers a session,
// with its number (VoiceBegin). The client takes it with a VoiceBegin of its own, sends the sound in pieces
// (VoicePayload: 8 kHz, one channel, signed 16-bit little-endian) and ends it (VoiceEnd). An offer can be declined
// with VoiceEnd too. The session is over when the client goes away, or drops the feature.
//
// What a TV doesn't take is from that client's comments: a Shield TV took no piece below 8 KiB, and a TV closes the
// connection on one above 20 KiB. How a TV says no isn't known: a remote_error is this simulator's guess.
//
// voice_mode says what SEARCH does: accept, silent (nothing is offered), refuse (a remote_error, and one for all that's
// sent if it listened already), or "", where it's a key like any other. voice_delay is how long the offer takes, in
// seconds. voice_enough is after how many bytes the TV says VoiceEnd itself, 0 for never: no TV is known to do that, but
// one might, as its assistant hears when a sentence is over.
const (
	rmVoiceBegin    = 30
	rmVoicePayload  = 31
	rmVoiceEnd      = 32
	keySearch       = 84
	directionShort  = 3
	minVoiceSamples = 8 * 1024
	maxVoiceSamples = 20 * 1024
)

// VoiceState is the voice session, or the last one. The sound itself is never kept: its digest is enough for a
// test to check every byte.
type VoiceState struct {
	SessionID uint64 `json:"session_id"`
	Phase     string `json:"phase"` // offered, streaming, ended, cancelled
	Chunks    int    `json:"chunks"`
	Bytes     int    `json:"bytes"`
	SHA256    string `json:"sha256"`
}

type voiceSession struct {
	owner  *remoteConn
	digest hash.Hash
}

func validVoiceMode(mode string) bool {
	return mode == "" || mode == "accept" || mode == "silent" || mode == "refuse"
}

// offerVoice answers SEARCH.
func (s *Sim) offerVoice(rc *remoteConn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !rc.voiceActive || !s.conns[rc] || s.st.VoiceMode == "" || s.st.VoiceMode == "silent" {
		return
	}
	if s.st.VoiceMode == "refuse" || s.voice != nil || s.st.Power != "on" || s.nextVoiceID == math.MaxInt32 {
		rc.send(refusal(remote(rmKeyInject, enc(nil).varint(1, keySearch).varint(2, directionShort))))
		return
	}
	s.nextVoiceID++
	id := s.nextVoiceID
	s.voice = &voiceSession{owner: rc, digest: sha256.New()}
	s.st.Voice = &VoiceState{SessionID: id, Phase: "offered"}
	offer := remote(rmVoiceBegin, enc(nil).varint(1, id).str(2, s.st.App))
	if s.st.VoiceDelay == 0 {
		rc.send(offer)
		return
	}
	time.AfterFunc(time.Duration(s.st.VoiceDelay*float64(time.Second)), func() { rc.send(offer) })
}

// voiceFailure refuses a voice message by its kind and session alone: never with the sound that was in it.
func voiceFailure(rc *remoteConn, num int, id uint64) {
	rc.send(refusal(remote(num, enc(nil).varint(1, id))))
}

func (s *Sim) voiceMessage(rc *remoteConn, m fields) {
	num := rmVoiceBegin
	if m.has(rmVoicePayload) {
		num = rmVoicePayload
	} else if m.has(rmVoiceEnd) {
		num = rmVoiceEnd
	}
	body, ok := m.msg(num)
	idField, hasID := body.get(1)
	id := idField.v

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(m) != 1 || !ok || !hasID || idField.wire != wireVarint || id == 0 || id > math.MaxInt32 ||
		!rc.voiceActive || s.voice == nil || s.voice.owner != rc || s.st.Voice.SessionID != id || s.st.VoiceMode == "refuse" {
		voiceFailure(rc, num, id)
		return
	}
	state := *s.st.Voice
	switch num {
	case rmVoiceBegin:
		if state.Phase != "offered" {
			voiceFailure(rc, num, id)
			return
		}
		state.Phase = "streaming"
	case rmVoicePayload:
		samples, _ := body.get(2)
		n := len(samples.b)
		if n > maxVoiceSamples {
			rc.t.Close()
			return
		}
		if state.Phase != "streaming" || samples.wire != wireBytes || n < minVoiceSamples || n%2 != 0 {
			voiceFailure(rc, num, id)
			return
		}
		s.voice.digest.Write(samples.b)
		state.SHA256 = hex.EncodeToString(s.voice.digest.Sum(nil))
		state.Chunks++
		state.Bytes += n
		if enough := s.st.VoiceEnough; enough > 0 && state.Bytes >= enough {
			state.Phase = "ended"
			s.voice = nil
			rc.send(remote(rmVoiceEnd, enc(nil).varint(1, id)))
		}
	case rmVoiceEnd:
		if state.Phase == "offered" {
			state.Phase = "cancelled"
		} else {
			state.Phase = "ended"
		}
		s.voice = nil
	}
	s.st.Voice = &state
}

func (s *Sim) cancelVoice(rc *remoteConn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelVoiceLocked(rc)
}

// cancelVoiceLocked ends rc's session, if it has one: rc went away, or dropped the feature (s.mu held).
func (s *Sim) cancelVoiceLocked(rc *remoteConn) {
	if s.voice != nil && s.voice.owner == rc {
		state := *s.st.Voice
		state.Phase = "cancelled"
		s.st.Voice = &state
		s.voice = nil
	}
}
