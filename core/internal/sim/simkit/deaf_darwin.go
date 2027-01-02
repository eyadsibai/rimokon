package simkit

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
)

// deaf is what this program has the Mac's packet filter drop: a rule for each connection and listener
// that's deaf. A Mac has no filter of a socket's own, as Linux has.
var deaf = struct {
	sync.Mutex
	rules map[string]string
}{rules: map[string]string{}}

// Deafen has the system drop all that comes for c, a TCP connection, as a network that's gone does:
// no acknowledgement goes back either. A deaf listener's callers keep dialing.
// (testguard.OwnNetwork is where that's allowed.)
func Deafen(c any) error {
	// Only what comes in: a sender is told when what goes out is dropped, which a lost network doesn't do
	switch c := c.(type) {
	case net.Conn:
		to, from := c.LocalAddr().(*net.TCPAddr), c.RemoteAddr().(*net.TCPAddr)
		return setDeaf(c, fmt.Sprintf("from %s port = %d to %s port = %d", from.IP, from.Port, to.IP, to.Port))
	case net.Listener:
		to := c.Addr().(*net.TCPAddr)
		return setDeaf(c, fmt.Sprintf("from any to %s port = %d flags S/SA", to.IP, to.Port))
	}
	return errors.New("not a socket")
}

// Hear is the network's return: what's sent again now arrives.
func Hear(c any) error { return setDeaf(c, "") }

// setDeaf has the packets that match dropped for c, or none of its.
func setDeaf(c any, match string) error {
	deaf.Lock()
	defer deaf.Unlock()
	key := fmt.Sprintf("%p", c)
	if deaf.rules[key] == match {
		return nil
	}
	if match == "" {
		delete(deaf.rules, key)
	} else {
		deaf.rules[key] = "block drop in quick on lo0 inet proto tcp " + match + "\n"
	}
	// Under the anchor for Apple's own, which every Mac's /etc/pf.conf asks
	cmd := exec.Command("sudo", "-n", "pfctl", "-q", "-a", fmt.Sprintf("com.apple/rimokon-test-%d", os.Getpid()), "-f", "-")
	cmd.Stdin = strings.NewReader(strings.Join(slices.Sorted(maps.Values(deaf.rules)), ""))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pfctl: %w: %s", err, out)
	}
	return nil
}
