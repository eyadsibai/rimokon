//go:build linux || darwin

package real

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// whoseQuestion is one of #824's: what a TV names as it has these clips on.
type whoseQuestion struct {
	name  string
	clips []string
	ask   func(ctx context.Context, n *onScreen, clips []string) error
	app   bool // it goes by the app in front, too
}

var whoseQuestions = []whoseQuestion{
	{name: "1, a file as it is", clips: []string{whoseOneName}, ask: func(ctx context.Context, n *onScreen, clips []string) error {
		return n.playAndStop(ctx, "cast", clips[0])
	}},
	{name: "2, a converted one", clips: []string{whoseOneName}, ask: func(ctx context.Context, n *onScreen, clips []string) error {
		return n.playAndStop(ctx, "cast", "--transcode", clips[0])
	}},
	{name: "3, stopped as it starts", clips: []string{whoseLateName}, ask: func(ctx context.Context, n *onScreen, clips []string) error {
		return n.stopEarly(ctx, clips[0])
	}},
	{name: "4, a queue that goes on", clips: []string{whoseOneName, whoseTwoName}, ask: func(ctx context.Context, n *onScreen, clips []string) error {
		return n.queueGoesOn(ctx, clips[0], clips[1])
	}},
	anotherApp, anotherSender,
}

// whoseVideo casts a file as it is, a converted one, one that's stopped as it starts, and a queue whose
// first video ends by itself; then one that another app comes over, and one that another sender's video
// does; and asks the TV all along which address it has on. It says which of the cases of #824 each was.
// A TV that names our video so that it's taken for somebody else's fails.
func whoseVideo(ctx context.Context, r *runner, diagnostic io.Writer) error {
	return askWhose(ctx, r, diagnostic, whoseQuestions)
}

func askWhose(ctx context.Context, r *runner, diagnostic io.Writer, questions []whoseQuestion) (err error) {
	clips := make([][]string, len(questions))
	for i, q := range questions {
		for _, name := range q.clips {
			seconds := whoseSeconds
			if name == filmClipName {
				seconds = filmSeconds
			}
			clip, err := r.clip(ctx, name, seconds)
			if err != nil {
				return err
			}
			clips[i] = append(clips[i], clip)
		}
	}
	player, err := r.findPlayer(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.castCleanup(ctx)) }()
	var failed []error
	for i, q := range questions {
		n := &onScreen{r: r, player: player, out: diagnostic, app: q.app, began: time.Now(), logged: r.logged()}
		askErr := n.watch(ctx, func(ctx context.Context, n *onScreen) error { return q.ask(ctx, n, clips[i]) })
		if ctx.Err() != nil {
			return ctx.Err()
		}
		found := n.report(q.name)
		if askErr = errors.Join(askErr, found); askErr != nil {
			failed = append(failed, fmt.Errorf("question %s: %w", q.name, askErr))
		}
	}
	return errors.Join(failed...)
}

// onScreen is what the TV says is on it, during one cast.
type onScreen struct {
	r       *runner
	player  *dlna.Player
	out     io.Writer
	app     bool // it asks which one is in front, too
	began   time.Time
	logged  []int
	mu      sync.Mutex
	said    []named // each change
	stopped time.Duration
	other   string // what else has come on the TV, or is about to ("": nothing)
	beside  beside
	notes   []string
}

// named is one of the TV's answers: its state, and what it names in each of its two; and the app in front.
type named struct {
	at             time.Duration
	state          string
	current, track address
	app            string
	beside         beside
}

// address is one that a TV names: uri as it gave it, or why there's none.
type address struct{ uri, why string }

func (n *onScreen) look(ctx context.Context) {
	n.mu.Lock()
	was := n.beside
	n.mu.Unlock()
	one := named{at: time.Since(n.began), state: n.player.State(ctx)}
	one.current.uri, one.current.why = n.player.Says(ctx, dlna.SaysCurrentURI)
	one.track.uri, one.track.why = n.player.Says(ctx, dlna.SaysTrackURI)
	if n.app {
		one.app = "?"
		if tv, err := n.r.status(ctx); err == nil {
			one.app = tv.App
		}
	}
	if ctx.Err() != nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if one.beside = n.beside; was != n.beside {
		one.beside = coming
	}
	if len(n.said) > 0 {
		last := n.said[len(n.said)-1]
		last.at = one.at
		if last == one {
			return
		}
	}
	n.said = append(n.said, one)
}

// watch asks the TV twice a second, as ask runs.
func (n *onScreen) watch(ctx context.Context, ask func(context.Context, *onScreen) error) error {
	n.look(ctx) // what it names before the cast
	asking, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for asking.Err() == nil {
			n.look(asking)
			n.r.pause(asking, 500*time.Millisecond)
		}
	}()
	err := ask(ctx, n)
	stop()
	<-done
	return err
}

