package remotev2

import (
	"bufio"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/pbwire"
)

// maxFrame limits the size of a message. Ordinary TV messages are a few hundred bytes. A frame this
// large suggests a broken stream.
const maxFrame = 64 << 10

// Client is this machine as a remote: its identity (the certificate the TV pairs with)
// and its name, shown on the TV while pairing.
type Client struct {
	Identity tls.Certificate
	Name     string

	// StepTimeout limits the wait for each reply to 10 seconds by default. The caller waits
	// separately for the user to type the pairing code.
	StepTimeout time.Duration
	// IdleTimeout defaults to 16 seconds. A quiet TV sends a ping every five seconds. A negative
	// value disables the idle limit.
	IdleTimeout time.Duration
	// DialWait is how long the TV has to take the connection (0: as long as the context says).
	DialWait time.Duration
	// Voice asks the TV to take what's said here too (StartVoice), on a connection that's only for that.
	Voice bool
	// Check, if set, is asked which TV it is during the handshake. Its error ends that before the
	// TV has seen this machine's certificate, and is the connection's.
	Check func(Peer) error
}

const (
	defaultStepTimeout = 10 * time.Second
	defaultIdleTimeout = 16 * time.Second
)

func (c *Client) stepTimeout() time.Duration {
	if c.StepTimeout > 0 {
		return c.StepTimeout
	}
	return defaultStepTimeout
}

func (c *Client) idleTimeout() time.Duration {
	if c.IdleTimeout == 0 {
		return defaultIdleTimeout
	}
	return c.IdleTimeout
}

// ---------- pairing ----------

var (
	// ErrWrongCode means the code has the wrong length, invalid hex digits or a bad
	// check byte. The TV has received nothing yet, so the caller can retry.
	ErrWrongCode = errors.New("that code didn't match")
	// ErrPairingClosed is a pairing the TV ended: it said a step failed (a wrong secret
	// among them), it closed the connection, or it didn't answer a step in time.
	ErrPairingClosed = errors.New("the TV closed the pairing")
	// ErrNoResponse is a pairing step the TV didn't answer within StepTimeout. It is
	// ErrPairingClosed.
	ErrNoResponse = fmt.Errorf("%w: no answer in time", ErrPairingClosed)
)

// StatusError is a pairing step the TV answered with a status other than OK (400, 401,
// 402 for a wrong secret). It is ErrPairingClosed.
type StatusError struct{ Status int }

func (e *StatusError) Error() string { return fmt.Sprintf("the TV answered status %d", e.Status) }

// Is makes a StatusError an ErrPairingClosed.
func (e *StatusError) Is(target error) bool { return target == ErrPairingClosed }

// PeerIdentity connects to the pairing port just long enough to read the TV's name and MAC address
// from its certificate.
func (c *Client) PeerIdentity(ctx context.Context, addr string) (name, mac string, err error) {
	conn, err := c.dial(ctx, addr)
	if err != nil {
		return "", "", err
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return "", "", errors.New("the TV sent no certificate")
	}
	name, mac = NameAndMAC(certs[0])
	return name, mac, nil
}

// Pairing is one pairing with the TV, from the request to the code on its screen and the
// secret made from it.
type Pairing struct {
	c      *Client
	conn   *tls.Conn
	r      *bufio.Reader
	client *rsa.PublicKey
	server *rsa.PublicKey
}

// StartPairing connects to the TV's pairing port (addr) and goes through the steps that
// put a code on its screen: the request, the options (6 hexadecimal digits, this side
// types them) and the configuration, each answered by the TV within StepTimeout. Then
// Finish takes the code. ctx ending stops it (its error is ctx's); it has no say over the
// pairing once this returns.
func (c *Client) StartPairing(ctx context.Context, addr string) (*Pairing, error) {
	client, err := identityKey(c.Identity)
	if err != nil {
		return nil, err
	}
	conn, err := c.dial(ctx, addr)
	if err != nil {
		return nil, err
	}
	p := &Pairing{c: c, conn: conn, r: bufio.NewReader(conn), client: client}
	err = p.during(ctx, p.start)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return p, nil
}

// during runs a step with ctx's end closing the connection: what the step then fails with
// is ctx's error.
func (p *Pairing) during(ctx context.Context, step func() error) error {
	stop := context.AfterFunc(ctx, func() { p.conn.Close() })
	err := step()
	if !stop() { // ctx ended, and closed the connection under the step
		return ctx.Err()
	}
	return err
}

