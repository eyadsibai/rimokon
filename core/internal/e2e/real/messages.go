//go:build linux || darwin

package real

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

const messageShows = "Showing message for"

// messageHolds is how long each message is on the screen; the tests shorten it.
var messageHolds = 9 * time.Second

// barGoes is how long after a message or a page is shown its screenshot is taken: an LG's player has its
// bar over the foot of it for the first 5 s or so. The tests shorten it.
var barGoes = 7 * time.Second

// messageFullScreen shows a message in English and one in Arabic, a screenshot of each, and ends each
// with message --clear. What was on before has to be back.
func messageFullScreen(ctx context.Context, r *runner, diagnostic io.Writer) error {
	before, err := r.status(ctx)
	if err != nil {
		return err
	}
	r.sayNoShots(diagnostic)
	for _, m := range []struct{ name, text string }{{"message-en", messageEnglish}, {"message-ar", messageArabic}} {
		if err := r.showMessage(ctx, diagnostic, m.name, m.text); err != nil {
			return fmt.Errorf("%s: %w", m.name, err)
		}
		if err := r.waitApp(ctx, 30*time.Second, before.App); err != nil {
			return fmt.Errorf("%s: what was on before didn't come back: %w", m.name, err)
		}
	}
	return nil
}

func (r *runner) showMessage(ctx context.Context, diagnostic io.Writer, name, text string) (err error) {
	from := time.Now()
	p, err := r.foreground(ctx, 60*time.Second, messageShows, "message", "--for", messageMost, text)
	if p != nil {
		defer func() { err = errors.Join(err, p.letGo()) }()
	}
	if err != nil {
		return err
	}
	shown := time.Now()
	fmt.Fprintf(diagnostic, "e2e: %s: on the screen after %.1f s\n", name, shown.Sub(from).Seconds())
	if err = r.keep(ctx, diagnostic, name, shown); err != nil {
		return err
	}
	if err = r.pause(ctx, messageHolds-time.Since(shown)); err != nil {
		return err
	}
	if err = r.Run(ctx, "message", "--clear"); err != nil {
		return err
	}
	return r.ends(ctx, p, 30*time.Second, "after message --clear")
}

// filmFrom is before every second of the film that messageOverAFilm looks at, and after every one of a
// message's own video, which starts at 0 and plays for a few.
const filmFrom = 25

// messageOverAFilm asks for a message while a silent film plays: without --over it's refused and the
// film goes on; with it the film pauses, and goes on from the same place.
func messageOverAFilm(ctx context.Context, r *runner, diagnostic io.Writer) (err error) {
	film, err := r.clip(ctx, filmClipName, filmSeconds)
	if err != nil {
		return err
	}
	before, err := r.status(ctx)
	if err != nil {
		return err
	}
	player, err := r.findPlayer(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.castCleanup(ctx)) }()
	r.sayNoShots(diagnostic)
	if _, err = r.okWithin(ctx, 120*time.Second, "cast", film); err != nil {
		return err
	}
	if _, err = waitPlaying(ctx, r, timingStarts); err != nil {
		return err
	}
	if err = r.Run(ctx, "cast", "seek", "30"); err != nil {
		return err
	}
	if err = r.playsOn(ctx, player, 20*time.Second, 30); err != nil {
		return err
	}

	_, was := tvClock(ctx, player)
	refused, err := r.rimokonResult(ctx, 30*time.Second, nil, "message", messageEnglish)
	if err != nil {
		return err
	}
	if refused.Code != 1 || !strings.Contains(refused.Err, "--over") {
		return fmt.Errorf("a message over a film wasn't refused without --over: exit %d: %s", refused.Code, r.diagnostic(refused))
	}
	if err = r.playsOn(ctx, player, 5*time.Second, was+1); err != nil {
		return fmt.Errorf("the film didn't go on after the refused message: %w", err)
	}

	samples, err := r.messageOver(ctx, diagnostic, player)
	if err != nil {
		return err
	}
	place, back, unseen, ok := filmPlaces(samples)
	if !ok {
		return fmt.Errorf("the TV's own clock wasn't seen to leave the film and come back to it (%s)", clockSaid(samples))
	}
	if off := float64(back - place); off < -2 || off > 2+unseen {
		return fmt.Errorf("the film was at %d s before the message, and went on from %d s by the TV's own clock (%s)", place, back, clockSaid(samples))
	}
	fmt.Fprintf(diagnostic, "e2e: the film was at %d s, and went on from %d s by the TV's own clock\n", place, back)
	if err = stopCast(ctx, r); err != nil {
		return err
	}
	if err = r.waitApp(ctx, 30*time.Second, before.App); err != nil {
		return fmt.Errorf("what was on before the film didn't come back: %w", err)
	}
	return nil
}

