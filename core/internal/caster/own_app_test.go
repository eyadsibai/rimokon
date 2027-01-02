package caster

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// room is a TV that plays the link in its own YouTube app, as its driver would reach it. All of it is under its wall's lock.
type room struct {
	w       *wall
	power   string // its own word; "" is for one that doesn't say
	app     string // in front; "" as well
	gone    bool   // it doesn't answer
	deep    bool   // nor once it has said that it's off
	dumb    bool   // its kind doesn't say what it plays, nor jumps
	quiet   bool   // its app doesn't answer now
	itself  bool   // the command that opens its app wakes it
	stuck   bool   // it takes no jump
	short   bool   // or not all of it
	video   *device.Playing
	at      time.Time // when that was where it says
	comesOn func()    // what a wake does; the lock isn't held
	looks   int
	jumps   []string
	closed  bool
}

const ourVideo = "dQw4w9WgXcQ"

func (r *room) wakes() bool { return !r.itself }
func (r *room) tells() (is bool) {
	r.w.put(func() { is = !r.dumb })
	return is
}
func (r *room) close() { r.w.put(func() { r.closed = true }) }

func (r *room) state(context.Context) (st device.Inventory) {
	r.w.put(func() {
		if r.looks++; !r.gone {
			st = device.Inventory{Reachable: true, Power: r.power, App: r.app}
			r.gone = r.deep && device.PoweredOff(r.power)
		}
	})
	return st
}

func (r *room) plays(context.Context) (p *device.Playing, err error) {
	r.w.put(func() {
		r.looks++
		if r.quiet {
			err = errors.New("no answer")
		} else if r.video != nil {
			now := *r.video
			if now.State == "playing" {
				now.Position += r.w.at.Sub(r.at)
			}
			p = &now
		}
	})
	return p, err
}

func (r *room) seek(_ context.Context, to float64) (landed float64, err error) {
	r.w.put(func() {
		r.jumps = append(r.jumps, clock(to))
		if r.stuck {
			landed, err = -1, errors.New("no")
			return
		}
		if landed = to; r.short {
			landed, err = to/2, errors.New("it got no further")
		}
		if r.video != nil {
			r.video.Position, r.at = time.Duration(landed)*time.Second, r.w.at
		}
	})
	return landed, err
}

// rooms gives these TVs of the wall an app that can be asked: each is on, and plays our video from its start as soon as
// it's given the link. What rimokon is told to do there goes for the video too.
func (w *wall) rooms(names ...string) map[string]*room {
	all := map[string]*room{}
	for _, name := range names {
		all[name] = &room{w: w, power: "Active"}
	}
	w.finder.app = func(name, _ string) appTV {
		if r := all[name]; r != nil {
			return r
		}
		return nil
	}
	rimokon := w.finder.rimokon
	w.finder.rimokon = func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
		r, what := all[name], strings.Join(args, " ")
		if !rimokon(ctx, name, stdin, wait, args...) || r == nil {
			return r == nil
		}
		if r.comesOn != nil && (what == "tv on" || r.itself && what == "tv youtube --stdin") {
			r.comesOn()
		}
		w.put(func() {
			switch what {
			case "tv youtube --stdin":
				r.shows(ourVideo, "playing", time.Duration(youtube.Start(stdin))*time.Second)
			case "tv pause":
				r.video.State, r.video.Position, r.at = "paused", r.video.Position+w.at.Sub(r.at), w.at
			case "tv play":
				r.video.State, r.at = "playing", w.at
			}
		})
		return true
	}
	w.prep.visit = nowhere
	w.prep.resolve = func(context.Context, string, *Encoder) (*Link, error) {
		return &Link{Title: "A song", Info: Info{Streams: []Stream{}}}, nil
	}
	return all
}

// shows has its app play this from there. The wall's lock is held.
func (r *room) shows(id, state string, at time.Duration) {
	r.video, r.at = &device.Playing{App: "YouTube", ID: id, State: state, Position: at, Duration: 10 * time.Minute}, r.w.at
}

// asked waits until what this TV says now has been heard.
func (w *wall) asked(r *room) {
	w.t.Helper()
	var since int
	w.put(func() { since = r.looks })
	w.until("more looks at a TV's app", func() (done bool) {
		w.put(func() { done = r.looks > since+2*stateEvery || r.closed })
		return done
	})
}

func (w *wall) message(name string) string { return text(w.row(name).Get("message")) }

// says waits until a TV's line says this.
func (w *wall) says(name, want string) {
	w.t.Helper()
	w.until(name+" to say "+want, func() bool { return w.message(name) == want })
}

const (
	inApp      = "In its YouTube app"
	inAppBlind = inApp + ". Rimokon can't tell when the video ends there"
)

