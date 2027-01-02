//go:build linux || darwin

// Package logind is a stand-in for systemd's logind on a test's own bus (dbustest), as far as sleep goes,
// and for systemd-inhibit (Inhibit, one of a suite's Programs). Test-only.
//
// As logind(8), org.freedesktop.login1(5) and systemd-inhibit(1) have it: it says PrepareForSleep(true),
// waits for the programs that hold a "delay" lock for sleep, for 5 s at most, sleeps, and says
// PrepareForSleep(false) when it's awake again. A lock is held for as long as the program runs that
// systemd-inhibit was given.
package logind

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

const (
	service  = "org.freedesktop.login1"
	path     = dbus.ObjectPath("/org/freedesktop/login1")
	manager  = service + ".Manager"
	longest  = 5 * time.Second // InhibitDelayMaxSec
	holdLock = "StandInHolds"  // Inhibit's, in place of the real Inhibit and the file it hands over
)

// Sim is a running stand-in.
type Sim struct {
	conn  *dbus.Conn
	mu    sync.Mutex
	locks map[string]string // who holds one, and what for
}

// Start puts one on the bus at address.
func Start(address string) (*Sim, error) {
	conn, err := dbus.Dial(address)
	if err != nil {
		return nil, err
	}
	s := &Sim{conn: conn, locks: map[string]string{}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn.Handle(s.handle)
	err = conn.AddMatch(ctx, "type='signal',sender='org.freedesktop.DBus',member='NameOwnerChanged',arg2=''")
	if err == nil {
		_, err = conn.RequestName(ctx, service, dbus.NameDoNotQueue)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

// Close takes it off the bus.
func (s *Sim) Close() { s.conn.Close() }

func (s *Sim) handle(m *dbus.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case m.Type == dbus.TypeSignal:
		gone, _ := m.Body[0].(string)
		delete(s.locks, gone)
	case m.Member == holdLock:
		s.locks[m.Sender], _ = m.Body[0].(string)
		s.conn.Reply(m, "")
	default:
		s.conn.ReplyError(m, "org.freedesktop.DBus.Error.UnknownMethod", "a stand-in")
	}
}

// Locks are what the locks are held for, as systemd-inhibit was told.
func (s *Sim) Locks() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []string
	for _, l := range s.locks {
		all = append(all, l)
	}
	slices.Sort(all)
	return all
}

// Sleep has the computer sleep. asleep is done once nobody holds it up any more.
func (s *Sim) Sleep(asleep func()) error {
	if err := s.conn.Emit(path, manager, "PrepareForSleep", "b", true); err != nil {
		return err
	}
	for end := time.Now().Add(longest); len(s.Locks()) > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	asleep()
	return s.conn.Emit(path, manager, "PrepareForSleep", "b", false)
}

// Inhibit is systemd-inhibit: it holds a lock while the program it's given runs.
func Inhibit(args []string) int {
	split := slices.IndexFunc(args, func(a string) bool { return !strings.HasPrefix(a, "--") })
	if split < 0 {
		fmt.Fprintln(os.Stderr, "Missing argument, command line to execute.")
		return 1
	}
	conn, err := dbus.System()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to connect to system scope bus via local transport: No such file or directory")
		return 1
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := conn.Call(ctx, service, path, manager, holdLock, "s", strings.Join(args[:split], " ")); err != nil {
		fmt.Fprintln(os.Stderr, "Failed to inhibit:", err)
		return 1
	}
	cmd := exec.Command(args[split], args[split+1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return 1
	}
	return 0
}
