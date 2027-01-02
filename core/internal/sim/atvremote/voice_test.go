package atvremote

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/pbwire"
)

// Use the driver's separate codec for the client side of these protocol tests.
// The field numbers are those of remotemessage.proto in androidtvremote2 0.3.3.
const (
	clientVoiceBegin   = 30
	clientVoicePayload = 31
	clientVoiceEnd     = 32
	voiceSearch        = 84
	voiceChunkMax      = 20 * 1024
	voiceChunkMin      = 8 * 1024
)

func voiceClientMessage(field int, id uint64, samples []byte) []byte {
	body := pbwire.AppendUint3(nil, 1, id)
	if samples != nil {
		body = pbwire.AppendBytes(body, 2, samples)
	}
	return pbwire.AppendBytes(nil, field, body)
}

func voiceOffer(id uint64, app string) []byte {
	body := pbwire.AppendUint3(nil, 1, id)
	return pbwire.AppendBytes(nil, clientVoiceBegin, pbwire.AppendString3(body, 2, app))
}

func voiceKey(code int) []byte {
	return pbwire.AppendBytes(nil, 10, pbwire.AppendUint3(pbwire.AppendUint3(nil, 1, uint64(code)), 2, 3))
}

func voiceRefusal(field int, id uint64) []byte {
	body := pbwire.AppendBool3(nil, 1, true)
	return pbwire.AppendBytes(nil, 3, pbwire.AppendBytes(body, 2, voiceClientMessage(field, id, nil)))
}

func voiceMode(t *testing.T, s *Sim, mode string) {
	t.Helper()
	b, err := json.Marshal(mode)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(map[string]json.RawMessage{"voice_mode": b}); err != nil {
		t.Fatal("set voice session mode:", err)
	}
}

func voiceFixture(t *testing.T, mode string) (*Sim, tls.Certificate) {
	t.Helper()
	cert := clientCert(t)
	s, err := Start(Options{Paired: []*x509.Certificate{cert.Leaf}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	voiceMode(t, s, mode)
	return s, cert
}

func voiceConnect(t *testing.T, s *Sim, cert tls.Certificate, configure, active bool) *client {
	t.Helper()
	c, err := dial(t, s.APIPort(), cert)
	if err != nil {
		t.Fatal(err)
	}
	features := s.State().Features
	c.expect("configure", remoteConfigure(features, DefaultVendor, DefaultModel))
	mask := uint64(featureKey | featurePing)
	if configure {
		mask |= featureVoice
	}
	c.send(pbwire.AppendBytes(nil, 1, pbwire.AppendUint3(nil, 1, mask)))
	c.expect("set active", remoteSetActive(features))
	mask &^= featureVoice
	if active {
		mask |= featureVoice
	}
	c.send(pbwire.AppendBytes(nil, 2, pbwire.AppendUint3(nil, 1, mask)))
	c.expect("power", remoteStart(true))
	c.expect("app", imeKeyInject("com.google.android.tvlauncher", 1, 0))
	st := s.State()
	c.expect("volume", setVolume(*st.Volume, st.Max, st.Muted))
	return c
}

// An ordinary command with a reply is a deterministic ordering fence for all
// earlier frames on this connection, including those with no voice reply.
func voiceBarrier(c *client, s *Sim) {
	c.t.Helper()
	st := s.State()
	c.send(voiceKey(keyVolumeMute))
	c.expect("ordinary key after voice messages", setVolume(*st.Volume, st.Max, !st.Muted))
}

// Assert the public simulator control snapshot; tests don't need any raw audio
// from the simulator, even for verifying every byte it received.
type voiceSnapshot struct {
	SessionID uint64 `json:"session_id"`
	Phase     string `json:"phase"`
	Chunks    int    `json:"chunks"`
	Bytes     int    `json:"bytes"`
	SHA256    string `json:"sha256"`
}

func voiceState(t *testing.T, s *Sim) voiceSnapshot {
	t.Helper()
	b, err := json.Marshal(s.State())
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Voice voiceSnapshot `json:"voice"`
	}
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	return state.Voice
}

func voiceWant(t *testing.T, s *Sim, id uint64, phase string, chunks int, audio []byte) {
	t.Helper()
	digest := ""
	if len(audio) != 0 {
		sum := sha256.Sum256(audio)
		digest = hex.EncodeToString(sum[:])
	}
	want := voiceSnapshot{id, phase, chunks, len(audio), digest}
	if got := voiceState(t, s); got != want {
		t.Fatalf("voice session = %+v; want %+v", got, want)
	}
}

func syntheticVoice(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/voice-synthetic.pcm")
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != voiceChunkMax+voiceChunkMin {
		t.Fatalf("fixture length %d", len(b))
	}
	return b
}

func TestVoiceSessionStreamsFixture(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	c := voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("TV allocates session", voiceOffer(1, "com.google.android.tvlauncher"))
	voiceWant(t, s, 1, "offered", 0, nil)

	// Fragment a varint length and a protobuf message across writes, then
	// concatenate the remaining audio and end frames. The simulator must read
	// exactly the payload bytes without confusing TCP/TLS boundaries with frames.
	audio := syntheticVoice(t)
	begin := pbwire.AppendFrame(nil, voiceClientMessage(clientVoiceBegin, 1, nil))
	first := pbwire.AppendFrame(nil, voiceClientMessage(clientVoicePayload, 1, audio[:voiceChunkMax]))
	last := pbwire.AppendFrame(nil, voiceClientMessage(clientVoicePayload, 1, audio[voiceChunkMax:]))
	end := pbwire.AppendFrame(nil, voiceClientMessage(clientVoiceEnd, 1, nil))
	for _, part := range [][]byte{begin[:1], begin[1:], first[:1], first[1:19], first[19:], append(last, end...)} {
		if _, err := c.c.Write(part); err != nil {
			t.Fatal(err)
		}
	}
	voiceBarrier(c, s)
	voiceWant(t, s, 1, "ended", 2, audio)
	stateJSON, err := json.Marshal(s.State())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stateJSON, []byte(`"samples"`)) || bytes.Contains(stateJSON, []byte(base64.StdEncoding.EncodeToString(audio[:96]))) {
		t.Fatal("simulator state exposes audio samples")
	}
	c.send(voiceKey(voiceSearch))
	c.expect("next session has a new id", voiceOffer(2, "com.google.android.tvlauncher"))
	c.send(voiceClientMessage(clientVoiceEnd, 2, nil))
	voiceBarrier(c, s)
	voiceWant(t, s, 2, "cancelled", 0, nil)
}