// A TV in its own app is where that says, and does what it says, from its own remote too. Without a TV that's cast to, it
// leads.
func TestWhatATVInItsOwnAppSays(t *testing.T) {
	w, to := newWall(t, "lg lg", "sam samsung")
	tvs := w.rooms("lg", "sam")
	tvs["sam"].dumb, tvs["sam"].power = true, "on"
	w.do("play", to, aYouTubeLink)
	w.states("lg playing", "sam playing")
	w.says("lg", inApp)
	w.says("sam", inAppBlind)
	w.pass(40 * time.Second)
	w.until("the place", func() bool { return w.place("lg") == 40 })
	w.asked(tvs["lg"])
	st := w.Status()
	if text(st.State.Get("leader")) != "lg" || st.State.Get("position") != 40 || st.State.Get("duration") != 600 || w.place("sam") != 0 {
		t.Error(jsonv.Dumps(st.State, true))
	}

	w.put(func() { tvs["lg"].shows(ourVideo, "paused", 45*time.Second) }) // from its own remote
	w.states("lg paused", "sam playing")
	w.pass(graceSeek + time.Second)
	w.asked(tvs["lg"])
	if at, said := w.place("lg"), w.message("lg"); at != 45 || said != inApp {
		t.Errorf("paused at %d, and it says %q", at, said)
	}
	w.do("resume", nil)
	w.states("lg playing", "sam playing")
	w.do("pause", nil)
	w.states("lg paused", "sam paused")
	w.says("sam", inAppBlind)

	// Its app says nothing for a while, and then again
	w.do("resume", nil)
	w.pass(graceSeek + time.Second)
	w.put(func() { tvs["lg"].quiet = true })
	w.says("lg", inAppBlind)
	if lead, at := text(w.Status().State.Get("leader")), w.place("lg"); lead != "" || at != 0 {
		t.Errorf("%q leads and lg is at %d, which nobody knows", lead, at)
	}
	w.put(func() { tvs["lg"].quiet = false })
	w.says("lg", inApp)
}

// What a TV in its own app says ends its part in the broadcast, and the broadcast once it was the last. With another app
// in front, it doesn't count that YouTube's last word is that it plays, or that it's paused.
func TestWhatEndsATVInItsOwnApp(t *testing.T) {
	const otherVideo = "M7lc1UVf-VE"
	near := 9*time.Minute + 40*time.Second
	for what, c := range map[string]struct {
		does  func(r *room)
		later time.Duration // until it's taken to be over
		ends  string
	}{
		"turned off":              {func(r *room) { r.power = "Suspend" }, 0, "stopped " + appOff},
		"in standby":              {func(r *room) { r.power = "standby" }, 0, "stopped " + appOff},
		"off, and silent":         {func(r *room) { r.power, r.deep, r.quiet = "Active Standby", true, true }, 0, "stopped " + appOff},
		"another app":             {func(r *room) { r.app, r.video = "netflix", nil }, 0, "stopped " + appBehind},
		"another app, says Roku":  {func(r *room) { r.app, r.dumb = "12", true }, appLeft, "stopped " + appBehind},
		"Netflix over ours":       {func(r *room) { r.app = "netflix" }, appLeft, "stopped " + appBehind},
		"Netflix, ours paused":    {func(r *room) { r.app = "netflix"; r.shows(ourVideo, "paused", time.Minute) }, appLeft, "stopped " + appBehind},
		"another video":           {func(r *room) { r.shows(otherVideo, "playing", 0) }, 0, "stopped " + appOther},
		"stopped":                 {func(r *room) { r.video = nil }, 0, "stopped " + appStopped},
		"played out":              {func(r *room) { r.shows(ourVideo, "playing", near) }, 30 * time.Second, "finished "},
		"played out, off at once": {func(r *room) { r.shows(ourVideo, "playing", near) }, 30 * time.Second, "finished "},
		"no answer":               {func(r *room) { r.gone, r.quiet = true, true }, 0, "error Lost the TV"},
	} {
		t.Run(what, func(t *testing.T) {
			w, to := newWall(t, "lg lg")
			r := w.rooms("lg")["lg"]
			r.app = "youtube.leanback.v4"
			w.do("play", to, aYouTubeLink)
			w.says("lg", inApp)
			w.pass(100 * time.Second)
			w.asked(r)
			w.states("lg playing")
			w.put(func() { c.does(r) })
			if c.later > 0 {
				w.asked(r)
				if state := text(w.row("lg").Get("state")); ended(state) {
					t.Errorf("it's %s already", state)
				}
				w.pass(c.later)
				if strings.HasPrefix(c.ends, "finished") {
					w.put(func() {
						if r.video = nil; what == "played out, off at once" {
							r.power = "Suspend"
						}
					})
				}
			}
			state, message, _ := strings.Cut(c.ends, " ")
			w.states("lg " + state)
			if got := w.message("lg"); got != message {
				t.Errorf("it says %q, not %q", got, message)
			}
			overall := map[string]string{"stopped": "stopped", "finished": "idle", "error": "error"}[state]
			w.until("the end", func() bool { return text(w.Status().State.Get("state")) == overall })
			w.until("its last look", func() (closed bool) { w.put(func() { closed = r.closed }); return closed })
			w.put(func() {
				if n := len(w.ran); n != 1 { // the TV is somebody else's by now
					t.Errorf("rimokon was told %q", w.ran)
				}
			})
		})
	}
}

