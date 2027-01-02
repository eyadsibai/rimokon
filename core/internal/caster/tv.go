package caster

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	proc "github.com/eyadsibai/rimokon/core/internal/shared/command"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// screen is a TV's player, found and answering: over DLNA, or a Google Cast device's.
type screen interface {
	// load hands it a video, and starts it.
	load(v handed) error
	stop()
	// stopOurs is for a stop that nobody asked for: what another sender has put on the TV since plays on,
	// where the TV can tell (#744).
	stopOurs()
	// others says whether something that's known to be another sender's is on the TV.
	others() bool
	pause()
	// play isn't waited for: an LG TV answers it when its player has opened, some 30 s later.
	play(wait time.Duration)
	// played is what it has answered to the last Play.
	played() toPlay
	// plays are the types that a DLNA TV says it plays, nil when it doesn't say.
	plays(ctx context.Context) []string
	// seek says whether the TV took it.
	seek(to float64) bool
	look() looked
	// place is where the video is and its length, as of the last look where that said so.
	place() (at float64, known bool, length float64)
	answers(ctx context.Context) bool
	close()
}

// handed is a video as a TV is told of it.
type handed struct {
	moving                 bool // load only on an idle receiver
	title, url, mime, subs string
	credits
	cover          string  // the address of a song's picture, "" for none
	start          float64 // for a Cast device, which can start further in
	seekable, live bool
	length         float64         // in seconds, for speakers; 0: not known
	app            string          // instead of all that: a YouTube video for the TV's YouTube app
	until          context.Context // it isn't to be sent once this is done; nil for never
	token          string          // the part of url that only this service has; "" for a link elsewhere
}

// looked is what a TV is doing, in DLNA's words: PLAYING, PAUSED_PLAYBACK, TRANSITIONING,
// STOPPED, NO_MEDIA_PRESENT, or "?" with no answer.
type looked struct {
	state string
	why   string // why a Cast device stopped: FINISHED, ERROR, INTERRUPTED, CANCELLED; "" when it doesn't say
	taken bool   // by another app
	gone  bool   // it can't be reached again on this connection
}

// toPlay is a TV's answer to Play. An error isn't always a refusal: an LG may answer one after 30 s,
// and play (dlna.Player.Play). So it's only to say what happened, once a video hasn't started.
type toPlay struct {
	none bool   // it hasn't answered yet, or can't have
	why  string // the error it answered, "" for none
}

// told ends the words for a video that didn't start with what the TV answered.
func (t toPlay) told() string {
	switch {
	case t.why != "":
		return ": it answered Play with " + t.why
	case t.none:
		return ", and never answered Play"
	}
	return ""
}

// unplayed is why a video that a TV took isn't playing in time, as far as is known (#770). A TV that has
// fetched some of it gets through the firewall, which plays no part in a video that isn't fetched from
// this computer (ours); one that's silent answers no look either.
func unplayed(said toPlay, ours, fetched, silent bool) error {
	why := "The TV didn't start playing"
	if fetched {
		why = "The TV fetched the start of the video but didn't play it"
	}
	if silent {
		return errors.New("The TV took the video, then stopped answering")
	}
	why += said.told()
	if ours && !fetched {
		why += ". If it never fetched the video, run: rimokon firewall"
	}
	return errors.New(why)
}

// clockWatch tells a TV that plays from one still getting ready by its clock, while starting:
// one fed a stream slower than it plays (a 4K60 link converted) may say TRANSITIONING all
// along, never PLAYING. The first position it gives only sets where it starts from; one that
// goes back (a TV fetching from the start again) starts it over.
type clockWatch struct {
	from, moved float64
	have, asked bool      // asked: where it is, this look
	said        string    // what it last said, as logged (RIMOKON_CAST_DEBUG)
	sameSince   time.Time // when a playing clock was last seen at a different position
	loaded      bool      // it has said it's loading since the load
	playing     time.Time // since when it has said PLAYING, look after look, while starting
	playedAt    float64   // and where its clock was then
	at          float64   // where a PLAYING said it was, this look
	known       bool      // and whether it said
	ran         bool      // its clock was seen to run on while it started
}

// stillPlaying is how long an LG that says PLAYING, its clock standing, takes to be believed
// after a load: longer than its stale PLAYING lasts.
const stillPlaying = 2 * time.Second

// standsFor is how long cast status counts on from when an LG's PLAYING after a load, its clock
// standing at 0:00, is believed (stillPlaying after it first says so), while the clock stands. An
// LG that has played the video before says STOPPED, then PLAYING at once, and plays; but its
// clock said 0:00 for about 7 s from that PLAYING, then 4, 5, 6: it lags the picture (#636). So
// status counts from when the PLAYING is believed, not from the PLAYING, and steps back no more
// than a second when it goes over to the TV's clock. Only such a load, one it hasn't said it's
// loading since: on a first load it says TRANSITIONING, and a PLAYING at 0:00 after that is
// where it is, as for a TV that buffers.
const standsFor = 8 * time.Second

