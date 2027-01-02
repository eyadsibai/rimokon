package caster

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// A TV of a broadcast that plays a YouTube link in its own app (memberOn.mode "tvapp"). Nothing is cast to it, so it
// has no player for the caster to look at: what it does is asked of its driver, as far as its kind of TV says.

// appTV is such a TV, as its driver reaches it.
type appTV interface {
	// wakes is whether it has to be turned on before its app is opened: for some kinds the command that opens it does
	// that itself.
	wakes() bool
	// tells is whether its app says which video it plays and where, and takes a jump.
	tells() bool
	// state is whether the TV is on, and which app is in front. It's asked quietly: nothing shows on the TV.
	state(ctx context.Context) device.Inventory
	// plays is what its app plays, nil for nothing.
	plays(ctx context.Context) (*device.Playing, error)
	// seek takes the video to another time, and returns where that got it: less than 0 for nowhere.
	seek(ctx context.Context, to float64) (float64, error)
	close()
}

// memberApp is what's known of a TV that plays in its own app.
type memberApp struct {
	jumps     bool   // it takes a jump
	tells     bool   // it says what it plays; else nobody can tell when the video ends there
	placed    bool   // and where it is
	fromStart bool   // it began at the video's start, as that app takes no other
	odd       string // what its line says instead, when it isn't what was asked for
}

// line is what a TV says of itself while it plays there.
func (a memberApp) line() string {
	said := cmp.Or(a.odd, "In its YouTube app")
	if a.fromStart && a.odd == "" {
		said += ", from the beginning"
	}
	if !a.tells && a.odd == "" {
		said += ". Rimokon can't tell when the video ends there"
	}
	return said
}

const (
	appOff     = "The TV was turned off"
	appBehind  = "The TV left its YouTube app"
	appOther   = "Another video plays on the TV"
	appStopped = "Stopped on the TV"
	appIdle    = "Its YouTube app doesn't play the video; look at the TV"
)

// ---------- asking it ----------

const (
	appWakeWait  = 30 * time.Second // for `tv on`: a TV that doesn't answer is looked for before it gets its wake packet
	appStateWait = 5 * time.Second  // for a TV to say whether it's on
	appPlaysWait = 20 * time.Second // and what its app plays
	appLinkWait  = 5 * time.Second  // before a link to its app that has ended is made again, as each shows a notice on the TV
)

// drivenTV is the TV of a line in the settings.
type drivenTV struct {
	conf    device.Config
	drv     device.Driver
	refused atomic.Bool // it has said no to this computer, and would ask about it on its screen each time

	mu     sync.Mutex
	app    device.YouTubeApp // the link to its app, for a TV that's followed over one
	since  time.Time         // when that was made
	wait   time.Duration     // and how long after it the next may be
	closed bool
}

// openApp is the TV of this name at this address: nil when the settings have another there by now, and in the demo, which
// has no TV with such an app.
func openApp(name, host string) appTV {
	line := tvLine(name)
	if demomode.Active() != nil || line == nil || line.Value("host") != host {
		return nil
	}
	conf := driverConfig(line)
	d, err := device.Open(conf)
	if err != nil {
		return nil
	}
	return &drivenTV{conf: conf, drv: d}
}

func (d *drivenTV) wakes() bool {
	_, itself := d.drv.(device.AppLaunchPreparer)
	is, known := device.Paired(d.conf.Kind, d.conf.Name) // one that isn't paired doesn't say whether it's on
	return !itself && (is || !known)
}

func (d *drivenTV) tells() bool {
	if _, ok := d.drv.(device.YouTubeFollower); ok {
		return true
	}
	if a, ok := d.drv.(interface{ UsesADB() bool }); ok && !a.UsesADB() {
		return false
	}
	_, ok := d.drv.(device.Seeker)
	return ok && !d.refused.Load()
}

func (d *drivenTV) state(ctx context.Context) device.Inventory {
	r, ok := d.drv.(device.InventoryReader)
	if !ok {
		return device.Inventory{}
	}
	short, cancel := context.WithTimeout(ctx, appStateWait)
	defer cancel()
	st := r.Inventory(short, d.conf)
	if s, ok := d.drv.(device.Seeker); ok && !st.Reachable && d.tells() { // it may answer the other way still
		short, cancel := context.WithTimeout(ctx, appStateWait)
		defer cancel()
		_, err := s.Playing(short)
		st.Reachable = err == nil
	}
	return st
}

