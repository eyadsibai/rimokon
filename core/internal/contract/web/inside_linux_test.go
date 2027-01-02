package web

import (
	"bufio"
	"net"
	"os"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
)

// service listens where the caster or a presentation does, gives each who asks the answer
// for its line, and keeps which processes asked.
type service struct {
	mu     sync.Mutex
	askers []int
	lines  []string
	after  time.Duration // how long it takes to answer
}

func (w *remote) service(name, answer string) *service {
	w.t.Helper()
	must(w.t, os.MkdirAll(w.Path("run/cast"), 0o700))
	l, err := net.Listen("unix", w.Path("run/cast", name))
	must(w.t, err)
	w.t.Cleanup(func() { l.Close() })
	s := &service{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.answer(c, answer) // those who ask at the same time don't wait for each other, as with the real ones
		}
	}()
	return s
}

func (s *service) answer(c net.Conn, answer string) {
	pid := 0
	raw, err := c.(*net.UnixConn).SyscallConn()
	if err == nil {
		raw.Control(func(fd uintptr) {
			if u, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED); err == nil {
				pid = int(u.Pid)
			}
		})
	}
	line, _ := bufio.NewReader(c).ReadString('\n')
	s.mu.Lock()
	s.askers, s.lines = append(s.askers, pid), append(s.lines, line)
	after := s.after
	s.mu.Unlock()
	time.Sleep(after)
	c.Write([]byte(answer + "\n"))
	c.Close()
}

func (s *service) asked() (by []int, lines []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.askers), slices.Clone(s.lines)
}

// askedBy is how often a process asked. The TV's status has what is cast too, so its program asks as well.
func (s *service) askedBy(pid int) (times int) {
	by, _ := s.asked()
	for _, who := range by {
		if who == pid {
			times++
		}
	}
	return times
}

// The page's server asks the caster and the presentation itself: it starts no program for
// either, though a page asks every few seconds.
func TestStatus_AsksTheServicesItself(t *testing.T) {
	w := newRemote(t)
	w.ownPrograms()
	caster := w.service("control.sock", `{"ok": true, "state": {"state": "playing", "title": "Night \u0637", "position": 7, "queue": [{"src": "a"}]}}`)
	w.start(startWeb{})
	state := w.accepted("status", nil)["data"].(object)
	jsonEqual(t, state["cast"], object{"state": "playing", "title": "Night \u0637", "position": 7, "queue": []object{{"src": "a"}}})
	equals(t, caster.askedBy(w.proc.PID()), 1)
	by, lines := caster.asked()
	if len(by) > 2 {
		t.Errorf("the service was asked by %v", by)
	}
	equals(t, slices.Compact(lines), []string{`{"cmd": "status", "args": [], "opts": {}}` + "\n"})
}

// A caster that's busy for a while, with a TV say, is waited for as long as cast status was.
func TestStatus_ABusyCaster(t *testing.T) {
	w := newRemote(t)
	w.ownPrograms()
	caster := w.service("control.sock", `{"ok": true, "state": {"state": "playing"}}`)
	caster.after = 6 * time.Second
	w.start(startWeb{})
	jsonEqual(t, w.accepted("status", nil)["data"].(object)["cast"], object{"state": "playing"})
	equals(t, caster.askedBy(w.proc.PID()), 1)
}

func TestStatus_AsksThePresentationItself(t *testing.T) {
	w := newRemote(t)
	w.ownPrograms()
	shown := w.service("present.sock", `{"page":2,"pages":5,"tvs":["den"]}`)
	w.start(startWeb{})
	state := w.accepted("status", nil)["data"].(object)
	jsonEqual(t, state["present"], object{"page": 2, "pages": 5, "tvs": []string{"den"}})
	by, lines := shown.asked()
	equals(t, by, []int{w.proc.PID()})
	equals(t, lines, []string{"status\n"})
}

// With a cast on the PATH that's another program, that's the one to say.
func TestStatus_AnotherProgramsCast(t *testing.T) {
	w := newRemote(t)
	w.ownPrograms()
	caster := w.service("control.sock", `{"ok": true, "state": {"state": "playing"}}`)
	w.Stub("cast", `[ "$*" = "status --json" ] && echo '{"state": "theirs"}'`)
	w.start(startWeb{})
	jsonEqual(t, w.accepted("status", nil)["data"].(object)["cast"], object{"state": "theirs"})
	equals(t, caster.askedBy(w.proc.PID()), 0)
}
