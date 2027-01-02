package caster

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/py"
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
// it's given the link. What beam is told to do there goes for the video too.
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
	beam := w.finder.beam
	w.finder.beam = func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
		r, what := all[name], strings.Join(args, " ")
		if !beam(ctx, name, stdin, wait, args...) || r == nil {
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
		t.Error(py.Dumps(st.State, true))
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

// What a TV in its own app says ends its part in the broadcast, and the broadcast once it was the last.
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
				w.states("lg playing")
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
					t.Errorf("beam was told %q", w.ran)
				}
			})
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

// An app that's open but never plays the video says so, and counts as done with after a while.
func TestAnAppThatNeverPlaysTheVideo(t *testing.T) {
	w, to := newWall(t, "den androidtv")
	r := w.rooms("den")["den"]
	beam := w.finder.beam
	w.finder.beam = func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool {
		defer w.put(func() { r.video = nil }) // it asks who's watching, say
		return beam(ctx, name, stdin, wait, args...)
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
			t.Errorf("beam was told %q", w.ran)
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
					t.Errorf("beam was told %q, not %q", w.ran, want)
				}
			})
			w.told("late") // nothing was cast to it
		})
	}
}
