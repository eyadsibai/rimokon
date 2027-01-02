//go:build linux

// Package speed measures the installed program against simulated TVs: how long from starting a
// command until the TV has done it (TestSpeed), and what the windows and the phone's page use
// while nobody presses anything (TestIdle). docs/performance.md and
// docs/design/daemon-185-measurements.md have the numbers and the commands.
//
// Every run checks that each thing measured really happens, once. The measuring itself, which
// takes long and prints a table, is asked for: RIMOKON_MEASURE_SPEED=200 is that many runs of
// each, RIMOKON_MEASURE_IDLE=300 that many seconds of each. RIMOKON_MEASURE_DELAY=5ms makes the
// way to the TV and back 10 ms longer.
package speed

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/roku"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

const (
	warmUp = 5                      // runs before the ones that count
	gap    = 50 * time.Millisecond  // between two runs
	glance = 200 * time.Microsecond // between two looks at the simulated TV
)

// tv is a simulated TV in a home of its own. Its state is read in this process, so that
// watching it adds no connection to what's timed.
type tv struct {
	*contract.Home
	t        *testing.T
	volume   func() int
	keys     func() int    // how many it has been sent
	requests func() int    // how many it has had, where its simulator counts them
	pause    time.Duration // what it needs between two keys
	pressed  time.Time     // when the last one went
	phones   atomic.Int64  // connections that its phone made, to Rimokon's page
}

// tvs are a TV of each kind.
var tvs = []struct {
	name  string
	start func(*testing.T) *tv
}{{"LG", newLG}, {"Samsung", newSamsung}, {"Android TV", newAndroidTV}, {"Roku", newRoku}}

// asked is how much a variable asks to measure, and whether it asks at all. Nobody else may be in
// the network then, whose connections would count too, and it must be as slow as
// RIMOKON_MEASURE_DELAY says (contract/namespace_linux.go).
func asked(t *testing.T, variable, what string, least, most int) (n int, measuring bool) {
	t.Helper()
	s := os.Getenv(variable)
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < least || n > most {
		t.Fatalf("%s is %s: %d to %d", variable, what, least, most)
	}
	if !ownNetwork(t) {
		t.Fatal("measuring needs a network of its own, which this system doesn't give the tests")
	}
	if s := os.Getenv("RIMOKON_MEASURE_DELAY"); s != "" {
		delay, err := time.ParseDuration(s)
		if took := thereAndBack(t); err != nil || took < 2*delay {
			t.Fatalf("RIMOKON_MEASURE_DELAY=%s: there and back took %v (%v)", s, took, err)
		}
	}
	return n, true
}

// ownNetwork is whether this network has only loopback in it, and so nobody but these tests.
func ownNetwork(t *testing.T) bool {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	return !slices.ContainsFunc(addresses, func(a net.Addr) bool {
		ip, _, err := net.ParseCIDR(a.String())
		return err != nil || !ip.IsLoopback()
	})
}

// thereAndBack is how long it takes to connect to somebody on loopback.
func thereAndBack(t *testing.T) time.Duration {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	began := time.Now()
	c, err := net.Dial("tcp", l.Addr().String())
	took := time.Since(began)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	return took
}