func (d *drivenTV) plays(ctx context.Context) (*device.Playing, error) {
	ctx, cancel := context.WithTimeout(ctx, appPlaysWait)
	defer cancel()
	f, ok := d.drv.(device.YouTubeFollower)
	if !ok {
		p, err := d.drv.(device.Seeker).Playing(ctx)
		if errors.Is(err, device.ErrNotPaired) {
			d.refused.Store(true)
		}
		return p, err
	}
	app, err := d.follow(ctx, f)
	if err != nil {
		return nil, err
	}
	p, err := app.Now(ctx)
	if err != nil && !errors.Is(err, youtube.ErrSilent) { // (that one's link still stands)
		d.lose(app)
	}
	return p, err
}

var errNotYet = errors.New("the TV's YouTube app isn't asked again yet")

// follow is the link to its app, which stands until it ends.
func (d *drivenTV) follow(ctx context.Context, f device.YouTubeFollower) (device.YouTubeApp, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case d.closed:
		return nil, context.Canceled
	case d.app != nil:
		return d.app, nil
	case time.Since(d.since) < d.wait:
		return nil, errNotYet
	}
	app, err := f.FollowYouTube(ctx)
	d.since, d.wait = time.Now(), min(max(appLinkWait, 2*d.wait), 5*time.Minute)
	if err != nil {
		return nil, err
	}
	d.app = app
	return app, nil
}

// lose ends a link that says nothing any more. One that lasted is made again soon.
func (d *drivenTV) lose(app device.YouTubeApp) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.app != app {
		return
	}
	if d.app = nil; time.Since(d.since) > time.Minute {
		d.wait = appLinkWait
	}
	app.Close()
}

func (d *drivenTV) seek(ctx context.Context, to float64) (float64, error) {
	at := time.Duration(to) * time.Second
	f, ok := d.drv.(device.YouTubeFollower)
	if !ok {
		own, err := device.Open(d.conf) // the other one is asked what plays meanwhile
		if err != nil {
			return -1, err
		}
		landed, err := own.(device.Seeker).Seek(ctx, at, false)
		return landed.Seconds(), err
	}
	app, err := d.follow(ctx, f)
	if err != nil {
		return -1, err
	}
	s, ok := app.(device.YouTubeSeeker)
	if !ok {
		return -1, device.Unsupported("seek")
	}
	if _, err := app.Now(ctx); err != nil && !errors.Is(err, youtube.ErrSilent) { // a link that has only just been made takes nothing yet
		return -1, err
	}
	if err := s.Seek(ctx, at); err != nil {
		return -1, err
	}
	return at.Seconds(), nil
}

func (d *drivenTV) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed = true; d.app != nil {
		d.app.Close()
		d.app = nil
	}
}

// appSaid is what a TV said of itself when it was asked.
type appSaid struct {
	turn  int64             // as of which command
	state *device.Inventory // nil: it wasn't asked for that
	off   bool              // the last thing it said of itself is that it's off, now or before it fell silent
	can   bool              // its app says what it plays at all
	told  bool              // it has said so now
	plays *device.Playing   // nil for nothing
	at    time.Time         // when it had
}

// appWatch asks a TV in its own app what it's doing, on a goroutine of its own: an answer can take seconds, and no
// command waits for one.
type appWatch struct {
	tv   appTV
	said chan appSaid // its last answer
	turn atomic.Int64 // how often it was told something: an answer to a question from before is of no account
	soon atomic.Bool  // its state was odd, and is asked for again at the next look
	end  context.CancelFunc
	done chan struct{} // closed once it isn't asked any more

	// What the looks at it have found, as most things take more than one. Its member's goroutine alone has them.
	opened time.Time
	on     bool      // it has said that it's on
	silent int       // looks in a row that got no answer
	off    int       // or found it off
	front  bool      // its YouTube app has been in front
	behind int       // looks in a row that found another app there
	away   time.Time // the first of them
	untold int       // looks in a row that its app said nothing at
	played bool      // it has been seen to play our video, or an ad before it
	odd    int       // looks in a row that found nothing playing, or another video
	since  time.Time // the first of them
	title  string    // what it plays, for a TV that says no more than that
	titled time.Time // and since when
	plays  string    // the app on the TV that plays it, for one that says which
}

