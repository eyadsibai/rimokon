//go:build linux || darwin

package firetv

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"errors"
	"image/png"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests here speak ADB with a client of their own, written from AOSP's description of the protocol and not from this
// simulator's code: what both of them got wrong in the same way would stay unseen.
type peer struct {
	t      *testing.T
	c      net.Conn
	next   uint32
	modern bool // without checksums
}

type message struct {
	verb string
	a, b uint32
	body []byte
}

func call(t *testing.T, tv *Sim) *peer {
	t.Helper()
	c, err := net.DialTimeout("tcp", tv.Addr(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &peer{t: t, c: c}
}

// wire is a message: the verb, five numbers with the smallest byte first, and the body.
func wire(verb string, a, b uint32, body []byte) []byte {
	var sum uint32
	for _, b := range body {
		sum += uint32(b)
	}
	msg := []byte(verb)
	for _, n := range []uint32{a, b, uint32(len(body)), sum, ^binary.LittleEndian.Uint32(msg)} {
		msg = binary.LittleEndian.AppendUint32(msg, n)
	}
	return append(msg, body...)
}

func (p *peer) send(verb string, a, b uint32, body []byte) {
	p.t.Helper()
	msg := wire(verb, a, b, body)
	if p.modern {
		clear(msg[16:20])
	}
	if _, err := p.c.Write(msg); err != nil {
		p.t.Fatal(err)
	}
}

func (p *peer) recv() message {
	p.t.Helper()
	p.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var h [24]byte
	if _, err := io.ReadFull(p.c, h[:]); err != nil {
		p.t.Fatal(err)
	}
	number := func(at int) uint32 { return binary.LittleEndian.Uint32(h[at:]) }
	if number(12) > 4096 {
		p.t.Fatalf("a message of %d bytes", number(12))
	}
	m := message{string(h[:4]), number(4), number(8), make([]byte, number(12))}
	if _, err := io.ReadFull(p.c, m.body); err != nil {
		p.t.Fatal(err)
	}
	want := wire(m.verb, m.a, m.b, m.body)
	if p.modern {
		clear(want[16:20])
	}
	if !bytes.Equal(h[:], want[:24]) {
		p.t.Fatalf("a header that's wrong: %x", h)
	}
	return m
}

func (p *peer) expect(verb string, a, b uint32) message {
	p.t.Helper()
	m := p.recv()
	if m.verb != verb || m.a != a || m.b != b {
		p.t.Fatalf("%s %d %d, want %s %d %d", m.verb, m.a, m.b, verb, a, b)
	}
	return m
}

// silent fails when the TV says anything in the next moment.
func (p *peer) silent(why string) {
	p.t.Helper()
	p.c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, err := p.c.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		p.t.Fatalf("%s: %v", why, err)
	}
}

// ended fails unless the TV ends the connection, saying nothing more.
func (p *peer) ended(why string) {
	p.t.Helper()
	p.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := p.c.Read(make([]byte, 1)); n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		p.t.Fatalf("%s: read %d, %v", why, n, err)
	}
}

func (p *peer) hello() (token []byte) {
	p.t.Helper()
	version := uint32(0x01000000)
	if p.modern {
		version++
	}
	p.send("CNXN", version, 4096, []byte("host::\x00"))
	token = p.expect("AUTH", 1, 0).body
	if len(token) != 20 {
		p.t.Fatalf("a token of %d bytes", len(token))
	}
	return token
}

func signed(t *testing.T, k *rsa.PrivateKey, token []byte) []byte {
	t.Helper()
	b, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA1, token)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// pair gives the TV a key that it doesn't know, which it then asks about.
func (p *peer) pair(k *rsa.PrivateKey) {
	p.t.Helper()
	token := p.hello()
	p.send("AUTH", 2, 0, signed(p.t, k, token))
	if again := p.expect("AUTH", 1, 0).body; bytes.Equal(token, again) {
		p.t.Fatal("the same token twice")
	}
	p.send("AUTH", 3, 0, publicKeyOf(k))
}

func (p *peer) connected() {
	p.t.Helper()
	version := uint32(0x01000000)
	if p.modern {
		version++
	}
	if m := p.expect("CNXN", version, 4096); !strings.HasPrefix(string(m.body), "device::ro.product.name=") || !strings.Contains(string(m.body), "shell_v2") {
		p.t.Fatalf("it says it's %q", m.body)
	}
}

// open opens a service, and run reads all it says.
func (p *peer) open(service string) (theirs uint32) {
	p.t.Helper()
	p.next++
	p.send("OPEN", p.next, 0, []byte(service+"\x00"))
	m := p.recv()
	if m.verb != "OKAY" || m.a == 0 || m.b != p.next {
		p.t.Fatalf("opened %s: %s %d %d", service, m.verb, m.a, m.b)
	}
	return m.a
}

