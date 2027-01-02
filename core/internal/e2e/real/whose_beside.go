//go:build linux || darwin

package real

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/webserve"
)

// Questions 5 and 6 of #824 are about a TV that has something else on by now: what it names then, and whether that
// goes on when the caster ends, which nobody asked to stop the TV.
var (
	anotherApp = whoseQuestion{name: "5, another app", clips: []string{filmClipName}, app: true,
		ask: func(ctx context.Context, n *onScreen, clips []string) error { return n.behindAnApp(ctx, clips[0]) }}
	anotherSender = whoseQuestion{name: "6, another sender", clips: []string{filmClipName}, app: true,
		ask: func(ctx context.Context, n *onScreen, clips []string) error { return n.replaced(ctx, clips[0]) }}
)

// beside is whether something else is on the TV.
type beside int

const (
	alone  beside = iota // only our video
	coming               // it's on its way, so the TV may say either
	there
)

// The waits of both, which the tests shorten: appHolds is how long the TV is watched with the other app, theirsStarts
// how long the other sender's video may take to play, and stopHolds how long after a stop the TV has to be as it was.
var (
	appHolds     = 30 * time.Second
	theirsStarts = 45 * time.Second
	stopHolds    = 3 * time.Second
)

// comes has bring put something else on the TV, called name.
func (n *onScreen) comes(name string, bring func() error) error {
	set := func(b beside) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.other, n.beside = name, b
	}
	set(coming)
	err := bring()
	if err == nil {
		set(there)
	}
	return err
}

// makes is what the caster makes of a TV that answers this with something else on (caster's stopOurs).
func (s named) makes(other string) string {
	names, stops := "names nothing", "no stop"
	switch k, _ := s.whose(); k {
	case ours, oursInAny:
		names, stops = "still names our video", "a stop"
	case unknown:
		names = "names another video"
	}
	return fmt.Sprintf("with %s on the TV it %s, and says %.20s: a cast that ends by itself sends %s", other, names, s.state, stops)
}

// behindAnApp opens another app over our video, ends the caster meanwhile, and looks at whether the app stays. The
// caster has most likely seen its video go by then, and sends no stop. One that ends sooner sends it, as long as the
// TV names our video, so that's done here, too.
func (n *onScreen) behindAnApp(ctx context.Context, film string) (err error) {
	r := n.r
	if err = n.plays(ctx, "cast", film); err != nil {
		return err
	}
	app, opens := browserApp, []string{"tv", "app", browserApp}
	if r.intent.optional.publicYouTube { // this one plays something
		app, opens = youtubeApp, []string{"tv", "youtube", publicYouTubeID}
	}
	defer func() {
		if ctx.Err() == nil { // else the final restoration has the TV
			// Without going back to the app from before, which would come on over the next question's video.
			err = errors.Join(err, r.Run(ctx, "tv", "close", "--home", app),
				r.waitTV(ctx, 20*time.Second, "the other app to close", func(tv statusSnapshot) bool { return tv.App != app }))
		}
	}()
	if err = n.comes("another app", func() error {
		if _, err := r.okWithin(ctx, 90*time.Second, opens...); err != nil {
			return err
		}
		return r.waitApp(ctx, 30*time.Second, app)
	}); err != nil {
		return err
	}
	opened := time.Now()
	if err = r.keep(ctx, n.out, "whose-app", opened); err != nil {
		return err
	}
	if err = r.pause(ctx, appHolds/3-time.Since(opened)); err != nil {
		return err
	}
	status, err := r.castStatus(ctx)
	if err != nil {
		return err
	}
	n.note("cast status says %s by then", status.State)
	stays := func(after string) error {
		if err := r.pause(ctx, stopHolds); err != nil {
			return err
		}
		now, err := r.status(ctx)
		if err == nil && now.App != app {
			err = fmt.Errorf("the other app went off the screen %s: it has %s now", after, now.App)
		}
		return err
	}
	if err = r.Run(ctx, "cast", "quit"); err != nil {
		return err
	}
	after := "after cast quit"
	if err = stays(after); err != nil {
		return err
	}
	if k, _ := n.last().whose(); k == ours || k == oursInAny {
		n.player.Stop(ctx) // it may refuse it: for the TV, nothing plays
		if err = stays("after a stop, which a cast that ends by itself may send"); err != nil {
			return err
		}
		after += ", and after a stop"
	}
	n.note("the other app stayed on the screen %s", after)
	if err = r.keep(ctx, n.out, "whose-app-after", opened); err != nil {
		return err
	}
	return r.pause(ctx, appHolds-time.Since(opened))
}

