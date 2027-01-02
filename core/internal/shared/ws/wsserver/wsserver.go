// Package wsserver is a WebSocket where the connection came in: a simulated TV's end (simkit), and the end
// that the Linux windows speak to (qthost). Package ws is the client.
package wsserver

import (
	"bytes"
	"cmp"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	opCont  = 0x0
	opText  = 0x1
	opBin   = 0x2
	opClose = 0x8
	opPing  = 0x9
	opPong  = 0xA
)

// Conn is one connection. Recv is for one goroutine, which must end with Finish or Drop; Send and
// Close may be called from any, and never wait: a client that has stopped reading holds up nobody
// else. A frame that's wrong is answered with the close code for it. It offers no compression.
type Conn struct {
	NoPong bool // it doesn't answer a Ping

	conn net.Conn
	br   io.Reader
	end  func()
	max  uint64
	wait time.Duration

	mu      sync.Mutex
	goodbye bool        // the other end has closed it
	closing bool        // a close has been sent: nothing more is, and what comes is thrown away
	queue   net.Buffers // what's waiting to be written
	queued  int
	writing bool       // somebody is writing it
	written *sync.Cond // writing is over
	dead    bool       // writing failed
}

// maxMessage is the size a message must stay under, unless Accept says otherwise.
const maxMessage = 4 << 20

// closeWait is how long the other end has to answer a close, unless Accept says otherwise.
const closeWait = 10 * time.Second

// ErrEnded is the end of a WebSocket, however it ended.
var ErrEnded = errors.New("the WebSocket has ended")

// Accept answers a handshake with key on conn, taken over from HTTP with what br holds of it, and is the WebSocket there.
// max is the size a message must stay under (0: 4 MB; less than 0: any), wait how long the other end has
// to answer a close (0: 10 s), and end ends the connection.
func Accept(conn net.Conn, br io.Reader, key string, max int, wait time.Duration, end func()) *Conn {
	s := &Conn{conn: conn, br: br, max: maxMessage, wait: cmp.Or(wait, closeWait)}
	s.written = sync.NewCond(&s.mu)
	s.end = func() {
		s.mu.Lock()
		for s.writing {
			s.written.Wait()
		}
		s.mu.Unlock()
		end()
	}
	if max < 0 {
		s.max = 1 << 62
	} else if max > 0 {
		s.max = uint64(max)
	}
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: upgrade\r\n"+
		"Sec-WebSocket-Accept: %s\r\nDate: %s\r\n\r\n",
		base64.StdEncoding.EncodeToString(sum[:]), time.Now().UTC().Format(http.TimeFormat))
	return s
}

// Upgrade makes an HTTP request a WebSocket, as Accept does. One that isn't a handshake is answered with 400.
func Upgrade(w http.ResponseWriter, r *http.Request, max int) (*Conn, error) {
	has := func(name, token string) bool {
		return slices.ContainsFunc(strings.Split(strings.Join(r.Header.Values(name), ","), ","),
			func(v string) bool { return strings.EqualFold(strings.TrimSpace(v), token) })
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	nonce, err := base64.StdEncoding.DecodeString(key)
	if r.Method != http.MethodGet || !has("Upgrade", "websocket") || !has("Connection", "upgrade") ||
		r.Header.Get("Sec-WebSocket-Version") != "13" || err != nil || len(nonce) != 16 {
		http.Error(w, "this is a WebSocket", http.StatusBadRequest)
		return nil, errors.New("not a WebSocket handshake")
	}
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return nil, fmt.Errorf("taking the connection over: %w", err)
	}
	conn.SetDeadline(time.Time{}) // the HTTP server's were for the request
	return Accept(conn, brw.Reader, key, max, 0, func() { conn.Close() }), nil
}

// Send sends one text message, after those before it.
func (s *Conn) Send(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.dead {
		return ErrEnded
	}
	s.frame(opText, []byte(text))
	return nil
}

// frame writes one frame, unmasked as a server's are (s.mu held).
func (s *Conn) frame(op byte, payload []byte) {
	hdr := []byte{0x80 | op}
	switch n := len(payload); {
	case n < 126:
		hdr = append(hdr, byte(n))
	case n <= 0xffff:
		hdr = binary.BigEndian.AppendUint16(append(hdr, 126), uint16(n))
	default:
		hdr = binary.BigEndian.AppendUint64(append(hdr, 127), uint64(n))
	}
	s.queue = append(s.queue, append(hdr, payload...))
	if s.queued += len(payload); s.queued > maxQueue {
		s.dead, s.queue = true, nil
		s.conn.Close()
	}
	if !s.writing {
		s.writing = true
		go s.write()
	}
}

// maxQueue is how much waits for a client that isn't reading before it's given up on.
const maxQueue = 64 << 20

