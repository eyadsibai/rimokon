//go:build linux

package linuxapp

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
	"github.com/eyadsibai/rimokon/core/internal/shared/dbus/dbustest"
)

// A window that doesn't open says why on stderr. From the desktop's menu or a key nobody reads that, and a click did
// nothing at all. Then there's a notice (#162).
func TestAWindowThatDoesNotOpenIsSaidOnTheDesktop(t *testing.T) {
	contract.Need(t, dbustest.Daemon() != "", "no dbus-daemon, for a session bus of the test's own")
	h := appHome(t)
	bus := dbustest.Start(t, h.Path("run/bus"), os.Getenv("RIMOKON_CONTRACT_STRICT") != "")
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
	if _, err := conn.RequestName(context.Background(), "org.freedesktop.Notifications", 4); err != nil {
		t.Fatal(err)
	}
	for command, want := range map[string]string{
		"remote --window 2>/dev/null":            "Rimokon's remote window didn't open: To see why, and what to do, run this in a terminal: rimokon remote --window",
		"cast --window --toggle >/dev/null 2>&1": "Rimokon's cast window didn't open: To see why, and what to do, run this in a terminal: rimokon cast --window",
		"palette 2>&-":                           "Rimokon's palette window didn't open: To see why, and what to do, run this in a terminal: rimokon palette",
		"remote --window":                        "", // it's read
		"remote --window 2>log":                  "",
		"remote --window --check 2>/dev/null":    "", // a script's question
	} {
		if run := h.Script("rimokon " + command).Wait(); run.Code != 4 {
			t.Errorf("%s: exit %d, %s", command, run.Code, run.Err)
		}
		got := ""
		for len(said) > 0 {
			got += <-said
		}
		if got != want {
			t.Errorf("%s: %q, not %q", command, got, want)
		}
	}
	// A desktop that shows none, or doesn't answer, holds nothing up for long
	conn.ReleaseName(context.Background(), "org.freedesktop.Notifications")
	if run := h.Script("rimokon remote --window 2>/dev/null").Wait(); run.Code != 4 || strings.TrimSpace(run.Out+run.Err) != "" {
		t.Errorf("without notices: exit %d, %q %q", run.Code, run.Out, run.Err)
	}
}