// seekRunsFor is how far status counts on from where a playing TV was taken, or from where a
// resume went on, while graceSeek has the caster not believe what the TV says (#645): the grace,
// and a look slow to answer after it. Before, status stood there for the whole grace while the TV
// played on.
const seekRunsFor = graceSeek + 2*time.Second

// seekLag is how long after a TV takes a seek status counts on from (#645), until the TV's own clock
// is seen to run from there. The real LG's was 0 to 0.9 s late in 11 seeks of 2026-12-22, usually
// under 0.5 s, and 1.3-1.9 s in two captures before, after prev: no number fits them all, so it's
// only until then (taken). The DLNA, Samsung and Cast simulators go on at once, and no capture
// shows another TV lag: for them, none. A resume has no lag on any of them: the real LG (2026-12-22,
// 3 rounds) said TRANSITIONING at the paused second about 0.4 s after cast resume, then PLAYING a
// second on about 0.9 s after it, and on each second after that.
func seekLag(lg bool) time.Duration {
	if lg {
		return 500 * time.Millisecond
	}
	return 0
}

// taken is a seek a TV took as it played. Through graceSeek a TV may still say its old place, but
// one that says PLAYING past the new place, no further than it can have played since, and where the
// old one can't be by now, runs from there: it's followed at once (#666). In 11 seeks of the real
// LG, no answer after the seek gave the old place.
//
// It may land on the keyframe before instead: the real LG (2026-12-23), told to go to 0:35, said that
// for 0.7 s, then 0:30, and went on from there. So one that says an earlier second, no further back
// than keyframes are apart, and then goes on from it, runs from there (#781).
type taken struct {
	to       float64   // the place
	when     time.Time // zero: none
	from, on float64   // the old place then: no further back than from, no further on than on
	was      float64   // where status had it then
	seek     bool      // not a resume
	onward   bool      // one by so much forward: never to go back (further)
	there    bool      // it has said it's at the new place, so what it says next isn't the old one
	landed   float64   // the earlier second it has said
	landedAt time.Time // when it first did (zero: it hasn't)
}

// keyframes is how far apart a video's keyframes are at most, in seconds: x264 and x265 have one
// every 250 frames unless told otherwise, 10.4 s of a film.
const keyframes = 12

// resumedAt is instead a resume from there, where a TV said it was paused: it was nowhere else.
func resumedAt(to float64, now time.Time) taken {
	return taken{to: to, when: now, from: math.Inf(1), on: math.Inf(-1)}
}

// takes is a seek after this one, the TV being somewhere from least to most as it took it. If it
// wasn't seen to run after this one, it may still be at the place before both, or on the keyframe
// before this one's.
func (s taken) takes(to, least, most float64, now time.Time) taken {
	next := taken{to: to, when: now, was: most, seek: true}
	if !s.when.IsZero() {
		least, most = min(least, s.from), max(most, s.on+now.Sub(s.when).Seconds())
		if s.seek {
			least = min(least, s.to-keyframes)
		}
	}
	next.from, next.on = least, most
	return next
}

// says is what a PLAYING at tv tells of it: that the TV's clock runs from the new place, or from the
// keyframe before; or that it's there, and hasn't gone on. Neither, when that may be the old place
// still, or for no seek.
func (s *taken) says(tv float64, now time.Time) (runs, waits bool) {
	since := now.Sub(s.when).Seconds()
	past, on := math.Floor(tv)-math.Floor(s.to), math.Floor(tv)-math.Floor(s.landed)
	if past < 0 && !s.landedAt.IsZero() && on >= 1 && on <= now.Sub(s.landedAt).Seconds()+1 {
		return true, false // it may have come to its old place since, but it wasn't there as it landed
	}
	old := !s.there && tv <= s.on+since+1
	if s.seek && past < 0 && past >= -keyframes && !(old && tv >= math.Floor(s.from)) && (s.landedAt.IsZero() || on < 0) {
		s.landed, s.landedAt = tv, now
	}
	if past < 0 || old && tv >= s.from-1 {
		return false, false
	}
	s.there, s.landedAt = s.seek, time.Time{} // whatever it said before, it's there
	return past >= 1 && past <= since+1, past == 0
}

// further is where to take a TV that landed before where it was, though it was asked to go on by so
// much: twice as far from there, which is past the next keyframe for +5 or more, if they're
// 10 s apart. Whoever asked would only ask again. Once: wherever that lands, it stays. Not in a
// broadcast, where one TV could go on without the others. ok is false when it needn't, or when that's
// past the end.
func (s taken) further(length float64) (to float64, ok bool) {
	if !s.onward || s.landedAt.IsZero() || s.landed >= math.Floor(s.was) || s.to <= s.was {
		return 0, false
	}
	to = s.to + s.to - math.Floor(s.landed)
	return to, length <= 0 || to <= length-3
}