// A TV may say only once that it's off, and nothing after that. It isn't lost then, also when nobody heard it in time: the
// cast reads a TV's newest answer, and may be busy for longer than it takes to the next.
func TestATVsLastWordIsThatItsOff(t *testing.T) {
	w, to := newWall(t, "lg lg")
	r := w.rooms("lg")["lg"]
	r.app = "youtube.leanback.v4"
	w.do("play", to, aYouTubeLink)
	w.says("lg", inApp)
	w.asked(r)
	looks := func(more int) {
		var since, now int
		for w.put(func() { since = r.looks }); now < since+more; time.Sleep(time.Millisecond) {
			w.put(func() { now = r.looks })
		}
	}
	w.group.mu.Lock() // so it's busy, from its next answer on
	looks(4 * stateEvery)
	w.put(func() { r.power, r.deep, r.quiet = "Active Standby", true, true })
	looks(4 * stateEvery)
	w.group.mu.Unlock()
	w.states("lg stopped")
	if got := w.message("lg"); got != appOff {
		t.Errorf("it says %q, not %q", got, appOff)
	}
}

// A TV that was on when it got the link, or came on for it, and doesn't answer from that moment on is lost too.
func TestATVThatFallsSilentAsItsAppOpens(t *testing.T) {
	for _, power := range []string{"Active", "Suspend"} {
		t.Run(power, func(t *testing.T) {
			w, to := newWall(t, "den lg")
			r, rimokon := w.rooms("den")["den"], w.finder.rimokon
			r.power, r.comesOn = power, func() { w.put(func() { r.power = "Active" }) }
			w.finder.rimokon = func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
				if slices.Contains(args, "youtube") {
					defer w.put(func() { r.gone, r.quiet = true, true })
				}
				return rimokon(ctx, name, stdin, wait, args...)
			}
			w.do("play", to, aYouTubeLink)
			w.states("den error")
			if said := w.message("den"); said != "Lost the TV" {
				t.Errorf("it says %q", said)
			}
		})
	}
}

// What looks like an end and isn't one.
func TestWhatDoesntEndATVInItsOwnApp(t *testing.T) {
	for what, c := range map[string]struct {
		does, then func(r *room)
		says       string
	}{
		"an ad":          {func(r *room) { r.shows("", "ad", 3*time.Second) }, nil, inApp},
		"it buffers":     {func(r *room) { r.shows(ourVideo, "buffering", 100*time.Second) }, nil, inApp},
		"its settings":   {func(r *room) { r.app = "com.palm.app.settings" }, nil, inApp},
		"a screen saver": {func(r *room) { r.app = "com.webos.app.screensaver"; r.shows(ourVideo, "paused", 100*time.Second) }, nil, inApp},
		"a menu for a moment": {func(r *room) { r.app, r.dumb = "com.palm.app.settings", true }, func(r *room) { r.app = "youtube.leanback.v4" },
			inAppBlind},
	} {
		t.Run(what, func(t *testing.T) {
			w, to := newWall(t, "lg lg")
			r := w.rooms("lg")["lg"]
			r.app = "youtube.leanback.v4"
			w.do("play", to, aYouTubeLink)
			w.says("lg", inApp)
			w.pass(100 * time.Second)
			w.asked(r)
			w.put(func() { c.does(r) })
			w.asked(r)
			if c.then != nil {
				w.says("lg", appBehind)
				w.put(func() { c.then(r) })
			}
			w.says("lg", c.says)
			w.pass(appLeft)
			w.asked(r)
			if state := text(w.row("lg").Get("state")); ended(state) || w.message("lg") != c.says {
				t.Errorf("it's %s, and says %q", state, w.message("lg"))
			}
		})
	}
}

