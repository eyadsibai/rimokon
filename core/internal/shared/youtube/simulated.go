package youtube

import (
	"net"
	"net/url"
	"os"
	"strconv"
	"time"
)

// The contract tests run the whole program with a simulated TV, which has a lounge of its own
// (internal/sim/lg). RIMOKON_TEST_LOUNGE_URL says where that is.

// simulated is the simulated TV's lounge, "" in any program that isn't a test's. It's taken only on
// this computer, by number, and with the searches of the network off, as a test has them (so is
// Moonlight's test repository, drivers/lg): no setting can have a TV's token sent elsewhere.
func simulated() string {
	at := os.Getenv("RIMOKON_TEST_LOUNGE_URL")
	u, err := url.Parse(at)
	if err != nil || u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback() || os.Getenv("RIMOKON_NO_DISCOVERY") != "1" {
		return ""
	}
	return at
}

// lounge is where the lounge service is.
func lounge() string {
	if at := simulated(); at != "" {
		return at
	}
	return Lounge
}

// Paced is a wait for YouTube. With the simulated TV's lounge the tests have them shorter:
// RIMOKON_TEST_YOUTUBE_PACE=0.1 makes each a tenth.
func Paced(wait time.Duration) time.Duration {
	if pace, err := strconv.ParseFloat(os.Getenv("RIMOKON_TEST_YOUTUBE_PACE"), 64); err == nil && pace > 0 && pace < 1 && simulated() != "" {
		return time.Duration(pace * float64(wait))
	}
	return wait
}
