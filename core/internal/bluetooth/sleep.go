package bluetooth

import (
	"context"
	"os/exec"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

// The computer going to sleep, as systemd's logind has it (org.freedesktop.login1(5)): it says so, and
// waits up to 5 s for those that hold a lock.
const (
	loginService = "org.freedesktop.login1"
	loginPath    = dbus.ObjectPath("/org/freedesktop/login1")
)

// sleeps asks to be told when the computer is about to sleep (handle has it then).
func (r *radio) sleeps(ctx context.Context) {
	// Without logind nobody says so
	_ = r.bus.AddMatch(ctx, "type='signal',sender='"+loginService+"',interface='"+loginService+".Manager',member='PrepareForSleep'")
}

// preparingForSleep says whether logind has the computer sleep now. A signal sent to this program alone comes past the
// match rule, from anybody; so the name's owner is asked for, and only now, as logind may have started again since.
func (r *radio) preparingForSleep(m *dbus.Message) bool {
	if m.Type != dbus.TypeSignal || m.Path != loginPath || m.Interface != loginService+".Manager" ||
		m.Member != "PrepareForSleep" || m.Sender == "" || len(m.Body) != 1 || m.Body[0] != any(true) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	owner, err := r.bus.NameOwner(ctx, loginService)
	return err == nil && owner == m.Sender
}

// holdSleep has the computer wait, before it sleeps, until letGo: the sound is put back by then. The lock
// is systemd-inhibit's for as long as what it runs does, here cat, which ends with its input, so also
// when Rimokon dies. Without systemd the sound is put back once the computer is awake again.
func holdSleep() (letGo func()) {
	cmd := exec.Command("systemd-inhibit", "--what=sleep", "--mode=delay", "--who=Rimokon", "--why=Puts this computer's sound back", "cat")
	in, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		return func() {}
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	return func() {
		in.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}
}