func (n *onScreen) note(format string, a ...any) {
	n.notes = append(n.notes, fmt.Sprintf(format, a...))
}

// stop is cast stop; what's named from then on is after it.
func (n *onScreen) stop(ctx context.Context) error {
	err := stopCast(ctx, n.r)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.stopped = time.Since(n.began)
	return err
}

// plays casts something, and waits until the TV plays it.
func (n *onScreen) plays(ctx context.Context, words ...string) error {
	if _, err := n.r.okWithin(ctx, 120*time.Second, words...); err != nil {
		return err
	}
	if _, err := waitPlaying(ctx, n.r, timingStarts); err != nil {
		return err
	}
	return n.r.playsOn(ctx, n.player, 20*time.Second, 1)
}

func (n *onScreen) playAndStop(ctx context.Context, words ...string) error {
	if err := n.plays(ctx, words...); err != nil {
		return err
	}
	if err := n.stop(ctx); err != nil {
		return err
	}
	return n.r.pause(ctx, 2*time.Second)
}

// lateAnswer is how late an LG may answer Play, and lateHolds how long after its answer the TV is
// watched on; the tests shorten both.
var (
	lateAnswer = 40 * time.Second
	lateHolds  = 6 * time.Second
)

const leftAlone = "isn't known to be ours: it's left alone"

// stopEarly stops a cast about a second after it was sent, and watches that the video doesn't start.
func (n *onScreen) stopEarly(ctx context.Context, video string) error {
	if _, err := n.r.okWithin(ctx, 120*time.Second, "cast", video); err != nil {
		return err
	}
	if err := n.r.pause(ctx, time.Second); err != nil {
		return err
	}
	early, err := n.r.castStatus(ctx)
	if err != nil {
		return err
	}
	if early.State == "playing" {
		n.note("it already played as the stop came, so this question wasn't asked: run it again")
	}
	if err = n.stop(ctx); err != nil {
		return err
	}
	// Until the TV has answered Play, and for a while after that: it may start then.
	until := time.Now().Add(lateAnswer)
	answered := false
	for time.Now().Before(until) {
		if log := n.log(); !answered && strings.Contains(log, " Play: ") {
			answered, until = true, time.Now().Add(lateHolds)
		}
		if err = n.r.pause(ctx, 500*time.Millisecond); err != nil {
			return err
		}
	}
	if state, second := tvClock(ctx, n.player); state == "PLAYING" || state == "TRANSITIONING" {
		why := ""
		if strings.Contains(n.log(), leftAlone) {
			why = "; the caster couldn't tell that it was its own, and left it alone"
		}
		return fmt.Errorf("the video plays on the TV, though it was stopped as it started (%s at %d s)%s", state, second, why)
	}
	if strings.Contains(n.log(), leftAlone) {
		n.note("the caster couldn't tell that the video was its own as it stopped it, and left it alone")
	}
	if n.playedAfterStop() {
		n.note("it started, and was stopped at once")
	} else {
		n.note("it didn't start")
	}
	return nil
}

// log is what the caster's own log has had since the question began.
func (n *onScreen) log() string {
	text, err := os.ReadFile(n.r.timingLogs()[0].path)
	if err != nil {
		return ""
	}
	if len(text) >= n.logged[0] {
		text = text[n.logged[0]:]
	}
	return string(text)
}

func (n *onScreen) playedAfterStop() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.ContainsFunc(n.said, func(s named) bool { return s.at > n.stopped && s.state == "PLAYING" })
}

func (n *onScreen) queueGoesOn(ctx context.Context, first, second string) error {
	if _, err := n.r.okWithin(ctx, 120*time.Second, "cast", first, second); err != nil {
		return err
	}
	if _, err := waitVideo(ctx, n.r, 0); err != nil {
		return err
	}
	if _, err := pollCast(ctx, n.r, 75*time.Second, "the queue's second video", func(s castSnapshot) (bool, error) {
		if s.State == "error" || s.State == "stopped" {
			return false, fmt.Errorf("the queue didn't go on by itself: %s %q", s.State, s.Message)
		}
		return s.State == "playing" && s.Index == 1, nil
	}); err != nil {
		return err
	}
	n.note("the second video played by itself")
	return n.stop(ctx)
}

// ourAddress is one that Rimokon gives a TV. The 16 characters in it are what it knows its own by.
var (
	ourAddress  = regexp.MustCompile(`^http://[^/]+:8765/(file|stream)/[A-Za-z0-9_-]{16}/`)
	ourToken    = regexp.MustCompile(`(?:file|stream)(?:/|%2[Ff]|%252[Ff])([A-Za-z0-9_-]{16})(?:[^A-Za-z0-9_-]|$)`)
	secretWords = regexp.MustCompile(`[A-Za-z0-9_-]{16,}`)
	aHost       = regexp.MustCompile(`://([^/?#]*@)?(\[[^\]]*\]|[^/?#:]*)`) // and a name and password before it
	anIPv4      = regexp.MustCompile(`\d{1,3}(\.\d{1,3}){3}`)               // after an escaped slash, too
)

