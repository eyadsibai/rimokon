package youtube

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/urlopen"
)

// YouTube's lounge: how a phone's cast button tells a TV's YouTube app what to play
// (ytlounge.py). The TV's app has a screen id (LG: from DIAL; a Google Cast device: from
// its MDX namespace); the lounge gives that screen a token, a remote binds to it, and
// then sends it commands and reads its events.

// LinkOf is the environment variable that says whose link to the TV's YouTube app a pipe has, when it isn't
// that of a remote on this computer: ".phone".
const LinkOf = "RIMOKON_YOUTUBE_LINK"

// Lounge is YouTube's lounge service (tests change it).
var Lounge = "https://www.youtube.com/api/lounge"

// KeyError is a lounge reply without a field it should have: Python's KeyError, which
// says the field's name quoted.
type KeyError string

func (e KeyError) Error() string { return py.Repr(string(e)) }

// Event is one event from the lounge: its number, its name and its data.
type Event struct {
	N    int
	Name string
	Data any
}

// Events are the events in a lounge reply, each to each until it returns false. A reply
// is pieces of "<length>\n<json list>", a list spread over several lines; a piece is
// taken as whole once it parses.
func Events(lines func() (string, bool), each func(Event) bool) {
	var piece []string
	inPiece := false
	for {
		line, ok := lines()
		if !ok {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if !inPiece {
			if py.IsDigits(line) {
				inPiece, piece = true, nil
			}
			continue
		}
		piece = append(piece, line)
		if !strings.HasSuffix(line, "]") {
			continue
		}
		v, err := py.Load([]byte(strings.Join(piece, "\n")))
		if err != nil {
			continue
		}
		inPiece = false
		list, _ := v.([]any)
		for _, e := range list {
			pair, _ := e.([]any)
			if len(pair) < 2 {
				continue
			}
			num, _ := pair[0].(py.Number)
			ev, _ := pair[1].([]any)
			if len(ev) == 0 {
				continue
			}
			name, _ := ev[0].(string)
			var data any
			if len(ev) > 1 {
				data = ev[1]
			}
			n := 0
			fmt.Sscan(string(num), &n)
			if !each(Event{n, name, data}) {
				return
			}
		}
	}
}

// LinesOf is text a line at a time, for Events.
func LinesOf(text string) func() (string, bool) {
	ls := py.SplitLines(text)
	i := 0
	return func() (string, bool) {
		if i >= len(ls) {
			return "", false
		}
		i++
		return ls[i-1], true
	}
}

// UUID4 is uuid.uuid4().
func UUID4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

// UUID5DNS is uuid.uuid5(uuid.NAMESPACE_DNS, name).
func UUID5DNS(name string) string {
	ns := []byte{0x6b, 0xa7, 0xb8, 0x10, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}
	h := sha1.Sum(append(ns, name...))
	b := h[:16]
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

func formatUUID(b []byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Bind links to a YouTube screen as a remote called name (the app shows it), with device
// as its id ("" for a new one). Returns the parameters every request on the link
// carries, and the events it opens with. A KeyError is an answer of the lounge's in which the
// screen isn't there.
func Bind(ctx context.Context, screen, name, capabilities, device string) (urlopen.Form, []Event, error) {
	text, err := urlopen.TextContext(ctx, lounge()+"/pairing/get_lounge_token_batch", []byte(urlopen.Form{"screen_ids", screen}.Encode()), nil, 10*time.Second)
	if err != nil {
		return nil, nil, err
	}
	v, err := py.Load([]byte(text))
	if err != nil {
		return nil, nil, err
	}
	screens, _ := py.AsObject(v).Get("screens").([]any)
	if len(screens) == 0 {
		return nil, nil, KeyError("screens")
	}
	tok, ok := py.AsObject(screens[0]).Get("loungeToken").(string)
	if !ok {
		return nil, nil, KeyError("loungeToken")
	}
	if device == "" {
		device = UUID4()
	}
	q := urlopen.Form{"device", "REMOTE_CONTROL", "id", device, "name", name, "app", "youtube-desktop",
		"mdx-version", "3", "loungeIdToken", tok, "VER", "8", "v", "2", "theme", "cl",
		"capabilities", capabilities, "ui", "", "TYPE", "", "CVER", "1", "zx", "x", "t", "1"}
	raw, err := urlopen.TextContext(ctx, lounge()+"/bc/bind?"+q.With("RID", "1").Encode(), []byte(urlopen.Form{"count", "0"}.Encode()), nil, 10*time.Second)
	if err != nil {
		return nil, nil, err
	}
	var events []Event
	ids := map[string]any{}
	Events(LinesOf(raw), func(e Event) bool {
		events = append(events, e)
		ids[e.Name] = e.Data
		return true
	})
	sid, ok1 := ids["c"].(string)
	gs, ok2 := ids["S"].(string)
	if !ok1 || !ok2 {
		return nil, nil, KeyError("c")
	}
	return q.With("SID", sid, "gsessionid", gs), events, nil
}

// Send sends a link's nth command (from 0); aid is the last event received on it.
func Send(ctx context.Context, q urlopen.Form, n, aid int, command string, args urlopen.Form) error {
	form := urlopen.Form{"count", "1", "ofs", fmt.Sprint(n), "req0__sc", command}
	for i := 0; i+1 < len(args); i += 2 {
		form = append(form, "req0_"+args[i], args[i+1])
	}
	_, err := urlopen.TextContext(ctx, lounge()+"/bc/bind?"+q.With("RID", fmt.Sprint(n+2), "AID", fmt.Sprint(aid)).Encode(),
		[]byte(form.Encode()), nil, 10*time.Second)
	return err
}

// Stream reads a link's events (RID=rpc), each to each until it says stop; a read that
// times out ends it with timedOut. It ends with ctx.
func Stream(ctx context.Context, q urlopen.Form, aid int, timeout time.Duration, each func(Event) bool) (timedOut bool, err error) {
	u := lounge() + "/bc/bind?" + q.With("RID", "rpc", "AID", fmt.Sprint(aid), "CI", "0", "TYPE", "xmlhttp").Encode()
	resp, err := urlopen.OpenContext(ctx, u, nil, nil, timeout)
	if err != nil {
		if ue, ok := err.(urlopen.URLError); ok && ue.HeaderTimeout { // Python's TimeoutError: listen again
			return true, nil
		}
		return false, err
	}
	defer resp.Body.Close()
	br := bufio.NewReader(resp.Body)
	var readErr error
	Events(func() (string, bool) {
		line, err := br.ReadString('\n')
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			if line == "" {
				return "", false
			}
		}
		return py.DecodeIgnore([]byte(line)), true
	}, each)
	var ne interface{ Timeout() bool }
	if readErr != nil && errors.As(readErr, &ne) && ne.Timeout() {
		return true, nil
	}
	return false, readErr
}

// ---------- playing a video, and seeing that it plays ----------
// Telling the app once isn't enough: just after it starts, or while it asks "who's
// watching?", it queues the video and plays nothing. So say it again until the app itself
// reports this video playing.

// Resend is how long PlayOn waits for the app to say it plays before telling it again
// (tests change it).
var Resend = 10 * time.Second

// Most is the longest that playing a video takes, the TV's start and the wait for an account
// included: who runs rimokon youtube waits longer than that for it.
const Most = 3 * time.Minute

// What rimokon youtube says on a line of its own, once, when a video takes longer. The remotes and the
// agents' tool know each by its words.
const (
	Waking  = "the TV is off: turning it on"
	Waiting = "waiting for the TV's YouTube app; if it asks who's watching, pick an account"
)

// What a video waits for.
const (
	ForTV      = "waking"  // the TV to be on
	ForAccount = "account" // the app to play it: somebody may have to choose an account on the TV
)

// WaitsFor is what a video waits for, by a line of the command that plays it, and "" for any other line.
// (rimokon move says which TV first.)
func WaitsFor(line string) string {
	switch {
	case strings.HasSuffix(line, Waking):
		return ForTV
	case strings.HasSuffix(line, Waiting):
		return ForAccount
	}
	return ""
}

// WithoutWaits is what such a command printed, without what it waited for: once it has ended that's over.
func WithoutWaits(out string) string {
	lines := strings.Split(out, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return WaitsFor(line) != "" }), "\n")
}

