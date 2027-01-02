package route

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRoutes(t *testing.T) {
	for _, c := range []struct{ iface, dst, source, want string }{
		{"en0", "192.0.2.4", "192.0.2.5", "direct"},
		{"tailscale0", "192.0.2.4", "100.64.0.1", "tailscale"},
		{"tailscale0", "100.64.0.3", "100.64.0.1", "tailscale"},
		{"wg0", "192.0.2.4", "100.64.0.1", "routed"},
		// A Mac calls every tunnel utun. What tells Tailscale's from its own services' and other VPNs' is an address that
		// Tailscale gives: the TV's, or for a TV behind a computer at home, this one's in the tunnel
		{"utun2", "100.64.0.3", "100.64.0.1", "tailscale"},
		{"utun2", "fd7a:115c:a1e0::3", "fd7a:115c:a1e0::1", "tailscale"},
		{"utun2", "192.0.2.4", "100.64.0.1", "tailscale"},
		{"utun2", "fd00::4", "fd7a:115c:a1e0::1", "tailscale"},
		{"utun2", "100.64.0.3", "192.0.2.5", "tailscale"},
		{"utun2", "192.0.2.4", "192.0.2.5", "unknown"},
		{"utun2", "fd00::4", "fd00::5", "unknown"},
		{"utun2", "100.63.255.255", "100.128.0.0", "unknown"}, // just outside
		{"utun2", "fd7a:115c:a1e1::3", "fd7a:115c:a1df::1", "unknown"},
		{"en0", "192.0.2.4", "100.64.0.1", "unknown"},
		{"en0", "100.64.0.3", "100.64.0.1", "direct"},
	} {
		dest, src := netip.MustParseAddr(c.dst), netip.MustParseAddr(c.source)
		got := classify(dest, src, []link{{"tailscale2", netip.MustParsePrefix("127.0.0.1/8")}, {c.iface, netip.PrefixFrom(src, 24)}})
		if string(got) != c.want {
			t.Errorf("%s via %s = %v, want %s", c.dst, c.iface, got, c.want)
		}
	}
	if classify(netip.Addr{}, netip.Addr{}, nil) != Unknown {
		t.Fatal("missing route classified")
	}
}

// A name that Tailscale gives says it by itself: nothing is looked up for that, on no system. What the owner says
// still goes before it.
func TestTailscaleNames(t *testing.T) {
	saved := inspect
	defer func() { inspect = saved }()
	inspect = func(a netip.Addr) Path { t.Errorf("looked up as %v", a); return Unknown }
	t.Setenv(Selected, "")
	t.Setenv(Local, "")
	for host, want := range map[string]Path{
		"tv.tail1234.ts.net": Tailscale, "TV.Tail1234.TS.net.": Tailscale, "a.b.c.ts.net": Tailscale,
		"ts.net": Unknown, ".ts.net": Unknown, "tv.ts.net.example": Unknown, "tvts.net": Unknown, "tv.nots.net": Unknown, "tv": Unknown, "tv.lan": Unknown,
	} {
		if got := To(host, ""); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
		if got := Remote(host); got != (want == Tailscale) {
			t.Errorf("%s: remote: %v", host, got)
		}
		if To(host, "0") != Direct || To(host, "1") != Routed {
			t.Errorf("%s: what the owner says is lost", host)
		}
	}
	const host = "tv.tail1234.ts.net"
	t.Setenv(Local, host)
	if Remote(host) {
		t.Error("remote = false is lost")
	}
}

func TestRecheck(t *testing.T) {
	saved := inspect
	defer func() { inspect = saved }()
	calls := 0
	inspect = func(netip.Addr) Path {
		calls++
		if calls == 1 {
			return Direct
		}
		return Routed
	}
	if To("192.0.2.20", "") != Direct || To("192.0.2.20", "") != Routed {
		t.Fatal("stale route")
	}
	if To("tv.home.arpa", "1") != Routed || To("tv.example", "") != Unknown {
		t.Fatal("hostname policy")
	}
	if calls != 2 {
		t.Fatal("extra lookups")
	}
}

