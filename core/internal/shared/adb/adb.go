// Package adb is a client of ADB, Android's debugging protocol, over the network: a TV with "ADB debugging" on
// runs commands for a computer whose key somebody allowed at its screen. Nothing else has to be installed for
// it, no adb program and none of its servers.
//
// It has what a remote needs, which is running commands (Shell) and reading what they write (Exec). It has no
// file transfer, no forwarding, no USB, and no wireless debugging (Android 11's, over TLS, which ends with
// ErrWireless).
//
// What was sent and what came back is never logged and never in an error: what somebody types goes this way.
package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/keypress"
	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
)

// Port is where a TV listens while debugging is on.
const Port = 5555

// Why there's no connection, or none any more (errors.Is).
var (
	ErrOff        = errors.New("nothing listens for ADB there")
	ErrNotADB     = errors.New("what answers there isn't ADB")
	ErrWireless   = errors.New("that is the port of wireless debugging")
	ErrNotAllowed = errors.New("the TV doesn't know this computer's key")
	// ErrUnanswered is a prompt that nobody allowed in time. A TV doesn't tell a computer that Cancel was chosen.
	ErrUnanswered = errors.New("nobody allowed this computer at the TV")
	ErrHungUp     = errors.New("the TV ended the connection while it asked")
	ErrSilent     = errors.New("the TV doesn't answer")
	ErrClosed     = errors.New("the connection to the TV ended")
	ErrCut        = errors.New("the TV's answer broke off")
	ErrTooMuch    = errors.New("the TV sent more than was asked for")
	ErrNoService  = errors.New("the TV doesn't run commands for ADB")
)

// Options are how to connect.
type Options struct {
	Key *Key
	// Timeout is how long connecting may take, and then each of the TV's answers but for the prompt's.
	Timeout time.Duration
	// Ask is called once, just before a TV that doesn't know the key is given it: that has it ask at its
	// screen. An error from it ends Dial. Without Ask no TV ever asks: it's ErrNotAllowed.
	Ask func() error
	// Wait is how long somebody has to answer then.
	Wait time.Duration
}

// maxRounds is how often a TV may send another token: once for a key it doesn't know, and again while its system
// is still starting.
const maxRounds = 20

// again is how long after a try the key is tried anew while the TV asks. It's a variable for the tests.
var again = 3 * time.Second

// Dial connects to the TV at addr ("host:port"). While the TV asks, the key is tried on other connections too:
// Android before 11 tells only the first one that asked, which can be another command's, but it knows the key from
// then on.
func Dial(ctx context.Context, addr string, o Options) (*Conn, error) {
	ask := o.Ask
	if ask == nil {
		return dial(ctx, addr, o)
	}
	waiting, stop := context.WithCancel(ctx)
	defer stop()
	asks := make(chan struct{})
	o.Ask = func() error {
		if err := ask(); err != nil {
			return err
		}
		close(asks)
		return nil
	}
	quiet := o
	quiet.Ask = nil
	first := make(chan dialled, 1)
	go func() {
		c, err := dial(waiting, addr, o)
		first <- dialled{c, err}
	}()
	select {
	case got := <-first:
		return got.conn, got.err
	case <-asks:
	}
	for {
		var got dialled
		select {
		case got = <-first:
			if !errors.Is(got.err, ErrUnanswered) {
				return got.conn, got.err
			}
		case <-time.After(again):
		}
		if c, err := dial(ctx, addr, quiet); err == nil {
			stop()
			if got.err == nil {
				if got = <-first; got.conn != nil { // it was told as well
					c.Close()
					return got.conn, nil
				}
			}
			return c, nil
		}
		if got.err != nil {
			return nil, got.err
		}
	}
}

type dialled struct {
	conn *Conn
	err  error
}