func (p *Pairing) start() error {
	certs := p.conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return errors.New("the TV sent no certificate")
	}
	server, ok := certs[0].PublicKey.(*rsa.PublicKey)
	if !ok {
		return errors.New("the TV's certificate has no RSA key")
	}
	p.server = server
	// Send the request first. Each reply advances pairing by one step. After
	// acknowledging the configuration the TV shows the code.
	if err := p.send(pairingRequest(p.c.Name)); err != nil {
		return err
	}
	for {
		m, err := p.next()
		if err != nil {
			return err
		}
		var reply []byte
		switch {
		case m.Has(poloPairingAck):
			reply = options()
		case m.Has(poloOptions):
			reply = configuration()
		case m.Has(poloConfigAck):
			return nil
		default:
			return fmt.Errorf("%w: an unexpected message", ErrPairingClosed)
		}
		if err := p.send(reply); err != nil {
			return err
		}
	}
}

// Finish sends the secret for code, the 6 characters on the TV's screen (either case), and
// waits for the TV to take it. ErrWrongCode is a code checked wrong here, with nothing
// sent (the pairing stays open); ErrPairingClosed (or a StatusError) is the TV refusing it
// or going away, and ctx's error is ctx ending first. Otherwise the pairing is closed when
// this returns.
func (p *Pairing) Finish(ctx context.Context, code string) error {
	secret, ok := Secret(p.client, p.server, code)
	if !ok {
		return ErrWrongCode
	}
	defer p.conn.Close()
	return p.during(ctx, func() error {
		if err := p.send(secretMessage(secret)); err != nil {
			return fmt.Errorf("%w: %v", ErrPairingClosed, err)
		}
		m, err := p.next()
		if err != nil {
			return err
		}
		if !m.Has(poloSecretAck) {
			return fmt.Errorf("%w: an unexpected message", ErrPairingClosed)
		}
		return nil
	})
}

// Close ends the pairing.
func (p *Pairing) Close() error { return p.conn.Close() }

// Peer is the TV it's with. The code is made with its key too.
func (p *Pairing) Peer() Peer { return peerOf(p.conn.ConnectionState().PeerCertificates) }

func (p *Pairing) send(msg []byte) error {
	p.conn.SetWriteDeadline(time.Now().Add(p.c.stepTimeout()))
	_, err := p.conn.Write(pbwire.AppendFrame(nil, msg))
	return err
}

// next is the TV's next message, within the step timeout. A status other than OK is a
// StatusError; the connection closing, a message that doesn't parse, or no answer in time
// is ErrPairingClosed.
func (p *Pairing) next() (pbwire.Message, error) {
	p.conn.SetReadDeadline(time.Now().Add(p.c.stepTimeout()))
	raw, err := pbwire.ReadFrame(p.r, maxFrame)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil, ErrNoResponse
		}
		return nil, fmt.Errorf("%w: %v", ErrPairingClosed, err)
	}
	m, err := pbwire.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPairingClosed, err)
	}
	if st := m.Uint(poloStatus); st != StatusOK {
		return nil, &StatusError{Status: int(st)}
	}
	return m, nil
}

func identityKey(id tls.Certificate) (*rsa.PublicKey, error) {
	if len(id.Certificate) == 0 {
		return nil, ErrNotPaired
	}
	leaf := id.Leaf
	if leaf == nil {
		var err error
		if leaf, err = x509.ParseCertificate(id.Certificate[0]); err != nil {
			return nil, ErrNotPaired
		}
	}
	k, ok := leaf.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, ErrNotPaired
	}
	return k, nil
}

// Secret hashes the client's RSA modulus and exponent, then the TV's, then the last two bytes of the
// pairing code with SHA-256. A valid code has six hex digits. Its first byte must match the first byte
// of the hash.
func Secret(client, server *rsa.PublicKey, code string) (secret []byte, ok bool) {
	if len(code) != codeLength {
		return nil, false
	}
	if _, ok := fromHex(code); !ok {
		return nil, false
	}
	nonce, ok := fromHex(code[2:])
	if !ok {
		return nil, false
	}
	// (white space can't be among the first two: fromHex would have refused the code)
	check, err := strconv.ParseUint(code[:2], 16, 8)
	if err != nil {
		return nil, false
	}
	h := sha256.New()
	for _, k := range []*rsa.PublicKey{client, server} {
		n, e := publicNumbers(k)
		h.Write(n)
		h.Write(e)
	}
	h.Write(nonce)
	sum := h.Sum(nil)
	if sum[0] != byte(check) {
		return nil, false
	}
	return sum, true
}

// fromHex reads two digits per byte, in either case. ASCII whitespace is allowed between bytes.
func fromHex(s string) ([]byte, bool) {
	var out []byte
	for i := 0; i < len(s); {
		switch s[i] {
		case ' ', '\t', '\n', '\r', '\f', '\v':
			i++
			continue
		}
		if i+1 >= len(s) {
			return nil, false
		}
		hi, ok1 := hexDigit(s[i])
		lo, ok2 := hexDigit(s[i+1])
		if !ok1 || !ok2 {
			return nil, false
		}
		out = append(out, hi<<4|lo)
		i += 2
	}
	return out, true
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
