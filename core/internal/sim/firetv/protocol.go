//go:build linux || darwin

package firetv

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
	"slices"
	"strings"
	"time"
)

// Legacy ADB and the newer checksum-optional version use the same frame shape.
// We advertise a small max payload and shell_v2, without TLS or delayed ACK.
const (
	legacyVersion  uint32 = 0x01000000
	modernVersion  uint32 = 0x01000001
	maxPayload     uint32 = 4096
	packetTimeout         = 30 * time.Second
	pairingTimeout        = 15 * time.Second
	maxStreams            = 8
)

type packet struct {
	verb string
	a, b uint32
	data []byte
}

func checksum(data []byte) uint32 {
	var sum uint32
	for _, n := range data {
		sum += uint32(n)
	}
	return sum
}

func readPacket(conn net.Conn, limit uint32, check bool) (packet, error) {
	conn.SetReadDeadline(time.Now().Add(packetTimeout))
	var hdr [24]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return packet{}, err
	}
	cmd := binary.LittleEndian.Uint32(hdr[:4])
	n := binary.LittleEndian.Uint32(hdr[12:16])
	if binary.LittleEndian.Uint32(hdr[20:24]) != ^cmd || n > limit {
		return packet{}, errors.New("invalid ADB frame")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(conn, data); err != nil {
		return packet{}, err
	}
	sum := binary.LittleEndian.Uint32(hdr[16:20])
	legacyHello := string(hdr[:4]) == "CNXN" && binary.LittleEndian.Uint32(hdr[4:8]) == legacyVersion
	if (check || legacyHello || sum != 0) && sum != checksum(data) {
		return packet{}, errors.New("bad ADB checksum")
	}
	return packet{string(hdr[:4]), binary.LittleEndian.Uint32(hdr[4:8]), binary.LittleEndian.Uint32(hdr[8:12]), data}, nil
}