// A paused video may have a screen saver in front of it, for as long as it likes. An app that Rimokon knows is there
// instead of it, and so is an HDMI input: nobody goes on with the video then.
func TestAnotherAppOverAPausedVideo(t *testing.T) {
	for _, c := range []struct{ kind, youtube, other string }{
		{"lg", "youtube.leanback.v4", "netflix"},
		{"lg", "youtube.leanback.v4", "com.webos.app.hdmi1"},
		{"lg", "youtube.leanback.v4", "com.webos.app.livetv"},
		{"androidtv", "com.google.android.youtube.tv", "com.netflix.ninja"},
		{"firetv", "com.amazon.firetv.youtube", "com.netflix.ninja"},
		{"roku", "837", "12"},
	} {
		t.Run(c.kind+" "+c.other, func(t *testing.T) {
			w, to := newWall(t, "den "+c.kind)
			r := w.rooms("den")["den"]
			r.app, r.dumb = c.youtube, true
			w.do("play", to, aYouTubeLink)
			w.says("den", inAppBlind)
			w.asked(r)
			w.do("pause", nil)
			w.states("den paused")
			w.put(func() { r.app = "org.example.saver" })
			w.asked(r)
			w.pass(time.Hour)
			w.asked(r)
			w.states("den paused")
			w.put(func() { r.app = c.other })
			w.says("den", appBehind)
			w.states("den paused")
			w.pass(appLeft)
			w.states("den stopped")
		})
	}
}

// A TV may still report our paused video for a while after somebody opened another app.
// A group command during that time is for the other TVs alone. It does as they do once our video is in front again.
func TestAResumeLeavesAnotherAppAlone(t *testing.T) {
	w, to := newWall(t, "den lg", "kitchen lg")
	rooms := w.rooms("den", "kitchen")
	r := rooms["den"]
	r.app = "youtube.leanback.v4"
	w.do("play", to, aYouTubeLink)
	w.states("den playing", "kitchen playing")
	w.says("den", inApp)
	w.asked(r)
	w.do("pause", nil)
	w.states("den paused", "kitchen paused")
	w.put(func() { r.app = "netflix" })
	w.says("den", appBehind)
	w.put(func() { w.ran = nil })
	w.do("resume", nil)
	w.states("kitchen playing")
	w.put(func() {
		if slices.Contains(w.ran, "den|tv play|") {
			t.Error("play went to the app that replaced ours")
		}
	})
	w.put(func() { r.app = "youtube.leanback.v4" })
	w.states("den playing", "kitchen playing")
}

// A pause that comes while its app still loads the video is made once that plays there: else it would play on by itself.
func TestAPauseWaitsForAnAppThatLoads(t *testing.T) {
	w, to := newWall(t, "den lg", "kitchen lg")
	r, rimokon := w.rooms("den", "kitchen")["den"], w.finder.rimokon
	w.finder.rimokon = func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
		if name == "den" && slices.Contains(args, "youtube") {
			defer w.put(func() { r.video = nil })
		}
		return rimokon(ctx, name, stdin, wait, args...)
	}
	w.do("play", to, aYouTubeLink)
	w.says("den", appIdle)
	w.do("pause", nil)
	w.states("den playing", "kitchen paused")
	w.put(func() { r.shows(ourVideo, "playing", 0) })
	w.states("den paused", "kitchen paused")
}

// The service may stop or pause a broadcast while its TV is still answering a jump.
type duringJump struct {
	*room
	while func()
}

func (r duringJump) seek(ctx context.Context, to float64) (float64, error) {
	r.while()
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	return r.room.seek(ctx, to)
}

func TestALaterPauseOrStopCancelsPlayDuringAJump(t *testing.T) {
	for _, cmd := range []string{"stop", "pause"} {
		t.Run(cmd, func(t *testing.T) {
			w, _ := newWall(t, "den lg")
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			g := &broadcast{ctx: ctx, finder: w.finder, now: w.now, changed: func() {}}
			m := &member{g: g, name: "den", state: "paused"}
			r := w.rooms("den")["den"]
			w.put(func() { r.shows(ourVideo, "paused", 0) })
			while := stop
			if cmd == "pause" {
				while = func() { g.pause(true) }
			}
			m.app = &appWatch{tv: duringJump{r, while}}
			m.on.mode, m.on.app.jumps, m.order.jump = "tvapp", true, true
			g.pauses, g.from = 1, 60
			if err := m.catchUp(); err != nil {
				t.Fatal(err)
			}
			if slices.Contains(w.ran, "den|tv play|") {
				t.Errorf("a play key went out after %s", cmd)
			}
		})
	}
}

// An app that's open but never plays the video says so, and counts as done with after a while.
func TestAnAppThatNeverPlaysTheVideo(t *testing.T) {
	w, to := newWall(t, "den androidtv")
	r := w.rooms("den")["den"]
	rimokon := w.finder.rimokon
	w.finder.rimokon = func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
		defer w.put(func() { r.video = nil }) // it asks who's watching, say
		return rimokon(ctx, name, stdin, wait, args...)
	}
	w.do("play", to, aYouTubeLink)
	w.says("den", appIdle)
	w.states("den playing")
	w.pass(appNever + time.Second)
	w.states("den stopped")
	if said := w.message("den"); said != appIdle {
		t.Errorf("it says %q", said)
	}
}