// goesOnFrom is where status counts on from, resumed at shown, for a TV that last said it was at tv:
// from the start of that second, if it said so as it was paused (said), or is an LG. The real one
// goes on from the start of its own, 0 to 0.8 s late (16 resumes, 2026-12-22); others may go on from
// inside it, but late too. What status is ahead by would add up with each resume (#666). A TV that
// said it was paused further on goes on from there: it may not have answered for a while before.
// behind is whether the TV has yet to come to that second.
func goesOnFrom(shown, tv float64, said, lg bool) (at float64, behind bool) {
	if said || lg {
		shown = math.Floor(shown)
	}
	if !said {
		return shown, false
	}
	return max(shown, tv), shown > math.Floor(tv)
}

// easePace is how fast status counts when it has come to a second the TV isn't at yet: the TV
// catches up 0.3 s in each, and no second shows for longer than about 1.4 s. Going back, or
// waiting there for the TV, up to 3 s after a seek, would show (#666).
const easePace = 0.7

// easesTo is how far status may count so, the TV at sure: until just short of three seconds on from
// that one, as its clock runs, or may start late after a seek; or of two, if it said the same second
// again: its clock may have stopped.
func easesTo(sure float64, runs bool) float64 {
	if runs {
		return math.Floor(sure) + 2.99
	}
	return math.Floor(sure) + 1.99
}

// easesFor is how long it takes from at to there: never 0, which runsOn takes for runOn.
func easesFor(at, to float64) time.Duration {
	return max(1, time.Duration((to-at)/easePace*float64(time.Second)))
}

// news is whether a TV that says PLAYING while it starts, since seconds after the load, is
// playing the new video; at and known are where it says it is, for a PLAYING. Just after a
// load an LG's DLNA renderer still says PLAYING for a moment, at 0:00, for the video before,
// before it says STOPPED and then TRANSITIONING while it loads (#629); and that PLAYING may come
// after a first STOPPED. So for an LG (stale) a PLAYING is the new video's once it has said
// it's loading since the load, which it does for seconds; or once its clock runs on in PLAYING,
// no further than the time since the load; or, its clock standing still, once it has said
// PLAYING for stillPlaying. Other TVs' PLAYING is: their stale answers weren't seen, and each
// load would take them a look or two longer. The TV's track isn't asked instead: the real LG's
// two videos were alike in length, and what it names while stale wasn't seen.
func (c *clockWatch) news(l looked, at float64, known, stale bool, now time.Time, since float64) bool {
	if loading(l.state) {
		c.loaded = true
	}
	if l.state != "PLAYING" {
		c.playing = time.Time{}
		return false
	}
	c.at, c.known = at, known
	if known && (c.have && at > c.from || !c.playing.IsZero() && at > c.playedAt) {
		c.ran = true
	}
	first := c.playing.IsZero() || known && at < c.playedAt
	if first {
		c.playing, c.playedAt = now, at
	}
	if !stale || c.loaded {
		return true
	}
	if first {
		return false
	}
	runs := known && at >= c.playedAt+1 && at <= since+1
	return runs || now.Sub(c.playing) >= stillPlaying
}

// stands is when a PLAYING it plays from was believed, stillPlaying after it first said so, for
// one whose clock says 0:00 and hasn't been seen to run, with no word of loading since the load
// (zero for any other): where status counts on from while the clock stands, for an LG
// (standsFor).
func (c *clockWatch) stands() time.Time {
	if !c.known || c.at >= 1 || c.ran || c.loaded || c.playing.IsZero() {
		return time.Time{}
	}
	return c.playing.Add(stillPlaying)
}

// observe records a playing TV's clock and reports forward movement.
func (c *clockWatch) observe(at float64, now time.Time) bool {
	advanced := c.have && at > c.from
	if !c.have || c.from != at || c.sameSince.IsZero() {
		c.sameSince = now
	}
	c.from, c.have = at, true
	return advanced
}

// stalled credits only the portion of the frozen clock interval supported by
// continuous stream reads. A buffering TV or a receiver that stopped fetching
// must not start a local playback estimate.
func (c *clockWatch) stalled(now time.Time, fetched Fetch) (time.Duration, bool) {
	if c.sameSince.IsZero() || now.Sub(c.sameSince) < 5*time.Second || !fetched.flowing(now) {
		return 0, false
	}
	from := c.sameSince
	if fetched.First.After(from) {
		from = fetched.First
	}
	return max(0, now.Sub(from)), true
}