// stateEvery is how many looks at what its app plays there are to one at whether the TV is on.
const stateEvery = 3

func watchApp(tv appTV, every time.Duration, now func() time.Time) *appWatch {
	ctx, cancel := context.WithCancel(context.Background())
	w := &appWatch{tv: tv, said: make(chan appSaid, 1), end: cancel, done: make(chan struct{}), opened: now()}
	go func() {
		defer close(w.done)
		off := false
		for n := 0; ; n++ {
			s := appSaid{turn: w.turn.Load()}
			if n%stateEvery == 0 || w.soon.Load() {
				st := tv.state(ctx)
				if st.Reachable {
					off = device.PoweredOff(st.Power)
				}
				s.state = &st
			}
			s.off = off
			if tv.tells() {
				p, err := tv.plays(ctx)
				s.told, s.plays = err == nil, p
			}
			s.can, s.at = tv.tells(), now()
			if ctx.Err() != nil {
				return
			}
			select { // the one before is old by now
			case <-w.said:
			default:
			}
			w.said <- s
			if !pause(ctx, every) {
				return
			}
		}
	}()
	return w
}

// answer is what it says next: never anything, for a TV that isn't watched.
func (w *appWatch) answer() <-chan appSaid {
	if w == nil {
		return nil
	}
	return w.said
}

// leaves has the TV asked no more, and then lets go of it.
func (w *appWatch) leaves() {
	w.end()
	go func() { <-w.done; w.tv.close() }()
}

// told has the answers to what was asked until now be of no account.
func (w *appWatch) told() {
	if w != nil {
		w.turn.Add(1)
	}
}

// ---------- opening it ----------

// woke is how a TV took to being woken.
type woke int

const (
	notWoken woke = iota // its app's own command wakes it
	wasOn
	cameOn
	noWord // it doesn't say
	staysOff
)

// appTries is how often the link is given to a TV that has only just come on, whose app may not be up yet.
const appTries = 5

// opensInApp has the TV open the link in its own app. opened is false for one that didn't, and is to be cast to; an error
// is for one that can't be.
func (m *member) opensInApp() (opened bool, err error) {
	g, f := m.g, m.g.finder
	m.note("Opening YouTube…")
	if err := m.hold(); err != nil {
		return false, err
	}
	var tv appTV
	if f.app != nil {
		tv = f.app(m.name, m.host)
	}
	defer func() {
		if tv != nil && !opened {
			tv.close()
		}
	}()
	woken := m.wakesForApp(tv)
	if woken != notWoken {
		m.do(func() { m.message, m.on.waits = "Opening YouTube…", "" })
		if err := m.hold(); err != nil {
			return false, err
		}
	}
	fresh, cancel := context.WithTimeout(g.ctx, cmp.Or(f.wakeWait, time.Minute))
	defer cancel()
	for n := 1; woken != staysOff; n++ {
		if opened = m.opensLink(tv); opened || woken != cameOn || n == appTries || !pause(fresh, f.settle) {
			break
		}
	}
	if err := g.ctx.Err(); err != nil {
		return false, err
	}
	if opened {
		if tv != nil {
			m.app = watchApp(tv, g.pace.apps, g.now)
			m.app.on = woken == wasOn || woken == cameOn
		}
		m.asked.owes, m.runs.at = true, g.now()
		m.do(func() { m.state, m.message, m.on.waits = "playing", m.on.app.line(), "" })
		return true, nil
	}
	m.tv.screen, m.tv.stayedOff = nil, woken == noWord || woken == staysOff
	m.do(func() { m.part.handed, m.on = false, memberOn{} })
	if device.About(m.kind).ControlOnly {
		if woken == staysOff {
			return false, errors.New("The TV didn't turn on")
		}
		return false, errors.New("Its YouTube app didn't open the video")
	}
	g.log("INFO", "broadcast: "+m.name+": its YouTube app didn't take the video; casting it instead")
	return false, nil
}

