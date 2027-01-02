//go:build linux || darwin

package discover

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestNoDiscovery_OutputAndAliases(t *testing.T) {
	t.Parallel()
	// Even with discovery off, a regression could send real traffic. Use a private network.
	lab := contract.Lab(t)
	h := contract.New(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'samsung'\nhost = '192.0.2.30'\n")
	h.Stub("avahi-resolve", `echo called >>"$HOME/lookup"; exit 99`)
	const notice = searching + "rimokon: not searching the network (RIMOKON_NO_DISCOVERY is set)\n"
	for _, tc := range []struct {
		args []string
		out  string
	}{
		{[]string{"discover", "--json"}, "[]\n"},
		{[]string{"discover"}, "nothing found (see: rimokon setup --help)\n"},
	} {
		r := lab.Rimokon(h, nil, tc.args...)
		r.Want(0, tc.out, notice)
		if r.UDPSent != 0 {
			t.Errorf("rimokon %v sent %d UDP packets with discovery off", tc.args, r.UDPSent)
		}
	}
	if _, err := os.Stat(h.Path("lookup")); !os.IsNotExist(err) {
		t.Errorf("discovery tried mDNS: %v", err)
	}
}

func TestNoDiscovery_NoAddressAsksNoOne(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind string
		args []string
	}{
		{"lg", []string{"vol"}},
		{"lg", []string{"youtube", "https://youtu.be/dQw4w9WgXcQ"}},
		{"lg", []string{"tv", "youtube", "https://youtu.be/dQw4w9WgXcQ"}},
		{"samsung", []string{"vol"}},
		{"samsung", []string{"key", "up"}},
		{"samsung", []string{"app", "netflix"}},
		{"samsung", []string{"tv", "on"}},
	} {
		t.Run(tc.kind+" "+strings.Join(tc.args, " "), func(t *testing.T) {
			h := lookupHome(t, tc.kind)
			var r *contract.Result
			if tc.kind == "lg" && tc.args[0] != "vol" {
				// DIAL can discover the TV without mDNS. Isolate both command aliases.
				lab := contract.Lab(t)
				got := lab.Rimokon(h, nil, tc.args...)
				if got.UDPSent != 0 {
					t.Errorf("rimokon %v sent %d UDP packets with discovery off", tc.args, got.UDPSent)
				}
				r = got.Result
			} else {
				r = h.Rimokon(tc.args...)
			}
			if tc.kind == "samsung" {
				r.Want(1, "", "rimokon: set the TV's host in "+h.Path("config/rimokon/config.toml")+" (or run: rimokon setup)\n")
			} else if tc.args[0] == "vol" {
				r.Want(1, "", "rimokon: can't find the TV (LGwebOSTV.local); set RIMOKON_LG_HOST\n")
			} else if r.Code == 0 || !strings.Contains(r.Err, "can't find the TV (LGwebOSTV.local); set RIMOKON_LG_HOST") {
				t.Errorf("rimokon %v: exit %d, stdout %q, stderr %q", tc.args, r.Code, r.Out, r.Err)
			}
			if _, err := os.Stat(h.Path("lookup")); !os.IsNotExist(err) {
				t.Errorf("a command tried mDNS: %v", err)
			}
		})
	}
}

func lookupHome(t *testing.T, kind string) *contract.Home {
	t.Helper()
	h := contract.New(t)
	h.Stub("avahi-resolve", `printf '%s\n' "$*" >>"$HOME/lookup"; exit 1`)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = '" + kind + "'\n")
	return h
}