func writePacket(conn net.Conn, p packet, check bool) error {
	data := make([]byte, 24+len(p.data))
	copy(data, p.verb)
	binary.LittleEndian.PutUint32(data[4:8], p.a)
	binary.LittleEndian.PutUint32(data[8:12], p.b)
	binary.LittleEndian.PutUint32(data[12:16], uint32(len(p.data)))
	if check {
		binary.LittleEndian.PutUint32(data[16:20], checksum(p.data))
	}
	binary.LittleEndian.PutUint32(data[20:24], ^binary.LittleEndian.Uint32(data[:4]))
	copy(data[24:], p.data)
	conn.SetWriteDeadline(time.Now().Add(packetTimeout))
	for len(data) > 0 {
		n, err := conn.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

// decodeKey decodes Android's 2048-bit RSA public-key binary representation.
// Go verifies signatures directly using modulus and exponent; it does not need
// the Montgomery precomputations encoded around the modulus.
func decodeKey(data []byte) (*rsa.PublicKey, error) {
	if len(data) == 0 || data[len(data)-1] != 0 || strings.ContainsRune(string(data[:len(data)-1]), 0) {
		return nil, errors.New("invalid ADB key termination")
	}
	fields := strings.Fields(string(data[:len(data)-1]))
	if len(fields) == 0 {
		return nil, errors.New("empty ADB key")
	}
	raw, err := base64.StdEncoding.DecodeString(fields[0])
	if err != nil || len(raw) != 524 || binary.LittleEndian.Uint32(raw[:4]) != 64 {
		return nil, errors.New("invalid ADB RSA key")
	}
	n := slices.Clone(raw[8:264])
	slices.Reverse(n)
	pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(binary.LittleEndian.Uint32(raw[520:524]))}
	if pub.N.BitLen() != 2048 || pub.N.Bit(0) == 0 || pub.E != 65537 {
		return nil, errors.New("invalid ADB RSA modulus or exponent")
	}
	return pub, nil
}

func (s *Sim) verified(token, sig []byte) bool {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	for _, key := range s.trusted {
		if rsa.VerifyPKCS1v15(key, crypto.SHA1, token, sig) == nil {
			return true
		}
	}
	return false
}

// waitPairing is bounded even if a client never accepts. Read with a short
// deadline while pending so a disconnected or premature shell client cannot
// leave a prompt that will later approve a different connection.
func (s *Sim) waitPairing(conn net.Conn) bool {
	s.mu.Lock()
	s.st.Prompts++
	s.mu.Unlock()
	end := time.Now().Add(pairingTimeout)
	for time.Now().Before(end) {
		s.mu.Lock()
		allowed := s.allowPairing
		s.mu.Unlock()
		conn.SetReadDeadline(minTime(end, time.Now().Add(50*time.Millisecond)))
		var b [1]byte
		n, err := conn.Read(b[:])
		if n != 0 {
			return false
		}
		var ne net.Error
		if err != nil && (!errors.As(err, &ne) || !ne.Timeout()) {
			return false
		}
		select {
		case <-s.done:
			return false
		default:
		}
		// A timeout observed before the approval cannot establish that
		// the pending peer was still connected when it was approved.
		// Require a quiet read interval after approval, which also
		// rejects a premature command instead of trusting its sender.
		if allowed && ne != nil && time.Now().Before(end) {
			s.mu.Lock()
			allowed = s.allowPairing
			s.mu.Unlock()
			if allowed {
				return true
			}
		}
	}
	return false
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (s *Sim) authenticate(conn net.Conn, check bool) (*rsa.PublicKey, bool) {
	for range 16 {
		token := make([]byte, 20)
		if _, err := rand.Read(token); err != nil {
			return nil, false
		}
		if writePacket(conn, packet{"AUTH", 1, 0, token}, check) != nil {
			return nil, false
		}
		p, err := readPacket(conn, maxPayload, check)
		if err != nil || p.verb != "AUTH" || p.b != 0 {
			return nil, false
		}
		switch p.a {
		case 2:
			if len(p.data) == 256 && s.verified(token, p.data) {
				return nil, true
			}
		case 3:
			pub, err := decodeKey(p.data)
			if err != nil || !s.waitPairing(conn) {
				return nil, false
			}
			return pub, true
		default:
			return nil, false
		}
	}
	return nil, false
}

func (s *Sim) serve(conn net.Conn) {
	hello, err := readPacket(conn, maxPayload, false)
	if err != nil || hello.verb != "CNXN" || hello.a < legacyVersion || hello.b < maxPayload || !strings.HasPrefix(string(hello.data), "host::") {
		return
	}
	version, limit := min(hello.a, modernVersion), min(hello.b, maxPayload)
	check := version == legacyVersion
	pub, ok := s.authenticate(conn, check)
	if !ok {
		return
	}
	if !s.connected(conn, version, limit, check, pub) {
		return
	}
	s.stream(conn, limit, check)
}

// Commit a newly approved key only when the authorization reply was sent
// successfully. A different link proving possession of that key must wait
// for the commit, without blocking State, pairing controls or shutdown.
func (s *Sim) connected(conn net.Conn, version, limit uint32, check bool, pub *rsa.PublicKey) bool {
	banner := []byte("device::ro.product.name=firetv;ro.product.model=Fire_TV;ro.product.device=firetv;features=shell_v2;\x00")
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if writePacket(conn, packet{"CNXN", version, limit, banner}, check) != nil {
		return false
	}
	if pub != nil && !slices.ContainsFunc(s.trusted, func(k *rsa.PublicKey) bool { return k.Equal(pub) }) {
		s.trusted = append(s.trusted, pub)
	}
	s.mu.Lock()
	s.st.Paired = len(s.trusted)
	s.st.Authenticated++
	s.mu.Unlock()
	return true
}

type adbStream struct {
	peerID  uint32
	out     []byte
	closing bool
	v2      bool
}

func (s *Sim) stream(conn net.Conn, limit uint32, check bool) {
	streams := map[uint32]*adbStream{}
	var next uint32
	send := func(p packet) bool { return writePacket(conn, p, check) == nil }
	advance := func(id uint32, st *adbStream) bool {
		if len(st.out) == 0 {
			st.closing = true
			return send(packet{"CLSE", id, st.peerID, nil})
		}
		n := min(len(st.out), int(limit))
		ok := send(packet{"WRTE", id, st.peerID, st.out[:n]})
		st.out = st.out[n:]
		return ok
	}
	for {
		p, err := readPacket(conn, limit, check)
		if err != nil {
			return
		}
		if p.verb == "OPEN" {
			if p.a == 0 || p.b != 0 || len(streams) >= maxStreams || peerOpen(streams, p.a) {
				return
			}
			command, v2, ok := shellService(p.data)
			if !ok {
				if !send(packet{"CLSE", 0, p.a, nil}) {
					return
				}
				continue
			}
			next++
			if next == 0 {
				return
			}
			if !send(packet{"OKAY", next, p.a, nil}) {
				return
			}
			out := s.command(command).wire(v2)
			st := &adbStream{peerID: p.a, out: out, v2: v2}
			streams[next] = st
			if !advance(next, st) {
				return
			}
			continue
		}
		st := streams[p.b]
		// A duplicate close can arrive after the peer's stream has been
		// removed. Ignore it only for an already allocated local ID.
		if st == nil && p.verb == "CLSE" && p.b > 0 && p.b <= next && len(p.data) == 0 {
			continue
		}
		if st == nil || st.peerID != p.a {
			return
		}
		switch p.verb {
		case "OKAY":
			if st.closing || len(p.data) != 0 || !advance(p.b, st) {
				return
			}
		case "CLSE":
			if len(p.data) != 0 {
				return
			}
			if !st.closing && !send(packet{"CLSE", p.b, p.a, nil}) {
				return
			}
			delete(streams, p.b)
		case "WRTE":
			// Non-interactive commands have no stdin. Shell v2 clients still
			// announce closure of stdin; acknowledge precisely that frame.
			if !st.v2 || !slices.Equal(p.data, []byte{4, 0, 0, 0, 0}) {
				return
			}
			// The final stdin-close can cross our outgoing CLSE. Acknowledging
			// it would address a socket the host has already closed.
			if st.closing {
				continue
			}
			if !send(packet{"OKAY", p.b, p.a, nil}) {
				return
			}
		default:
			return
		}
	}
}
func peerOpen(streams map[uint32]*adbStream, peer uint32) bool {
	for _, st := range streams {
		if st.peerID == peer {
			return true
		}
	}
	return false
}

func shellService(data []byte) (command string, v2, ok bool) {
	if len(data) == 0 || data[len(data)-1] != 0 {
		return "", false, false
	}
	service, cmd, ok := strings.Cut(string(data[:len(data)-1]), ":")
	if !ok || cmd == "" || strings.ContainsRune(cmd, 0) {
		return "", false, false
	}
	switch service {
	case "shell", "exec":
		return cmd, false, true
	case "shell,v2", "shell,v2,raw":
		return cmd, true, true
	default:
		return "", false, false
	}
}