// PlayingStates are the app's states that mean the video plays: playing, or an ad before it.
var PlayingStates = map[string]bool{"1": true, "1081": true}

// Link is a remote's link to a YouTube app, which Bind made: what was sent on it, and what the app said.
type Link struct {
	q urlopen.Form

	mu    sync.Mutex
	sent  int           // the commands so far
	aid   int           // the number of the last event
	video string        // the video that the app said last that it plays, "" for none
	state string        // and what that does (PlayingStates)
	says  chan struct{} // it has just said what it plays
}

// NewLink is a link with the events that it opened with.
func NewLink(q urlopen.Form, opening []Event) *Link {
	l := &Link{q: q, says: make(chan struct{}, 1)}
	for _, e := range opening {
		l.hear(e)
	}
	return l
}

// hear takes in an event.
func (l *Link) hear(e Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.aid = e.N
	d := py.AsObject(e.Data)
	if d == nil || e.Name != "nowPlaying" && e.Name != "onStateChange" {
		return
	}
	if e.Name == "nowPlaying" || py.Truthy(d.Get("videoId")) {
		l.video = strOr(d, "videoId")
	}
	l.state = strOr(d, "state")
	if e.Name == "nowPlaying" {
		select {
		case l.says <- struct{}{}:
		default:
		}
	}
}

