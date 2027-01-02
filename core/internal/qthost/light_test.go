//go:build linux

package qthost

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
)

// fakePortal answers for the desktop's settings, as colours_test.go's in contract/linuxapp does, which Qt asks too.
// silent: it takes the question and says nothing.
func fakePortal(t *testing.T, bus *dbustest.Bus, value uint32, silent bool) *dbus.Conn {
	t.Helper()
	conn, err := dbus.Dial(bus.Address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.Handle(func(m *dbus.Message) {
		if m.Type == dbus.TypeCall && m.Member == "Read" && !silent {
			inner := dbus.Variant{Sig: "u", Value: value}
			conn.Reply(m, "v", dbus.Variant{Sig: "v", Value: inner})
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := conn.RequestName(ctx, portal, 0); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestTheDesktopsLightIsFollowed(t *testing.T) {
	bus := dbustest.Start(t, filepath.Join(t.TempDir(), "bus"), false)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", bus.Address)
	portalConn := fakePortal(t, bus, 2, false)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	light := followLight(ctx)
	set := func(name string, value uint32) {
		if err := portalConn.Emit(portalPath, settings, "SettingChanged", "ssv", appearance, name, dbus.Variant{Sig: "u", Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	if !<-light {
		t.Fatal("it isn't light")
	}
	set("accent-color", 1)
	set(scheme, 2) // no change
	set(scheme, 1)
	if <-light {
		t.Error("still light")
	}
	set(scheme, 0)
	set(scheme, 2)
	if !<-light {
		t.Error("not light again")
	}
	stop()
	if _, more := <-light; more {
		t.Error("it goes on after the end")
	}
}

// Without an answer it's dark, and the windows wait a second for it at most.
func TestWithoutThePortalItIsDark(t *testing.T) {
	bus := dbustest.Start(t, filepath.Join(t.TempDir(), "bus"), false)
	for _, how := range []string{"no bus", "no portal", "a silent portal"} {
		t.Run(how, func(t *testing.T) {
			t.Setenv("DBUS_SESSION_BUS_ADDRESS", bus.Address)
			switch how {
			case "no bus":
				t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "nothing"))
			case "a silent portal":
				fakePortal(t, bus, 2, true)
			}
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			start := time.Now()
			if <-followLight(ctx) {
				t.Error("it's light")
			}
			if took := time.Since(start); took > portalWait+5*time.Second {
				t.Errorf("after %s", took)
			}
		})
	}
}

func TestASettingsNumber(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  uint32
		ok    bool
	}{
		{uint32(2), 2, true}, {dbus.Variant{Sig: "u", Value: uint32(1)}, 1, true},
		{dbus.Variant{Sig: "v", Value: dbus.Variant{Sig: "u", Value: uint32(2)}}, 2, true},
		{"2", 0, false}, {nil, 0, false}, {dbus.Variant{Sig: "s", Value: "2"}, 0, false},
	} {
		if got, ok := number(tc.value); got != tc.want || ok != tc.ok {
			t.Errorf("%v: %d, %t", tc.value, got, ok)
		}
	}
}