func TestNoDiscovery_GuardWouldCatchALookup(t *testing.T) {
	t.Parallel()
	lab := contract.Lab(t)
	h := lookupHome(t, "lg")
	lab.Rimokon(h, nil, "vol").Want(1, "", "rimokon: can't find the TV (LGwebOSTV.local); set RIMOKON_LG_HOST\n")
	if _, err := os.Stat(h.Path("lookup")); !os.IsNotExist(err) {
		t.Errorf("with no discovery, mDNS was invoked: %v", err)
	}
	on := lookupHome(t, "lg")
	// An empty value enables discovery. The test allows it only inside the lab.
	lab.Rimokon(on.With("RIMOKON_NO_DISCOVERY="), nil, "vol").Want(1, "", "rimokon: can't find the TV (LGwebOSTV.local); set RIMOKON_LG_HOST\n")
	got, err := os.ReadFile(on.Path("lookup"))
	if err != nil || string(got) != "-4 -n LGwebOSTV.local\n" {
		t.Errorf("with discovery on, lookup = %q, %v", got, err)
	}
}

func TestNoDiscovery_RefusesWakeOutsideLoopback(t *testing.T) {
	t.Parallel()
	lab := contract.Lab(t)
	h := contract.New(t)
	for _, c := range []struct{ kind, host string }{{"lg", "192.0.2.20"}, {"samsung", "192.0.2.30"}} {
		h.ConfigTOML("default = 'den'\n[tv.den]\nmac = 'aa:bb:cc:dd:ee:0f'\nkind = '" + (c.kind) + "'\nhost = '" + (c.host) + "'\n")
		r := lab.Rimokon(h, nil, "tv", "on")
		r.Want(1, "", "rimokon: not waking the TV: discovery is off ([discovery] disabled, or RIMOKON_NO_DISCOVERY), and that holds back wake packets too\n")
		if r.UDPSent != 0 {
			t.Errorf("%s sent %d UDP packets with discovery off", c.kind, r.UDPSent)
		}
	}
}

// wakeListener runs inside LoopbackLab before starting Rimokon. It binds only the
// local broadcast address and verifies the real magic packet on both ports.
func wakeListener(args []string) int {
	if len(args) != 1 || os.Getenv("RIMOKON_NO_DISCOVERY") != "1" {
		fmt.Fprintln(os.Stderr, "wake-listener requires the installed Rimokon path and discovery off")
		return 2
	}
	ports := []int{9, 7}
	var listeners []*net.UDPConn
	for _, port := range ports {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 255), Port: port})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		defer conn.Close()
		listeners = append(listeners, conn)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], "tv", "on")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	want := append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat([]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x0f}, 16)...)
	for i, conn := range listeners {
		if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		packet := make([]byte, 2048)
		n, from, err := conn.ReadFromUDP(packet)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if !from.IP.IsLoopback() || !bytes.Equal(packet[:n], want) {
			fmt.Fprintf(os.Stderr, "port %d: unexpected sender %s or bytes %x\n", ports[i], from, packet[:n])
			return 1
		}
		fmt.Printf("magic packet on port %d\n", ports[i])
	}
	return 0
}

func TestNoDiscovery_WakePacketStaysOnLoopback(t *testing.T) {
	t.Parallel()
	lab := contract.LoopbackLab(t)
	h := contract.New(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nmac = 'aa:bb:cc:dd:ee:0f'\nkind = 'lg'\nhost = '127.0.0.9'\n")
	h.Install("wake-listener")
	r := lab.Run(h, nil, "wake-listener", h.Path("install/bin/rimokon"))
	r.Want(0,
		"wake packet sent (needs TV setting: General > Devices > TV Management/Mobile TV On > Turn on via Wi-Fi)\n"+
			"magic packet on port 9\nmagic packet on port 7\n", "")
	if r.UDPSent != 2 {
		t.Errorf("sent %d UDP packets, want two loopback packets", r.UDPSent)
	}
	// With discovery enabled, Rimokon additionally attempts the broad broadcast.
	// This namespace only routes loopback: the broad broadcast must fail.
	lab.Rimokon(h.With("RIMOKON_NO_DISCOVERY="), nil, "tv", "on").
		Want(1, "", "rimokon: can't send the wake packet: [Errno 101] Network is unreachable\n")
}