// plays says whether the app's last word is that it plays vid.
func (l *Link) plays(vid string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.video == vid && PlayingStates[l.state]
}

// send sends the app a command.
func (l *Link) send(ctx context.Context, command string, args urlopen.Form) error {
	l.mu.Lock()
	n, aid := l.sent, l.aid
	l.sent++
	l.mu.Unlock()
	return Send(ctx, l.q, n, aid, command, args)
}

// listen reads what the app says, for as long as Stream does.
func (l *Link) listen(ctx context.Context, timeout time.Duration, goOn func() bool) (timedOut bool, err error) {
	l.mu.Lock()
	aid := l.aid
	l.mu.Unlock()
	return Stream(ctx, l.q, aid, timeout, func(e Event) bool { l.hear(e); return goOn() })
}

// Listen hears what the app says until ctx ends or the link is gone, for Plays.
func (l *Link) Listen(ctx context.Context) {
	for ctx.Err() == nil {
		began := time.Now()
		timedOut, err := l.listen(ctx, 2*time.Minute, func() bool { return true })
		if !timedOut && (err != nil || time.Since(began) < time.Second) {
			return
		}
	}
}

// ErrSilent is an app that doesn't answer what it plays.
var ErrSilent = errors.New("the TV's YouTube app doesn't say what it plays")

// answerWait is how long it may take for that. On a new link a real LG's app once said nothing for 5 s, while it asked
// who's watching, and then all at once.
const answerWait = 10 * time.Second

