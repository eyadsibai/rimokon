package androidemulator

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
)

// Rimokon knows an Android TV by the key of its certificate (#187). Pairing saves the one that the TV shows at
// its pairing port, and the TV is looked for by the one at its remote's port.

var errTwoKeys = errors.New("the TV has another key at its pairing port than at its remote's")

// keyAt is the key of the TV at these ports, which has to be the same at both. The TV isn't shown a certificate.
func keyAt(ctx context.Context, api, pair int) (key string, err error) {
	for _, port := range []int{api, pair} {
		p, err := remotev2.Ask(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 5*time.Second)
		if err != nil {
			return "", fmt.Errorf("port %d: %w", port, err)
		}
		if key != "" && p.Key != key {
			return "", errTwoKeys
		}
		key = p.Key
	}
	return key, nil
}

// key waits for both ports, which a TV that has just started opens late.
func (e *emulator) key() (key string) {
	e.t.Helper()
	api, pair := port(e.t, "RIMOKON_ATV_API_PORT", 6466), port(e.t, "RIMOKON_ATV_PAIR_PORT", 6467)
	e.wait("the TV's certificate at both of its ports", 2*time.Minute, func() bool {
		e.verify()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var err error
		if key, err = keyAt(ctx, api, pair); errors.Is(err, errTwoKeys) {
			e.t.Fatal(err)
		}
		return err == nil
	})
	return key
}

// A property that's set while the TV runs is gone after a restart.
const (
	markRunning = "setprop debug.rimokon.running 1"
	askRunning  = "getprop sys.boot_completed; getprop debug.rimokon.running"
)

// startedAnew says whether this answer to askRunning is from a TV that has started since markRunning.
func startedAnew(answer string) bool { return strings.ReplaceAll(answer, "\r", "") == "1\n\n" }

// restartTime is how long the emulator has for that.
const restartTime = 3 * time.Minute

// untried says that this run didn't see a restart. A test that's skipped leaves the run green, so GitHub is given it as
// a notice, which it shows on the run's page.
func untried(github bool) string {
	said := fmt.Sprintf("the emulator didn't start the TV again within %s, so this run didn't check that the TV keeps its key (#187)", restartTime)
	if github {
		return "::notice::" + said
	}
	return said
}

// restart restarts the TV in the same emulator, whose ports stay redirected: whether it's up again.
func (e *emulator) restart() bool {
	e.t.Helper()
	e.shell(markRunning)
	if startedAnew(e.shell(askRunning)) {
		e.t.Fatal("the running TV can't be told from one that has just started")
	}
	e.adbRun("reboot").ok(e.t)
	return waitUntil(restartTime, func() bool {
		r := e.adbRun("shell", askRunning) // it fails while the TV is away
		return r.code == 0 && startedAnew(r.out)
	})
}

// staysKnown is the last subtest. Only the second run restarts the TV, as it has the pairing of the first.
func (e *emulator) staysKnown() {
	key := e.key()
	if os.Getenv("RIMOKON_ANDROID_EMULATOR_REUSE_ONLY") != "1" {
		return
	}
	if !e.restart() {
		fmt.Println(untried(os.Getenv("GITHUB_ACTIONS") == "true"))
		e.t.Skip("the emulator didn't start the TV again in time")
	}
	if e.key() != key {
		e.t.Fatal("the TV has another key after a restart")
	}
	e.wait("status Active without pairing again", time.Minute, e.active)
}

func TestKeyAtBothPorts(t *testing.T) {
	start := func() *atvremote.Sim {
		s, err := atvremote.Start(atvremote.Options{})
		must(t, err)
		t.Cleanup(func() { s.Close() })
		return s
	}
	tv, other := start(), start()
	key, err := keyAt(t.Context(), tv.APIPort(), tv.PairPort())
	if err != nil || len(key) != 64 || tv.State().Shown != 0 {
		t.Errorf("one TV: %q, %v, and it was shown %d certificates", key, err, tv.State().Shown)
	}
	if key, err := keyAt(t.Context(), tv.APIPort(), other.PairPort()); !errors.Is(err, errTwoKeys) || key != "" {
		t.Errorf("two keys: %q, %v", key, err)
	}
	gone := other.PairPort()
	other.Close()
	if key, err := keyAt(t.Context(), tv.APIPort(), gone); err == nil || errors.Is(err, errTwoKeys) || key != "" {
		t.Errorf("no pairing port: %q, %v", key, err)
	}
}

func TestARestartThatWasntSeenIsSaid(t *testing.T) {
	const said = "the emulator didn't start the TV again within 3m0s, so this run didn't check that the TV keeps its key (#187)"
	for github, want := range map[bool]string{true: "::notice::" + said, false: said} {
		if got := untried(github); got != want {
			t.Errorf("on GitHub %t: %q", github, got)
		}
	}
}

func TestStartedAnew(t *testing.T) {
	for answer, want := range map[string]bool{"1\n\n": true, "1\r\n\r\n": true, "1\n1\n": false, "\n\n": false, "": false, "0\n\n": false} {
		if startedAnew(answer) != want {
			t.Errorf("%q: %v", answer, !want)
		}
	}
}