func (p *peer) run(service string) []byte {
	p.t.Helper()
	theirs := p.open(service)
	var out []byte
	for {
		m := p.recv()
		if m.a != theirs || m.b != p.next {
			p.t.Fatalf("for another stream: %+v", m)
		}
		if m.verb == "CLSE" {
			p.send("CLSE", p.next, theirs, nil)
			return out
		}
		if m.verb != "WRTE" {
			p.t.Fatalf("%s in a stream", m.verb)
		}
		out = append(out, m.body...)
		p.send("OKAY", p.next, theirs, nil)
	}
}

const askMaker, maker = "shell:getprop ro.product.manufacturer", "Amazon\n"

func TestAuthorization(t *testing.T) {
	tv := newTV(t, nil)
	p := call(t, tv)
	p.pair(simulatedKey())
	p.silent("in before the prompt was answered")
	if st := tv.State(); st.Prompts != 1 || st.Paired != 0 || st.Authenticated != 0 {
		t.Fatalf("%d prompts, %d keys saved, %d let in", st.Prompts, st.Paired, st.Authenticated)
	}
	tv.test(t, map[string]any{"prompt": Allowed})
	p.connected()
	p.c.Close()
	tv.test(t, map[string]any{"prompt": Ignored})

	again := call(t, tv)
	again.send("AUTH", 2, 0, signed(t, simulatedKey(), again.hello()))
	again.connected()
	if st := tv.State(); st.Prompts != 1 || st.Paired != 1 || st.Authenticated != 2 {
		t.Errorf("with the saved key: %d prompts, %d keys saved, %d let in", st.Prompts, st.Paired, st.Authenticated)
	}

	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	wrong := call(t, tv)
	wrong.send("AUTH", 2, 0, signed(t, other, wrong.hello()))
	wrong.expect("AUTH", 1, 0)
	wrong.send("OPEN", 1, 0, []byte("shell:input keyevent 26\x00"))
	wrong.ended("a shell without a key")
	if st := tv.State(); st.Power != "Awake" || len(st.Lines) != 0 {
		t.Errorf("without a key it ran %q", st.Lines)
	}
}

// OK without "Always allow" lets one connection in, and the next one is asked about again.
func TestAllowedOnce(t *testing.T) {
	tv := newTV(t, map[string]any{"prompt": AllowedOnce})
	for range 2 {
		p := call(t, tv)
		p.pair(simulatedKey())
		p.connected()
		p.c.Close()
	}
	if st := tv.State(); st.Prompts != 2 || st.Paired != 0 {
		t.Errorf("%d prompts, %d keys saved", st.Prompts, st.Paired)
	}
}

// The other ways a TV can answer a computer: not at all, with another token, without asking, and with TLS.
func TestOtherAnswersToAComputer(t *testing.T) {
	tv := newTV(t, map[string]any{"prompt": HungUp})
	p := call(t, tv)
	p.pair(simulatedKey())
	p.ended("the TV hung up while it asked")

	tv.test(t, map[string]any{"prompt": AllowedMute})
	p = call(t, tv)
	p.pair(simulatedKey())
	p.silent("told that it's allowed")
	p = call(t, tv)
	p.send("AUTH", 2, 0, signed(t, simulatedKey(), p.hello()))
	p.connected()

	tv.test(t, map[string]any{"prompt": Allowed, "forget": true, "second_token": true})
	p = call(t, tv)
	p.pair(simulatedKey())
	p.send("AUTH", 2, 0, signed(t, simulatedKey(), p.expect("AUTH", 1, 0).body))
	p.expect("AUTH", 1, 0)
	p.send("AUTH", 3, 0, publicKeyOf(simulatedKey()))
	p.connected()

	tv.test(t, map[string]any{"no_prompt": true})
	p = call(t, tv)
	p.send("CNXN", 0x01000000, 4096, []byte("host::\x00"))
	p.connected()

	tv.test(t, map[string]any{"tls": true})
	p = call(t, tv)
	p.send("CNXN", 0x01000000, 4096, []byte("host::\x00"))
	p.expect("STLS", 0x01000000, 0)
}

func TestRefusesAKeyThatIsNone(t *testing.T) {
	tv := newTV(t, map[string]any{"prompt": Allowed})
	good := testKey()
	for _, bad := range [][]byte{[]byte("garbled public key\x00"), good[:len(good)-1]} {
		p := call(t, tv)
		p.hello()
		p.send("AUTH", 3, 0, bad)
		p.ended("a key that is none")
	}
	if st := tv.State(); st.Prompts != 0 || st.Paired != 0 {
		t.Errorf("%d prompts, %d keys saved", st.Prompts, st.Paired)
	}
}