// movesOn is whether the screen's clock has gone on 2 s since the start, asked only of a TV
// that says it's neither playing nor stopped.
// loading: what a TV says may be while it gets ready to play, or while it plays without saying so
// (an LG's TRANSITIONING, then LG_TRANSITIONING, with a 4K conversion).
func loading(state string) bool {
	switch state {
	case "PLAYING", "STOPPED", "NO_MEDIA_PRESENT", "PAUSED_PLAYBACK", "?", "": // (none: #639)
		return false
	}
	return true
}

func (c *clockWatch) movesOn(s screen, l looked) bool {
	if !loading(l.state) {
		return false
	}
	at, known, _ := s.place()
	c.asked = known
	switch {
	case !known:
		return false
	case !c.have || at < c.from:
		c.moved = 0
	default:
		c.moved += at - c.from
		c.ran = c.ran || at > c.from
	}
	c.from, c.have = at, true
	return c.moved >= 2
}

// note logs recognized playback states while the TV starts. DLNA can return
// arbitrary words, so an unknown state gets a fixed label in the log.
func (c *clockWatch) note(l looked, log func(level, line string)) {
	state := l.state
	switch state {
	case "PLAYING", "PAUSED_PLAYBACK", "TRANSITIONING", "LG_TRANSITIONING", "STOPPED", "NO_MEDIA_PRESENT", "?":
	default:
		state = "an unrecognized playback state"
	}
	said := "starting: the TV says " + state
	if c.asked {
		said += ", at " + clock(c.from)
	}
	if c.asked = false; said != c.said {
		c.said = said
		log("DEBUG", said)
	}
}

// ---------- DLNA ----------

type dlnaScreen struct {
	p          *dlna.Player
	unlessOver func(play, stop func())
	answered   func(level, line string) // RIMOKON_CAST_DEBUG: the TV's answers to Play, and to a load it refuses (nil: not logged)
	said       atomic.Pointer[toPlay]   // to the last one (nil: there was none)
	gave       *given
	log        func(level, line string) // (nil: a test's)
	unheard    bool                     // it answered nothing to the last jump (silent)
}

func (s *dlnaScreen) knows(g *given) { s.gave = g }

// notTaken is a TV that didn't take a video at all: it refused it or didn't answer, and Play
// wasn't sent. why is for the log.
type notTaken struct{ why string }

func (e *notTaken) Error() string { return "The TV refused the video" }

func (s *dlnaScreen) load(v handed) error {
	s.gave.add(v.url, v.token)
	load := s.p.Load
	ctx := cmp.Or(v.until, context.Background())
	if v.moving {
		if err := s.freeForMove(ctx); err != nil {
			return err
		}
		load = s.p.LoadIdle
	}
	asked := time.Now()
	if err := load(ctx, dlna.Video{Title: v.title, Artist: v.Artist, Album: v.Album, Cover: v.cover,
		URL: v.url, MIME: v.mime, Subs: v.subs, Seekable: v.seekable}); err != nil {
		why := dlna.Why(err)
		logAnswer(s.answered, "Load", why, asked)
		return &notTaken{why}
	}
	if v.moving {
		// No late Play after cancellation or after another sender's load.
		if got, err := s.p.MediaURI(ctx); err != nil || got != v.url {
			return errNotOurs
		}
		return s.p.Play(ctx, 10*time.Second)
	}
	s.play(60 * time.Second)
	return nil
}

func (s *dlnaScreen) stop()  { s.p.Stop(context.Background()) }
func (s *dlnaScreen) pause() { s.p.Pause(context.Background()) }

// sayWait is how long a TV has to say what's on it, before a stop or a load of the caster's own: less than
// a service that ends gives it (endWait).
const sayWait = 2 * time.Second

// stopOurs asks the TV what's on it first, as DLNA's Stop can't say which video it's for. A video that
// comes between the two is stopped all the same. One that the TV doesn't name so that it's surely ours is
// left alone: if it's ours after all, there's nothing more for the TV to fetch (takeBack).
func (s *dlnaScreen) stopOurs() {
	ctx, cancel := context.WithTimeout(context.Background(), sayWait)
	defer cancel()
	if uri, err := s.p.MediaURI(ctx); err == nil && s.gave.ours(uri) {
		s.stop()
	} else if s.log != nil {
		s.log("INFO", "what's on the TV isn't known to be ours: it's left alone")
	}
}

func (s *dlnaScreen) others() bool {
	ctx, cancel := context.WithTimeout(context.Background(), sayWait)
	defer cancel()
	uri, err := s.p.MediaURI(ctx)
	if err != nil || s.gave.ours(uri) {
		return false
	}
	state := s.p.State(ctx) // it may name what has ended, too
	return state == "PLAYING" || state == "PAUSED_PLAYBACK" || loading(state)
}

