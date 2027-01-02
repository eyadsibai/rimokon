//go:build linux || darwin

package firetv

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"image/png"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

// This client uses only the public ADB wire format, independently of the simulator's encoder.
// Its messages are four-byte ASCII verbs followed by five little-endian 32-bit words.
type peer struct {
	t      *testing.T
	c      net.Conn
	next   uint32
	modern bool
}
type packet struct {
	verb string
	a, b uint32
	body []byte
}

func newTV(t *testing.T, opts sim.Options) *sim.Sim {
	t.Helper()
	tv, err := sim.Start(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tv.Close)
	return tv
}
func dial(t *testing.T, tv *sim.Sim) *peer {
	t.Helper()
	c, err := net.DialTimeout("tcp", tv.Addr(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &peer{t: t, c: c}
}
func wire(verb string, a, b uint32, body []byte) []byte {
	msg := make([]byte, 24+len(body))
	copy(msg, verb)
	binary.LittleEndian.PutUint32(msg[4:8], a)
	binary.LittleEndian.PutUint32(msg[8:12], b)
	binary.LittleEndian.PutUint32(msg[12:16], uint32(len(body)))
	var sum uint32
	for _, b := range body {
		sum += uint32(b)
	}
	binary.LittleEndian.PutUint32(msg[16:20], sum)
	binary.LittleEndian.PutUint32(msg[20:24], ^binary.LittleEndian.Uint32(msg[:4]))
	copy(msg[24:], body)
	return msg
}
func (p *peer) send(verb string, a, b uint32, body []byte) {
	p.t.Helper()
	p.c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	msg := wire(verb, a, b, body)
	if p.modern {
		clear(msg[16:20])
	}
	if _, err := p.c.Write(msg); err != nil {
		p.t.Fatal(err)
	}
}
func (p *peer) recv() packet {
	p.t.Helper()
	p.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var h [24]byte
	if _, err := io.ReadFull(p.c, h[:]); err != nil {
		p.t.Fatal(err)
	}
	n := binary.LittleEndian.Uint32(h[12:16])
	if n > 4096 {
		p.t.Fatalf("oversized ADB packet: %d", n)
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(p.c, data); err != nil {
		p.t.Fatal(err)
	}
	msg := wire(string(h[:4]), binary.LittleEndian.Uint32(h[4:8]), binary.LittleEndian.Uint32(h[8:12]), data)
	if p.modern {
		clear(msg[16:20])
	}
	if !bytes.Equal(h[:], msg[:24]) {
		p.t.Fatal("invalid ADB packet header/checksum")
	}
	return packet{string(h[:4]), binary.LittleEndian.Uint32(h[4:8]), binary.LittleEndian.Uint32(h[8:12]), data}
}
func (p *peer) expect(verb string, a, b uint32) packet {
	p.t.Helper()
	r := p.recv()
	if r.verb != verb || r.a != a || r.b != b {
		p.t.Fatalf("ADB reply %s %d %d; want %s %d %d", r.verb, r.a, r.b, verb, a, b)
	}
	return r
}
func (p *peer) hello() []byte {
	version := uint32(0x01000000)
	if p.modern {
		version++
	}
	p.send("CNXN", version, 4096, []byte("host::\x00"))
	r := p.expect("AUTH", 1, 0)
	if len(r.body) != 20 {
		p.t.Fatal("bad AUTH token length")
	}
	return r.body
}
func key(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	return k
}
func sign(t *testing.T, k *rsa.PrivateKey, token []byte) []byte {
	t.Helper()
	b, e := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA1, token)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

// Android's public key representation: 64 uint32 words, modulus (little-endian), exponent.
// The Montgomery precomputations are unused by the Go verifier.
func publicKey(k *rsa.PrivateKey) []byte {
	b := make([]byte, 524)
	binary.LittleEndian.PutUint32(b[:4], 64)
	n := k.N.Bytes()
	for i, v := range n {
		b[8+len(n)-1-i] = v
	}
	binary.LittleEndian.PutUint32(b[520:], uint32(k.E))
	return []byte(base64.StdEncoding.EncodeToString(b) + " simulated-client\x00")
}
func (p *peer) connected() {
	p.t.Helper()
	version := uint32(0x01000000)
	if p.modern {
		version++
	}
	r := p.expect("CNXN", version, 4096)
	if !strings.Contains(string(r.body), "device::") || !strings.Contains(string(r.body), "shell_v2") {
		p.t.Fatalf("bad CNXN banner")
	}
}
func (p *peer) pair(k *rsa.PrivateKey) {
	tok := p.hello()
	p.send("AUTH", 2, 0, sign(p.t, k, tok))
	r := p.expect("AUTH", 1, 0)
	if bytes.Equal(tok, r.body) {
		p.t.Fatal("AUTH challenge reused")
	}
	p.send("AUTH", 3, 0, publicKey(k))
}
func (p *peer) known(k *rsa.PrivateKey) {
	tok := p.hello()
	p.send("AUTH", 2, 0, sign(p.t, k, tok))
	p.connected()
}
func waitState(t *testing.T, what string, ok func() bool) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(end) {
			t.Fatalf("waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func (p *peer) shell(service string) []byte {
	p.t.Helper()
	p.next++
	id := p.next
	p.send("OPEN", id, 0, []byte(service+"\x00"))
	ok := p.recv()
	if ok.verb != "OKAY" || ok.a == 0 || ok.b != id {
		p.t.Fatalf("OPEN reply %s %d %d", ok.verb, ok.a, ok.b)
	}
	var out []byte
	for {
		r := p.recv()
		if r.a != ok.a || r.b != id {
			p.t.Fatalf("wrong stream IDs")
		}
		switch r.verb {
		case "WRTE":
			out = append(out, r.body...)
			p.send("OKAY", id, ok.a, nil)
		case "CLSE":
			p.send("CLSE", id, ok.a, nil)
			return out
		default:
			p.t.Fatalf("unexpected stream packet %s", r.verb)
		}
	}
}
func (p *peer) run(words ...string) (out, stderr string, code byte) {
	p.t.Helper()
	var quoted []string
	for _, word := range words {
		quoted = append(quoted, textfmt.ShellQuote(word))
	}
	b := p.shell("shell,v2,raw:" + strings.Join(quoted, " "))
	code = 255
	for len(b) > 0 {
		if len(b) < 5 {
			p.t.Fatal("short shell v2 frame")
		}
		n := int(binary.LittleEndian.Uint32(b[1:5]))
		if n > len(b)-5 {
			p.t.Fatal("bad shell v2 length")
		}
		payload := b[5 : 5+n]
		switch b[0] {
		case 1:
			out += string(payload)
		case 2:
			stderr += string(payload)
		case 3:
			if n != 1 || len(b) != 6 {
				p.t.Fatal("bad shell v2 exit")
			}
			code = payload[0]
		default:
			p.t.Fatal("unexpected shell stream")
		}
		b = b[5+n:]
	}
	return
}
func (p *peer) success(words ...string) string {
	p.t.Helper()
	out, errs, code := p.run(words...)
	if code != 0 || errs != "" {
		p.t.Fatalf("shell %s: exit %d %q", words[0], code, errs)
	}
	return out
}

func TestFireTVADBAuthorization(t *testing.T) {
	tv := newTV(t, sim.Options{})
	k := key(t)
	p := dial(t, tv)
	p.pair(k)
	waitState(t, "pairing prompt", func() bool { return tv.State().Prompts == 1 })
	p.c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var b [1]byte
	if _, err := p.c.Read(b[:]); err == nil {
		t.Fatal("authorized before prompt acceptance")
	}
	if st := tv.State(); st.Paired != 0 || st.Authenticated != 0 || st.Commands != 0 {
		t.Fatalf("unapproved state %+v", st)
	}
	tv.SetPairingAllowed(true)
	p.connected()
	p.c.Close()
	waitState(t, "first connection close", func() bool { return tv.State().Open == 0 })
	tv.SetPairingAllowed(false)
	again := dial(t, tv)
	again.known(k)
	// The simulator commits authorization after sending CNXN. Reading the
	// reply and the server's state update may be scheduled independently.
	waitState(t, "saved-key authorization committed", func() bool { return tv.State().Authenticated == 2 })
	if st := tv.State(); st.Prompts != 1 || st.Paired != 1 || st.Authenticated != 2 {
		t.Fatalf("saved key did not bypass prompt: %+v", st)
	}
	wrong := dial(t, tv)
	tok := wrong.hello()
	wrong.send("AUTH", 2, 0, sign(t, key(t), tok))
	wrong.expect("AUTH", 1, 0)
	wrong.send("OPEN", 1, 0, []byte("shell:input keyevent 26\x00"))
	wrong.c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := wrong.c.Read(b[:]); err == nil {
		t.Fatal("unverified key opened shell")
	}
	if !tv.State().Power || tv.State().Commands != 0 {
		t.Fatal("unpaired client changed TV")
	}
}

func TestFireTVADBCommands(t *testing.T) {
	tv := newTV(t, sim.Options{AllowPairing: true})
	p := dial(t, tv)
	p.pair(key(t))
	p.connected()
	if got := p.success("getprop", "ro.product.manufacturer"); got != "Amazon\n" {
		t.Errorf("manufacturer %q", got)
	}
	if got := p.success("dumpsys", "power"); !strings.Contains(got, "mWakefulness=Awake") {
		t.Errorf("power %q", got)
	}
	if got := p.success("pm", "list", "packages", "-3"); !strings.Contains(got, "package:com.amazon.firetv.youtube") || !strings.Contains(got, "package:com.netflix.ninja") {
		t.Errorf("apps %q", got)
	}
	if got := p.success("cmd", "package", "query-activities", "--components", "-a", "android.intent.action.MAIN", "-c", "android.intent.category.LEANBACK_LAUNCHER"); !strings.Contains(got, "com.netflix.ninja/") {
		t.Fatalf("activities %q", got)
	}
	p.success("input", "keyevent", "KEYCODE_DPAD_RIGHT", "23", "KEYCODE_VOLUME_UP", "25", "164", "KEYCODE_SLEEP")
	if st := tv.State(); st.Power || !st.Muted || st.Volume != 15 || !slices.Equal(st.Keys, []int{22, 23, 24, 25, 164, 223}) {
		t.Fatalf("key effect %+v", st)
	}
	if got := p.success("dumpsys", "audio"); !strings.Contains(got, "Muted: true") || !strings.Contains(got, "(speaker): 15") {
		t.Fatalf("audio status %q", got)
	}
	if got := p.success("dumpsys", "power"); !strings.Contains(got, "mWakefulness=Asleep") {
		t.Fatalf("sleep status %q", got)
	}
	p.success("input", "keyevent", "224")
	if !tv.State().Power {
		t.Fatal("wake did not turn on simulated TV")
	}
	p.success("monkey", "-p", "com.netflix.ninja", "-c", "android.intent.category.LEANBACK_LAUNCHER", "1")
	if got := p.success("dumpsys", "activity", "activities"); !strings.Contains(got, "com.netflix.ninja/") {
		t.Errorf("foreground %q", got)
	}
	if got := p.success("pm", "path", "com.netflix.ninja"); !strings.HasPrefix(got, "package:") {
		t.Errorf("installed package %q", got)
	}
	p.success("input", "text", "hello%sworld's;$(no-command)")
	link := "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=10"
	p.success("am", "start", "-a", "android.intent.action.VIEW", "-d", link, "-p", "com.amazon.firetv.youtube")
	if st := tv.State(); st.App != "com.amazon.firetv.youtube" || st.Text != "hello world's;$(no-command)" || st.VideoURL != link || !slices.Equal(st.Launches, []string{"com.netflix.ninja", "com.amazon.firetv.youtube"}) {
		t.Fatalf("app/text effects %+v", st)
	}
	if _, err := png.Decode(bytes.NewReader(p.shell("exec:screencap -p"))); err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	_, e, code := p.run("am", "start", "-n", "com.nonexistent.tv/.Main")
	if code == 0 || !strings.Contains(e, "Error") {
		t.Fatalf("unknown app returned %d %q", code, e)
	}
	_, e, code = p.run("am", "start", "-n", "com.netflix.ninja/.NonexistentActivity")
	if code == 0 || !strings.Contains(e, "Error") {
		t.Error("unknown activity of an installed app was accepted")
	}
	_, e, code = p.run("input", "text", "界")
	if code == 0 || !strings.Contains(e, "ASCII") {
		t.Error("unsupported non-ASCII ADB typing was accepted")
	}
	if tv.State().Text != "hello world's;$(no-command)" {
		t.Fatal("refused text changed the input field")
	}
	_, e, code = p.run("rm", "-rf", "/")
	if code == 0 || !strings.Contains(e, "unsupported") {
		t.Fatal("arbitrary shell command accepted")
	}
	if got := p.shell("shell:input keyevent 26; input keyevent 26"); !bytes.Contains(got, []byte("unsupported shell command")) {
		t.Fatal("unquoted shell operators were accepted")
	}
	if st := tv.State(); st.App != "com.amazon.firetv.youtube" || st.VideoURL != link {
		t.Fatal("refusal changed TV")
	}
	if !tv.State().Power || len(tv.State().Keys) != 7 {
		t.Fatal("refused shell input affected playback or keys")
	}
	p.success("am", "force-stop", "com.amazon.firetv.youtube")
	if st := tv.State(); st.App != "com.amazon.tv.launcher" || st.VideoURL != "" {
		t.Fatal("force-stop did not restore the simulated launcher")
	}
}

func TestFireTVADBRejectsMalformedFrames(t *testing.T) {
	tv := newTV(t, sim.Options{AllowPairing: true})
	for _, bad := range []string{"magic", "length", "checksum", "zero legacy checksum", "unauthenticated OPEN"} {
		t.Run(bad, func(t *testing.T) {
			p := dial(t, tv)
			b := wire("CNXN", 0x01000000, 4096, []byte("host::\x00"))
			switch bad {
			case "magic":
				b[20] ^= 1
			case "length":
				b = wire("CNXN", 0x01000000, 4096, append([]byte("host::"), bytes.Repeat([]byte("x"), 4091)...))
			case "checksum":
				b[16] ^= 1
			case "zero legacy checksum":
				clear(b[16:20])
			case "unauthenticated OPEN":
				b = wire("OPEN", 1, 0, []byte("shell:input keyevent 26\x00"))
			}
			p.c.SetDeadline(time.Now().Add(time.Second))
			if _, e := p.c.Write(b); e != nil {
				t.Fatal(e)
			}
			var r [1]byte
			n, e := p.c.Read(r[:])
			if n != 0 || e == nil {
				t.Fatalf("accepted malformed frame %s", bad)
			}
			if ne, ok := e.(net.Error); ok && ne.Timeout() {
				t.Fatalf("failed to promptly close malformed transport %s", bad)
			}
		})
	}
	if !tv.State().Power || tv.State().Commands != 0 {
		t.Fatal("bad wire input mutated TV")
	}
}

// The modern checksum-optional framing uses the same legacy authorization.
// A screenshot larger than maxdata must be split, with no extra WRTE before
// the client acknowledges its predecessor. Unknown services close only their stream.
func TestFireTVADBStreamBackpressure(t *testing.T) {
	tv := newTV(t, sim.Options{AllowPairing: true})
	p := dial(t, tv)
	p.modern = true
	p.pair(key(t))
	p.connected()
	p.send("OPEN", 1, 0, []byte("tcp:5500\x00"))
	p.expect("CLSE", 0, 1)
	p.send("OPEN", 2, 0, []byte("exec:screencap -p\x00"))
	ok := p.recv()
	if ok.verb != "OKAY" || ok.b != 2 {
		t.Fatal("screenshot stream did not open")
	}
	first := p.expect("WRTE", ok.a, 2)
	if len(first.body) != 4096 {
		t.Fatalf("first screenshot chunk length %d", len(first.body))
	}
	p.c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var b [1]byte
	if _, err := p.c.Read(b[:]); err == nil {
		t.Fatal("ADB wrote without stream ACK")
	}
	p.send("OKAY", 2, ok.a, nil)
	data := first.body
	for {
		r := p.recv()
		if r.a != ok.a || r.b != 2 {
			t.Fatal("screenshot routed to another stream")
		}
		if r.verb == "CLSE" {
			p.send("CLSE", 2, ok.a, nil)
			break
		}
		if r.verb != "WRTE" {
			t.Fatal("unexpected screenshot frame")
		}
		data = append(data, r.body...)
		p.send("OKAY", 2, ok.a, nil)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal("split screenshot was not a complete PNG")
	}
	p.next = 2
	if got := p.shell("shell:getprop ro.product.manufacturer"); string(got) != "Amazon\n" {
		t.Fatalf("legacy shell %q", got)
	}
}

// Platform-tools can send the final close-stdin frame after the device has
// sent CLSE, then repeat CLSE. These late frames belong to a completed stream
// and must not end the transport or be acknowledged as a live stream.
func TestFireTVADBLateStdinClose(t *testing.T) {
	tv := newTV(t, sim.Options{AllowPairing: true})
	p := dial(t, tv)
	p.pair(key(t))
	p.connected()
	p.send("OPEN", 1, 0, []byte("shell,v2,raw:input keyevent 22\x00"))
	ok := p.recv()
	if ok.verb != "OKAY" || ok.b != 1 {
		t.Fatal("shell did not open")
	}
	p.expect("WRTE", ok.a, 1)
	p.send("OKAY", 1, ok.a, nil)
	p.expect("CLSE", ok.a, 1)
	p.send("WRTE", 1, ok.a, []byte{4, 0, 0, 0, 0})
	p.send("CLSE", 1, ok.a, nil)
	p.send("CLSE", 1, ok.a, nil)
	p.next = 1
	if got := p.success("getprop", "ro.product.manufacturer"); got != "Amazon\n" {
		t.Fatalf("next stream: %q", got)
	}
	if !slices.Equal(tv.State().Keys, []int{22}) {
		t.Fatal("late frames repeated command effects")
	}
}

func TestFireTVADBRejectsInvalidKey(t *testing.T) {
	tv := newTV(t, sim.Options{AllowPairing: true})
	encoded := publicKey(key(t))
	for _, data := range [][]byte{[]byte("garbled public key\x00"), encoded[:len(encoded)-1]} {
		p := dial(t, tv)
		p.hello()
		p.send("AUTH", 3, 0, data)
		p.c.SetReadDeadline(time.Now().Add(time.Second))
		var b [1]byte
		if n, err := p.c.Read(b[:]); n != 0 || err == nil {
			t.Fatal("invalid key authorized")
		}
	}
	if st := tv.State(); st.Prompts != 0 || st.Paired != 0 || st.Authenticated != 0 {
		t.Fatal("malformed key reached the approval path")
	}
}

func TestFireTVADBCloseStopsPendingClients(t *testing.T) {
	tv := newTV(t, sim.Options{})
	p := dial(t, tv)
	p.pair(key(t))
	waitState(t, "pending pairing", func() bool { return tv.State().Prompts == 1 })
	done := make(chan struct{})
	go func() { tv.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("simulator did not stop pending clients")
	}
	if st := tv.State(); st.Open != 0 || st.Paired != 0 {
		t.Fatal("a pending client remained open or was paired")
	}
}
func TestFireTVADBLoopbackOnly(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "192.0.2.5", "localhost"} {
		t.Run(host, func(t *testing.T) {
			tv, err := sim.Start(sim.Options{Host: host})
			if err == nil {
				tv.Close()
				t.Fatalf("accepted unsafe listen host %s", host)
			}
		})
	}
}