func TestRemoteWakeRelay(t *testing.T) {
	args, err := wakeArgs("home-box", "den")
	if err != nil || strings.Join(args, " ") != "-T -o BatchMode=yes -o StrictHostKeyChecking=yes -o ClearAllForwardings=yes -o ForwardAgent=no -o ConnectTimeout=10 -- home-box rimokon -t '=den' on" {
		t.Fatalf("%v %v", args, err)
	}
	// ssh hands the words to the login shell there, and zsh, a Mac's, takes =den for a command's path
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rimokon"), []byte("#!/bin/sh\nprintf '<%s>' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{"sh", "bash", "zsh"} {
		path, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		there := exec.Command(path, "-c", strings.Join(args[slices.Index(args, "rimokon"):], " "))
		there.Env = []string{"HOME=" + dir, "PATH=" + dir + ":/usr/bin:/bin"}
		if out, err := there.Output(); err != nil || string(out) != "<-t><=den><on>" {
			t.Errorf("%s ran it as %q (%v)", shell, out, err)
		}
	}
	for _, word := range []string{"", "-V", "a b", "a;date", "$(id)", "x\nwhoami", "user@place"} {
		if _, err := wakeArgs(word, "den"); err == nil {
			t.Fatalf("accepted bad alias %q", word)
		}
		if _, err := wakeArgs("home", word); err == nil {
			t.Fatalf("accepted bad name %q", word)
		}
	}
}

func TestRemoteRelayRefusal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	refused := func() string {
		t.Helper()
		err := Wake(context.Background(), "home", "den")
		if err == nil {
			t.Fatal("the relay refused, and it went well")
		}
		return err.Error()
	}
	if said := refused(); !strings.Contains(said, "no ssh on this computer") {
		t.Errorf("with no ssh: %q", said)
	}
	for code, why := range map[string]string{
		"255": "couldn't reach the wake relay", // ssh's own failures
		"127": "no rimokon command",            // the shell there
		"1":   "Run rimokon -t den on there",   // rimokon there
		"2":   "Run rimokon -t den on there",
	} {
		if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\necho \"$@\" > \"$HOME/seen\"\necho private-details >&2\nexit "+code+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if said := refused(); !strings.Contains(said, why) || strings.Contains(said, "private-details") {
			t.Errorf("exit %s: %q", code, said)
		}
		got, readerr := os.ReadFile(filepath.Join(dir, "seen"))
		if readerr != nil || !strings.HasSuffix(string(got), "-- home rimokon -t '=den' on\n") {
			t.Fatalf("ssh: %s %v", got, readerr)
		}
	}
}

func BenchmarkHomeRoute(b *testing.B) {
	for b.Loop() {
		To("127.0.0.1", "")
	}
}

func TestDiscoveryExcludesTunnels(t *testing.T) {
	if !Tunnel("tailscale0") || !Tunnel("wg0") || Tunnel("en0") {
		t.Fatal("discovery policy")
	}
}

func TestNumericOnLoopback(t *testing.T) {
	if To("127.0.0.1", "") != Direct {
		t.Fatal("wrong local route")
	}
}

func TestRemoteOwnerOverrideDoesNotLeakToAnotherHost(t *testing.T) {
	saved := inspect
	defer func() { inspect = saved }()
	for _, guess := range []Path{Routed, Tailscale} {
		inspect = func(netip.Addr) Path { return guess }
		t.Setenv(Selected, "")
		t.Setenv(Local, "192.0.2.12")
		if To("192.0.2.12", "1") != Routed || To("192.0.2.12", "") != guess || To("192.0.2.12", "0") != Direct {
			t.Fatal("owner choice lost", guess)
		}
		if Remote("192.0.2.12") {
			t.Error("router's home exception lost", guess)
		}
		if !Remote("192.0.2.13") {
			t.Error("exception escaped to another TV")
		}
	}
	if !strings.Contains(ErrMedia.Error(), "remote = false") {
		t.Error("no way out of a wrong route guess")
	}
}
