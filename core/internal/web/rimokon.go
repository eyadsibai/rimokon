package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/remotecontrol"
	"github.com/eyadsibai/rimokon/core/internal/shared/command"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

const (
	usual       = 30 * time.Second // for a command to end
	statusFresh = 2 * time.Second  // a status is shown again for this long
	appsEvery   = time.Minute      // the app buttons are asked for again this often, and when the TV changes
	pipeIdle    = time.Minute      // an unused pipe is closed
)

// Rimokon runs rimokon and cast for the page. With a TV or a speaker it's pinned to them (rimokon -t, -s);
// otherwise its commands follow the current TV, so switching TVs from the page works.
type Rimokon struct {
	About       func(kind string) Kind // what the page needs of the TV's kind
	Path        func() string          // the program, as it is now: an update may move it
	TV, Speaker string                 // what it's pinned to
	Env         []string               // its environment
	Scenes      string                 // the folder of the scenes
	IsCommand   func(string) bool      // whether rimokon has a command of this name, which it runs over a scene called so
	// Inside is what `rimokon present status --json` or `cast status --json` prints, found without
	// starting it; ok is false when only the command can say. The page asks both every few seconds.
	Inside func(ctx context.Context, words ...string) (out string, ok bool)

	run1    func(argv []string, timeout time.Duration, input string) (bool, string) // for the tests (run)
	demoRun DemoExecutor
	now     func() time.Time // theirs too

	ctx     context.Context // the server's: once it's done, what runs is ended (Serve sets it)
	running atomic.Int32    // the commands that run

	mu                    sync.Mutex
	starts                []*starting // the videos on their way to a TV, the last one sent at the end
	strip                 remotecontrol.Strip
	source                [5]string
	instance, sourceStamp string
	request               uint64
	changing              int
	last                  object // the last status, and when
	lastAt                time.Time
	kind, id              string // the TV it was about

	apps          []button  // the app buttons, and the TV they're for
	appsFor       [2]string // (kind, id)
	shows         []any     // the displayed TV’s buttons, last read by status
	appsAt        time.Time // zero: never
	appsLoading   bool
	appsGen       int  // one up when the TV changes: only that lookup's answer is kept
	appsChecked   bool // the list is from the TV's own (rimokon apps' "checked")
	appsReachable bool // the TV answered the status that the list was asked for

	pipe     *pipe
	pipeUsed time.Time
	pipeLost time.Time // when one that said what plays had ended by itself (followVideo)

	keys, levels *queue   // what's pressed and typed, and the volume, for the TV there is (inTurn)
	held         *heldKey // the key that a finger on the page keeps down
	left         string   // the last finger that left one (release)
	closed       bool     // Close was called: no more pipes
}

type button struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func (b *Rimokon) clock() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

// argv is rimokon's command line, for a TV (none: the current one, or the one it's pinned to).
func (b *Rimokon) argv(tv string, args ...string) []string {
	argv := []string{b.Path()}
	if tv != "" {
		argv = append(argv, "-t", tv)
	}
	if b.Speaker != "" {
		argv = append(argv, "-s", b.Speaker)
	}
	return append(argv, args...)
}

// rimokon runs a rimokon command, with input (a link, a search) as the line on its stdin.
func (b *Rimokon) rimokon(timeout time.Duration, input string, args ...string) (ok bool, out string) {
	return b.run(b.argv(b.TV, args...), timeout, input)
}

// run is what argv printed, or the last line of why it failed: of one that has to ask first, its question. A command
// that takes too long is ended, with the tool it runs.
func (b *Rimokon) run(argv []string, timeout time.Duration, input string) (ok bool, out string) {
	return b.runWith(nil, argv, timeout, input)
}

// look is run for a command that only says how things are, without starting it when that can be. The
// time is for both.
func (b *Rimokon) look(argv []string, timeout time.Duration) (ok bool, out string) {
	if b.Inside != nil && b.demoRun == nil && b.run1 == nil {
		ctx := b.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		end := time.Now().Add(timeout)
		if out, ok := b.Inside(ctx, argv...); ok {
			return true, out
		}
		if timeout = time.Until(end); ctx.Err() != nil || timeout <= 0 {
			return false, tookTooLong
		}
	}
	if argv[0] == "present" {
		argv = append([]string{b.Path()}, argv...)
	}
	return b.run(argv, timeout, "")
}

const tookTooLong = "the TV took too long to answer"