func TestVoiceSessionNegotiation(t *testing.T) {
	for _, tc := range []struct {
		name, mode                           string
		configure, active, supported, refuse bool
	}{
		{"ordinary-client", "accept", false, false, true, false},
		{"not-configured", "accept", false, true, true, false},
		{"not-active", "accept", true, false, true, false},
		{"not-supported", "accept", true, true, false, false},
		{"disabled-mode", "", true, true, true, false},
		{"silent-mode", "silent", true, true, true, false},
		{"refused-mode", "refuse", true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, cert := voiceFixture(t, tc.mode)
			if !tc.supported {
				mask, _ := json.Marshal(defaultFeatures &^ featureVoice)
				if err := s.Set(map[string]json.RawMessage{"features": mask}); err != nil {
					t.Fatal(err)
				}
			}
			c := voiceConnect(t, s, cert, tc.configure, tc.active)
			search := voiceKey(voiceSearch)
			c.send(search)
			if tc.refuse {
				c.expect("search refused", refusal(search))
			}
			voiceBarrier(c, s)
			voiceWant(t, s, 0, "", 0, nil)
			c.send(voiceClientMessage(clientVoiceBegin, 1, nil))
			c.expect("no offered session", voiceRefusal(clientVoiceBegin, 1))
		})
	}
}