func TestRefusesBadMessages(t *testing.T) {
	tv := newTV(t, map[string]any{"prompt": Allowed})
	hello := func(change func([]byte)) []byte {
		b := wire("CNXN", 0x01000000, 4096, []byte("host::\x00"))
		change(b)
		return b
	}
	for name, bad := range map[string][]byte{
		"magic":         hello(func(b []byte) { b[20] ^= 1 }),
		"checksum":      hello(func(b []byte) { b[16] ^= 1 }),
		"no checksum":   hello(func(b []byte) { clear(b[16:20]) }),
		"too long":      wire("CNXN", 0x01000000, 4096, append([]byte("host::"), bytes.Repeat([]byte("x"), 4091)...)),
		"no handshake":  wire("OPEN", 1, 0, []byte("shell:input keyevent 26\x00")),
		"no computer":   wire("CNXN", 0x01000000, 4096, []byte("device::\x00")),
		"an old client": wire("CNXN", 0x00ffffff, 4096, []byte("host::\x00")),
	} {
		t.Run(name, func(t *testing.T) {
			p := call(t, tv)
			if _, err := p.c.Write(bad); err != nil {
				t.Fatal(err)
			}
			p.ended(name)
		})
	}
	if st := tv.State(); st.Power != "Awake" || len(st.Lines) != 0 {
		t.Errorf("it ran %q", st.Lines)
	}
}

// A message waits for the one before it to be taken, a service that isn't there ends only its own stream, and
// both versions of the protocol work.
func TestStreams(t *testing.T) {
	for _, modern := range []bool{false, true} {
		tv := newTV(t, map[string]any{"prompt": Allowed})
		p := call(t, tv)
		p.modern = modern
		p.pair(simulatedKey())
		p.connected()

		p.next++
		p.send("OPEN", p.next, 0, []byte("tcp:5500\x00"))
		p.expect("CLSE", 0, p.next)

		theirs := p.open("exec:screencap -p")
		picture := p.expect("WRTE", theirs, p.next).body
		if len(picture) != 4096 {
			t.Errorf("the first message has %d bytes", len(picture))
		}
		p.silent("more came before that was taken")
		for {
			p.send("OKAY", p.next, theirs, nil)
			m := p.recv()
			if m.verb == "CLSE" {
				p.send("CLSE", p.next, theirs, nil)
				break
			}
			picture = append(picture, m.body...)
		}
		if _, err := png.Decode(bytes.NewReader(picture)); err != nil {
			t.Error(err)
		}
		if got := string(p.run(askMaker)); got != maker {
			t.Errorf("after the picture: %q", got)
		}
		if got := string(p.run("shell,v2,raw:nothing")); got != "\x02\x23\x00\x00\x00/system/bin/sh: nothing: not found\n\x03\x01\x00\x00\x00\x7f" {
			t.Errorf("a command that isn't there: %q", got)
		}
	}
}

// adb says that its input has ended when the TV may have closed the stream, and closes it again then. That ends
// nothing else, and does nothing twice.
func TestLateEndOfInput(t *testing.T) {
	tv := newTV(t, map[string]any{"prompt": Allowed})
	p := call(t, tv)
	p.pair(simulatedKey())
	p.connected()
	theirs := p.open("shell,v2,raw:input keyevent 22")
	p.expect("WRTE", theirs, p.next)
	p.send("OKAY", p.next, theirs, nil)
	p.expect("CLSE", theirs, p.next)
	p.send("WRTE", p.next, theirs, []byte{4, 0, 0, 0, 0})
	p.send("CLSE", p.next, theirs, nil)
	p.send("CLSE", p.next, theirs, nil)
	if got := string(p.run(askMaker)); got != maker {
		t.Errorf("the next stream: %q", got)
	}
	if got := tv.State().Keys; !slices.Equal(got, []int{22}) {
		t.Errorf("keys: %v", got)
	}
}

// The key that has it sleep is answered, and then it's off the network.
func TestItLeavesAsItGoesToSleep(t *testing.T) {
	for _, leaves := range []string{"closed", "silent"} {
		tv := newTV(t, map[string]any{"no_prompt": true, "leaves": leaves})
		p := call(t, tv)
		p.send("CNXN", 0x01000000, 4096, []byte("host::\x00"))
		p.connected()
		p.run("shell:echo a")
		if out := p.run("shell:input keyevent 223"); len(out) != 0 {
			t.Errorf("%s: %q", leaves, out)
		}
		p.next++
		p.send("OPEN", p.next, 0, []byte("shell:echo a\x00"))
		if leaves == "closed" {
			p.ended(leaves)
		} else {
			p.silent(leaves)
		}
	}
}

func TestCloseEndsThoseWhoWait(t *testing.T) {
	tv := newTV(t, nil)
	p := call(t, tv)
	p.pair(simulatedKey())
	until(t, func() bool { return tv.State().Prompts == 1 })
	tv.Close()
	p.ended("the TV is gone")
	if st := tv.State(); st.Open != 0 || st.Paired != 0 {
		t.Errorf("%d connections are open, %d keys saved", st.Open, st.Paired)
	}
}
