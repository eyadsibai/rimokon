package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/discover"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

const remoteRoom = "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.0.0.1'\nremote = true\n"

// tailnetRoom has a TV at a name that Tailscale gives. That alone says that it's away from home.
const tailnetRoom = "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = 'den.tail1234.ts.net'\n"

func TestRemoteRefusesBeforeServing(t *testing.T) {
	for room, conf := range map[string]string{"its setting": remoteRoom, "its name": tailnetRoom} {
		for _, args := range [][]string{{"cast", "play", "movie.mp4"}, {"screen", "mirror"}, {"on"}} {
			t.Run(room+", "+args[0], func(t *testing.T) {
				setupBox(t, conf)
				code, out, errout, _ := runRimokon(t, args...)
				if code == 0 || !strings.Contains(errout, "remote route") {
					t.Fatalf("exit %d %s %s", code, out, errout)
				}
			})
		}
	}
}

// The status says the way by the name alone, and what the TV can't do from here. The owner's word goes before
// what the name says: for a router at home that carries the tunnel, say.
func TestTheStatusSaysThatATailscaleNameIsAway(t *testing.T) {
	for setting, want := range map[string]string{"": "false tailscale", "remote = false\n": "true <nil>"} {
		setupBox(t, tailnetRoom+setting)
		settings, err := config.Settings()
		if err != nil {
			t.Fatal(err)
		}
		tv, err := config.ResolveTV("den", settings)
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		there := answeringDriver{answering{info: device.Info{Kind: "lg", Name: "den"}, status: device.Status{Power: "Active", Answered: device.Answered{Power: true}}}}
		c := &command{rimokon: &rimokon{stdout: &out, stderr: io.Discard, settings: settings}, drv: there, tv: "den", kind: "lg"}
		code := c.statusJSON(t.Context(), tv, false, false)
		v, err := jsonv.Load([]byte(out.String()))
		said := jsonv.AsObject(jsonv.AsObject(v).Get("tv"))
		if got := fmt.Sprint(said.Get("can_cast"), " ", said.Get("via")); code != 0 || err != nil || got != want {
			t.Errorf("with %q: exit %d, %v, %q, want %q", setting, code, err, got, want)
		}
	}
}

func TestRemoteSetupStaysAtOneHost(t *testing.T) {
	setupBox(t, "")
	findDevices = func(context.Context, string, io.Writer) ([]discover.Device, bool, error) {
		t.Fatal("unexpected search")
		return nil, false, nil
	}
	code, _, errout, _ := runRimokon(t, "setup", "--remote", "127.0.0.1", "--kind", "lg")
	if code == 0 || !strings.Contains(errout, "couldn't connect to 127.0.0.1") || configNow(t) != "" {
		t.Fatalf("exit %d %s %s", code, errout, configNow(t))
	}
}

// A kind that has no port to try can't be named by hand, and isn't among those to choose from.
func TestRemoteSetupOffersTheKindsItTakes(t *testing.T) {
	for _, kind := range []string{"dlna", "cec", "toaster"} {
		setupBox(t, "")
		code, _, errout, _ := runRimokon(t, "setup", "127.0.0.1", "--kind", kind)
		if code == 0 || !strings.Contains(errout, "choose a network TV kind from: ") || !strings.Contains(errout, "roku, samsung. ") ||
			strings.Contains(errout, "dlna") || strings.Contains(errout, "cec") {
			t.Errorf("%s: exit %d %s", kind, code, errout)
		}
	}
}

func TestRemoteSetupNameNeverReusesAnotherDevice(t *testing.T) {
	setupBox(t, remoteRoom)
	code, _, stderr, _ := runRimokon(t, "setup", "--remote", "den.tail.example", "--kind", "lg", "--name", "den")
	if code == 0 || !strings.Contains(stderr, "another device") || configNow(t) != remoteRoom {
		t.Fatalf("exit %d %s", code, stderr)
	}
}

func TestRemoteControlUsesOnlyItsHost(t *testing.T) {
	setupBox(t, remoteRoom)
	code, out, stderr, _ := runRimokon(t, "tv", "host")
	if code != 0 || strings.TrimSpace(out) != "127.0.0.1" {
		t.Fatalf("host = %d %q %s", code, out, stderr)
	}
}

func TestRemoteNames(t *testing.T) {
	for _, tc := range []struct {
		host string
		ok   bool
	}{{"tv", true}, {"tv.example", true}, {"tv.local", false}, {"--flag", false}, {"tv:111", false}, {"a/path", false}, {"bad,good", false}, {"bad..name", false}, {"127.0.0.1", true}, {"::1", true}, {"224.0.0.1", false}} {
		if validEndpoint(tc.host) != tc.ok {
			t.Errorf("host %q", tc.host)
		}
	}
}

func TestRemoteOffStillWorks(t *testing.T) {
	setupBox(t, remoteRoom)
	code, _, errout, _ := runRimokon(t, "screen", "off")
	if strings.Contains(errout, "remote route") {
		t.Fatalf("exit %d %s", code, errout)
	}
}

func TestRemoteSetupNeverPairsAnotherHost(t *testing.T) {
	setupBox(t, "")
	t.Setenv("RIMOKON_LG_HOST", "127.0.0.1")
	code, _, stderr, _ := runRimokon(t, "setup", "--remote", "den.ts.example", "--kind", "lg")
	if code == 0 || !strings.Contains(stderr, "override") || configNow(t) != "" {
		t.Fatalf("exit %d %s", code, stderr)
	}
}

func TestRemoteOwnerChoiceRoundTrip(t *testing.T) {
	for _, tc := range []struct{ line, choice string }{
		{"", ""}, {"remote=true", "1"}, {"remote=false", "0"},
	} {
		setupBox(t, "default='den'\n[tv.den]\nkind='lg'\nhost='127.0.0.1'\n"+tc.line+"\n")
		s, err := config.Settings()
		if err != nil {
			t.Fatal(err)
		}
		tv, err := config.ResolveTV("den", s)
		if err != nil || tv.Value("remote") != tc.choice {
			t.Fatal("explicit false disappeared", tc.line, tv, err)
		}
		t.Setenv(route.Selected, "")
		t.Setenv(route.Local, "")
		(&rimokon{}).exportSelection(tv)
		if (os.Getenv(route.Local) != "") != (tc.choice == "0") || route.Marked("127.0.0.1") != (tc.choice == "1") {
			t.Errorf("lost route selection for %q", tc.line)
		}
	}
}

func TestRemoteOwnAppIsAnExceptionAtCLIToo(t *testing.T) {
	setupBox(t, "default='den'\n[tv.den]\nkind='chromecast'\nhost='127.0.0.1'\nremote=true\n")
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{{"cast", "https://youtu.be/dQw4w9WgXcQ"}, {"cast", "add", "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}, {"cast", "play", "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}, {"tv", "cast", "https://youtu.be/dQw4w9WgXcQ"}} {
		_, _, stderr, _ := runRimokon(t, args...)
		if strings.Contains(stderr, "remote route") {
			t.Fatal("rejected the TV's own app", args)
		}
	}
}