// runWith is run with these in the command's environment too.
func (b *Rimokon) runWith(env, argv []string, timeout time.Duration, input string) (ok bool, out string) {
	return b.follow(env, argv, timeout, input, nil)
}

// follow is runWith for a command that says something before it ends: said gets each line. Why it failed is the sentence alone,
// without the program's name: whoever reads it has typed no command.
func (b *Rimokon) follow(env, argv []string, timeout time.Duration, input string, said func(string)) (ok bool, out string) {
	if ok, out = b.ended(env, argv, timeout, input, said); !ok {
		out = strings.TrimPrefix(out, naming.New+": ")
	}
	return ok, out
}

func (b *Rimokon) ended(env, argv []string, timeout time.Duration, input string, said func(string)) (ok bool, out string) {
	b.running.Add(1)
	defer b.running.Add(-1)
	if b.demoRun != nil {
		ctx := b.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return b.demoRun(ctx, argv, input)
	}
	if b.run1 != nil {
		return b.run1(argv, timeout, input)
	}
	if input != "" {
		input += "\n"
	}
	ctx := b.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r, err := command.Follow(ctx, argv, slices.Concat(b.Env, env), input, said)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return false, tookTooLong
	case errors.Is(err, context.Canceled):
		return false, "rimokon web is stopping"
	case err != nil:
		return false, "can't run " + filepath.Base(argv[0]) + " (" + command.Why(err) + ")"
	case r.Code == 0:
		return true, textfmt.Strip(textfmt.Strip(r.Out) + "\n" + warnings(r.Err))
	case r.Code == exitcode.Unanswered && r.Out != "":
		return false, textfmt.Strip(r.Out)
	}
	if lines := textfmt.SplitLines(textfmt.Strip(r.Err)); len(lines) > 0 {
		return false, lines[len(lines)-1]
	}
	return false, "exit " + strconv.Itoa(r.Code)
}

// status is rimokon status and cast's, with what the page shows besides.
func (b *Rimokon) status() object { return b.withStarting(b.statusNow()) }