func (m *member) opensLink(tv appTV) bool {
	g, about := m.g, device.About(m.kind)
	if m.tv.screen == nil {
		m.tv.screen = g.finder.turns.screen(m.host, ownApp{name: m.name, kind: m.kind, rimokon: g.finder.rimokon,
			ours: func() bool { return m.oursInFront(tv) }, log: g.log})
	}
	m.tv.screen.load(handed{})
	link, late := "", ""
	m.do(func() {
		m.part.handed, m.order.jump = true, false
		m.on = memberOn{mode: "tvapp"} // (how late it is goes by that: ahead)
		at := math.Floor(g.from)
		lead, its := g.ahead(m, at)
		if lead != nil {
			at = its
		}
		tells := tv != nil && tv.tells()
		m.on.app = memberApp{jumps: tells, tells: tells, fromStart: at > 0 && !about.YouTubeStarts}
		if link = g.item.Src; about.YouTubeStarts {
			if link = g.appLink(int(at)); lead != nil {
				late = fmt.Sprintf("broadcast: %s joins late, at %s, where %s is", m.name, clock(at), lead.name)
			}
		}
	})
	if late != "" {
		g.log("INFO", late)
	}
	return g.finder.youtube(g.ctx, m.name, link, m.heldUp)
}

// appLink is the link for a TV's own app, which goes by the time in it.
func (g *broadcast) appLink(at int) string {
	if at == youtube.Start(g.item.Src) {
		return g.item.Src
	}
	link := "https://www.youtube.com/watch?v=" + g.video
	if at > 0 {
		link += fmt.Sprintf("&t=%ds", at)
	}
	return link
}

// wakesForApp turns on a TV that says it's off or doesn't answer, and waits until it's on: only then is it known where the
// link is to start, as the others play on.
func (m *member) wakesForApp(tv appTV) woke {
	g, f := m.g, m.g.finder
	if tv == nil || !tv.wakes() {
		return notWoken
	}
	said := tv.state(g.ctx)
	on := func() bool { return said.Reachable && !device.PoweredOff(said.Power) }
	if on() {
		return wasOn
	}
	m.heldUp(youtube.Waking)
	if f.rimokon(g.ctx, m.name, "", appWakeWait, "tv", "on") {
		ctx, cancel := context.WithTimeout(g.ctx, cmp.Or(f.wakeWait, time.Minute))
		defer cancel()
		for pause(ctx, g.pace.look) {
			if said = tv.state(ctx); on() {
				return cameOn
			}
		}
	}
	if said.Reachable {
		return staysOff
	}
	return noWord
}

// ---------- following it ----------

const (
	appLost    = 10               // looks in a row without an answer before the TV counts as lost
	appUntold  = 5                // or its app as one that doesn't say what it plays
	appLeft    = 30 * time.Second // how long another app is in front before the TV counts as gone from the broadcast
	appAd      = 90 * time.Second // how long another title may be an ad's, for a TV that says no more than that
	appNever   = 10 * time.Minute // how long its app may take to play the video at all
	appNearEnd = 30.0             // seconds before its end from which a video that's over was played out
)

// hears goes by what the TV says of itself.
func (m *member) hears(s appSaid) {
	if s.turn != m.app.turn.Load() || m.jumps() {
		return
	}
	ours, why := false, ""
	if s.told {
		ours, why = m.finds(s)
	}
	if s.state != nil {
		m.hearsState(s, ours)
	}
	if ended(m.state) {
		return
	}
	switch {
	case s.told && ours && m.app.behind > 0: // from behind another app
	case s.told && ours:
		m.playsOurs(*s.plays, s.at)
	case s.told:
		m.playsOther(why, s)
	case s.can:
		if m.app.untold++; m.app.untold == appUntold {
			m.untells()
		}
	case m.on.app.jumps: // it won't be asked any more
		m.untells()
		m.do(func() { m.on.app.jumps = false })
	}
}