// write writes what's queued, until there's no more.
func (s *Conn) write() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.queue) > 0 && !s.dead {
		q := s.queue
		s.queue, s.queued = nil, 0
		s.mu.Unlock()
		s.conn.SetWriteDeadline(time.Now().Add(closeWait)) // not for ever, though
		_, err := q.WriteTo(s.conn)
		s.mu.Lock()
		if s.dead = s.dead || err != nil; errors.Is(err, os.ErrDeadlineExceeded) {
			s.conn.Close() // it isn't reading. (One that's gone may have said something first)
		}
	}
	s.queue, s.writing = nil, false
	s.written.Broadcast()
}

// Close says goodbye. Recv then waits for the other end's, and returns ErrEnded.
func (s *Conn) Close() { s.close(1000) }

func (s *Conn) close(code uint16) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closing {
		s.closing = true
		s.frame(opClose, binary.BigEndian.AppendUint16(nil, code))
		s.conn.SetReadDeadline(time.Now().Add(s.wait))
	}
}

// Goodbye says whether the other end has closed the connection. One that was lost it hasn't.
func (s *Conn) Goodbye() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.goodbye
}

// Drop ends the connection once all it was sent is written, with no goodbye.
func (s *Conn) Drop() { s.end() }

// Finish says goodbye if nobody has, waits for the other end's, and ends the connection.
func (s *Conn) Finish() {
	s.Close()
	for {
		if _, err := s.Recv(); err != nil {
			return
		}
	}
}

// protocolError is a frame the other end shouldn't have sent: the code it's closed with.
type protocolError uint16

func (e protocolError) Error() string { return fmt.Sprintf("a frame worth a close %d", uint16(e)) }

// Recv is the next text message. Pings are answered, binary messages passed over. Once the
// other end has closed, or sent a frame it shouldn't, or gone, the connection is ended too and
// it's ErrEnded.
func (s *Conn) Recv() (string, error) {
	var msg []byte
	var kind byte // the message under way: opText, opBin, or 0 for none
	for {
		op, fin, payload, err := s.readFrame(uint64(len(msg)))
		if err == nil && op < opClose {
			switch {
			case (op == opCont) == (kind == 0): // a piece of nothing, or a new message inside another
				err = protocolError(1002)
			case op != opCont:
				kind = op
			}
			if msg = append(msg, payload...); err == nil && fin && kind == opText && !utf8.Valid(msg) {
				err = protocolError(1007)
			}
		}
		if err != nil {
			var bad protocolError
			if errors.As(err, &bad) {
				s.close(uint16(bad))
			}
			s.end()
			return "", ErrEnded
		}
		s.mu.Lock()
		closing := s.closing
		s.goodbye = s.goodbye || op == opClose
		if op == opPing && !closing && !s.NoPong {
			s.frame(opPong, payload)
		}
		s.mu.Unlock()
		switch {
		case op == opClose:
			s.Close()
			s.end()
			return "", ErrEnded
		case op > opClose || !fin:
		default:
			if kind == opText && !closing {
				return string(msg), nil
			}
			msg, kind = nil, 0
		}
	}
}

// readFrame reads one frame. had is the size of the message it may go on with.
func (s *Conn) readFrame(had uint64) (op byte, fin bool, payload []byte, err error) {
	var h [8]byte
	if _, err = io.ReadFull(s.br, h[:2]); err != nil {
		return
	}
	op, fin = h[0]&0x0f, h[0]&0x80 != 0
	masked, n := h[1]&0x80 != 0, uint64(h[1]&0x7f)
	if h[0]&0x70 != 0 || op > opBin && op < opClose || op > opPong || op >= opClose && (!fin || n > 125) {
		return op, fin, nil, protocolError(1002)
	}
	if !masked { // a client's always are
		return op, fin, nil, protocolError(1002)
	}
	switch n {
	case 126:
		if _, err = io.ReadFull(s.br, h[:2]); err != nil {
			return
		}
		n = uint64(binary.BigEndian.Uint16(h[:]))
	case 127:
		if _, err = io.ReadFull(s.br, h[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(h[:])
	}
	if op < opClose && (n >= s.max || n+had >= s.max) {
		return op, fin, nil, protocolError(1009)
	}
	var mask [4]byte
	if _, err = io.ReadFull(s.br, mask[:]); err != nil {
		return
	}
	var b bytes.Buffer // not all n at once: that's only what the other end says is coming
	if _, err = io.CopyN(&b, s.br, int64(n)); err != nil {
		return
	}
	payload = b.Bytes()
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	if op == opClose && n > 0 {
		if code := closeCode(payload); n == 1 || code < 3000 && !slices.Contains(closeCodes, code) {
			err = protocolError(1002)
		} else if !utf8.Valid(payload[2:]) {
			err = protocolError(1007)
		}
	}
	return
}

func closeCode(payload []byte) uint16 {
	if len(payload) < 2 {
		return 0
	}
	return binary.BigEndian.Uint16(payload)
}

// closeCodes are the ones under 3000 a close may have.
var closeCodes = []uint16{1000, 1001, 1002, 1003, 1006, 1007, 1008, 1009, 1010, 1011, 1012, 1013, 1014}