func TestVoiceSessionRequiresMatchingOwnerAndOrder(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	c := voiceConnect(t, s, cert, true, true)
	other := voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("offer", voiceOffer(1, "com.google.android.tvlauncher"))
	audio := syntheticVoice(t)[:voiceChunkMin]
	refuse := func(c *client, field int, id uint64, data []byte) {
		t.Helper()
		c.send(voiceClientMessage(field, id, data))
		got, err := c.read()
		if err != nil || !bytes.Equal(got, voiceRefusal(field, id)) {
			t.Fatalf("voice refusal has no sample data: want only kind and id, got %d bytes, error %v", len(got), err)
		}
	}
	refuse(c, clientVoicePayload, 1, audio) // begin must be acknowledged first
	refuse(c, clientVoiceBegin, 2, nil)
	other.send(voiceKey(voiceSearch))
	other.expect("one session at a time", refusal(voiceKey(voiceSearch)))
	refuse(other, clientVoiceBegin, 1, nil)
	voiceWant(t, s, 1, "offered", 0, nil)
	c.send(voiceClientMessage(clientVoiceBegin, 1, nil))
	voiceBarrier(c, s)
	voiceWant(t, s, 1, "streaming", 0, nil)
	st := s.State()
	other.expect("other client sees mute", setVolume(*st.Volume, st.Max, st.Muted))
	refuse(c, clientVoiceBegin, 1, nil)
	refuse(other, clientVoicePayload, 1, audio)
	refuse(other, clientVoiceEnd, 1, nil)
	refuse(c, clientVoicePayload, 2, audio)
	for _, bad := range [][]byte{nil, {}, make([]byte, voiceChunkMin-2), make([]byte, voiceChunkMin+1)} {
		refuse(c, clientVoicePayload, 1, bad)
	}
	refuse(c, clientVoiceEnd, 2, nil)
	// A compound message carrying audio must never be interpreted as a key or
	// an end. The sanitized refusal must contain no bytes from the samples.
	for _, ancillary := range [][]byte{voiceKey(voiceSearch), voiceClientMessage(clientVoiceEnd, 1, nil)} {
		c.send(append(ancillary, voiceClientMessage(clientVoicePayload, 1, audio)...))
		got, err := c.read()
		if err != nil || !bytes.Equal(got, voiceRefusal(clientVoicePayload, 1)) {
			t.Fatalf("compound voice frame: want sanitized refusal, got %d bytes, error %v", len(got), err)
		}
	}
	c.send(pbwire.AppendUint(nil, clientVoicePayload, 1))
	c.expect("malformed payload field", voiceRefusal(clientVoicePayload, 0))
	other.c.Close()
	waitFor(t, "other connection to close", func() bool { return s.State().Open == 1 })
	voiceWant(t, s, 1, "streaming", 0, nil)
	c.send(voiceClientMessage(clientVoicePayload, 1, audio))
	voiceBarrier(c, s)
	voiceWant(t, s, 1, "streaming", 1, audio)
	c.send(voiceClientMessage(clientVoiceEnd, 1, nil))
	voiceBarrier(c, s)
	voiceWant(t, s, 1, "ended", 1, audio)
	refuse(c, clientVoicePayload, 1, audio)
	voiceWant(t, s, 1, "ended", 1, audio)
}

func TestVoiceSessionDisconnectCancels(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	c := voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("offer", voiceOffer(1, "com.google.android.tvlauncher"))
	c.c.Close()
	waitFor(t, "unacknowledged session cancellation", func() bool {
		return voiceState(t, s).Phase == "cancelled"
	})
	voiceWant(t, s, 1, "cancelled", 0, nil)
	c = voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("new offer", voiceOffer(2, "com.google.android.tvlauncher"))
	c.send(voiceClientMessage(clientVoiceBegin, 2, nil))
	audio := syntheticVoice(t)[:voiceChunkMin]
	c.send(voiceClientMessage(clientVoicePayload, 2, audio))
	voiceBarrier(c, s)
	voiceWant(t, s, 2, "streaming", 1, audio)
	// An invalid frame length terminates this connection via the existing
	// bounded decoder. It must also retire the streaming session.
	if _, err := c.c.Write(binary.AppendUvarint(nil, maxMessage+1)); err != nil {
		t.Fatal(err)
	}
	_, err := c.read()
	closedByPeer(t, "oversize voice frame", err)
	waitFor(t, "stream cancellation", func() bool { return voiceState(t, s).Phase == "cancelled" })
	voiceWant(t, s, 2, "cancelled", 1, audio)
	c = voiceConnect(t, s, cert, true, true)
	c.send(voiceClientMessage(clientVoiceEnd, 2, nil))
	c.expect("old session cannot be used again", voiceRefusal(clientVoiceEnd, 2))
	c.send(voiceKey(voiceSearch))
	c.expect("new connection gets its own id", voiceOffer(3, "com.google.android.tvlauncher"))
}

// "Limit chunk size, otherwise Android TV will close the connection" (androidtvremote2 0.3.3, remote.py)
func TestVoicePieceTooLargeClosesTheConnection(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	c := voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("offer", voiceOffer(1, "com.google.android.tvlauncher"))
	c.send(voiceClientMessage(clientVoiceBegin, 1, nil))
	c.send(voiceClientMessage(clientVoicePayload, 1, make([]byte, voiceChunkMax+2)))
	_, err := c.read()
	closedByPeer(t, "a piece above 20 KiB", err)
	waitFor(t, "the session's end", func() bool { return voiceState(t, s).Phase == "cancelled" })
	voiceWant(t, s, 1, "cancelled", 0, nil)
}

