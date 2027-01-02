//go:build linux || darwin

package firetv

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"slices"
	"strings"
	"time"
)

// ADB's messages: a command of four letters, two numbers, and data. Both versions are here, the older one with
// checksums. The most that one message holds is small, so that screenshots come in many.
const (
	legacyVersion uint32 = 0x01000000
	modernVersion uint32 = 0x01000001 // the checksum is optional
	maxPayload    uint32 = 4096
	packetTimeout        = 30 * time.Second
	maxStreams           = 8
	maxTries             = 16
)

const (
	authToken uint32 = iota + 1
	authSignature
	authPublicKey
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
	conn.SetReadDeadline(time.Now().Add(packetTimeout))
	defer conn.SetReadDeadline(time.Time{})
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
	_, err := conn.Write(data)
	return err
}

// savedKey is a key that the TV always allows.
type savedKey struct{ *rsa.PublicKey }

// decodeKey reads a computer's RSA key as ADB writes it: the modulus and its helpers in 32-bit words, in
// base64, then a comment. The signatures are checked with the modulus and the exponent alone.
func decodeKey(data []byte) (*savedKey, error) {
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
	// A real TV checks signatures with these two, which are worked out from the modulus
	word := new(big.Int).Lsh(big.NewInt(1), 32)
	inverse := new(big.Int).ModInverse(pub.N, word)
	rr := new(big.Int).Exp(big.NewInt(2), big.NewInt(2*2048), pub.N)
	got := slices.Clone(raw[264:520])
	slices.Reverse(got)
	if uint32(new(big.Int).Sub(word, inverse).Uint64()) != binary.LittleEndian.Uint32(raw[4:8]) || rr.Cmp(new(big.Int).SetBytes(got)) != 0 {
		return nil, errors.New("invalid ADB RSA helper values")
	}
	return &savedKey{pub}, nil
}

func (s *Sim) verified(token, sig []byte) bool {
	s.mu.Lock()
	keys := slices.Clone(s.trusted)
	s.mu.Unlock()
	return slices.ContainsFunc(keys, func(k *savedKey) bool {
		return rsa.VerifyPKCS1v15(k.PublicKey, crypto.SHA1, token, sig) == nil
	})
}

// question is "Allow USB debugging?" on the TV's screen. It stays there when the computer leaves, and an OK with
// "Always allow" saves its key all the same.
type question struct {
	key    *savedKey
	answer chan string
}

// answer gives what's asked on the screen the answer that Set chose (s.mu held).
func (s *Sim) answer() {
	if s.st.Prompt == Ignored {
		return
	}
	for _, q := range s.asking {
		if s.st.Prompt == Allowed || s.st.Prompt == AllowedMute {
			if !slices.ContainsFunc(s.trusted, func(k *savedKey) bool { return k.Equal(q.key.PublicKey) }) {
				s.trusted = append(s.trusted, q.key)
			}
			s.st.Paired = len(s.trusted)
		}
		q.answer <- s.st.Prompt
	}
	s.asking = nil
}

// ask shows "Allow USB debugging?", and says whether that lets this connection in. A TV says nothing while it
// waits, and nothing when Cancel is chosen: the computer then waits for as long as it likes.
func (s *Sim) ask(conn net.Conn, key *savedKey) bool {
	q := question{key, make(chan string, 1)}
	s.mu.Lock()
	s.st.Prompts++
	s.asking = append(s.asking, q)
	s.answer()
	s.mu.Unlock()
	// Nothing may come from the computer before the answer: that ends the connection, as its leaving does
	came := make(chan error, 1)
	go func() {
		var b [1]byte
		_, err := conn.Read(b[:])
		came <- err
	}()
	for {
		select {
		case said := <-q.answer:
			switch said {
			case AllowedMute:
				continue
			case HungUp:
				return false
			}
			conn.SetReadDeadline(time.Unix(1, 0))
			err := <-came
			conn.SetReadDeadline(time.Time{})
			var timeout net.Error
			return errors.As(err, &timeout) && timeout.Timeout()
		case <-came:
			return false
		case <-s.done:
			return false
		}
	}
}

// authenticate has the computer sign a token with a key the TV has saved, or else asks at its screen.
func (s *Sim) authenticate(conn net.Conn, check bool) bool {
	s.mu.Lock()
	again, open := s.st.SecondToken, s.st.NoPrompt
	s.mu.Unlock()
	if open {
		return true
	}
	for range maxTries {
		token := make([]byte, 20)
		rand.Read(token)
		if writePacket(conn, packet{"AUTH", authToken, 0, token}, check) != nil {
			return false
		}
		p, err := readPacket(conn, maxPayload, check)
		if err != nil || p.verb != "AUTH" || p.b != 0 {
			return false
		}
		switch p.a {
		case authSignature:
			if len(p.data) == 256 && s.verified(token, p.data) {
				return true
			}
		case authPublicKey:
			key, err := decodeKey(p.data)
			if err != nil {
				return false
			}
			if !again {
				return s.ask(conn, key)
			}
			again = false
		default:
			return false
		}
	}
	return false
}