func (b *Rimokon) statusNow() object {
	b.mu.Lock()
	if b.last != nil && b.clock().Sub(b.lastAt) < statusFresh {
		defer b.mu.Unlock()
		return b.last
	}
	b.request++
	seq, changing := b.request, b.changing != 0
	b.mu.Unlock()

	ok, out := b.rimokon(20*time.Second, "", "status", "--json", "--remote-controls")
	state := object{"error": out}
	if ok {
		v, _ := parse([]byte(out))
		if state, ok = v.(object); !ok {
			state = object{"error": "rimokon status didn't return its usual JSON"}
		}
	}
	state["cast"] = object{}
	// While a presentation has the TV there is no cast
	if shown := b.presentation(state); len(shown) > 0 {
		state["present"] = shown
	} else if ok, out := b.look([]string{"cast", "status", "--json"}, 10*time.Second); ok {
		if v, ok := parse([]byte(out)); ok {
			state["cast"] = v
		}
	}
	state["pinned"] = b.TV != ""
	tv, _ := state["tv"].(object)
	kind, id := word(tv, "backend"), word(tv, "id")
	// A scene called like one of rimokon's commands can't run (the command wins): no button for it
	if scenes, ok := state["scenes"].([]any); ok {
		state["scenes"] = slices.DeleteFunc(scenes, func(s any) bool {
			scene, _ := s.(object)
			name, ok := scene["name"].(string)
			return ok && b.IsCommand(name)
		})
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// A slow command or another phone's poll can overtake this read.
	// Return its levels and cast just the same, without publishing a new
	// destination, changing rooms or caching the possibly stale report.
	if changing || seq != b.request {
		delete(state, "contextual")
		delete(state, "shows")
		state["apps"] = []button{}
		if b.appsFor == [2]string{kind, id} {
			state["apps"] = b.apps
		}
		// A level press can overlap several polls. Keep existing controls
		// only for a phone already bound to this exact room and app.
		sp, _ := state["speaker"].(object)
		same := kind == b.kind && id == b.id && b.source[2] == word(tv, "app") &&
			(b.strip.Route != "speaker" || b.strip.Target == word(sp, "id"))
		if same && b.strip.Source != "" {
			state["keep_source"] = b.strip.Source
			b.video(tv)
		} else if !same && b.last != nil {
			state["superseded"] = true
		}
		return state
	}
	b.bindStrip(state, tv, seq)
	b.shows, _ = state["shows"].([]any)
	if kind == "" || b.strip.Mode == remotecontrol.SpeakerOnly {
		state["apps"] = []button{}
	} else {
		state["apps"] = b.appButtons([2]string{kind, id}, tv["reachable"] != false)
	}
	// Another TV (picked here, on the bar or with rimokon use): the pipe still talks to the old one,
	// even when both are LGs, so the next key opens a new one
	if kind != b.kind || id != b.id {
		if b.kind != "" {
			b.endQueues()
		}
		b.closePipe()
		b.kind, b.id = kind, id
	}
	b.followVideo(tv)
	b.last, b.lastAt = state, b.clock()
	return state
}

// Kind is what the page needs to know of a kind of TV.
type Kind struct {
	Pipe      bool // rimokon tv pipe: one connection that stays open, so keys are quick
	PipePlays bool // it says what YouTube plays there, and not in the TV's status
	Apps      bool // it opens apps
	YouTube   bool // it plays YouTube links itself, and isn't cast them
	Cast      bool // it can be sent a video
}

// kindNow is the kind of the TV that commands go to.
func (b *Rimokon) kindNow() string {
	b.mu.Lock()
	kind, changing := b.kind, b.changing != 0
	b.mu.Unlock()
	if kind == "" || changing {
		// An overlapping read still identifies the TV, even when we
		// can't install its controls or remember it for the next key.
		tv, _ := b.status()["tv"].(object)
		return word(tv, "backend")
	}
	return kind
}

// appButtons are your favourites that the TV (kind, id) can open, as on the bar and the Mac. rimokon
// apps is asked in the background (a TV can take a while to list its apps) while the last answer
// is shown: at once for another TV, once a minute after that, and when a TV that wasn't answering
// when its list was made answers again. One that can't open apps has none.
func (b *Rimokon) appButtons(tv [2]string, reachable bool) []button { // caller holds b.mu
	if b.appsFor != tv || b.apps == nil {
		// A lookup that's still running for the TV before mustn't land here
		b.appsGen++
		b.apps, b.appsFor, b.appsAt, b.appsLoading = []button{}, tv, time.Time{}, false
		b.appsChecked, b.appsReachable = false, false
	}
	due := b.appsAt.IsZero() || b.clock().Sub(b.appsAt) >= appsEvery || reachable && !b.appsChecked && !b.appsReachable
	if b.About(tv[0]).Apps && !b.appsLoading && due {
		b.appsLoading = true
		go b.loadApps(tv[1], b.appsGen, reachable)
	}
	return b.apps
}

// loadApps asks rimokon apps about the TV that the status named, so that a switch in the meantime
// can't give another TV's apps, and keeps the answer if it's still wanted.
func (b *Rimokon) loadApps(tv string, gen int, reachable bool) {
	ok, out := b.run(b.argv(tv, "apps", "--json"), 40*time.Second, "")
	var list []any
	var checked bool
	if ok {
		v, _ := parse([]byte(out))
		answer, _ := v.(object)
		if about, given := answer["tv"]; !given || about == tv {
			list, _ = answer["apps"].([]any)
			checked = answer["checked"] == true
		}
	}
	apps := []button{}
	for _, v := range list {
		row, _ := v.(object)
		if id := text(row["id"]); id != "" && row["available"] == true {
			label := text(row["label"])
			if label == "" {
				label = text(row["name"])
			}
			if label == "" {
				label = id
			}
			apps = append(apps, button{id, label})
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if gen != b.appsGen { // the TV changed while this ran
		return
	}
	if list != nil || b.appsAt.IsZero() { // a lookup that failed keeps the last list
		b.apps, b.appsChecked = apps, checked && list != nil
	}
	b.appsReachable, b.appsAt, b.appsLoading = reachable, b.clock(), false
}

// text is a text or a number in some JSON, as text.
func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}

func (b *Rimokon) forgetStatus() {
	b.mu.Lock()
	defer b.mu.Unlock()
	// A level or a sleep timer can change without invalidating the
	// destination of the next step already waiting in its queue.
	b.last = nil
	b.request++
}

// forgetTV is for when another TV was picked: the pipe to the old one closes, and plain commands
// are used until the next status says which TV it is now.
func (b *Rimokon) forgetTV() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.invalidate()
	b.endQueues()
	b.closePipe()
	b.kind, b.id = "", ""
	b.shows = nil
}

// tvs is rimokon tvs --json: a row for each TV set up; nil when it's something else.
func (b *Rimokon) tvs() (ok bool, msg string, rows []object) {
	ok, out := b.rimokon(10*time.Second, "", "tvs", "--json")
	if !ok {
		return false, out, nil
	}
	v, _ := parse([]byte(out))
	list, isList := v.([]any)
	if !isList {
		return false, "rimokon tvs didn't return its usual JSON", nil
	}
	for _, v := range list {
		if row, _ := v.(object); row != nil {
			if _, named := row["name"].(string); named {
				rows = append(rows, row)
			}
		}
	}
	return true, "", rows
}

func (b *Rimokon) isTV(name string) bool {
	if !nameRe.MatchString(name) {
		return false
	}
	_, _, rows := b.tvs()
	return slices.ContainsFunc(rows, func(row object) bool { return row["name"] == name })
}

// tvList is GET /tvs, for the extension's list of TVs: a name, a kind, and which is current.
func (b *Rimokon) tvList() answer {
	ok, msg, rows := b.tvs()
	if !ok {
		return answer{msg: msg}
	}
	tvs := []object{}
	for _, row := range rows {
		about, away := b.About(word(row, "kind")), route.To(word(row, "host"), word(row, "remote")).Remote()
		tvs = append(tvs, object{"name": row["name"], "kind": word(row, "kind"), "current": row["current"] == true,
			"can_cast": about.Cast && !away})
		// As the status has it: its own app opens a YouTube link that's cast to every TV
		if !about.Cast && about.YouTube && !away {
			tvs[len(tvs)-1]["can_cast_youtube"] = true
		}
	}
	return answer{ok: true, data: object{"tvs": tvs, "pinned": b.TV}}
}

// pipe is a rimokon tv pipe that runs.
type pipe struct {
	cmd   *exec.Cmd
	in    *os.File
	ended chan struct{} // closed once it has
	said  *firstOf      // its stderr, for why it ended: read it then
	ready chan struct{} // closed once its first line has come, which says
	holds []string      // the keys that it can hold down

	// Under Rimokon.mu:
	asked   int                     // the number of the last line it was given
	waiting map[int]chan pipeAnswer // the lines it hasn't answered yet
	app     string                  // the app that it said is in front
	playing object                  // and what plays there, if it said that
}

func (p *pipe) isOver() bool {
	select {
	case <-p.ended:
		return true
	default:
		return false
	}
}

// firstOf keeps the first 2 KB written to it.
type firstOf struct{ kept bytes.Buffer } // (not embedded: its ReadFrom would keep it all)

func (f *firstOf) Write(b []byte) (int, error) {
	f.kept.Write(b[:min(len(b), 2048-f.kept.Len())])
	return len(b), nil
}

// pipeWait is how long a line may take to go into the pipe. One that stops reading fills up
// (64 KiB), and is then taken as broken.
const pipeWait = 2 * time.Second

// openPipe starts one. Of what it says, only its first line, the answers to the lines it's given and what
// plays are read: the page asks for the status.
func (b *Rimokon) openPipe() bool {
	if b.demoRun != nil {
		return false
	}
	if b.closed {
		return false
	}
	argv := b.argv(b.TV, "tv", "pipe")
	c := exec.Command(argv[0], argv[1:]...)
	c.Env = append(slices.Clone(b.Env), youtube.LinkOf+"=.phone")
	why := &firstOf{}
	c.Stderr, c.WaitDelay = why, time.Second // (something it started may still have it)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	r, w, err := os.Pipe() // (StdinPipe's has no deadline)
	if err != nil {
		return false
	}
	said, says, err := os.Pipe()
	if err != nil {
		r.Close()
		w.Close()
		return false
	}
	c.Stdin, c.Stdout = r, says
	err = c.Start()
	r.Close()
	says.Close()
	if err != nil {
		w.Close()
		said.Close()
		return false
	}
	p := &pipe{cmd: c, in: w, ended: make(chan struct{}), said: why, ready: make(chan struct{}), waiting: map[int]chan pipeAnswer{}}
	read := make(chan struct{})
	go func() {
		defer close(read)
		b.answers(p, said)
	}()
	go func() {
		c.Wait()
		said.SetReadDeadline(time.Now().Add(time.Second)) // something it started may still have the other end
		<-read
		said.Close()
		close(p.ended)
	}()
	b.pipe = p
	return true
}

// answers hands out what the pipe says of the lines it was given, and keeps what it says plays, until it
// ends.
func (b *Rimokon) answers(p *pipe, said io.Reader) {
	ready := false
	for r := bufio.NewReader(said); ; {
		text, err := r.ReadBytes('\n')
		var a struct {
			pipeAnswer
			Ready    bool     `json:"ready"`
			HoldKeys []string `json:"hold_keys"`
		}
		if json.Unmarshal(text, &a) != nil {
			a.ID, a.Ready = 0, false
		}
		if a.Ready && !ready {
			ready, p.holds = true, a.HoldKeys
			close(p.ready)
		}
		if a.ID != 0 {
			b.mu.Lock()
			if asked := p.waiting[a.ID]; asked != nil {
				asked <- a.pipeAnswer
				delete(p.waiting, a.ID)
			}
			b.mu.Unlock()
		}
		if v, ok := parse(text); ok {
			b.mu.Lock()
			line, _ := v.(object)
			if app, there := line["app"].(string); there {
				p.app = app
			}
			if playing, there := line["playing"]; there {
				p.playing, _ = playing.(object)
			}
			b.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// videoAgain is how long it takes until a connection that ended is opened again just to say what plays: each
// one links to YouTube anew, and the TV shows a notice of that.
const videoAgain = time.Minute

// followVideo keeps the pipe open while YouTube is in front and a page asks how the TV is, when only the
// pipe says what plays there (Kind.PipePlays), and puts that in the TV's status. So the TV is asked no more
// often for it. The caller has b.mu.
func (b *Rimokon) followVideo(tv object) {
	if b.strip.Mode != remotecontrol.YouTube || !b.About(b.kind).PipePlays {
		return
	}
	now := b.clock()
	if b.pipe != nil && b.pipe.isOver() {
		b.closePipe()
		b.pipeLost = now
	}
	if b.pipe == nil && (now.Sub(b.pipeLost) < videoAgain || !b.openPipe()) {
		return
	}
	b.pipeUsed = now
	b.video(tv)
}

// video puts what the pipe says plays in the TV's status, while both say that the same app is in front.
// The caller has b.mu.
func (b *Rimokon) video(tv object) {
	if p := b.pipe; p != nil && p.playing != nil && p.app != "" && p.app == word(tv, "app") {
		tv["playing"] = p.playing
		if canJump(p.playing) {
			tv["can_jump"] = true
		}
	}
}

// endPipe is closePipe for p, unless there's another by now.
func (b *Rimokon) endPipe(p *pipe) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pipe == p {
		b.closePipe()
	}
}

// closePipe ends the pipe, if there's one; the caller has b.mu. A line that's being written to it
// fails at once.
func (b *Rimokon) closePipe() {
	if b.pipe == nil {
		return
	}
	b.holdEnds() // it lets go of the key as it ends
	b.pipe.in.Close()
	if !b.pipe.isOver() { // (else its process id may be another program's by now)
		syscall.Kill(-b.pipe.cmd.Process.Pid, syscall.SIGTERM)
	}
	b.pipe = nil
}

func (b *Rimokon) closeIdlePipe() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pipe != nil && len(b.pipe.waiting) == 0 && b.clock().Sub(b.pipeUsed) > pipeIdle {
		b.closePipe()
	}
}

// Close ends what it keeps open, and waits for the commands that run, once b.ctx is done, to end
// (command.Stopping).
func (b *Rimokon) Close() {
	b.mu.Lock()
	b.closed = true
	b.endQueues()
	b.closePipe()
	b.mu.Unlock()
	for end := time.Now().Add(command.Stopping + time.Second); b.running.Load() > 0 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
}

// presentation is what's presented from this computer (rimokon present), if anything is. A page that's
// pinned to a TV shows only one that's on that TV.
func (b *Rimokon) presentation(state object) object {
	ok, out := b.look([]string{"present", "status", "--json"}, 5*time.Second)
	if !ok {
		return nil
	}
	v, _ := parse([]byte(out))
	shown, _ := v.(object)
	if shown["pages"] == nil { // {}: nothing is
		return nil
	}
	if b.TV != "" {
		tv, _ := state["tv"].(object)
		on, _ := shown["tvs"].([]any)
		if !slices.ContainsFunc(on, func(name any) bool { return name == word(tv, "id") }) {
			return nil
		}
	}
	return shown
}