// messageOver shows a message over the film, and asks the TV where it is all along, until 4 s after the
// film is back.
func (r *runner) messageOver(ctx context.Context, diagnostic io.Writer, player *dlna.Player) (samples []timingSample, err error) {
	began := time.Now()
	p, err := r.start(ctx, []string{"message", "--over", "--for", "9s", messageEnglish}, nil, childIO{})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, p.letGo()) }()
	var shown, back time.Time
	photographed := false
	for time.Since(began) < 2*time.Minute {
		link, _ := player.MediaURI(ctx)
		state, second := tvClock(ctx, player)
		if strings.HasSuffix(link, "/message.mp4") { // its clip has a clock too
			state = "message " + state
		}
		samples = append(samples, timingSample{time.Since(began).Seconds(), state, second})
		if shown.IsZero() && strings.Contains(p.output(), messageShows) {
			shown = time.Now()
		}
		if !photographed && !shown.IsZero() && time.Since(shown) >= barGoes {
			photographed = true
			if err = r.keep(ctx, diagnostic, "message-over-a-film", shown); err != nil {
				return samples, err
			}
		}
		if p.isEnded() {
			if back.IsZero() {
				if err = r.ends(ctx, p, time.Second, "message --over"); err != nil {
					return samples, err
				}
				if shown.IsZero() {
					return samples, errors.New("message --over ended without showing its message")
				}
			}
			if _, _, _, on := filmPlaces(samples); on && back.IsZero() {
				back = time.Now()
			}
			if !back.IsZero() && time.Since(back) > 4*time.Second {
				return samples, nil
			}
		}
		if err = r.pause(ctx, timingGap); err != nil {
			return samples, err
		}
	}
	return samples, fmt.Errorf("the film wasn't back within 2 minutes (%s)", clockSaid(samples))
}

// filmPlaces are the film's last second before the message, and the least one it played at since: an LG
// that lands elsewhere may say where it was sent to first. It may have played for unseen seconds by then:
// a TV that's busy with its film can take that long to say anything.
func filmPlaces(samples []timingSample) (place, back int, unseen float64, ok bool) {
	place, back = -1, -1
	left, said := false, 0.0
	for _, s := range samples {
		switch {
		case s.second < 0: // it didn't say
		case !left && s.second >= filmFrom:
			place = s.second
		case !left:
			left = place >= 0
		case s.state == "PLAYING" && s.second > 2 && (back < 0 || s.second < back):
			back, unseen = s.second, s.at-said
		}
		if s.second >= 0 || strings.HasPrefix(s.state, "message ") {
			said = s.at
		}
	}
	return place, back, unseen, back >= 0
}

// clockSaid is what the samples have, each change of it.
func clockSaid(samples []timingSample) string {
	var out []string
	last := ""
	for _, s := range samples {
		if now := fmt.Sprintf("%.20s %d", s.state, s.second); now != last {
			out, last = append(out, fmt.Sprintf("%s from %.1f s", now, s.at)), now
		}
	}
	return strings.Join(out, ", ")
}