func (s *dlnaScreen) play(wait time.Duration) {
	waits := &toPlay{none: true}
	s.said.Store(waits)
	go s.unlessOver(func() {
		asked, why := time.Now(), ""
		err := s.p.Play(context.Background(), wait)
		if err != nil {
			why = dlna.Why(err)
		}
		if err == nil || dlna.Answered(err) {
			s.said.CompareAndSwap(waits, &toPlay{why: why}) // unless there's been another since
		}
		logAnswer(s.answered, "Play", why, asked)
	}, s.stopOurs)
}
func (s *dlnaScreen) played() toPlay {
	if said := s.said.Load(); said != nil {
		return *said
	}
	return toPlay{}
}

func (s *dlnaScreen) plays(ctx context.Context) []string { return s.p.Plays(ctx) }

// logAnswer has the log say what a TV answered to a command (an error, "" for none), and how long it
// took. log is nil without RIMOKON_CAST_DEBUG.
func logAnswer(log func(level, line string), command, why string, asked time.Time) {
	if log != nil {
		log("DEBUG", fmt.Sprintf("%s: %s after %.1fs", command, cmp.Or(why, "answered"), time.Since(asked).Seconds()))
	}
}
func (s *dlnaScreen) seek(to float64) bool {
	err := s.p.Seek(context.Background(), int64(to))
	s.unheard = err != nil && !dlna.Answered(err)
	return err == nil
}
func (s *dlnaScreen) silent() bool                     { return s.unheard }
func (s *dlnaScreen) look() looked                     { return looked{state: s.p.State(context.Background())} }
func (s *dlnaScreen) answers(ctx context.Context) bool { return s.p.Answers(ctx) }
func (s *dlnaScreen) close()                           {}
func (s *dlnaScreen) place() (float64, bool, float64) {
	at, known, length := s.p.Position(context.Background())
	return float64(at), known, float64(length)
}

// ---------- Google Cast ----------

// castWait is how long a Cast device may take for a command: it waits by itself for an app
// that has just started.
const castWait = 25 * time.Second

type castScreen struct {
	s interface {
		Do(wait time.Duration, req *jsonv.Object) (*jsonv.Object, error)
		Gone() bool
		Close()
	}
	log      func(level, line string)
	answered func(level, line string) // RIMOKON_CAST_DEBUG: its answers to load and Play (nil: not logged)
	last     *jsonv.Object            // the last look's answer
	gave     *given
}

func (c *castScreen) knows(g *given) { c.gave = g }

func (c *castScreen) ask(wait time.Duration, cmd string, fields ...any) (*jsonv.Object, error) {
	req := jsonv.NewObject().Set("cmd", cmd)
	for i := 0; i < len(fields); i += 2 {
		req.Set(fields[i].(string), fields[i+1])
	}
	asked := time.Now()
	answer, err := c.s.Do(wait, req)
	if name := map[string]string{"load": "Load", "play": "Play"}[cmd]; name != "" { // (a load plays it, too)
		why := ""
		if err != nil {
			why = withoutLinks(err.Error())
		}
		logAnswer(c.answered, name, why, asked)
	}
	if err != nil && cmd != "status" && cmd != "load" { // those two's are dealt with
		c.log("WARN", "cast "+cmd+": "+withoutLinks(err.Error()))
	}
	return answer, err
}

func seconds(t float64) jsonv.Number { return jsonv.Number(jsonv.FloatRepr(t)) }

func (c *castScreen) load(v handed) error {
	c.gave.add(cmp.Or(v.app, v.url), v.token)
	if v.app != "" {
		_, err := c.ask(30*time.Second, "youtube", "video", v.app)
		return err
	}
	if v.mime == "video/quicktime" { // the device takes a .mov's H.264 as MP4
		v.mime = "video/mp4"
	}
	_, err := c.ask(45*time.Second, "load", "idle_only", v.moving, "url", v.url, "mime", v.mime, "title", v.title,
		"artist", v.Artist, "album", v.Album, "cover", v.cover, "subs", v.subs, "start", seconds(v.start), "live", v.live)
	return err
}

func (c *castScreen) stop() { c.ask(castWait, "stop") }

func (c *castScreen) stopOurs() {
	if answer, _ := c.ask(castWait, "stop_ours", "given", c.gave.urls()); jsonv.Truthy(answer.Get("left")) {
		c.log("INFO", "what's on the Cast device isn't known to be ours: it's left alone")
	}
}

func (c *castScreen) others() bool {
	answer, _ := c.ask(castWait, "others", "given", c.gave.urls())
	return jsonv.Truthy(answer.Get("others"))
}

// standby is whether the device says that its TV is off. A load would turn it on.
func (c *castScreen) standby() bool {
	answer, _ := c.ask(10*time.Second, "standby")
	return jsonv.Truthy(answer.Get("standby"))
}