func dial(ctx context.Context, addr string, o Options) (*Conn, error) {
	conn, err := connect(ctx, addr, o.Timeout)
	if err != nil {
		return nil, err
	}
	banner, size, err := o.introduce(ctx, conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	c := &Conn{conn: conn, link: keypress.NewLink(conn), timeout: o.Timeout, size: size, streams: map[uint32]*stream{}, heard: time.Now(), done: make(chan struct{})}
	c.Model, c.v2 = readBanner(banner)
	go c.read()
	return c, nil
}

func connect(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error) {
	conn, err := netdial.Dialer{Timeout: timeout}.DialContext(ctx, "tcp", addr)
	if errors.Is(err, syscall.ECONNREFUSED) {
		return nil, fmt.Errorf("%w: %w", ErrOff, err)
	}
	return conn, err
}

// Greeting is what a TV says before it knows who asks.
type Greeting struct {
	Model    string // "" but for a TV that lets anybody in
	Wireless bool   // it's the port of wireless debugging
}

// Greet asks what listens at addr whether it's ADB. No TV asks anything at its screen for it.
func Greet(ctx context.Context, addr string, timeout time.Duration) (Greeting, error) {
	conn, err := connect(ctx, addr, timeout)
	if err != nil {
		return Greeting{}, err
	}
	defer conn.Close()
	h := newHandshake(ctx, conn, timeout)
	defer h.end()
	m, err := h.say(hello)
	if err != nil {
		return Greeting{}, err
	}
	switch m.verb {
	case stls:
		return Greeting{Wireless: true}, nil
	case cnxn:
		model, _ := readBanner(m.data)
		return Greeting{Model: model}, nil
	case auth:
		return Greeting{}, nil
	}
	return Greeting{}, ErrNotADB
}

// hello is who this computer is. Its features are those that the shell needs.
var hello = message{cnxn, version, maxData, []byte("host::features=shell_v2,cmd\x00")}

// handshake is the messages before the connection is the TV's too. ctx's end, or end, ends it.
type handshake struct {
	ctx     context.Context
	conn    net.Conn
	timeout time.Duration
	end     func() bool
}

func newHandshake(ctx context.Context, conn net.Conn, timeout time.Duration) *handshake {
	h := &handshake{ctx: ctx, conn: conn, timeout: timeout}
	h.end = context.AfterFunc(ctx, func() { conn.Close() })
	return h
}

// say sends a message, and gives the TV's answer.
func (h *handshake) say(m message) (message, error) {
	h.conn.SetWriteDeadline(time.Now().Add(h.timeout))
	if _, err := h.conn.Write(m.bytes()); err != nil {
		return message{}, h.why(err)
	}
	return h.hear(h.timeout)
}

func (h *handshake) hear(wait time.Duration) (message, error) {
	h.conn.SetReadDeadline(time.Now().Add(wait))
	m, err := readMessage(h.conn)
	if err != nil {
		return message{}, h.why(err)
	}
	return m, nil
}

func (h *handshake) why(err error) error {
	switch {
	case h.ctx.Err() != nil:
		return context.Cause(h.ctx)
	case errors.Is(err, os.ErrDeadlineExceeded):
		return ErrSilent
	case errors.Is(err, ErrNotADB):
		return err
	}
	return fmt.Errorf("%w: %w", ErrClosed, err)
}

// introduce says who this computer is, and proves it. The TV sends a token, which is signed with the key. A TV
// that knows the key lets it in. Another one sends a token again, and is given the key, for somebody to allow.
func (o Options) introduce(ctx context.Context, conn net.Conn) (banner []byte, size int, err error) {
	h := newHandshake(ctx, conn, o.Timeout)
	defer func() {
		if !h.end() && err == nil { // ctx ended just now, and closed it
			err = context.Cause(ctx)
		}
	}()
	m, err := h.say(hello)
	asked := false
	signed := false // the last answer was a signature
	for range maxRounds {
		if err != nil {
			return nil, 0, err
		}
		switch m.verb {
		case cnxn:
			conn.SetDeadline(time.Time{})
			return m.data, int(min(max(m.b, oldMaxData), maxData)), nil
		case stls:
			return nil, 0, ErrWireless
		case auth:
		default:
			return nil, 0, ErrNotADB
		}
		if m.a != authToken {
			return nil, 0, ErrNotADB
		}
		if o.Key == nil {
			return nil, 0, ErrNotAllowed
		}
		if !signed {
			sig, signErr := o.Key.sign(m.data)
			if signErr != nil {
				return nil, 0, ErrNotADB // a token is 20 bytes, and anything else isn't ADB's
			}
			signed = true
			m, err = h.say(message{auth, authSignature, 0, sig})
			continue
		}
		signed = false
		if m, err = o.ask(h, &asked); err != nil {
			return nil, 0, err
		}
	}
	return nil, 0, ErrNotADB
}

// ask gives the TV the key, for somebody to allow.
func (o Options) ask(h *handshake, asked *bool) (message, error) {
	if o.Ask == nil {
		return message{}, ErrNotAllowed
	}
	if !*asked {
		*asked = true
		if err := o.Ask(); err != nil {
			return message{}, err
		}
	}
	h.conn.SetWriteDeadline(time.Now().Add(h.timeout))
	_, err := h.conn.Write(message{auth, authPublicKey, 0, o.Key.announced()}.bytes())
	if err != nil {
		err = h.why(err)
	}
	var m message
	if err == nil {
		m, err = h.hear(o.Wait)
	}
	switch {
	case errors.Is(err, ErrSilent):
		return m, ErrUnanswered
	case errors.Is(err, ErrClosed):
		return m, fmt.Errorf("%w: %w", ErrHungUp, err)
	}
	return m, err
}

// readBanner is what a TV says it is: "device::ro.product.model=AFTMM;...;features=shell_v2,cmd,...". Android 5's
// has no features.
func readBanner(data []byte) (model string, v2 bool) {
	_, properties, _ := strings.Cut(strings.TrimRight(string(data), "\x00"), "::")
	for _, p := range strings.Split(properties, ";") {
		switch name, v, _ := strings.Cut(p, "="); name {
		case "ro.product.model":
			model = v
		case "features":
			for _, f := range strings.Split(v, ",") {
				v2 = v2 || f == "shell_v2"
			}
		}
	}
	return model, v2
}

// Conn is a connection to a TV that has let this computer in. Several commands can run on it at once.
type Conn struct {
	Model string // what the TV calls itself: "AFTMM"

	conn    net.Conn
	link    *keypress.Link
	timeout time.Duration // for what the TV has to take
	size    int           // the most data in a message to the TV
	v2      bool          // it has the shell with separate errors and an exit status

	writing sync.Mutex

	mu      sync.Mutex
	streams map[uint32]*stream
	last    uint32
	heard   time.Time     // when the TV last said something
	said    chan struct{} // closed once it says something again, while it's asked whether it answers (Answers)
	err     error         // why it ended, once done is closed
	done    chan struct{}
}

// RemoteAddr is the address that the TV was reached at.
func (c *Conn) RemoteAddr() net.Addr { return c.conn.RemoteAddr() }

// Done is closed once the connection has ended, and Err is why (nil until then).
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended: ErrClosed.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Link is what a remote asks whether its keys have reached the TV.
func (c *Conn) Link() *keypress.Link { return c.link }

// Close ends the connection, and returns once its reader has ended too.
func (c *Conn) Close() error {
	c.link.End()
	err := c.conn.Close()
	<-c.done
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// write sends a message. One that the TV doesn't take in time ends the connection: nobody can say how much of it
// went out.
func (c *Conn) write(m message) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	return c.send(m)
}

// send has the next message written, with writing held.
func (c *Conn) send(m message) error {
	c.conn.SetWriteDeadline(time.Now().Add(c.timeout))
	if _, err := c.conn.Write(m.bytes()); err != nil {
		c.conn.Close()
		return fmt.Errorf("%w: %w", ErrClosed, err)
	}
	return nil
}

// read gives each stream what comes for it, until the connection ends.
func (c *Conn) read() {
	var err error
	for err == nil {
		var m message
		if m, err = readMessage(c.conn); err == nil {
			c.got(m)
		}
	}
	c.link.End()
	c.conn.Close()
	if err == io.EOF || errors.Is(err, net.ErrClosed) {
		err = ErrClosed
	} else {
		err = fmt.Errorf("%w: %w", ErrClosed, err)
	}
	c.mu.Lock()
	c.err = err
	for _, s := range c.streams {
		s.lost = true
		close(s.over)
	}
	c.streams = nil
	c.mu.Unlock()
	close(c.done)
}

func (c *Conn) got(m message) {
	c.mu.Lock()
	c.heard = time.Now()
	if c.said != nil {
		close(c.said)
		c.said = nil
	}
	s := c.streams[m.b]
	if s == nil { // one that was given up, maybe before the TV opened it
		c.mu.Unlock()
		if m.verb != clse {
			c.write(message{clse, m.b, m.a, nil})
		}
		return
	}
	switch m.verb {
	case okay:
		s.theirs = m.a
	case wrte:
		s.theirs = m.a
		if s.tooMuch = len(s.data)+len(m.data) > s.limit; !s.tooMuch {
			s.data = append(s.data, m.data...)
			c.mu.Unlock()
			c.write(message{okay, m.b, m.a, nil})
			return
		}
		fallthrough
	case clse:
		delete(c.streams, m.b)
		close(s.over)
		c.mu.Unlock()
		if s.theirs != 0 {
			c.write(message{clse, m.b, s.theirs, nil})
		}
		return
	}
	c.mu.Unlock()
}

// stream is one service that the TV runs, and what it has written.
type stream struct {
	limit   int
	theirs  uint32 // the TV's ID for it, 0 until it has opened it
	data    []byte
	tooMuch bool
	lost    bool          // the connection ended before it did
	over    chan struct{} // closed once nothing more comes
}

// handing is how a write goes out, by what it's for (keypress.Link).
type handing func(ctx context.Context, write func() error) error

// run runs a service to its end, and gives what it wrote.
func (c *Conn) run(ctx context.Context, service string, limit int, hand handing) ([]byte, error) {
	if len(service) >= c.size || strings.ContainsRune(service, 0) {
		return nil, fmt.Errorf("%w: a command of %d bytes", ErrTooMuch, len(service))
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	s := &stream{limit: limit, over: make(chan struct{})}
	c.mu.Lock()
	if c.err != nil {
		defer c.mu.Unlock()
		return nil, c.err
	}
	c.last++
	id := c.last
	c.streams[id] = s
	c.mu.Unlock()
	// Check a press only once the previous write has finished. Give the reader
	// its turn again as soon as this one goes out, even if hand waits for a reply.
	c.writing.Lock()
	unlock := sync.OnceFunc(c.writing.Unlock)
	err := hand(ctx, func() error {
		defer unlock()
		return c.send(message{open, id, 0, []byte(service + "\x00")})
	})
	unlock() // hand may have dropped it
	if err == nil {
		select {
		case <-s.over:
		case <-ctx.Done():
			err = context.Cause(ctx)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if c.streams[id] != nil {
			delete(c.streams, id)
			if s.theirs != 0 { // it's given up: what it still writes is for nobody
				go c.write(message{clse, id, s.theirs, nil})
			}
		}
		return nil, err
	}
	switch {
	case s.tooMuch:
		return nil, ErrTooMuch
	case s.lost:
		return s.data, c.err
	case s.theirs == 0:
		return nil, ErrNoService
	}
	return s.data, nil
}
