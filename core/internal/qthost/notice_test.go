//go:build linux

package qthost

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
)

// Nobody reads what the app in the background writes. A window that's gone by an error of Qt's is told of in a notice,
// and the log says how it went. One that had said goodbye was closed already, whatever Qt does after that.
func TestAWindowThatIsGoneIsSaidOnTheDesktop(t *testing.T) {
	bus := dbustest.Start(t, filepath.Join(t.TempDir(), "bus"), false)
	conn, err := dbus.Dial(bus.Address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	said := make(chan string, 10)
	conn.Handle(func(m *dbus.Message) {
		if m.Type == dbus.TypeCall && m.Member == "Notify" && len(m.Body) == 8 {
			said <- m.Body[3].(string) + ": " + m.Body[4].(string)
			conn.Reply(m, "u", uint32(1))
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := conn.RequestName(ctx, "org.freedesktop.Notifications", 0); err != nil {
		t.Fatal(err)
	}
	const notice = "A window of Rimokon's closed by an error: Open it again. To see what happened, run this in a terminal: rimokon logs"
	for _, tc := range []struct{ how, notice, log string }{
		{"fail", notice, "the window ended by an error (exit status 7)"},
		{"fall", notice, "the window ended by an error (signal: killed)"},
		{"fail late", "", "the window ended by an error (exit status 7)"},
		{"quit", "", ""},
	} {
		t.Run(tc.how, func(t *testing.T) {
			h := newHome(t, "")
			t.Setenv("DBUS_SESSION_BUS_ADDRESS", bus.Address)
			h.open()
			h.ask(tc.how)
			until(t, "end of the app", func() bool { code, _, _ := h.ask("state"); return code == noCopy })
			got := ""
			for len(said) > 0 {
				got += <-said
			}
			if got != tc.notice {
				t.Errorf("the notice: %q, not %q", got, tc.notice)
			}
			if log := h.log(); !strings.Contains(log, tc.log) || tc.log == "" && log != "" {
				t.Errorf("in the log: %q, not %q", log, tc.log)
			}
		})
	}
}
