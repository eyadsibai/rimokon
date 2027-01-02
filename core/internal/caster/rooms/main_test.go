package rooms

import (
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/testguard"
)

// port is the one that all the simulated rooms have, each at an address of its own: a real Sonos has port 1400.
var port int

func TestMain(m *testing.M) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	os.Setenv("RIMOKON_SONOS_PORT", fmt.Sprint(port))
	knownBy, looksAgain = 300*time.Millisecond, 5*time.Millisecond
	testguard.Main(m)
}