// An Android TV gives its video's title and not its ID. An ad's title, before it or in it, is no other video.
func TestATVThatSaysOnlyATitle(t *testing.T) {
	w, to := newWall(t, "den androidtv")
	r := w.rooms("den")["den"]
	titled := func(title string) {
		w.put(func() {
			r.shows("", "playing", 0)
			r.video.Title, r.video.Package, r.video.Duration = title, "com.google.android.youtube.tv", 0
		})
		w.asked(r)
	}
	w.do("play", to, aYouTubeLink)
	w.states("den playing")
	titled("Shoes for everybody")
	w.pass(30 * time.Second)
	titled("A song")
	w.pass(appAd + 10*time.Second)
	w.asked(r)
	titled("Shoes again")
	w.pass(30 * time.Second)
	w.asked(r)
	if lead := text(w.Status().State.Get("leader")); lead != "" {
		t.Errorf("%q leads, by an ad's clock", lead)
	}
	titled("A song")
	w.states("den playing")
	w.until("its place again", func() bool { return text(w.Status().State.Get("leader")) == "den" })
	titled("Another song")
	w.states("den playing")
	w.pass(appAd)
	w.states("den stopped")
	if said := w.message("den"); said != appOther {
		t.Errorf("it says %q", said)
	}

	// What another app plays is no ad. One that Rimokon doesn't know may be what this TV opens YouTube's links with
	for _, app := range []string{"com.google.android.youtube.tv", "org.example.tube"} {
		w.put(func() { r.closed = false })
		w.do("play", to, aYouTubeLink)
		w.states("den playing")
		w.put(func() { r.video.Title, r.video.Package = "A song", app })
		w.asked(r)
		w.says("den", inApp)
		w.put(func() { r.video.Title, r.video.Package = "A film", "com.netflix.ninja" })
		w.states("den stopped")
		if said := w.message("den"); said != appBehind {
			t.Errorf("it says %q", said)
		}
	}
}

// A TV that can't say when its video ends is done once the others are, or when it must be.
func TestATVThatCantSayWhenItsVideoEnds(t *testing.T) {
	w, to := newWall(t, "sam samsung", "cc chromecast cast", "old dlna")
	w.rooms("sam")["sam"].dumb = true
	w.plays(to, aYouTubeLink)
	w.pass(graceLoad + time.Second)
	w.put(func() { w.tvs["old"].say = looked{state: "STOPPED"} })
	w.states("sam playing", "cc playing", "old stopped")
	w.put(func() { w.tvs["cc"].say = looked{state: "STOPPED", why: "FINISHED"} })
	w.states("sam finished", "cc finished")
	w.until("the end", func() bool { return text(w.Status().State.Get("state")) == "idle" })

	w, to = newWall(t, "den roku")
	w.rooms("den")["den"].dumb = true
	w.plays(to, aYouTubeLink)
	w.pass(appLimit - time.Minute)
	w.asked(w.finder.app("den", "").(*room))
	w.states("den playing")
	w.pass(2 * time.Minute)
	w.states("den finished")
}