func TestVoiceOfferTakesItsTime(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	if err := s.Set(map[string]json.RawMessage{"voice_delay": json.RawMessage(`-1`)}); err == nil {
		t.Error("an offer before it was asked for was accepted")
	}
	if err := s.Set(map[string]json.RawMessage{"voice_delay": json.RawMessage(`0.3`)}); err != nil {
		t.Fatal(err)
	}
	c := voiceConnect(t, s, cert, true, true)
	asked := time.Now()
	c.send(voiceKey(voiceSearch))
	c.expect("offer", voiceOffer(1, "com.google.android.tvlauncher"))
	if took := time.Since(asked); took < 300*time.Millisecond {
		t.Errorf("the offer came after %s, want 0.3 s or more", took)
	}
}

func TestVoiceEndsWhenTheTVHasHeardEnough(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	if err := s.Set(map[string]json.RawMessage{"voice_enough": json.RawMessage(`-1`)}); err == nil {
		t.Error("less than nothing was accepted")
	}
	if err := s.Set(map[string]json.RawMessage{"voice_enough": json.RawMessage(`10000`)}); err != nil {
		t.Fatal(err)
	}
	c := voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("offer", voiceOffer(1, "com.google.android.tvlauncher"))
	c.send(voiceClientMessage(clientVoiceBegin, 1, nil))
	sound := make([]byte, voiceChunkMin)
	c.send(voiceClientMessage(clientVoicePayload, 1, sound))
	voiceBarrier(c, s)
	c.send(voiceClientMessage(clientVoicePayload, 1, sound))
	c.expect("its end", voiceClientMessage(clientVoiceEnd, 1, nil))
	voiceWant(t, s, 1, "ended", 2, make([]byte, 2*voiceChunkMin))
	c.send(voiceClientMessage(clientVoicePayload, 1, sound))
	c.expect("more than enough", voiceRefusal(clientVoicePayload, 1))
}

// A TV that listens, and refuses what's sent to it.
func TestVoiceRefusedWhileItListens(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	c := voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("offer", voiceOffer(1, "com.google.android.tvlauncher"))
	c.send(voiceClientMessage(clientVoiceBegin, 1, nil))
	voiceBarrier(c, s)
	voiceMode(t, s, "refuse")
	c.send(voiceClientMessage(clientVoicePayload, 1, syntheticVoice(t)[:voiceChunkMin]))
	c.expect("no to the sound", voiceRefusal(clientVoicePayload, 1))
	c.send(voiceClientMessage(clientVoiceEnd, 1, nil))
	c.expect("no to its end", voiceRefusal(clientVoiceEnd, 1))
	voiceWant(t, s, 1, "streaming", 0, nil)
}

func TestVoiceSessionRetiresOnFeatureDropAndClear(t *testing.T) {
	s, cert := voiceFixture(t, "accept")
	if err := s.Set(map[string]json.RawMessage{"voice_mode": json.RawMessage(`"invalid"`)}); err == nil {
		t.Fatal("invalid voice mode accepted")
	}
	c := voiceConnect(t, s, cert, true, true)
	c.send(voiceKey(voiceSearch))
	c.expect("offer", voiceOffer(1, "com.google.android.tvlauncher"))
	if err := s.Set(map[string]json.RawMessage{"clear": json.RawMessage(`true`)}); err != nil {
		t.Fatal(err)
	}
	voiceWant(t, s, 1, "offered", 0, nil)
	c.send(voiceClientMessage(clientVoiceBegin, 1, nil))
	voiceBarrier(c, s)
	voiceWant(t, s, 1, "streaming", 0, nil)
	c.send(pbwire.AppendBytes(nil, 2, pbwire.AppendUint3(nil, 1, featureKey)))
	voiceBarrier(c, s)
	voiceWant(t, s, 1, "cancelled", 0, nil)
	c.send(voiceClientMessage(clientVoiceEnd, 1, nil))
	c.expect("retired session", voiceRefusal(clientVoiceEnd, 1))
	if err := s.Set(map[string]json.RawMessage{"clear": json.RawMessage(`true`)}); err != nil {
		t.Fatal(err)
	}
	voiceWant(t, s, 0, "", 0, nil)
	c.send(pbwire.AppendBytes(nil, 2, pbwire.AppendUint3(nil, 1, featureKey|featureVoice)))
	c.send(voiceKey(voiceSearch))
	c.expect("new id after reactivation and clear", voiceOffer(2, "com.google.android.tvlauncher"))
}