// kind of address, as #824's list has them.
type kind string

const (
	ours      kind = "our address: nothing to change"
	oursInAny kind = "another form of our address, with our 16 characters in it: nothing to change"
	unknown   kind = "another address, without our 16 characters: ours is taken for somebody else's, and the code has to learn it"
	empty     kind = "an empty address: the TV doesn't say, so a stop nobody asked for isn't sent"
	noAnswer  kind = "no address that can be read: the same as an empty one"
)

// counts is the answer the caster goes by (dlna.Player.MediaURI): GetMediaInfo's, or when that has none,
// or says NOT_IMPLEMENTED, GetPositionInfo's.
func (s named) counts() (said address, byTrack bool) {
	if s.current.why != "" || s.current.uri == "NOT_IMPLEMENTED" {
		return s.track, true
	}
	return s.current, false
}

// whose is what the caster makes of it.
func (s named) whose() (k kind, byTrack bool) {
	said, byTrack := s.counts()
	switch {
	case said.why != "" || said.uri == "NOT_IMPLEMENTED":
		return noAnswer, byTrack
	case said.uri == "":
		return empty, byTrack
	case ourAddress.MatchString(said.uri):
		return ours, byTrack
	case ourToken.MatchString(said.uri):
		return oursInAny, byTrack
	}
	return unknown, byTrack
}

// text is an address to print: HOST for the computer's, and nothing of the 16 characters.
func (a address) text(r *runner) string {
	switch {
	case a.why != "":
		return a.why
	case a.uri == "":
		return "an empty address"
	}
	text := ourToken.ReplaceAllStringFunc(a.uri, func(part string) string {
		return strings.Replace(part, ourToken.FindStringSubmatch(part)[1], "<16 characters>", 1)
	})
	text = anIPv4.ReplaceAllString(aHost.ReplaceAllString(text, "://HOST"), "HOST")
	return r.hidden(secretWords.ReplaceAllString(text, "<characters>"))
}

// text is the answer itself, to print.
func (s named) text(r *runner) string {
	return fmt.Sprintf("%.20s: GetMediaInfo %s; GetPositionInfo %s", s.state, s.current.text(r), s.track.text(r))
}

// report prints what the TV said and which case it was. Its error is a video of ours that isn't known
// for one.
func (n *onScreen) report(question string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	var cases []string
	var wrong error
	first := n.firstOfCast()
	for i, s := range n.said {
		when, app := "", ""
		switch {
		case s.beside == coming:
			when = ", as " + n.other + " comes"
		case s.beside == there:
			when = ", with " + n.other + " on the TV"
		case n.stopped > 0 && s.at > n.stopped:
			when = ", after the stop"
		}
		if n.app {
			app = "; on the screen: " + n.r.hidden(s.app)
		}
		fmt.Fprintf(n.out, "e2e: #824, %s: %.1f s%s: %s%s\n", question, s.at.Seconds(), when, s.text(n.r), app)
		if s.beside == there {
			if text := s.makes(n.other); !slices.Contains(cases, text) {
				cases = append(cases, text)
			}
			continue
		}
		if when != "" || s.state != "PLAYING" && s.state != "TRANSITIONING" && s.state != "PAUSED_PLAYBACK" {
			continue // nothing of ours has to be on it then
		}
		if i < first {
			continue // it still names what was on before
		}
		k, byTrack := s.whose()
		text := string(k)
		if byTrack {
			text += " (by GetPositionInfo, as GetMediaInfo has none)"
		}
		if !slices.ContainsFunc(cases, func(c string) bool { return strings.HasPrefix(c, text) }) {
			cases = append(cases, fmt.Sprintf("%s, from %s at %.1f s on", text, s.state, s.at.Seconds()))
		}
		if k == unknown {
			wrong = errors.New("the TV named our video by another address, without our 16 characters")
		}
	}
	if len(cases) == 0 {
		cases = []string{"the TV wasn't seen to play or load it"}
	}
	for _, c := range append(cases, n.notes...) {
		fmt.Fprintf(n.out, "e2e: #824, %s: CASE: %s\n", question, c)
	}
	return wrong
}

// firstOfCast is the first answer that names another address than the one before the cast did, as an LG
// goes on naming that one at first; all count when none does.
func (n *onScreen) firstOfCast() int {
	for i, s := range n.said {
		now, _ := s.counts()
		if before, _ := n.said[0].counts(); now != before {
			return i
		}
	}
	return 0
}
