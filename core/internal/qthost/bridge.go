package qthost

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wsserver"
)

// message is one between the bridge and the window, either way. Say is what it's about; each kind uses the fields it
// needs (apps/linux/plain/Rimokon/Bridge/Bridge.qml is the other end).
//
// The window says: run, write, close, stop and kill, for the programs it has by number; detach, for one that outlives
// it; watch, unwatch and save, for files; answer and refuse, for a call; opened or broken, once it has loaded its
// windows or couldn't. The bridge says: hello and env, with the variables; started, out, err, ended and missing, of a
// program; changed, of a file; and call, for what another rimokon asks.
type message struct {
	Say      string            `json:"say"`
	ID       int               `json:"id,omitempty"`
	Argv     []string          `json:"argv,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Stdin    bool              `json:"stdin,omitempty"`
	Text     string            `json:"text,omitempty"`
	Path     string            `json:"path,omitempty"`
	PID      int               `json:"pid,omitempty"`
	Code     int               `json:"code"`
	Killed   bool              `json:"killed,omitempty"`
	Target   string            `json:"target,omitempty"`
	Function string            `json:"function,omitempty"`
	Args     []string          `json:"args,omitempty"`
}

// bridge does what the window asks for.
type bridge struct {
	app     string // the folder of its files
	env     []string
	isScene func(word string) bool
	saves   string // the one file that the window may write
	window  *wsserver.Conn
	warn    func(format string, args ...any)
	loaded  chan error // gets one: nil once the windows are there, else why they aren't

	mu       sync.Mutex
	programs map[int]*program
	watched  map[string]stamp
	asked    map[int]chan reply
	asks     int
	ending   bool
}

func newBridge(window *wsserver.Conn, app string, isScene func(string) bool, saves string, warn func(format string, args ...any)) *bridge {
	return &bridge{window: window, app: app, env: os.Environ(), isScene: isScene, saves: saves, warn: warn, loaded: make(chan error, 1),
		programs: map[int]*program{}, watched: map[string]stamp{}, asked: map[int]chan reply{}}
}

func (b *bridge) send(m message) {
	text, err := json.Marshal(m)
	if err != nil {
		return // there's nothing in a message that JSON can't say
	}
	_ = b.window.Send(string(text)) // to a window that has gone: listen ends with it
}

// listen does what the window says, until it has gone.
func (b *bridge) listen() {
	for {
		text, err := b.window.Recv()
		if err != nil {
			return
		}
		var m message
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			b.warn("the window said something odd: %v", err)
			continue
		}
		b.hear(m)
	}
}

func (b *bridge) hear(m message) {
	b.mu.Lock()
	p := b.programs[m.ID]
	b.mu.Unlock()
	switch m.Say {
	case "opened":
		b.load(nil)
	case "broken":
		b.load(errors.New(m.Text))
	case "run":
		b.run(m)
	case "detach":
		b.detach(m.Argv)
	case "watch":
		b.watch(m.Path)
	case "unwatch":
		b.mu.Lock()
		delete(b.watched, m.Path)
		b.mu.Unlock()
	case "save":
		b.save(m.Path, m.Text)
	case "answer":
		b.answered(m.ID, reply{Text: m.Text})
	case "refuse":
		b.answered(m.ID, reply{Error: m.Text})
	default:
		if p != nil { // one that has ended can still be told something
			b.tell(p, m)
		}
	}
}

func (b *bridge) load(err error) {
	select {
	case b.loaded <- err:
	default: // it has said that already
	}
}

// tell does what the window wants of one program.
func (b *bridge) tell(p *program, m message) {
	switch m.Say {
	case "write":
		if p.input == nil {
			return
		}
		if err := p.input.add(m.Text); err != nil {
			b.warn("%s: %v", first(p.cmd.Args), err)
			p.stop()
		}
	case "close":
		if p.input != nil {
			p.input.close()
		}
	case "stop":
		p.stop()
	case "kill":
		go p.end()
	}
}

// run starts a program and tells the window all there is to hear of it. One that can't be started is missing.
func (b *bridge) run(m message) {
	begun := make(chan struct{}) // nothing it says comes before that it has started
	say := func(stream, text string) {
		<-begun
		b.send(message{Say: stream, ID: m.ID, Text: text})
	}
	over := func(code int, killed bool) {
		<-begun
		b.mu.Lock()
		delete(b.programs, m.ID)
		b.mu.Unlock()
		b.send(message{Say: "ended", ID: m.ID, Code: code, Killed: killed})
	}
	p, err := b.start(m, say, over)
	if err != nil {
		b.warn("%v", err)
		b.send(message{Say: "missing", ID: m.ID})
		return
	}
	b.send(message{Say: "started", ID: m.ID, PID: p.cmd.Process.Pid})
	close(begun)
}

func (b *bridge) start(m message, say func(stream, text string), over func(code int, killed bool)) (*program, error) {
	cmd, err := b.command(m.Argv, m.Env)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ending || b.programs[m.ID] != nil {
		return nil, errors.New("the window asked for a program at the wrong time")
	}
	p, err := start(cmd, m.Stdin, say, over)
	if err != nil {
		return nil, err
	}
	b.programs[m.ID] = p
	return p, nil
}

// detach starts a program that goes on without the window, and tells it nothing.
func (b *bridge) detach(argv []string) {
	cmd, err := b.command(argv, nil)
	if err == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		err = cmd.Start()
	}
	if err != nil {
		b.warn("%v", err)
		return
	}
	go cmd.Wait()
}

// end stops the programs that the window had running, and answers whoever still waits for it.
func (b *bridge) end() {
	b.mu.Lock()
	b.ending = true
	var all sync.WaitGroup
	for _, p := range b.programs {
		all.Add(1)
		go func() { defer all.Done(); p.end() }()
	}
	for id, answer := range b.asked {
		delete(b.asked, id)
		answer <- reply{Error: "the window has closed"}
	}
	b.mu.Unlock()
	all.Wait()
}

// ask has the window do what another rimokon asks of it.
func (b *bridge) ask(ctx context.Context, c call) reply {
	answer := make(chan reply, 1)
	b.mu.Lock()
	if b.ending {
		b.mu.Unlock()
		return reply{Error: "the window has closed"}
	}
	b.asks++
	id := b.asks
	b.asked[id] = answer
	b.mu.Unlock()
	b.send(message{Say: "call", ID: id, Target: c.Target, Function: c.Function, Args: c.Args})
	select {
	case r := <-answer:
		return r
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.asked, id)
		b.mu.Unlock()
		return reply{Error: "the window doesn't answer"}
	}
}

func (b *bridge) answered(id int, r reply) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if answer := b.asked[id]; answer != nil {
		delete(b.asked, id)
		answer <- r
	}
}

// ---- files ----

// stamp is what a file looks like from outside: another one means that it has changed.
type stamp struct {
	there bool
	size  int64
	time  time.Time
	inode uint64
}

func stampOf(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	s := stamp{there: true, size: info.Size(), time: info.ModTime()}
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		s.inode = uint64(sys.Ino)
	}
	return s
}

// lookEvery is how often the watched files are looked at. They are few: the language, the theme and the texts.
const lookEvery = time.Second

// watch has the window told when path changes. It has read the file by now: what changed just before may be new to it.
func (b *bridge) watch(path string) {
	now := stampOf(path)
	b.mu.Lock()
	b.watched[path] = now
	b.mu.Unlock()
	if now.there && time.Since(now.time).Abs() < 2*lookEvery {
		b.send(message{Say: "changed", Path: path})
	}
}

// look looks at the watched files until ctx is done.
func (b *bridge) look(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		b.mu.Lock()
		paths := slices.Collect(maps.Keys(b.watched))
		b.mu.Unlock()
		for _, path := range paths {
			now := stampOf(path)
			b.mu.Lock()
			before, still := b.watched[path]
			if still {
				b.watched[path] = now
			}
			b.mu.Unlock()
			if still && now != before {
				b.send(message{Say: "changed", Path: path})
			}
		}
	}
}

// save writes the one file that the windows keep something in.
func (b *bridge) save(path, text string) {
	if filepath.Clean(path) != b.saves { // the windows put it together from the folder's variable, as that is
		b.warn("the windows may not write that file")
		return
	}
	if err := config.WritePrivate(b.saves, []byte(strings.ToValidUTF8(text, ""))); err != nil {
		b.warn("saving what the windows keep: %v", err)
	}
}