// hearsState goes by whether the TV is on with YouTube in front, as far as it says. It takes more than one look to end its
// part, as a TV may say odd things while it changes.
func (m *member) hearsState(s appSaid, ours bool) {
	a, st, now := m.app, *s.state, s.at
	if !st.Reachable {
		if s.off { // it said so on its way there
			m.leftApp(appOff)
			return
		}
		a.soon.Store(a.on)
		if a.silent++; a.on && a.silent >= appLost {
			m.fail(errors.New("Lost the TV"), "lost")
		}
		return
	}
	a.on, a.silent = true, 0
	youtubes := m.isYouTube(st.App)
	a.front = a.front || youtubes
	behind := !s.off && a.front && (m.instead(st.App) || !youtubes && !ours && st.App != "" && m.state == "playing")
	a.soon.Store(s.off || behind)
	if !s.off {
		a.off = 0
	} else if a.off++; a.off >= 2 {
		m.leftApp(appOff)
		return
	}
	switch {
	case !behind && a.behind > 0:
		a.behind = 0
		m.oddly("")
	case behind:
		if a.behind++; a.behind == 1 {
			a.away = now
		} else if now.Sub(a.away) >= appLeft {
			m.leftApp(appBehind)
		} else {
			m.oddly(appBehind)
		}
	}
}

func (m *member) isYouTube(app string) bool {
	return slices.Contains(apps.Find("YouTube").IDs(m.kind), app)
}

// instead is whether what's in front is there instead of YouTube, whatever that says of itself: an app that Rimokon
// knows, an HDMI input or live TV. Something else may only cover the video: a screen saver one that's paused, the TV's
// settings one that plays, and so may an older LG's Home, which is a bar.
func (m *member) instead(app string) bool {
	known := slices.ContainsFunc(apps.Known(m.kind), func(a *apps.App) bool { return slices.Contains(a.IDs(m.kind), app) })
	screen := apps.BuiltIn[app][0]
	return !m.isYouTube(app) && (known || screen != "" && screen != "home" || slices.Contains(device.About(m.kind).HDMIApps, app))
}

// oursInFront asks the TV once whether our video is what's in front on it. It isn't for one that doesn't say so in time.
func (m *member) oursInFront(tv appTV) bool {
	ctx, cancel := context.WithTimeout(context.Background(), sayWait)
	defer cancel()
	if m.app != nil { // one asks it at a time
		m.app.end()
		select {
		case <-m.app.done:
		case <-ctx.Done():
			return false
		}
	}
	if tv == nil {
		return false
	}
	if st := tv.state(ctx); device.PoweredOff(st.Power) || !m.isYouTube(st.App) {
		return false
	}
	if m.app == nil || !tv.tells() {
		return true
	}
	p, err := tv.plays(ctx)
	if err != nil { // then its app is one that doesn't say, for now
		return true
	}
	ours, _ := m.finds(appSaid{plays: p, at: m.g.now()})
	return ours
}

// finds is whether what its app plays is the broadcast's video, or an ad in it; else why it isn't.
func (m *member) finds(s appSaid) (ours bool, why string) {
	p := s.plays
	switch {
	case p == nil || !slices.Contains([]string{"playing", "paused", "buffering", "ad"}, p.State):
		return false, appStopped
	case m.anothersApp(p.Package):
		return false, appBehind
	case p.State == "ad" || p.ID == m.g.video || p.ID == "" && m.oursByTitle(p.Title, s.at):
		return true, ""
	}
	return false, appOther
}

// anothersApp is whether what plays isn't the app's that opened the link. That's YouTube, or one that Rimokon doesn't
// know, which the TV has in its place.
func (m *member) anothersApp(id string) bool {
	a, app := m.app, apps.Find(id)
	if id == "" {
		return false
	}
	if app == apps.Find("YouTube") || app == nil && a.plays == "" {
		a.plays = id
	}
	return id != a.plays
}

// oursByTitle is for a TV that gives a title and no more: the video's own where the caster has that, else the first that
// stays for longer than an ad.
func (m *member) oursByTitle(title string, now time.Time) bool {
	a := m.app
	m.g.mu.Lock()
	known := title == m.g.title
	m.g.mu.Unlock()
	if title == "" || title == a.title {
		return true
	}
	if !known && a.title != "" && now.Sub(a.titled) >= appAd {
		return false
	}
	if a.title, a.titled = title, now; known {
		a.titled = time.Time{}
	}
	return true
}