// A seek and a resync reach the apps that take a jump, and the command names the TVs that it can't take along.
func TestJumpsInTheTVsOwnApps(t *testing.T) {
	w, to := newWall(t, "lg lg", "den androidtv", "sam samsung")
	tvs := w.rooms("lg", "den", "sam")
	tvs["sam"].dumb = true
	jumped := func(want ...string) {
		t.Helper()
		var got []string
		w.put(func() {
			for _, name := range []string{"lg", "den", "sam"} {
				got = append(got, name+" "+strings.Join(tvs[name].jumps, " "))
				tvs[name].jumps = nil
			}
		})
		if !slices.Equal(got, want) {
			t.Errorf("they jumped %q, not %q", got, want)
		}
	}
	refused := func(want, cmd string, args ...any) {
		t.Helper()
		var no refusal
		if err := w.Do(cmd, args, nil); want == "" && err != nil || want != "" && (!errors.As(err, &no) || string(no) != want) {
			t.Errorf("%s: %v, not %q", cmd, err, want)
		}
	}
	const samStays = "Rimokon can't jump in the YouTube app of sam, so the video goes on there as it was"
	w.do("play", to, aYouTubeLink)
	w.states("lg playing", "den playing", "sam playing")
	w.until("their places", func() bool { return text(w.Status().State.Get("leader")) == "lg" })
	refused(samStays, "seek", "100")
	jumped("lg 1:40", "den 1:40", "sam ")
	if lg, den := w.place("lg"), w.place("den"); lg != 100 || den != 100 {
		t.Errorf("they're at %d and %d", lg, den)
	}
	w.pass(10 * time.Second)
	w.asked(tvs["lg"])
	refused(samStays, "seek", "+30")
	jumped("lg 2:20", "den 2:20", "sam ")

	// The others go to where the first is
	w.put(func() { tvs["den"].shows(ourVideo, "playing", 50*time.Second) })
	w.until("its place", func() bool { return w.place("den") == 50 })
	refused(samStays, "resync")
	jumped("lg ", "den 2:20", "sam ")

	w.put(func() { tvs["den"].stuck = true })
	refused("den didn't take the jump. "+samStays, "seek", "200")
	jumped("lg 3:20", "den 3:20", "sam ")
	if den := w.place("den"); den != 140 {
		t.Errorf("den is at %d, and stayed at 140", den)
	}
	w.put(func() { tvs["den"].stuck, tvs["den"].short = false, true })
	refused("den didn't take the jump. "+samStays, "seek", "300")
	if den := w.place("den"); den != 150 {
		t.Errorf("den is at %d, and came to 150", den)
	}

	// An ad's clock isn't the video's, and nothing is sent to another video
	w.put(func() {
		tvs["lg"].shows("", "ad", 5*time.Second)
		tvs["den"].shows("", "ad", 5*time.Second)
	})
	w.until("no leader", func() bool { return text(w.Status().State.Get("leader")) == "" })
	refused("no TV in the broadcast says where it is in the video", "resync")
	jumped("lg 5:00", "den 5:00", "sam ")
}

// rimokon cast --at and --from-start go before the link's own time in the TVs' own apps too.
func TestOwnAppsStartWhereTheCommandSays(t *testing.T) {
	for option, want := range map[string]string{"": "&t=30s", "at": "&t=90s", "from_start": ""} {
		w, to := newWall(t, "a lg")
		w.rooms("a")
		switch option {
		case "at":
			to.Set("at", 90)
		case "from_start":
			to.Set("from_start", true)
		}
		w.plays(to, aYouTubeLink+"&t=30s")
		w.put(func() {
			if want = "a|tv youtube --stdin|https://www.youtube.com/watch?v=" + ourVideo + want + "\n"; !slices.Contains(w.ran, want) {
				t.Errorf("%q: rimokon was told %q, not %q", option, w.ran, want)
			}
		})
	}
}

// A broadcast in the TVs' own apps, and no more, is taken where it's asked, and kept there for the next time.
func TestOnlyTVsInTheirOwnApps(t *testing.T) {
	w, to := newWall(t, "a lg", "b lg")
	tvs := w.rooms("a", "b")
	w.do("play", to, aYouTubeLink)
	w.states("a playing", "b playing")
	w.pass(20 * time.Second)
	w.until("their places", func() bool { return w.place("a") == 20 && w.place("b") == 20 })
	w.do("seek", nil, "3:00")
	w.put(func() { tvs["b"].shows(ourVideo, "playing", 170*time.Second) })
	w.until("its place", func() bool { return w.place("b") == 170 })
	w.do("resync", nil)
	if got := fmt.Sprint(tvs["a"].jumps, tvs["b"].jumps); got != "[3:00] [3:00 3:00]" {
		t.Error("they jumped", got)
	}
	w.do("stop", nil)
	w.put(func() { w.ran = nil })
	w.do("play", to, aYouTubeLink)
	w.states("a playing", "b playing")
	w.put(func() {
		if want := "a|tv youtube --stdin|https://www.youtube.com/watch?v=" + ourVideo + "&t=180s\n"; !slices.Contains(w.ran, want) {
			t.Errorf("rimokon was told %q", w.ran)
		}
	})
}

// A TV that's cast to goes on through a resync when nobody shares its stream: only the apps jump.
func TestResyncFromAStreamThatOneTVPlays(t *testing.T) {
	w, to := newWall(t, "lg lg", "old dlna")
	r := w.rooms("lg")["lg"]
	w.plays(to, aYouTubeLink)
	if h := w.last("old"); !strings.Contains(h.url, "/stream/") {
		t.Fatalf("old was given %+v", h)
	}
	w.pass(graceLoad + time.Second)
	w.goesTo(60, "old")
	w.until("its place", func() bool { return w.place("old") == 60 })
	w.do("resync", nil)
	w.told("old")
	w.put(func() {
		if !slices.Equal(r.jumps, []string{"1:00"}) {
			t.Errorf("the app was sent to %q", r.jumps)
		}
	})
	if err := w.Do("seek", []any{"90"}, nil); err != nil {
		t.Error(err)
	}
	w.told("old", "load")
}

