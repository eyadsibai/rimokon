package discover

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestKnock(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(l.Addr().String())
	if !Knock(host, port, time.Second) {
		t.Error("a listening port doesn't answer")
	}
	l.Close()
	if Knock(host, port, time.Second) {
		t.Error("a closed port answers")
	}
}

// stub puts a script called name on a PATH of its own.
func stub(t *testing.T, name, script string) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestMACFromTheNeighbourTable(t *testing.T) {
	stub(t, "ip", "echo '127.0.0.2 dev lo lladdr AA:bb:cc:dd:ee:0f REACHABLE'\n")
	if got := MAC("127.0.0.2"); got != "aa:bb:cc:dd:ee:0f" {
		t.Errorf("ip neigh: %q", got)
	}
	stub(t, "arp", "echo '? (127.0.0.2) at a:b:c:d:e:f on lo ifscope [ethernet]'\n")
	if got := MAC("127.0.0.2"); got != "0a:0b:0c:0d:0e:0f" {
		t.Errorf("arp -n: %q", got)
	}
	stub(t, "ip", "exit 1\n")
	if got := MAC("127.0.0.2"); got != "" {
		t.Errorf("nothing known: %q", got)
	}
}

// A Mac's arp has IPv4 addresses alone, and its ndp has the others. The rows are as Apple's ndp.c (network_cmds)
// prints them: without leading zeros, and "(incomplete)" for a device that hasn't answered yet.
func TestMACOfAnIPv6AddressOnAMac(t *testing.T) {
	const heading = "Neighbor                                Linklayer Address  Netif Expire    St Flgs Prbs\n"
	for _, c := range []struct{ name, host, rows, want string }{
		{"a TV", "fe80::2%lo", heading + "fe80::2%lo                              2:0:a:1b:ff:3         lo 23h59m58s S  \n", "02:00:0a:1b:ff:03"},
		{"a long address", "2001:db8:1111:2222:3333:4444:5555:6666", heading +
			"2001:db8:1111:2222:3333:4444:5555:6666  a8:bb:cc:dd:ee:ff    en0 4s        R  R\n", "a8:bb:cc:dd:ee:ff"},
		{"no answer yet", "2001:db8::2", heading + "2001:db8::2                             (incomplete)         en0 1s        I      1\n", ""},
		{"nobody", "2001:db8::2", heading + "2001:db8::2 (2001:db8::2) -- no entry\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			stub(t, "ndp", "[ \"$*\" = '-n "+c.host+"' ] && printf %s '"+c.rows+"'\n")
			if got := MAC(c.host); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
	stub(t, "ndp", "printf %s '"+heading+"127.0.0.2 2:0:a:1b:ff:3 lo permanent R\n'\n")
	if got := MAC("127.0.0.2"); got != "" {
		t.Errorf("ndp was asked for an IPv4 address: %q", got)
	}
	stub(t, "arp", "echo '? (2001:db8::2) at a:b:c:d:e:f on lo ifscope [ethernet]'\n") // it'd look the address up as a name
	if got := MAC("2001:db8::2"); got != "" {
		t.Errorf("arp was asked for an IPv6 address: %q", got)
	}
}

// loopbackInterface is this computer's loopback interface.
func loopbackInterface(t *testing.T) net.Interface {
	all, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(i net.Interface) bool { return i.Flags&net.FlagLoopback != 0 })
	if i < 0 {
		t.Fatal("no loopback interface")
	}
	return all[i]
}

// A laptop that's on Wi-Fi and a cable has an address in the table twice, and one of them may be from long ago.
// The one on the interface that connections to the address use is who answers them.
func TestMACOnTheInterfaceInUse(t *testing.T) {
	toolsOnly(t)
	const used, old = "02:00:00:00:00:01", "02:00:00:00:00:02"
	lo := loopbackInterface(t).Name
	for tool, c := range map[string]struct{ host, row string }{
		"ip":  {"127.0.0.2", "127.0.0.2 dev %[1]s lladdr %[2]s REACHABLE\n"},
		"arp": {"127.0.0.2", "? (127.0.0.2) at %[2]s on %[1]s ifscope [ethernet]\n"},
		"ndp": {"::1", "::1 %[2]s %[1]s permanent R\n"},
	} {
		t.Run(tool, func(t *testing.T) {
			if here, err := net.ListenPacket("udp", net.JoinHostPort(c.host, "0")); err == nil {
				here.Close()
			} else if tool == "ndp" {
				t.Skip("this computer has no IPv6")
			}
			here, elsewhere := fmt.Sprintf(c.row, lo, used), fmt.Sprintf(c.row, "other0", old)
			for rows, want := range map[string]string{here + elsewhere: used, elsewhere + here: used, elsewhere: old,
				elsewhere + fmt.Sprintf(c.row, "other1", used): old} {
				stub(t, tool, "printf %s '"+rows+"'\n")
				if got := MAC(c.host); got != want {
					t.Errorf("%q, want %q of\n%s", got, want, rows)
				}
			}
		})
	}
}

func TestMACFromExternalNeighbourRows(t *testing.T) {
	for _, c := range []struct {
		name, row, want string
	}{
		{"reachable", "lladdr 02:00:0A:1B:FF:03 REACHABLE", "02:00:0a:1b:ff:03"},
		{"stale", "lladdr 02:00:0a:1b:ff:03 STALE", "02:00:0a:1b:ff:03"},
		{"failed", "lladdr 02:00:0a:1b:ff:03 FAILED", ""},
		{"incomplete", "lladdr 02:00:0a:1b:ff:03 INCOMPLETE", ""},
		{"none", "lladdr 02:00:0a:1b:ff:03 NONE", ""},
		{"missing", "INCOMPLETE", ""},
		{"malformed", "lladdr 02::00::0a:1b:ff:03 REACHABLE", ""},
		{"extra octets", "lladdr 02:00:0a:1b:ff:03:04:05 REACHABLE", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			stub(t, "ip", "echo '127.0.0.2 dev lo "+c.row+"'\n")
			if got := MAC("127.0.0.2"); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestMDNSThroughAvahi(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "0") // avahi-resolve is the stub below: nothing goes out
	stub(t, "avahi-resolve", "echo 'LGwebOSTV.local\t192.168.1.20'\n")
	if got := MDNS(t.Context(), "LGwebOSTV.local"); got != "192.168.1.20" {
		t.Errorf("found %q", got)
	}
	stub(t, "avahi-resolve", "exit 1\n")
	if got := MDNS(t.Context(), "LGwebOSTV.local"); got != "" {
		t.Errorf("found %q in nothing", got)
	}
}

func TestSameMAC(t *testing.T) {
	if !SameMAC("AA-BB-CC-DD-EE-0F", "aa:bb:cc:dd:ee:0f") || SameMAC("", "") || SameMAC("aa", "ab") {
		t.Error("SameMAC")
	}
}

func TestOffByDefaultInTests(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "") // so it's put back after the test
	os.Unsetenv("RIMOKON_NO_DISCOVERY")
	if !Off() {
		t.Error("a go test binary without RIMOKON_NO_DISCOVERY must have discovery off")
	}
	// In a test binary only an explicit "0" turns discovery back on: an empty value doesn't
	for v, want := range map[string]bool{"1": true, "yes": true, "": true, "0": false} {
		t.Setenv("RIMOKON_NO_DISCOVERY", v)
		if Off() != want {
			t.Errorf("RIMOKON_NO_DISCOVERY=%q: Off() = %v", v, !want)
		}
	}
}

func TestAllowedOnlyLoopbackWhenOff(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "1")
	for addr, want := range map[string]bool{"127.0.0.1": true, "127.4.5.255": true, "::1": true,
		"255.255.255.255": false, "192.168.1.255": false, "10.0.0.2": false, "tv.local": false, "": false} {
		if Allowed(addr) != want {
			t.Errorf("Allowed(%q) = %v", addr, !want)
		}
	}
	t.Setenv("RIMOKON_NO_DISCOVERY", "0")
	if !Allowed("255.255.255.255") {
		t.Error("with discovery on, a broadcast is allowed")
	}
}

// What runs while nobody is there searches for nothing, and a wake packet still goes by the person's own choice.
func TestNobodyThere(t *testing.T) {
	const network = "192.0.2.255"
	for _, own := range []string{"0", "1"} {
		t.Setenv("RIMOKON_NO_DISCOVERY", own)
		back := NobodyThere()
		again := NobodyThere()
		again()
		if !Off() || Allowed(network) || !Unattended() || WakeAllowed(network) != (own == "0") || Disabled() != (own == "1") {
			t.Errorf("RIMOKON_NO_DISCOVERY=%s: off %v, a search %v, unattended %v, a wake packet %v", own, Off(), Allowed(network), Unattended(), WakeAllowed(network))
		}
		back()
		if Unattended() || Off() != (own == "1") {
			t.Errorf("RIMOKON_NO_DISCOVERY=%s, afterwards: unattended %v, off %v", own, Unattended(), Off())
		}
	}
}

func TestMDNSAsksNothingWhenOff(t *testing.T) {
	t.Setenv("RIMOKON_NO_DISCOVERY", "1")
	marker := filepath.Join(t.TempDir(), "asked")
	t.Setenv("MARKER", marker) // a builtin writes it: the stub's PATH has nothing else
	stub(t, "avahi-resolve", ": > \"$MARKER\"; echo 'LGwebOSTV.local\t192.0.2.20'\n")
	if got := MDNS(t.Context(), "LGwebOSTV.local"); got != "" {
		t.Errorf("found %q with discovery off", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("avahi-resolve ran with discovery off")
	}
	// The stub does leave its mark when it runs, so the check above can't pass vacuously
	t.Setenv("RIMOKON_NO_DISCOVERY", "0")
	if got := MDNS(t.Context(), "LGwebOSTV.local"); got != "192.0.2.20" {
		t.Errorf("with discovery on: %q", got)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("the stub left no mark when it ran")
	}
}
