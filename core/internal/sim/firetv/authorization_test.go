//go:build linux || darwin

package firetv

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

type pairingGate struct {
	net.Conn
	pauseRead       bool
	paused, proceed chan struct{}
	once            sync.Once
	replies         atomic.Int32
}

func (c *pairingGate) stop() { c.once.Do(func() { close(c.proceed) }) }
func (c *pairingGate) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if ne, ok := err.(net.Error); c.pauseRead && ok && ne.Timeout() {
		close(c.paused)
		<-c.proceed
	}
	return n, err
}
func (c *pairingGate) Write(b []byte) (int, error) {
	if len(b) >= 4 && string(b[:4]) == "CNXN" {
		c.replies.Add(1)
		if !c.pauseRead {
			close(c.paused)
			<-c.proceed
		}
	}
	return c.Conn.Write(b)
}

func fixturePublicKey(t *testing.T) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 524)
	binary.LittleEndian.PutUint32(raw, 64)
	key.N.FillBytes(raw[8:264])
	slices.Reverse(raw[8:264])
	binary.LittleEndian.PutUint32(raw[520:], uint32(key.E))
	return []byte(base64.StdEncoding.EncodeToString(raw) + " fixture\x00")
}

func TestDisconnectedOrFailedApprovalDoesNotPersistKey(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pending bool
	}{
		{"disconnect before approval", true},
		{"authorization reply fails", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Sim{done: make(chan struct{}), allowPairing: !tc.pending}
			left, right := net.Pipe()
			defer left.Close()
			defer right.Close()
			gate := &pairingGate{Conn: left, pauseRead: tc.pending, paused: make(chan struct{}), proceed: make(chan struct{})}
			defer gate.stop()
			ended := make(chan struct{})
			go func() { s.serve(gate); close(ended) }()
			if err := writePacket(right, packet{"CNXN", legacyVersion, maxPayload, []byte("host::\x00")}, true); err != nil {
				t.Fatal(err)
			}
			challenge, err := readPacket(right, maxPayload, true)
			if err != nil || challenge.verb != "AUTH" {
				t.Fatalf("challenge failed: %v", err)
			}
			if err := writePacket(right, packet{"AUTH", 3, 0, fixturePublicKey(t)}, true); err != nil {
				t.Fatal(err)
			}
			select {
			case <-gate.paused:
			case <-time.After(3 * time.Second):
				t.Fatal("expected pending authorization boundary")
			}
			right.Close()
			s.SetPairingAllowed(true)
			gate.stop()
			select {
			case <-ended:
			case <-time.After(3 * time.Second):
				t.Fatal("server did not stop disconnected peer")
			}
			if st := s.State(); st.Paired != 0 || st.Authenticated != 0 || len(s.trusted) != 0 {
				t.Fatalf("disconnected or failed authorization persisted: paired=%d authenticated=%d", st.Paired, st.Authenticated)
			}
			if tc.pending && gate.replies.Load() != 0 {
				t.Fatal("attempted approval reply to a peer already disconnected")
			}
		})
	}
}
