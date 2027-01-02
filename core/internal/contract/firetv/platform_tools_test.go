//go:build linux

package firetv

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	sim "github.com/eyadsibai/rimokon/core/internal/sim/firetv"
)

// Actual platform-tools interoperability is an explicit opt-in. The ordinary
// independent wire tests require only Go. This starts a dedicated foreground
// daemon in the verified test namespace on a private loopback port, with a
// synthetic USB restriction and newly generated keys in its scratch HOME.
func TestActualADBWithFireTV(t *testing.T) {
	if os.Getenv("RIMOKON_TEST_FIRETV_ADB_REAL") != "1" {
		t.Skip("set RIMOKON_TEST_FIRETV_ADB_REAL=1 to exercise installed platform-tools")
	}
	if !contract.E2ENetwork() {
		t.Fatal("actual adb requires a verified private loopback namespace")
	}
	exe, err := exec.LookPath("adb")
	if err != nil {
		t.Fatal("explicit adb proof needs platform-tools")
	}
	home := t.TempDir()
	reservation, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer reservation.Close()
	port := strconv.Itoa(reservation.Addr().(*net.TCPAddr).Port)
	endpoint := "tcp:127.0.0.1:" + port
	env := []string{
		"HOME=" + home, "ANDROID_USER_HOME=" + filepath.Join(home, ".android"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"PATH=" + os.Getenv("PATH"), "ADB_VENDOR_KEYS=" + filepath.Join(home, "fixture-key"),
		"ADB_SERVER_SOCKET=" + endpoint, "ADB_MDNS=0", "ADB_MDNS_AUTO_CONNECT=none",
		"ADB_LOCAL_TRANSPORT_MAX_PORT=0", "ADB_USB=0", "ADB_LIBUSB=0", "RIMOKON_NO_DISCOVERY=1",
	}
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, exe, args...)
		c.Env = env
		c.Dir = home
		return c
	}
	keyCtx, keyCancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer keyCancel()
	if out, err := command(keyCtx, "keygen", filepath.Join(home, "fixture-key")).CombinedOutput(); err != nil {
		t.Fatalf("scratch adb keygen: %v (%d output bytes)", err, len(out))
	}
	log, err := os.OpenFile(filepath.Join(home, "daemon.log"), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Socket activation passes the already bound listener to adb on FD 3.
	// No close-then-rebind gap and no reliance on adb's default listen address.
	listenerFD, err := reservation.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer listenerFD.Close()
	daemon := command(ctx, "-L", "acceptfd:3", "--one-device", "rimokon-firetv-contract-no-usb-device", "server", "nodaemon")
	daemon.ExtraFiles = []*os.File{listenerFD}
	daemon.Stdout, daemon.Stderr = log, log
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	reservation.Close()
	listenerFD.Close()
	done := make(chan struct{})
	go func() { daemon.Wait(); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	end := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-done:
			t.Fatal("private adb daemon exited before readiness")
		default:
		}
		c, e := net.DialTimeout("tcp4", "127.0.0.1:"+port, 100*time.Millisecond)
		if e == nil {
			c.Close()
			break
		}
		if time.Now().After(end) {
			t.Fatal("private adb daemon did not listen")
		}
		time.Sleep(20 * time.Millisecond)
	}
	run := func(args ...string) ([]byte, error) {
		select {
		case <-done:
			return nil, fmt.Errorf("private adb daemon exited")
		default:
		}
		runCtx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		return command(runCtx, append([]string{"-H", "127.0.0.1", "-P", port}, args...)...).Output()
	}
	want := func(args ...string) []byte {
		t.Helper()
		out, e := run(args...)
		if e != nil {
			t.Fatalf("private adb %s: %v", args[0], e)
		}
		return out
	}
	tv := startTV(t, map[string]any{"volume": 15, "kind": "set", "max_volume": 30})
	connectDone := make(chan error, 1)
	go func() { _, e := run("connect", tv.Addr()); connectDone <- e }()
	waitState(t, "real adb authorization prompt", func() bool { return tv.State().Prompts > 0 })
	out := want("devices")
	if !bytes.Contains(out, []byte("unauthorized")) {
		t.Fatalf("expected unauthorized device before approval, got %q", out)
	}
	set(t, tv, map[string]any{"prompt": sim.Allowed})
	select {
	case err := <-connectDone:
		if err != nil {
			t.Fatal("adb connect failed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("private adb connect did not settle")
	}
	waitState(t, "real adb transport authorized", func() bool {
		out, e := run("-s", tv.Addr(), "get-state")
		return e == nil && strings.TrimSpace(string(out)) == "device"
	})
	serial := []string{"-s", tv.Addr()}
	got := want(append(slices.Clone(serial), "shell", "getprop ro.product.manufacturer")...)
	if string(got) != "Amazon\n" {
		t.Fatalf("manufacturer %q", got)
	}
	want(append(slices.Clone(serial), "shell", "input keyevent KEYCODE_DPAD_RIGHT 24 25")...)
	want(append(slices.Clone(serial), "shell", "monkey -p com.netflix.ninja -c android.intent.category.LEANBACK_LAUNCHER --pct-syskeys 0 1")...)
	if got := want(append(slices.Clone(serial), "shell", "dumpsys activity activities")...); !bytes.Contains(got, []byte("com.netflix.ninja/")) {
		t.Fatal("real adb did not report the launched app")
	}
	want(append(slices.Clone(serial), "shell", "input text "+textfmt.ShellQuote("hello%sworld's"))...)
	link := "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=10"
	want(append(slices.Clone(serial), "shell", "am start -a android.intent.action.VIEW -d "+textfmt.ShellQuote(link)+" -p com.amazon.firetv.youtube")...)
	if got := want(append(slices.Clone(serial), "shell", "dumpsys power")...); !bytes.Contains(got, []byte("mWakefulness=Awake")) {
		t.Fatal("real adb did not report the TV's power")
	}
	if _, err := png.Decode(bytes.NewReader(want(append(slices.Clone(serial), "exec-out", "screencap -p")...))); err != nil {
		t.Fatalf("actual adb screenshot: %v", err)
	}
	if st := tv.State(); st.App != "com.amazon.firetv.youtube" || st.Text != "hello world's" || st.VideoURL != link || st.Volume != 15 || !slices.Equal(st.Keys, []int{22, 24, 25}) {
		t.Fatalf("actual adb effects %+v", st)
	}
	want("disconnect", tv.Addr())
	waitState(t, "old link gone", func() bool { return tv.State().Open == 0 })
	set(t, tv, map[string]any{"prompt": sim.Ignored})
	want("connect", tv.Addr())
	waitState(t, "saved key reconnect", func() bool { return tv.State().Authenticated == 2 })
	if got := tv.State(); got.Prompts != 1 || got.Paired != 1 {
		t.Fatalf("unexpected replacement pairing: %+v", got)
	}
}