// Plays asks the app whether it has a video on, playing or paused, while Listen hears it. What it said before doesn't
// count. On links that were seven seconds old and more a real LG's app answered within half a second: with the video
// while one played, and with none on its home page and while it asked who's watching, when it was quiet (2 January
// 2027, #152).
func (l *Link) Plays(ctx context.Context) (bool, error) {
	select {
	case <-l.says:
	default:
	}
	if err := l.send(ctx, "getNowPlaying", nil); err != nil {
		return false, err
	}
	select {
	case <-l.says:
	case <-time.After(Paced(answerWait)):
		return false, ErrSilent
	case <-ctx.Done():
		return false, ctx.Err()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.video != "" || l.state != "", nil
}

// PlayOn tells the YouTube app to play vid from start (seconds), until the app says it does (true) or
// ctx ends. Each time before it tells the app again it calls again, whose error ends it. false with no
// error is a link that ended at once (the link itself is gone): link again.
func PlayOn(ctx context.Context, l *Link, vid string, start int, again func() error) (bool, error) {
	tell := func() (time.Time, error) {
		err := l.send(ctx, "setPlaylist", urlopen.Form{"videoId", vid, "currentTime", strconv.Itoa(start),
			"currentIndex", "0", "videoIds", vid, "listId", "", "audioOnly", "false"})
		return time.Now(), err
	}
	told, err := tell()
	if err != nil {
		return false, err
	}
	for ctx.Err() == nil {
		if time.Since(told) > Paced(Resend) {
			if err := again(); err != nil {
				return false, err
			}
			if told, err = tell(); err != nil {
				return false, err
			}
		}
		began := time.Now()
		timedOut, err := l.listen(ctx, Paced(3*time.Second), func() bool { return !l.plays(vid) })
		if l.plays(vid) {
			return true, nil
		}
		if timedOut {
			continue // nothing new for a moment: see whether to say it again
		}
		if err != nil {
			return false, err
		}
		if time.Since(began) < time.Second {
			return false, nil // the link is gone
		}
	}
	return false, ctx.Err()
}

// strOr is str(d[key]) when d has key, else "".
func strOr(d *py.Object, key string) string {
	if d.Has(key) {
		return py.Str(d.Get(key))
	}
	return ""
}

// ---------- telling the app once (casttube's way) ----------

// sidRe and gsessionRe find the link's ids in a bind's answer, as casttube does.
var (
	sidRe      = lazy.Pattern(`"c","(.*?)","`)
	gsessionRe = lazy.Pattern(`"S","(.*?)"]`)
)

// castTubeBind is casttube's bind, but for the remote's name (the TV shows it): Beam, where
// casttube said "Python".
var castTubeBind = urlopen.Form{"device", "REMOTE_CONTROL", "id", "aaaaaaaaaaaaaaaaaaaaaaaaaa", "name", "Beam",
	"mdx-version", "3", "pairing_type", "cast", "app", "android-phone-13.14.55"}

// loungeTimeout is how long each of PlayOnce's requests may take.
const loungeTimeout = 15 * time.Second

// PlayOnce tells the YouTube app with that lounge screen id to play vid from start (seconds), once, and
// returns: what pychromecast's YouTube controller (casttube's play_video) did for a Cast
// device. It binds as casttube does (a new link; the remote called Beam, not "Python"),
// then sends setPlaylist; it doesn't wait for the app to say it plays. Each request has
// pychromecast's 15 s timeout (its TimeoutYouTubeSession, given chromecast.py's request
// timeout), or what's left of ctx's time, and its errors are urllib's words, never the link.
// Once ctx is done no request is begun (one under way goes on until its time is up).
func PlayOnce(ctx context.Context, screen, vid string, start int) error {
	wait := func() time.Duration {
		if end, ok := ctx.Deadline(); ok {
			return max(time.Millisecond, min(loungeTimeout, time.Until(end)))
		}
		return loungeTimeout
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	text, err := urlopen.Text(lounge()+"/pairing/get_lounge_token_batch", []byte(urlopen.Form{"screen_ids", screen}.Encode()),
		map[string]string{"Origin": "https://www.youtube.com/"}, wait())
	if err != nil {
		return err
	}
	v, err := py.Load([]byte(text))
	if err != nil {
		return err
	}
	screens, _ := py.AsObject(v).Get("screens").([]any)
	if len(screens) == 0 {
		return KeyError("screens")
	}
	tok, ok := py.AsObject(screens[0]).Get("loungeToken").(string)
	if !ok {
		return KeyError("loungeToken")
	}
	headers := map[string]string{"Origin": "https://www.youtube.com/", "X-YouTube-LoungeId-Token": tok}
	q := urlopen.Form{"RID", "0", "VER", "8", "CVER", "1"}
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := urlopen.Text(lounge()+"/bc/bind?"+q.Encode(), []byte(castTubeBind.Encode()), headers, wait())
	if err != nil {
		return err
	}
	sid, gs := sidRe.FindStringSubmatch(raw), gsessionRe.FindStringSubmatch(raw)
	if sid == nil || gs == nil {
		return errors.New("'NoneType' object has no attribute 'group'") // casttube's, as it was
	}
	q = urlopen.Form{"SID", sid[1], "gsessionid", gs[1], "RID", "1", "VER", "8", "CVER", "1"}
	form := urlopen.Form{"req0__sc", "setPlaylist", "req0_currentTime", strconv.Itoa(start), "req0_currentIndex", "-1",
		"req0_audioOnly", "false", "req0_videoId", vid, "count", "1"}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = urlopen.Text(lounge()+"/bc/bind?"+q.Encode(), []byte(form.Encode()), headers, wait())
	return err
}