// playsOurs is for a look that found our video, which plays or stands by the TV's own remote too.
func (m *member) playsOurs(p device.Playing, now time.Time) {
	a := m.app
	a.untold, a.odd, a.played = 0, 0, true
	if p.State == "playing" {
		confirmRecent(m.g.history, m.tv)
	}
	says := "playing"
	if p.State == "paused" {
		says = "paused"
	}
	if says != m.state && !now.After(m.heard.graceEnd) { // it may not have got to what it was told
		return
	}
	m.do(func() {
		on := &m.on.app
		told, shown, same := p.Position.Seconds(), m.shownAt(now), on.placed && says == m.state
		m.state, on.odd, on.tells = says, "", true
		if on.placed = p.State != "ad" && told >= 0; !on.placed { // (an ad has a clock of its own)
			m.stops()
		} else {
			if p.Duration > 0 {
				m.on.length = p.Duration.Seconds()
			}
			if !same || math.Abs(shown-told) >= 1.5 { // (less than that is the time an answer takes)
				shown = told
			}
			m.placedAt(told, shown, now)
		}
		m.message = on.line()
	})
}

// playsOther is for a look that found nothing playing in its app, or another video.
func (m *member) playsOther(why string, s appSaid) {
	a := m.app
	a.untold = 0
	if a.odd++; a.odd == 1 { // it may be on its way from one to the other
		a.since = s.at
		return
	}
	if a.on && s.state == nil { // whether it's still on is asked first: that's a better reason
		a.soon.Store(true)
		return
	}
	if a.off > 0 {
		why = appOff
	} else if a.behind > 0 {
		why = appBehind
	}
	long, sure := s.at.Sub(a.since), s.plays == nil || s.plays.ID != "" || why == appBehind
	switch {
	case a.played && (sure || m.nearEnd() || long >= appAd):
		m.leftApp(why)
	case long >= appNever:
		m.leftApp(appIdle)
	default:
		m.do(func() { m.stops(); m.on.app.placed = false })
		if !a.played && a.behind == 0 {
			m.oddly(appIdle)
		}
	}
}

// oddly has its line say this instead; "" for as usual.
func (m *member) oddly(said string) {
	m.do(func() { m.on.app.odd = said; m.message = m.on.app.line() })
}

// untells is for an app that doesn't say any more what it plays.
func (m *member) untells() {
	m.do(func() {
		m.stops()
		m.on.app.placed, m.on.app.tells = false, false
		m.message = m.on.app.line()
	})
}

// placedAt has it be at told, by its own word, and at shown for clients. The lock is held.
func (m *member) placedAt(told, shown float64, now time.Time) {
	m.pos.stopsCounting()
	m.pos.goesTo(told, now)
	m.pos.at, m.pos.ahead = shown, shown-told
	if m.state == "playing" {
		m.pos.runsFrom = now
	}
}

// nearEnd is whether the video is as good as over where it is now.
func (m *member) nearEnd() bool {
	m.g.mu.Lock()
	defer m.g.mu.Unlock()
	length := cmp.Or(m.on.length, m.g.length)
	return length > 0 && m.where() >= length-appNearEnd
}

// leftApp ends its part: the video was played out there, or this is why.
func (m *member) leftApp(why string) {
	if m.app.played && m.nearEnd() {
		m.set("finished", "")
		return
	}
	m.g.log("INFO", fmt.Sprintf("broadcast: %s (%s): %s", m.name, m.kind, why))
	m.set("stopped", why)
}

// appRuns is how long a TV has played it in its own app, until at.
type appRuns struct {
	played time.Duration
	at     time.Time
}

const (
	appSlack = 10 * time.Minute // how much longer than the video a TV may play it that doesn't say when it's over: for ads
	appLimit = 12 * time.Hour   // and all in all, when nobody knows how long the video is
)

// endsUnseen ends the part of a TV that doesn't say when its video is over: once the others' is, or it must be.
func (m *member) endsUnseen() {
	g, now := m.g, m.g.now()
	if m.state == "playing" {
		m.runs.played += now.Sub(m.runs.at)
	}
	if m.runs.at = now; m.on.app.tells {
		return
	}
	g.mu.Lock()
	over, goesOn, length := false, false, g.length
	for _, o := range g.members {
		length = max(length, o.on.length)
		if o.on.mode != "tvapp" || o.on.app.tells {
			over, goesOn = over || o.state == "finished", goesOn || !ended(o.state)
		}
	}
	g.mu.Unlock()
	limit := appLimit
	if length > 0 {
		limit = time.Duration(length*float64(time.Second)) + appSlack
	}
	if over && !goesOn || m.runs.played > limit {
		m.set("finished", "")
	}
}