// saysOn is whether the device's latest status says that its TV isn't off. It isn't asked anew.
func (c *castScreen) saysOn() bool {
	answer, _ := c.ask(time.Second, "says_on")
	return jsonv.Truthy(answer.Get("on"))
}

func (c *castScreen) pause()                       { c.ask(castWait, "pause") }
func (c *castScreen) answers(context.Context) bool { return !c.s.Gone() }
func (c *castScreen) close()                       { c.s.Close() }

// played is nothing here: a load plays the video, and has its answer.
func (c *castScreen) played() toPlay { return toPlay{} }

func (c *castScreen) plays(context.Context) []string { return nil }

// play is waited for here: the session does one thing at a time.
func (c *castScreen) play(wait time.Duration) { c.ask(min(wait, castWait), "play") }

func (c *castScreen) seek(to float64) bool {
	_, err := c.ask(castWait, "seek", "t", seconds(to))
	return err == nil
}

func (c *castScreen) look() looked {
	st, err := c.ask(10*time.Second, "status")
	if c.last = st; err != nil {
		return looked{state: "?", gone: c.s.Gone()}
	}
	return looked{state: text(st.Get("state")), why: text(st.Get("idle_reason")), taken: jsonv.Truthy(st.Get("other_app"))}
}

func (c *castScreen) place() (float64, bool, float64) {
	return number(c.last.Get("position")), c.last.Has("position"), number(c.last.Get("duration"))
}

// ---------- which TV ----------

// tv is a TV videos are sent to. Its name, address and way are fixed; the rest is found, and
// found again when it doesn't answer.
type tv struct {
	name, host, via string
	speakers        *speakers // what it is instead, when via is viaSpeakers

	screen    screen
	model     string   // a Cast device's
	facing    string   // this computer's address that faces it
	addresses []string // its own: only they may fetch
	lg        bool     // an LG's DLNA renderer, which answers for the video before after a load (#629)
	late      bool     // an LG's player that came up while it was looked for: it may not take its first video (#690)
	wasOn     bool     // a Cast device has said in this queue that its TV is on: one that never does isn't believed about standby
	stayedOff bool     // it was woken in vain, so it isn't again
}

// sleeps is a screen that can say whether its TV is off.
type sleeps interface {
	standby() bool
	saysOn() bool
}

func (t *tv) cast() bool { return t.via == "chromecast" }

// finder finds a TV's player, and wakes a TV that's off.
type finder struct {
	port  func() int // the casting port, which a search goes out from too (nil: any)
	turns turns
	// the world, but for the tests
	dlna     func(ctx context.Context, host string, port int) (screen, error)
	cast     func(ctx context.Context, host string) (s screen, model string, err error)
	rimokon  func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) (ok bool)
	youtube  func(ctx context.Context, name, link string, said func(line string)) (took bool) // in the TV's own app
	kind     func(name string) string
	known    func(name string) bool                             // whether the settings have it
	where    func(ctx context.Context, name string) (tv, error) // that one, with its address; the default one for ""
	facing   func(ctx context.Context, host string) (string, error)
	stands   func(ctx context.Context, host string) []string
	settle   time.Duration                                             // a TV that's just been woken needs a moment more
	on       func(ctx context.Context, name, host string) device.Power // whether an LG says it's on (nil: not asked)
	wakeWait time.Duration                                             // maximum time for the LG renderer after a wake, or for a TV whose own app is to open (zero: one minute)
	app      func(name, host string) appTV                             // a TV with its own app, as its driver reaches it (nil: not asked)
}

// searchPort is the UDP port a search goes out from: the casting port, which the firewall
// lets the reply in to; 0, any, while RIMOKON_DLNA_PORT=0 has the server take none yet.
func (f *finder) searchPort() int {
	if f.port == nil {
		return 0
	}
	return f.port()
}

func newFinder(port func() int, log func(level, line string), debug bool) *finder {
	var answers func(level, line string)
	if debug {
		answers = log
	}
	return &finder{port: port, settle: 3 * time.Second, on: onNow, facing: dlna.Facing, stands: dlna.Addresses,
		rimokon: runRimokon, youtube: runYouTube,
		dlna: func(ctx context.Context, host string, port int) (screen, error) {
			p, err := dlna.FindPlayer(ctx, host, port)
			if err != nil {
				return nil, err
			}
			return &dlnaScreen{p: p, answered: answers, log: log}, nil
		},
		cast: func(ctx context.Context, host string) (screen, string, error) {
			receiver, err := device.GoogleCast()
			if err != nil {
				return nil, "", err
			}
			s, model, err := receiver.Connect(ctx, host)
			if err != nil {
				return nil, "", err
			}
			return &castScreen{s: s, log: log, answered: answers}, model, nil
		},
		kind: kindOf, known: inSettings, where: settingsTV, app: openApp}
}