func TestSpeed(t *testing.T) {
	runs, measuring := asked(t, "RIMOKON_MEASURE_SPEED", "how many runs of each", 1, 1000)
	var table []string
	measure := func(what string, once func() time.Duration) {
		t.Helper()
		if !measuring {
			once()
			return
		}
		var took []time.Duration
		for i := range warmUp + runs {
			time.Sleep(gap)
			if d := once(); i >= warmUp {
				took = append(took, d)
			}
		}
		table = append(table, fmt.Sprintf("| %s | %.1f ms | %.1f ms |", what, ms(rank(took, .5)), ms(rank(took, .9))))
	}

	for _, one := range tvs {
		t.Run(one.name, func(t *testing.T) { // a test of its own, so that its TV has gone before the next one
			h := one.start(t)
			up := false
			measure("`rimokon vol up` or `down`, simulated "+one.name, func() time.Duration {
				up = !up // up, then down: a loop of ups would end at the loudest
				return h.changeVolume(up)
			})
			remote := h.openRemote()
			measure("A key through an open remote (`rimokon pipe`), simulated "+one.name, func() time.Duration {
				return h.press(remote)
			})
			h.closeRemote(remote)
			measure("`rimokon status`, simulated "+one.name, func() time.Duration { return h.ends("status") })
			measure("`rimokon status --json`, simulated "+one.name, func() time.Duration { return h.ends("status", "--json") })
		})
	}
	t.Run("no TV", func(t *testing.T) {
		h := &tv{Home: contract.New(t), t: t}
		measure("`rimokon version`, no TV", func() time.Duration { return h.ends("version") })
	})

	if len(table) > 0 {
		fmt.Printf("\nMedian and 90th percentile of %d runs\n\n| What was timed | Median | 90th percentile |\n| --- | ---: | ---: |\n%s\n\n",
			runs, strings.Join(table, "\n"))
	}
}

// TestMeasuring asks for it, as docs/performance.md says: one run that counts, of the command that needs
// no TV. With a delay, that run itself checks that its network is as slow (asked).
func TestMeasuring(t *testing.T) {
	contract.Need(t, ownNetwork(t), "measuring needs a network of its own")
	h := contract.New(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, delay := range []string{"", "5ms"} {
		t.Run("delay "+delay, func(t *testing.T) {
			cmd := exec.Command(self, "-test.run=^TestSpeed$/^no_TV$")
			cmd.Env = append(os.Environ(), "RIMOKON_BIN="+h.Path("install/bin/beam"), "RIMOKON_MEASURE_SPEED=1", "RIMOKON_MEASURE_DELAY="+delay)
			out, err := cmd.CombinedOutput()
			if strings.Contains(string(out), "a slower loopback") { // tc or the kernel's netem is missing
				t.Skipf("no slower network on this system: %s", out)
			}
			if err != nil || !strings.Contains(string(out), "\n| `rimokon version`, no TV | ") {
				t.Errorf("%v: %s", err, out)
			}
		})
	}
}

// changeVolume is how long from starting the command until the TV's volume has changed.
func (h *tv) changeVolume(up bool) time.Duration {
	h.t.Helper()
	way, step := "up", 1
	if !up {
		way, step = "down", -1
	}
	before := h.volume()
	began := time.Now()
	p := h.Start("vol", way)
	for h.volume() == before {
		if time.Since(began) > 15*time.Second {
			h.t.Fatalf("vol %s: the TV's volume is still %d; stderr %q", way, before, p.Err())
		}
		time.Sleep(glance)
	}
	took := time.Since(began)
	p.CloseInput()
	p.Wait().Want(0, "", "")
	if got := h.volume(); (got-before)*step <= 0 {
		h.t.Fatalf("vol %s: the TV went from %d to %d", way, before, got)
	}
	return took
}

// openRemote is a remote that stays open, as the windows and the phone's page have one.
func (h *tv) openRemote() *contract.Process {
	h.t.Helper()
	p := h.Start("tv", "pipe")
	h.Until("the open remote to be ready", func() bool { return strings.Contains(p.Out(), `"ready": true`) })
	return p
}

func (h *tv) closeRemote(remote *contract.Process) {
	h.t.Helper()
	remote.CloseInput()
	if r := remote.Wait(); r.Code != 0 {
		h.t.Errorf("the open remote: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
}

// press is how long from a key pressed in an open remote until the TV has it.
func (h *tv) press(remote *contract.Process) time.Duration {
	h.t.Helper()
	time.Sleep(time.Until(h.pressed.Add(h.pause)))
	before := h.keys()
	began := time.Now()
	remote.Write("key UP\n")
	for h.keys() == before {
		if time.Since(began) > 15*time.Second {
			h.t.Fatalf("the TV never got the key; the remote said %q, %q", remote.Out(), remote.Err())
		}
		time.Sleep(glance)
	}
	h.pressed = time.Now()
	return h.pressed.Sub(began)
}

// ends is how long a command takes from its start to its end.
func (h *tv) ends(args ...string) time.Duration {
	h.t.Helper()
	began := time.Now()
	p := h.Start(args...)
	p.CloseInput()
	r := p.Wait()
	took := time.Since(began)
	if r.Code != 0 || r.Out == "" {
		h.t.Fatalf("%s: exit %d, stdout %q, stderr %q", strings.Join(args, " "), r.Code, r.Out, r.Err)
	}
	return took
}

func newHome(t *testing.T, config string, volume, keys func() int) *tv {
	t.Helper()
	h := &tv{Home: contract.New(t), t: t, volume: volume, keys: keys}
	h.ConfigTOML("default = 'living'\n[tv.living]\n" + config)
	return h
}

func newLG(t *testing.T) *tv {
	t.Helper()
	sim, err := lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...)})
	ended(t, sim, err)
	h := newHome(t, fmt.Sprintf("kind = 'lg'\nhost = '%s'\n", sim.Host()),
		func() int { return sim.State().Volume }, func() int { return len(sim.State().Keys) })
	if r := h.Beam("vol"); r.Code != 0 { // the first command pairs
		t.Fatalf("pairing: exit %d, stderr %q", r.Code, r.Err)
	}
	return h
}