func (n *onScreen) last() named {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.said[len(n.said)-1]
}

// replaced sends the TV a video over ours from here, as an app on a phone would. That one has to go on when the caster
// ends.
func (n *onScreen) replaced(ctx context.Context, film string) (err error) {
	r := n.r
	if err = n.plays(ctx, "cast", film); err != nil {
		return err
	}
	sender, err := r.sendsTheirs(ctx, film)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sender.close()) }()
	playing, over := context.WithCancel(ctx)
	defer func() { // after Ctrl-C, too: nothing else takes it off the TV
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		n.player.Stop(stop)
		over()
	}()
	err = n.comes("another sender's video", func() error {
		if err := n.player.Load(ctx, dlna.Video{Title: "Another sender", URL: sender.link, MIME: "video/mp4", Seekable: true}); err != nil {
			return errors.New("the TV didn't take it: " + r.hidden(dlna.Why(err)))
		}
		go n.player.Play(playing, time.Minute) // an LG may hold its answer for long, and plays meanwhile
		return r.playsOn(ctx, n.player, theirsStarts, 1)
	})
	if !sender.asked.Load() && ctx.Err() == nil {
		n.note("the TV didn't fetch the other sender's video, so this wasn't answered: let the TV in at port %d of this computer's firewall, and run it again", theirsPort)
		return nil
	}
	if err != nil {
		return fmt.Errorf("the other sender's video: %w", err)
	}
	if err = r.pause(ctx, stopHolds); err != nil {
		return err
	}
	if err = r.Run(ctx, "cast", "quit"); err != nil {
		return err
	}
	if err = r.pause(ctx, stopHolds); err != nil {
		return err
	}
	state, second := tvClock(ctx, n.player)
	if state == "PLAYING" {
		err = r.playsOn(ctx, n.player, 10*time.Second, second)
	}
	if state != "PLAYING" || err != nil {
		return errors.Join(fmt.Errorf("the other sender's video didn't go on after cast quit (%s at %d s)", state, second), err)
	}
	n.note("the other sender's video went on after cast quit")
	return nil
}

// theirsPort is where the other sender has its video. The caster has its own port all the while.
const theirsPort = 8766

type theirs struct {
	link  string
	asked atomic.Bool // the TV has asked for it
	close func() error
}

// sendsTheirs serves film to the TV, and to nobody else, as another sender than the caster.
func (r *runner) sendsTheirs(ctx context.Context, film string) (*theirs, error) {
	own, err := dlna.Facing(ctx, r.selection.TV.Host)
	if err != nil {
		return nil, errors.New("finding this computer's address: " + r.hidden(err.Error()))
	}
	l, err := net.Listen("tcp4", net.JoinHostPort(own, strconv.Itoa(theirsPort)))
	if err != nil {
		return nil, fmt.Errorf("port %d of this computer, for the other sender's video, can't be used: %s", theirsPort, r.hidden(err.Error()))
	}
	const path = "/theirs.mp4"
	s := &theirs{link: "http://" + l.Addr().String() + path}
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if from, _, _ := net.SplitHostPort(q.RemoteAddr); from != r.selection.TV.Host || q.URL.Path != path || q.Method != "GET" && q.Method != "HEAD" {
			http.NotFound(w, q)
			return
		}
		s.asked.Store(true)
		webserve.File(w, q, film, "video/mp4", "", nil)
	})}
	done := make(chan error, 1)
	go func() { done <- server.Serve(l) }()
	s.close = func() error {
		err := server.Close()
		if served := <-done; !errors.Is(served, http.ErrServerClosed) {
			err = errors.Join(err, served)
		}
		return err
	}
	return s, nil
}