// A TV that's off is turned on first, and then plays the link in its app: from where the others are by then.
func TestATVThatsOffIsWokenForItsOwnApp(t *testing.T) {
	const link = "https://www.youtube.com/watch?v=" + ourVideo
	for _, c := range []struct {
		kind, said string
		itself     bool // its app's command wakes it
		from       string
		says       string
	}{
		{"lg", "Suspend", false, "&t=30s", inApp},
		{"androidtv", "", false, "&t=30s", inApp}, // it doesn't answer at all
		{"firetv", "Standby", false, "&t=30s", inApp},
		{"roku", "standby", false, "", inApp + ", from the beginning"},
		{"samsung", "standby", true, "", inApp},
	} {
		t.Run(c.kind, func(t *testing.T) {
			w, to := newWall(t, "late "+c.kind, "old dlna")
			r := w.rooms("late")["late"]
			r.power, r.gone, r.itself = c.said, c.said == "", c.itself
			up := make(chan bool)
			r.comesOn = func() { <-up; w.put(func() { r.power, r.gone = "Active", false }) }
			w.do("play", to, link)
			w.states("late connecting", "old playing")
			if !c.itself {
				w.says("late", "Waking the TV…")
			}
			w.pass(graceLoad + time.Second)
			w.goesTo(30, "old")
			w.until("the other's place", func() bool { return w.place("old") == 30 })
			close(up)
			w.states("late playing", "old playing")
			w.says("late", c.says)
			want := []string{"late|tv on|", "late|tv youtube --stdin|" + link + c.from + "\n"}
			if c.itself {
				want = want[1:]
			}
			w.put(func() {
				if !slices.Equal(w.ran, want) {
					t.Errorf("rimokon was told %q, not %q", w.ran, want)
				}
			})
			w.told("late") // nothing was cast to it
		})
	}
}

// Beside another TV in its own app, one that's woken is late after a few seconds already: both apps open as fast.
func TestATVWokenBesideAnotherInItsOwnApp(t *testing.T) {
	const link = "https://www.youtube.com/watch?v=" + ourVideo
	for at, from := range map[float64]string{3: "", 10: "&t=10s"} {
		t.Run(clock(at), func(t *testing.T) {
			w, to := newWall(t, "first lg", "late lg")
			tvs := w.rooms("first", "late")
			up := make(chan bool)
			tvs["late"].power, tvs["late"].comesOn = "Suspend", func() { <-up; w.put(func() { tvs["late"].power = "Active" }) }
			w.do("play", to, link)
			w.states("first playing", "late connecting")
			w.says("late", "Waking the TV…")
			w.pass(time.Duration(at) * time.Second)
			w.until("the first one's place", func() bool { return float64(w.place("first")) == at })
			close(up)
			w.states("first playing", "late playing")
			w.put(func() {
				if want := "late|tv youtube --stdin|" + link + from + "\n"; w.ran[len(w.ran)-1] != want {
					t.Errorf("rimokon was told %q, not %q", w.ran[len(w.ran)-1], want)
				}
			})
		})
	}
}