// driverConfig is the TV on this line, for its driver.
func driverConfig(line *config.Dict) device.Config {
	c := device.Config{Name: line.Value("name"), Kind: line.Value("kind"), Host: line.Value("host"), Fields: map[string]string{}}
	for _, k := range line.Keys() {
		c.Fields[k] = line.Value(k)
	}
	return c
}

// onNow is what the TV of this name, at this address, says of its power.
func onNow(ctx context.Context, name, host string) device.Power {
	line := tvLine(name)
	if line == nil || line.Value("host") != host {
		return ""
	}
	d, err := device.Open(driverConfig(line))
	if err != nil {
		return ""
	}
	if r, ok := d.(device.OnReader); ok {
		return r.OnNow(ctx)
	}
	return ""
}

// onWait is how long an LG has to say whether it's on: no longer than the search beside it, so that a
// TV that's off isn't woken any later for it.
const onWait = 2 * time.Second

// asksOn asks an LG whether it's on, beside the search for its player: in standby that answers as well,
// and plays unseen. The answer is waited for; stop ends the question.
func (f *finder) asksOn(ctx context.Context, t tv) (on func() device.Power, stop func()) {
	if !t.lg || f.on == nil {
		return func() device.Power { return "" }, func() {}
	}
	ctx, stop = context.WithCancel(ctx)
	answer := make(chan device.Power, 1)
	go func() {
		short, cancel := context.WithTimeout(ctx, onWait)
		defer cancel()
		answer <- f.on(short, t.name, t.host)
	}()
	return sync.OnceValue(func() device.Power {
		select {
		case on := <-answer:
			return on
		case <-ctx.Done():
			return ""
		}
	}), stop
}

// inSettings is whether a TV of just this name is set up. While the settings can't be read it counts as
// one: whatever needs its address says why then.
func inSettings(name string) bool {
	s, err := config.Settings()
	if err != nil {
		return true
	}
	_, tvs := config.TVs(s)
	return tvs[name] != nil
}

// settingsTV is the TV of this name, or the default one for "", and its address. An error is a noTV.
func settingsTV(ctx context.Context, name string) (t tv, err error) {
	if t.name = name; name == "" {
		t.name, t.host, err = tvTarget(ctx)
	} else {
		t.host, err = tvHost(ctx, name)
	}
	if err == nil {
		t.via = (&command{stderr: os.Stderr}).via(t.name)
	}
	return t, err
}

// timedOut is whether err is a TV that hadn't answered yet: no reply to discovery, or a step
// its deadline cut short.
func timedOut(err error) bool {
	return errors.Is(err, dlna.ErrDiscoveryTimeout) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

func kindOf(name string) string {
	if line := tvLine(name); line != nil {
		return line.Value("kind")
	}
	return ""
}

// runRimokon runs rimokon for one TV. Anything a command line shouldn't show goes on its stdin.
func runRimokon(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
	r, err := runIn(ctx, rimokonEnv(name), wait, stdin, naming.New, args...)
	return err == nil && r.code == 0
}

// tvLeft is a TV that the service doesn't go on with by itself, in status's words.
type tvLeft string

func (e tvLeft) Error() string { return string(e) }

const (
	errOff  tvLeft = "The TV was turned off"
	errLost tvLeft = "Lost the TV"
)

var errStaysOff = errors.New("the TV is off and didn't turn on; rimokon doctor says whether it can be woken")

// youtubeTime is how long rimokon youtube has for a TV: it gives up first, by itself.
const youtubeTime = youtube.Most + 20*time.Second

// runYouTube has a TV's own YouTube app play a link. said gets each line that rimokon youtube prints meanwhile.
func runYouTube(ctx context.Context, name, link string, said func(line string)) (took bool) {
	if demomode.Active() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, youtubeTime)
	defer cancel()
	r, err := proc.Follow(ctx, []string{naming.New, "tv", "youtube", "--stdin"}, rimokonEnv(name), link+"\n", said)
	return err == nil && r.Code == 0
}

