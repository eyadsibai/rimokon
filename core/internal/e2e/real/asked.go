//go:build linux || darwin

package real

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
)

// askedJourneys are the checks that wait for a real LG before v0.14.0. Each runs only when
// RIMOKON_E2E_RUN names it.
var askedJourneys = []journey{
	{"message_full_screen", asked(playing(messageFullScreen))},
	{"message_over_a_film", asked(playing(messageOverAFilm))},
	{"present_pages", asked(playing(presentPages))},
	{"cast_sound_only", asked(playing(castSoundOnly))},
	{"whose_video", asked(playing(whoseVideo))},
	{"status_after_resume", asked(playing(statusAfterResume))},
	{"activity_plan_and_start", asked(activityPlanAndStart)},
}

// aboutSeconds is about how long each takes, putting the TV back included. They were measured on the
// simulated LG, which loads a video as slowly as a real one (lg.RealLoad).
var aboutSeconds = map[string]int{
	"message_full_screen": 35, "message_over_a_film": 40, "present_pages": 100, "cast_sound_only": 45,
	"whose_video": 140, "status_after_resume": 20, "activity_plan_and_start": 10,
}

// expected says how long the journeys take, if any of them is one of these.
func expected(journeys []journey) string {
	var parts []string
	total := 0
	for _, j := range journeys {
		if s := aboutSeconds[j.name]; s > 0 {
			parts, total = append(parts, fmt.Sprintf("%s %d s", j.name, s)), total+s
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("about %d s: %s", total, strings.Join(parts, ", "))
}

// asked is a journey that runs only when RIMOKON_E2E_RUN names it.
func asked(run func(context.Context, *runner, io.Writer) error) func(context.Context, *runner, io.Writer) error {
	return func(ctx context.Context, r *runner, diagnostic io.Writer) error {
		if r.intent.run == nil {
			return skipped{"it runs only when RIMOKON_E2E_RUN names it"}
		}
		return run(ctx, r, diagnostic)
	}
}

// playing is a journey that has the TV play what this computer serves.
func playing(run func(context.Context, *runner, io.Writer) error) func(context.Context, *runner, io.Writer) error {
	return func(ctx context.Context, r *runner, diagnostic io.Writer) error {
		if !r.castPortFree {
			return skipped{portTaken}
		}
		if err := r.need(r.tool("ffmpeg") && r.tool("ffprobe"), "this needs ffmpeg and ffprobe"); err != nil {
			return err
		}
		return run(ctx, r, diagnostic)
	}
}

const (
	portTaken = "port 8765 (the one rimokon firewall opens for casting) is taken, probably by your own cast service: run rimokon cast quit, then these tests"

	messageEnglish = "Rimokon test 123"
	messageArabic  = "تجربة ريموكون ١٢٣"
	// messageMost is longer than any is held: message --clear ends it.
	messageMost = "30s"

	filmClipName  = "rimokon-e2e-film.mp4"
	filmSeconds   = 120
	whoseOneName  = "one.mp4"
	whoseTwoName  = "two.mp4"
	whoseLateName = "late.mp4"
	whoseSeconds  = 12
	roomScene     = "e2e_room"
)

// soundQueue are castSoundOnly's files. The first is long enough to see its clock count up.
var soundQueue = []struct {
	name    string
	seconds int
}{{"one.aiff", 12}, {"two.mp3", 90}, {"three.flac", 90}}

// silentClips are the clips without a sound, and how many seconds apart their keyframes are: an LG may
// land on the one before the place it's sent to.
var silentClips = map[string]int{timingClipName: timingKeyframes, filmClipName: 1, whoseOneName: 1, whoseTwoName: 1, whoseLateName: 1}

// allowedAsked are these journeys' own commands, in a run that asked for journeys by name.
func allowedAsked(r *runner, args []string) bool {
	if r.intent.run == nil {
		return false
	}
	video := func(name string) string { return filepath.Join(r.root, "Videos", name) }
	name := r.selection.TV.Name
	sounds := []string{"cast", "--audio"}
	for _, sound := range soundQueue {
		sounds = append(sounds, video(sound.name))
	}
	for _, fixed := range [][]string{
		sounds,
		{"message", "--for", messageMost, messageEnglish}, {"message", "--for", messageMost, messageArabic},
		{"message", messageEnglish}, {"message", "--over", "--for", "9s", messageEnglish}, {"message", "--clear"},
		{"present", name, r.album()}, {"present", name, r.document()},
		{"present", "next"}, {"present", "prev"}, {"present", "stop"},
		{"cast", video(filmClipName)}, {"cast", "seek", "30"},
		{"cast", video(whoseOneName)}, {"cast", video(whoseLateName)}, {"cast", "--transcode", video(whoseOneName)}, {"cast", video(whoseOneName), video(whoseTwoName)},
		{"activity", roomScene, "--plan"}, {"activity", roomScene}, {"activity", "status"}, {"activity", "stop"},
	} {
		if slices.Equal(args, fixed) {
			return true
		}
	}
	return false
}

// foreground starts a command that runs until it's told to end, and waits until it says text.
func (r *runner) foreground(ctx context.Context, limit time.Duration, text string, args ...string) (*child, error) {
	p, err := r.start(ctx, args, nil, childIO{keepInput: true}) // at the end of its input, some end
	if err != nil {
		return nil, err
	}
	return p, r.says(ctx, p, limit, text)
}

func (r *runner) says(ctx context.Context, p *child, limit time.Duration, text string) error {
	return waitFor(ctx, limit, fmt.Sprintf("%q", text), func(context.Context) (bool, error) {
		if strings.Contains(p.output(), text) {
			return true, nil
		}
		if p.isEnded() {
			stderr, _ := p.stderr.text()
			return false, fmt.Errorf("it ended before it said %q: %s", text, r.diagnostic(Result{Out: p.output(), Err: stderr}))
		}
		return false, nil
	})
}

// ends waits for a command to end by itself, and well.
func (r *runner) ends(ctx context.Context, p *child, limit time.Duration, what string) error {
	deadline, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	result, err := p.wait(deadline)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if result.Code != 0 {
		return fmt.Errorf("%s: exit %d: %s", what, result.Code, r.diagnostic(result))
	}
	return nil
}

// letGoWait is how long a command may take to let go of the TV after Ctrl-C's signal.
const letGoWait = 45 * time.Second

// letGo ends a command that has the TV as Ctrl-C does, so that it takes its picture off the TV, also
// when the run itself was interrupted.
func (p *child) letGo() error {
	if p.isEnded() {
		return nil
	}
	err := p.signalGroup(syscall.SIGINT)
	timer := time.NewTimer(letGoWait)
	defer timer.Stop()
	select {
	case <-p.ended:
		return err
	case <-timer.C:
		return errors.Join(err, errors.New("it didn't let go of the TV after Ctrl-C's signal"), p.stop())
	}
}

// keep takes a screenshot of what has been on the screen since shown, once the TV's own bar is off it, and
// puts a copy in RIMOKON_E2E_SHOTS for the person to look at. Without RIMOKON_E2E_SCREENSHOT there's none.
func (r *runner) keep(ctx context.Context, diagnostic io.Writer, name string, shown time.Time) error {
	if !r.intent.optional.screenshot {
		return nil
	}
	if err := r.pause(ctx, barGoes-time.Since(shown)); err != nil {
		return err
	}
	from, err := r.shot(ctx, name)
	if err != nil {
		return err
	}
	if r.intent.optional.shots == "" {
		fmt.Fprintf(diagnostic, "e2e: took a screenshot, %s, which goes at the end: RIMOKON_E2E_SHOTS=<folder> keeps them\n", name)
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(r.intent.optional.shots, 0o700); err != nil {
		return err
	}
	if r.began.IsZero() {
		r.began = time.Now()
	}
	file := r.began.Format("20060102-150405-") + name + ".png"
	to, err := os.OpenFile(filepath.Join(r.intent.optional.shots, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = to.Write(data)
	if err = errors.Join(err, to.Close()); err != nil {
		return err
	}
	fmt.Fprintf(diagnostic, "e2e: look at %s in RIMOKON_E2E_SHOTS\n", file)
	return nil
}

func (r *runner) sayNoShots(diagnostic io.Writer) {
	if !r.intent.optional.screenshot {
		fmt.Fprintln(diagnostic, "e2e: no screenshots: RIMOKON_E2E_SCREENSHOT=1 authorizes them")
	}
}

// tvClock is what the TV says of its video: the state, and the second, or -1.
func tvClock(ctx context.Context, player *dlna.Player) (string, int) {
	state := player.State(ctx)
	if at, known, _ := player.Position(ctx); known {
		return state, int(at)
	}
	return state, -1
}

// playsOn waits until the TV itself plays its video, past the second from.
func (r *runner) playsOn(ctx context.Context, player *dlna.Player, limit time.Duration, from int) error {
	return waitFor(ctx, limit, fmt.Sprintf("the TV's own clock to pass %d s", from), func(ctx context.Context) (bool, error) {
		state, second := tvClock(ctx, player)
		if state == "PLAYING" && second > from {
			return true, nil
		}
		r.pause(ctx, timingGap)
		return false, nil
	})
}