// A stop that nobody asked for goes to a TV in its own app only while our video is in front there, as far as the TV says
// when it's asked just before. Somebody's own stop goes to whatever is on (#824).
func TestAStopThatNobodyAskedForInATVsOwnApp(t *testing.T) {
	type tv struct {
		kind, youtube, other, stop string
		tells                      bool
	}
	tvs := []tv{
		{"lg", "youtube.leanback.v4", "netflix", "stop", true},
		{"androidtv", "com.google.android.youtube.tv", "com.netflix.ninja", "stop", false},
		{"firetv", "com.amazon.firetv.youtube", "com.netflix.ninja", "stop", true},
		{"roku", "837", "12", "key home", false},
	}
	type change struct {
		does  func(r *room, on tv)
		stops bool
		tells bool // it's for a TV whose app says what it plays
	}
	changes := map[string]change{
		"nothing else":          {func(*room, tv) {}, true, false},
		"another app":           {func(r *room, on tv) { r.app = on.other }, false, false},
		"turned off":            {func(r *room, _ tv) { r.power = "standby" }, false, false},
		"no answer":             {func(r *room, _ tv) { r.gone, r.quiet = true, true }, false, false},
		"no word of its app":    {func(r *room, _ tv) { r.app = "" }, false, false},
		"another video there":   {func(r *room, _ tv) { r.shows("M7lc1UVf-VE", "playing", 0) }, false, true},
		"nothing plays there":   {func(r *room, _ tv) { r.video = nil }, false, true},
		"an ad before ours":     {func(r *room, _ tv) { r.shows("", "ad", time.Second) }, true, true},
		"its app is silent now": {func(r *room, _ tv) { r.quiet = true }, true, true},
	}
	ends := map[string]func(w *wall, bug *atomic.Bool){
		"the service ends": func(w *wall, _ *atomic.Bool) { w.End() },
		"a fault": func(w *wall, bug *atomic.Bool) {
			bug.Store(true)
			w.do("pause", nil)
			w.until("it to be given up", func() bool { return text(w.row("den").Get("state")) == "error" })
		},
	}
	// plays has the TV play the link in its app. What it does from then on is for the caster to find out.
	plays := func(t *testing.T, on tv) (*wall, *room, *atomic.Bool) {
		w, to := newWall(t, "den "+on.kind)
		w.queuePlayer.crash = func(string, any, []byte) {}
		w.pace.apps = time.Hour
		r, bug := w.rooms("den")["den"], &atomic.Bool{}
		r.app, r.dumb = on.youtube, !on.tells
		rimokon := w.finder.rimokon
		w.finder.rimokon = func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
			if bug.Load() && slices.Contains(args, "pause") {
				panic("a bug")
			}
			return rimokon(ctx, name, stdin, wait, args...)
		}
		w.do("play", to, aYouTubeLink)
		w.states("den playing")
		// (it has been asked once before it got the link)
		w.until("its first look", func() (is bool) { w.put(func() { is = r.looks > 1 }); return is })
		if on.tells {
			w.until("its place", func() bool { return text(w.Status().State.Get("leader")) == "den" })
		}
		w.put(func() { r.looks, w.ran = 0, nil })
		return w, r, bug
	}
	stops := func(t *testing.T, w *wall, want ...string) {
		t.Helper()
		w.put(func() {
			if got := slices.DeleteFunc(slices.Clone(w.ran), func(ran string) bool { return ran == "den|tv pause|" }); !slices.Equal(got, want) {
				t.Errorf("rimokon was told %q, not %q", got, want)
			}
		})
	}
	for _, on := range tvs {
		for what, c := range changes {
			if c.tells && !on.tells {
				continue
			}
			for how, end := range ends {
				t.Run(on.kind+"/"+how+"/"+what, func(t *testing.T) {
					w, r, bug := plays(t, on)
					w.put(func() { c.does(r, on) })
					end(w, bug)
					if c.stops {
						stops(t, w, "den|tv "+on.stop+"|")
					} else {
						stops(t, w)
					}
					w.until("its link to be closed", func() (is bool) { w.put(func() { is = r.closed }); return is })
				})
			}
		}
		t.Run(on.kind+"/somebody's own stop", func(t *testing.T) {
			w, r, _ := plays(t, on)
			w.put(func() { r.app = on.other })
			w.do("stop", nil)
			stops(t, w, "den|tv "+on.stop+"|")
		})
		// The link may have got there, or not
		for app, want := range map[string][]string{on.youtube: {"den|tv " + on.stop + "|"}, on.other: nil} {
			t.Run(on.kind+"/the service ends as the link is given/"+app, func(t *testing.T) {
				w, to := newWall(t, "den "+on.kind)
				r := w.rooms("den")["den"]
				r.app = app
				given := make(chan bool)
				w.finder.youtube = func(ctx context.Context, _, _ string, _ func(string)) bool {
					close(given)
					<-ctx.Done()
					return false
				}
				w.do("play", to, aYouTubeLink)
				<-given
				w.End()
				stops(t, w, want...)
			})
		}
	}
}

// silentTV is a TV whose YouTube app takes a link and a jump, and doesn't answer what it plays.
type silentTV struct {
	device.Driver
	links int
	jumps []time.Duration
}

func (s *silentTV) FollowYouTube(context.Context) (device.YouTubeApp, error) {
	s.links++
	return s, nil
}
func (s *silentTV) Now(context.Context) (*device.Playing, error) { return nil, youtube.ErrSilent }
func (s *silentTV) Pause(context.Context) error                  { return nil }
func (s *silentTV) Seek(_ context.Context, to time.Duration) error {
	s.jumps = append(s.jumps, to)
	return nil
}
func (s *silentTV) Close() error { return nil }

// Each new link shows a notice on the TV. So one that stands is kept, also when the app doesn't answer over it.
func TestASilentAppKeepsItsLink(t *testing.T) {
	tv := &silentTV{}
	d := &drivenTV{drv: tv}
	for range 3 {
		if p, err := d.plays(t.Context()); p != nil || !errors.Is(err, youtube.ErrSilent) {
			t.Errorf("it plays %+v, %v", p, err)
		}
	}
	if at, err := d.seek(t.Context(), 90); at != 90 || err != nil || !slices.Equal(tv.jumps, []time.Duration{90 * time.Second}) {
		t.Errorf("a jump to 90 s got to %v, %v; its app was told %v", at, err, tv.jumps)
	}
	if tv.links != 1 {
		t.Errorf("%d links", tv.links)
	}
}