// find is the TV with a screen that answers: the one it had when that still does. The TV given
// isn't changed. One that's off is turned on, but for a video that nobody asked for just now
// (unasked): then it's a tvLeft. note says what's going on meanwhile.
func (f *finder) find(ctx context.Context, was tv, unasked bool, note func(string)) (*tv, error) {
	t := was
	t.late, t.lg = false, !t.cast() && device.About(f.kind(t.name)).LatePlayer
	isOn, stop := f.asksOn(ctx, t)
	defer stop()
	var err error
	if t.screen == nil || !t.screen.answers(ctx) {
		if t.cast() {
			note("Connecting to the Cast device…")
		} else {
			note("Finding the TV…")
		}
		first, asked := dlna.Insist(ctx)
		err = f.open(first, &t)
		t.late = t.lg && asked.Load() > 1
	}
	if err == nil && isOn() == device.Asleep {
		err = errStaysOff // its player answers all the same, and plays unseen
	}
	if err != nil {
		if err = f.wake(ctx, &t, err, isOn, unasked, note); err != nil {
			return nil, err
		}
	}
	// Each time: this computer's address can change while the service runs, and the TV's too
	facing, err := f.facing(ctx, t.host)
	if err == nil {
		t.facing = facing
	} else if t.facing == "" { // else its name doesn't resolve right now, and last time's still serves
		if t.screen != was.screen {
			t.screen.close()
		}
		return nil, err
	}
	// A lookup that failed gives the name alone: its own requests would be refused then
	if found := f.stands(ctx, t.host); len(found) > 1 || t.addresses == nil || !slices.Contains(t.addresses, t.host) {
		t.addresses = found
	}
	return &t, nil
}

// open finds t's player, or connects to it. Its screen is nil when that fails.
func (f *finder) open(ctx context.Context, t *tv) (err error) {
	var s screen
	if t.cast() {
		s, t.model, err = f.cast(ctx, t.host)
	} else {
		s, err = f.dlna(ctx, t.host, f.searchPort())
	}
	if t.screen = nil; err == nil {
		t.screen = f.turns.screen(t.host, s)
	}
	return err
}

// wake turns a TV on, and finds its player. why is what there was instead of one.
func (f *finder) wake(ctx context.Context, t *tv, why error, isOn func() device.Power, unasked bool, note func(string)) error {
	if t.cast() && device.About(f.kind(t.name)).Cast == device.ByGoogleCast {
		return why // nothing to wake: a Chromecast is on while its TV is
	}
	if ctx.Err() != nil {
		return ctx.Err() // nor for a command that's been replaced
	}
	power := isOn()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	on := errors.Is(why, dlna.ErrDiscoveryTimeout) && power == device.On
	if power == device.Asleep {
		why = errStaysOff
	}
	if unasked && !on { // it was on a moment ago: whoever turned it off doesn't want it on again
		if power == device.Asleep {
			return errOff
		}
		if !pause(ctx, f.settle) { // or it was just busy
			return ctx.Err()
		}
		if f.open(ctx, t) != nil {
			return cmp.Or[error](ctx.Err(), errLost)
		}
		return nil
	}
	if t.stayedOff && !on {
		return why // it was woken in vain already
	}
	if t.late = on; on { // one that's woken gets its moment before the load
		note("Waiting for the TV's player…")
	} else {
		note("Waking the TV…")
		away, wait := remoteReceiver(t.name, t.host), 15*time.Second
		if away {
			wait = wakeAway
		}
		if woken := f.rimokon(ctx, t.name, "", wait, "tv", "on"); away && !woken {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !device.About(f.kind(t.name)).WakeOnLAN { // nothing turns it on, so rimokon on knows no more
				return why
			}
			return errAwayOff // no use in waiting for it
		}
	}
	// An LG's SSAP can answer tens of seconds before its DLNA renderer.
	// Wait for the renderer within a single deadline after the wake.
	ready := ctx
	if t.lg {
		var cancel context.CancelFunc
		ready, cancel = context.WithTimeout(ctx, cmp.Or(f.wakeWait, time.Minute))
		defer cancel()
	}
	if !on {
		f.rimokon(ready, t.name, "", 60*time.Second, "wait-tv", "45")
		if power == device.Asleep { // where it answers wait-tv as well
			f.comesOn(ready, *t)
		}
		if !t.cast() && !pause(ready, f.settle) || ready.Err() != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return why
		}
	}
	ready, _ = dlna.Insist(ready)
	for {
		gap := time.Second
		began := time.Now()
		err := f.open(ready, t)
		if on { // a search asks each second, and so goes on asking
			gap -= time.Since(began)
		}
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// At the deadline, what was cut short by it says less than the timeout before;
		// an answer of another kind says more (#625)
		if t.lg && ready.Err() != nil && timedOut(err) {
			return why
		}
		if !t.lg || !errors.Is(err, dlna.ErrDiscoveryTimeout) {
			return err
		}
		why = err
		if !pause(ready, gap) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return why
		}
	}
}

// comesOn waits until an LG no longer says that it's in standby, or for ctx's end.
func (f *finder) comesOn(ctx context.Context, t tv) {
	for {
		on, stop := f.asksOn(ctx, t)
		says := on()
		stop()
		if says == device.On || says == device.Dark || !pause(ctx, time.Second) {
			return
		}
	}
}

// pause waits, and says whether ctx still goes on.
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