func (s *Sim) serve(conn net.Conn) {
	hello, err := readPacket(conn, maxPayload, false)
	if err != nil || hello.verb != "CNXN" || hello.a < legacyVersion || hello.b < maxPayload || !strings.HasPrefix(string(hello.data), "host::") {
		return
	}
	s.mu.Lock()
	wireless := s.st.TLS
	s.mu.Unlock()
	if wireless {
		// It goes on with TLS once the computer says STLS too. This one never does
		if writePacket(conn, packet{"STLS", legacyVersion, 0, nil}, true) == nil {
			readPacket(conn, maxPayload, false)
		}
		return
	}
	version, limit := min(hello.a, modernVersion), min(hello.b, maxPayload)
	check := version == legacyVersion
	if !s.authenticate(conn, check) {
		return
	}
	s.mu.Lock()
	s.st.Authenticated++
	s.mu.Unlock()
	if writePacket(conn, packet{"CNXN", version, limit, []byte(s.banner())}, check) == nil {
		s.streams(conn, limit, check)
	}
}

// banner is who the TV says it is. Android 5's has no features.
func (s *Sim) banner() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := fmt.Sprintf("device::ro.product.name=simulated;ro.product.model=%s;ro.product.device=simulated;", s.st.model())
	if s.st.FireOS > 5 {
		b += "features=cmd,stat_v2,shell_v2"
	}
	return b + "\x00"
}

type adbStream struct {
	peerID  uint32
	out     []byte
	then    string // "half": nothing more is said after out; "gone": the connection ends there
	closing bool
	v2      bool
}

// advance sends the next of a stream's output, or its end.
func advance(send func(packet) bool, id uint32, st *adbStream, limit uint32) bool {
	if len(st.out) == 0 {
		switch st.then {
		case "half":
			return true
		case "gone":
			return false
		}
		st.closing = true
		return send(packet{"CLSE", id, st.peerID, nil})
	}
	n := min(len(st.out), int(limit))
	ok := send(packet{"WRTE", id, st.peerID, st.out[:n]})
	st.out = st.out[n:]
	return ok
}

// left is how it has left the network, "" while it's there (TV.Leaves).
func (s *Sim) left() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.awake() {
		return ""
	}
	return s.st.Leaves
}

// streams runs the services that the computer opens, each message waiting for the one before to be taken.
func (s *Sim) streams(conn net.Conn, limit uint32, check bool) {
	streams := map[uint32]*adbStream{}
	var next uint32
	send := func(p packet) bool { return writePacket(conn, p, check) == nil }
	for {
		p, err := readPacket(conn, limit, check)
		if err != nil {
			return
		}
		if p.verb == "OPEN" {
			switch s.left() {
			case "closed":
				return
			case "silent":
				continue
			}
			if p.a == 0 || p.b != 0 || len(streams) >= maxStreams || peerOpen(streams, p.a) {
				return
			}
			service, command, ok := shellService(p.data)
			if !ok || service.v2 && !s.hasV2() {
				s.unknown("service " + strings.TrimRight(string(p.data), "\x00"))
				if !send(packet{"CLSE", 0, p.a, nil}) {
					return
				}
				continue
			}
			next++
			if !send(packet{"OKAY", next, p.a, nil}) {
				return
			}
			out, then := s.run(command, service)
			st := &adbStream{peerID: p.a, out: out, then: then, v2: service.v2}
			streams[next] = st
			if !advance(send, next, st, limit) {
				return
			}
			continue
		}
		st := streams[p.b]
		// A second close can come after the stream is gone, as the two sides' messages cross
		if st == nil && p.verb == "CLSE" && p.b > 0 && p.b <= next && len(p.data) == 0 {
			continue
		}
		if st == nil || st.peerID != p.a {
			return
		}
		switch p.verb {
		case "OKAY":
			if st.closing || len(p.data) != 0 || !advance(send, p.b, st, limit) {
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
			// No command here reads anything, but adb still says that its input has ended. That can cross
			// the stream's end, and then nobody waits for an answer to it
			if !st.v2 || !slices.Equal(p.data, []byte{4, 0, 0, 0, 0}) {
				return
			}
			if !st.closing && !send(packet{"OKAY", p.b, p.a, nil}) {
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

func (s *Sim) hasV2() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.FireOS > 5
}

// service is how a command's output comes: v2 in frames, with the exit status, and raw as the command wrote it,
// not through a terminal.
type service struct{ v2, raw bool }

func shellService(data []byte) (how service, command string, ok bool) {
	if len(data) == 0 || data[len(data)-1] != 0 {
		return service{}, "", false
	}
	name, command, ok := strings.Cut(string(data[:len(data)-1]), ":")
	if !ok || command == "" || strings.ContainsRune(command, 0) {
		return service{}, "", false
	}
	switch name {
	case "shell":
		return service{}, command, true
	case "exec":
		return service{raw: true}, command, true
	case "shell,v2", "shell,v2,raw":
		return service{v2: true, raw: true}, command, true
	}
	return service{}, "", false
}
