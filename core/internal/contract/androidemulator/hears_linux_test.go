package androidemulator

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/pbwire"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
)

// A Samsung is asked whether it hears before a remote's key goes out, so that no key comes late from one that hung
// meanwhile (#760). An Android TV asks us that every few seconds (remote_ping_request). When we ask, Google's service ends
// the connection (2 January 2027), so Rimokon doesn't. Here is a connection that does, in case a newer one answers.

// Fields of RemoteMessage (remotemessage.proto).
const (
	rmConfigure    = 1
	rmSetActive    = 2
	rmPingRequest  = 8
	rmPingResponse = 9
	rmKeyInject    = 10
	rmStart        = 40
)

const (
	keyHome    = 3 // Android's KEYCODE_HOME
	shortPress = 3 // RemoteDirection's SHORT
)

var errSilent = errors.New("no answer in time")

// asker is a remote's connection that asks the TV whether it hears.
type asker struct {
	conn     net.Conn
	features int
	asked    int32
	answers  chan int32    // the numbers that the TV answered with
	over     chan struct{} // closed once the connection has ended
	why      error         // and why, then
}

// newAsker connects with a certificate that the TV knows, and returns once the TV says that the remote has started.
func newAsker(ctx context.Context, addr string, id tls.Certificate) (*asker, error) {
	d := tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true, // the TV signs its own
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &id, nil }}}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	a := &asker{conn: conn, answers: make(chan int32, 8), over: make(chan struct{})}
	ready := make(chan struct{})
	go a.read(ready)
	select {
	case <-ready:
		return a, nil
	case <-a.over:
		return nil, a.why
	case <-ctx.Done():
		a.close()
		return nil, ctx.Err()
	}
}

func (a *asker) close() {
	a.conn.Close()
	<-a.over
}

// read answers the TV's setup and its own questions, as Rimokon's remote does, until the connection ends.
func (a *asker) read(ready chan struct{}) {
	defer close(a.over)
	for r := bufio.NewReader(a.conn); ; {
		raw, err := pbwire.ReadFrame(r, 1<<20)
		if err != nil {
			a.why = err
			a.conn.Close()
			return
		}
		m, err := pbwire.Parse(raw)
		if err != nil {
			continue
		}
		number := func(field int) int64 { // the message's first field
			sub, _, _ := m.Message(field)
			return int64(sub.Int32(1))
		}
		switch {
		case m.Has(rmConfigure):
			a.features = remotev2.ClientFeatures & int(number(rmConfigure))
			me := pbwire.AppendUint(nil, 3, 1)
			me = pbwire.AppendString(me, 4, "1")
			me = pbwire.AppendString(me, 5, "atvremote")
			me = pbwire.AppendString(me, 6, "1.0.0")
			a.send(rmConfigure, pbwire.AppendBytes(pbwire.AppendInt(nil, 1, int64(a.features)), 2, me))
		case m.Has(rmSetActive):
			a.send(rmSetActive, pbwire.AppendInt(nil, 1, int64(a.features)))
		case m.Has(rmPingRequest): // one that isn't answered has the TV hang up
			a.send(rmPingResponse, pbwire.AppendInt(nil, 1, number(rmPingRequest)))
		case m.Has(rmPingResponse):
			select {
			case a.answers <- int32(number(rmPingResponse)):
			default: // (nobody waits for that many)
			}
		case m.Has(rmStart) && ready != nil:
			close(ready)
			ready = nil
		}
	}
}

func (a *asker) send(field int, body []byte) error {
	a.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := a.conn.Write(pbwire.AppendFrame(nil, pbwire.AppendBytes(nil, field, body)))
	return err
}

func (a *asker) press(key int64) error {
	select {
	case <-a.over:
		return a.why
	default:
		return a.send(rmKeyInject, pbwire.AppendInt(pbwire.AppendInt(nil, 1, key), 2, shortPress))
	}
}

// ask asks once, and returns how long the answer took.
func (a *asker) ask(wait time.Duration) (time.Duration, error) {
	a.asked++
	began := time.Now()
	if err := a.send(rmPingRequest, pbwire.AppendInt(nil, 1, int64(a.asked))); err != nil {
		return 0, err
	}
	late := time.NewTimer(wait)
	defer late.Stop()
	for {
		select {
		case n := <-a.answers:
			if n == a.asked {
				return time.Since(began), nil
			}
		case <-a.over:
			return 0, a.why
		case <-late.C:
			return 0, errSilent
		}
	}
}

// hears asks so many times, one after the other, and says what came of it.
func (a *asker) hears(times int, wait time.Duration) string {
	answered, slowest := 0, time.Duration(0)
	for n := range times {
		took, err := a.ask(wait)
		switch {
		case err == nil:
			answered++
			slowest = max(slowest, took)
		case !errors.Is(err, errSilent):
			return fmt.Sprintf("answered %d, and the connection ended at question %d: %v", answered, n+1, err)
		}
	}
	return fmt.Sprintf("answered %d of %d, each within %v; the slowest answer took %v", answered, times, wait, slowest.Round(10*time.Microsecond))
}

// asker is one to Google's service, with the certificate that Rimokon has paired.
func (e *emulator) asker() (*asker, error) {
	e.t.Helper()
	e.verify()
	keys := filepath.Join(e.home, "config/rimokon/keys")
	id, err := tls.LoadX509KeyPair(filepath.Join(keys, "androidtv-cert.pem"), filepath.Join(keys, "androidtv-key.pem"))
	must(e.t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a, err := newAsker(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port(e.t, "RIMOKON_ATV_API_PORT", 6466))), id)
	if err == nil {
		e.t.Cleanup(a.close)
	}
	return a, err
}

func TestAskingWhetherATVHears(t *testing.T) {
	cert, key, err := remotev2.MakeIdentity("Beam")
	must(t, err)
	id, err := tls.X509KeyPair(cert, key)
	must(t, err)
	known, err := x509.ParseCertificate(id.Certificate[0])
	must(t, err)
	tv, err := atvremote.Start(atvremote.Options{Paired: []*x509.Certificate{known}})
	must(t, err)
	t.Cleanup(func() { tv.Close() })
	set := func(name, value string) {
		t.Helper()
		must(t, tv.Set(map[string]json.RawMessage{name: json.RawMessage(value)}))
	}
	connected := func() *asker {
		t.Helper()
		a, err := newAsker(t.Context(), net.JoinHostPort("127.0.0.1", strconv.Itoa(tv.APIPort())), id)
		must(t, err)
		t.Cleanup(a.close)
		return a
	}
	set("ping_every", "0.01")
	if got := connected().hears(2, 10*time.Second); !strings.HasPrefix(got, "answered 0, and the connection ended at question 1: ") {
		t.Errorf("a TV like Google's: %s", got)
	}
	set("answers_pings", "true")
	a := connected()
	if got := a.hears(3, 10*time.Second); !strings.HasPrefix(got, "answered 3 of 3, ") {
		t.Errorf("a TV that answers: %s", got)
	}
	must(t, a.press(keyHome))
	if !waitUntil(10*time.Second, func() bool { s := tv.State(); return len(s.Keys) == 1 && s.Keys[0].Code == keyHome && s.Pongs > 0 }) {
		t.Errorf("after the questions the TV got the keys %+v, and %d answers to its own", tv.State().Keys, tv.State().Pongs)
	}
	tv.Close()
	if got := a.hears(2, 10*time.Second); !strings.HasPrefix(got, "answered 0, and the connection ended at question 1: ") {
		t.Errorf("a TV that's gone: %s", got)
	}
	if a.press(keyHome) == nil {
		t.Error("a key went to a TV that's gone")
	}
}