func newSamsung(t *testing.T) *tv {
	t.Helper()
	sim, err := samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...)})
	ended(t, sim, err)
	h := newHome(t, fmt.Sprintf("kind = 'samsung'\nhost = '%s'\nmac = '%s'\n", sim.Host(), samsung.DefaultMAC),
		func() int { return sim.State().Volume }, func() int { return len(sim.State().Keys) })
	h.pause = 300 * time.Millisecond // it takes five a second, and is asked whether it's still there after a quarter of one
	if r := h.Beam("tv", "pair"); r.Code != 0 {
		t.Fatalf("pairing: exit %d, stderr %q", r.Code, r.Err)
	}
	return h
}

// newAndroidTV is a TV paired with this computer long ago: it knows the certificate.
func newAndroidTV(t *testing.T) *tv {
	t.Helper()
	cert, key, err := remotev2.MakeIdentity("Rimokon")
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(cert)
	known, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	sim, err := atvremote.Start(atvremote.Options{Host: contract.Loopback(t), Paired: []*x509.Certificate{known}})
	ended(t, sim, err)
	// A real one asks every 5 s whether the other end is there. Rimokon hangs up when nothing comes
	if err := sim.Set(map[string]json.RawMessage{"ping_every": json.RawMessage("5")}); err != nil {
		t.Fatal(err)
	}
	h := newHome(t, fmt.Sprintf("kind = 'androidtv'\nhost = '%s'\napi_port = %d\npair_port = %d\nmac = '%s'\n",
		sim.Host(), sim.APIPort(), sim.PairPort(), sim.MAC()),
		func() int { return *sim.State().Volume }, func() int { return len(sim.State().Keys) })
	if err := os.Mkdir(h.Path("config/beam/keys"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.File("config/beam/keys/androidtv-cert.pem", string(cert), 0o600)
	h.File("config/beam/keys/androidtv-key.pem", string(key), 0o600)
	return h
}

func newRoku(t *testing.T) *tv {
	t.Helper()
	sim, err := roku.Start(roku.Options{Host: contract.Loopback(t), Port: roku.FreePort, SSDPPort: roku.FreePort})
	ended(t, sim, err)
	h := newHome(t, fmt.Sprintf("kind = 'roku'\nhost = '%s'\napi_port = %d\n", sim.Host(), sim.Port()),
		func() int { return sim.State().Volume }, func() int { return len(sim.State().Keys) })
	h.requests = func() int { return len(sim.State().Requests) }
	return h
}

// ended has the simulator stop with the test.
func ended(t *testing.T, sim interface{ Close() error }, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sim.Close(); err != nil {
			t.Error(err)
		}
	})
}

// rank is the nearest-rank percentile.
func rank(took []time.Duration, fraction float64) time.Duration {
	slices.Sort(took)
	return took[max(0, int(math.Ceil(float64(len(took))*fraction))-1)]
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