// ---------- telling it ----------

// steersApp does what the commands since it last looked ask of it: a jump, a pause or the end of one.
func (m *member) steersApp(jump bool, to float64, paused bool) {
	if jump && m.on.app.jumps {
		m.jumpsInApp(to)
		m.g.mu.Lock()
		changed := m.asked.pauses != m.g.pauses
		m.g.mu.Unlock()
		if changed {
			return // the next turn already asks for a different play or pause
		}
	}
	state, word := "playing", "play"
	if paused {
		state, word = "paused", "pause"
	}
	if !m.asked.owes || state == m.state {
		m.asked.owes = false
		return
	}
	if m.app != nil && (m.app.behind > 0 || m.app.odd > 0 || m.app.off > 0) {
		return // even the first look matters: play or pause would reach something else. It waits until our video is there
	}
	m.asked.owes = false
	m.app.told()
	took := ownApp{name: m.name, rimokon: m.g.finder.rimokon}.tell(m.g.ctx, word)
	m.app.told()
	if !took { // it goes on as it was
		return
	}
	m.doubts()
	m.do(func() {
		told, shown := m.where(), m.shown()
		if m.state = state; m.on.app.placed {
			m.placedAt(told, shown, m.g.now())
		}
	})
}

func (m *member) jumpsInApp(to float64) {
	g, landed, err := m.g, -1.0, error(errNotYet)
	if m.app.odd == 0 && m.app.behind == 0 { // else the jump would be for something else
		ctx, cancel := context.WithTimeout(g.ctx, jumpWait)
		defer cancel()
		m.app.told()
		landed, err = m.app.tv.seek(ctx, to)
		m.app.told()
	}
	m.do(func() {
		if m.order.refusedJump = err != nil; landed >= 0 {
			m.on.app.placed = true
			m.placedAt(landed, landed, g.now())
		}
	})
	if err != nil && g.ctx.Err() == nil {
		g.log("INFO", "broadcast: "+m.name+noJump+" to "+clock(to))
	}
}

// ---------- its player, for what treats all TVs alike ----------

// ownApp is a TV's own YouTube app, which rimokon's commands for that TV open and steer.
type ownApp struct {
	name, kind string
	rimokon    func(ctx context.Context, name, stdin string, wait time.Duration, args ...string) bool
	ours       func() bool // what's in front there is our video, as far as the TV says
	log        func(level, line string)
}

func (a ownApp) tell(ctx context.Context, words ...string) bool {
	if ctx.Err() != nil { // the broadcast may have ended during a jump
		return false
	}
	return a.rimokon(ctx, a.name, "", 20*time.Second, append([]string{"tv"}, words...)...)
}

// stop ends the video. A TV of a kind without a stop (a Roku) leaves the app for it.
func (a ownApp) stop() {
	if device.About(a.kind).Stops {
		a.tell(context.Background(), "stop")
	} else {
		a.tell(context.Background(), "key", "home")
	}
}

// stopOurs asks the TV first, as its stop is for whatever is in front.
func (a ownApp) stopOurs() {
	if a.ours() {
		a.stop()
	} else {
		a.log("INFO", "broadcast: "+a.name+": what's on the TV isn't known to be ours: it's left alone")
	}
}

func (a ownApp) load(handed) error               { return nil }
func (a ownApp) others() bool                    { return false }
func (a ownApp) pause()                          { a.tell(context.Background(), "pause") }
func (a ownApp) play(time.Duration)              { a.tell(context.Background(), "play") }
func (a ownApp) plays(context.Context) []string  { return nil }
func (a ownApp) played() toPlay                  { return toPlay{} }
func (a ownApp) seek(float64) bool               { return false }
func (a ownApp) look() looked                    { return looked{state: "?"} }
func (a ownApp) place() (float64, bool, float64) { return 0, false, 0 }
func (a ownApp) answers(context.Context) bool    { return true }
func (a ownApp) close()                          {}
