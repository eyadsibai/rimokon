//go:build linux || darwin

package real

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// askedLoad is a real LG's load at a quarter of its time: these journeys load many videos, and at the real pace
// a page takes about 13 s. At fakeLoad's half, this part of tests/e2e/run took 444 s.
var askedLoad = lg.RealLoad().Scaled(0.25)

func askedIntent(t *testing.T, f *fakeSetup, pattern string) Intent {
	t.Helper()
	intent := genericWithoutWake(t, f)
	intent.run = regexp.MustCompile(pattern)
	return intent
}

// Each of them passes on the simulated LG, and the TV is as it was after each.
func TestAskedOnFakeDevices(t *testing.T) {
	f := setupFakeLoading(t, "living", askedLoad)
	before := f.tv.State()
	f.tv.VideosEnd()
	f.tv.BehindAnApp(lg.Behind{State: "STOPPED"})
	shots := filepath.Join(t.TempDir(), "shots")
	values := genericIntentEnv(f.tv.Host(), f.intent.artifact)
	values["RIMOKON_E2E_SCREENSHOT"], values["RIMOKON_E2E_SHOTS"] = "1", shots
	values["RIMOKON_E2E_RUN"] = "^(message_|present_|cast_sound|whose_|status_after|activity_)"
	intent, err := ParseIntent(lookup(values))
	check(t, err)
	var out, diag bytes.Buffer
	if err = runJourneys(context.Background(), intent, f.sources, f.parent, &out, &diag, askedJourneys); err != nil {
		t.Fatalf("%v\n%s\n%s", err, out.String(), diag.String())
	}
	t.Log(diag.String())
	for _, j := range askedJourneys {
		includes(t, out.String(), "PASS "+j.name+"\n")
		includes(t, diag.String(), "e2e: "+j.name+" took ")
	}
	includes(t, diag.String(), "e2e: expected: about ")
	for _, question := range []string{"1, a file as it is", "2, a converted one", "4, a queue that goes on"} {
		includes(t, diag.String(), "e2e: #824, "+question+": CASE: our address: nothing to change, from ")
	}
	includes(t, diag.String(), "http://HOST:8765/file/<16 characters>/one.mp4")
	includes(t, diag.String(), "http://HOST:8765/stream/<16 characters>/")
	includes(t, diag.String(), "#824, 4, a queue that goes on: CASE: the second video played by itself")
	includes(t, diag.String(), "#824, 5, another app: CASE: the other app stayed on the screen after cast quit")
	includes(t, diag.String(), "#824, 6, another sender: CASE: the other sender's video went on after cast quit")
	if said := out.String() + diag.String(); strings.Contains(said, f.tv.Host()) || strings.Contains(said, "127.") || ourToken.MatchString(said) {
		t.Error("the output has an address, or the 16 characters of one")
	}
	kept, err := os.ReadDir(shots)
	check(t, err)
	var names []string
	for _, entry := range kept {
		names = append(names, regexp.MustCompile(`^\d{8}-\d{6}-`).ReplaceAllString(entry.Name(), ""))
		info, err := entry.Info()
		check(t, err)
		same(t, info.Mode().Perm(), os.FileMode(0o600))
		check(t, pngFile(filepath.Join(shots, entry.Name())))
	}
	slices.Sort(names)
	same(t, names, []string{"message-ar.png", "message-en.png", "message-over-a-film.png", "pdf-1.png", "pdf-2.png", "photo-1.png", "photo-2.png", "photo-3.png", "whose-app-after.png", "whose-app.png"})
	same(t, f.tv.BarShots(), 0) // on each, the player's bar was gone
	f.verify(t, before)
}

// With something wrong, each says what, and the TV is put back all the same.
func TestAskedFindsAFault(t *testing.T) {
	slowResume := askedLoad
	slowResume.Resume = 20 * time.Second
	elsewhere := func(tv *lg.Sim) {
		tv.Names(func(uri string) string {
			if uri == "" {
				return ""
			}
			return "http://192.0.2.7/somebody/elses.mp4"
		})
	}
	// after acts once a command with these words has ended.
	after := func(act func(*lg.Sim), words ...string) func(*lg.Sim, *runner) {
		return func(tv *lg.Sim, r *runner) {
			var once sync.Once
			r.ran = func(args []string) {
				if slices.Equal(args[:min(len(words), len(args))], words) {
					once.Do(func() { act(tv) })
				}
			}
		}
	}
	atOnce := func(act func(*lg.Sim)) func(*lg.Sim, *runner) { return func(tv *lg.Sim, _ *runner) { act(tv) } }
	oneWhose := slices.Clone(askedJourneys) // whose_video asks just its first question here
	for i, j := range oneWhose {
		if j.name == "whose_video" {
			oneWhose[i] = questions(j.name, func(*runner) {}, whoseQuestions[0])
		}
	}
	for _, c := range []struct {
		name, journey string
		load          lg.Load
		plant         func(*lg.Sim, *runner)
		want          string
	}{
		{"the message's picture isn't taken", "message_full_screen", askedLoad, atOnce(func(tv *lg.Sim) { tv.FailLoads(99, lg.PlayRefused) }), "it ended before it said"},
		{"the film starts over", "message_over_a_film", askedLoad, after(func(tv *lg.Sim) { tv.RefuseSeeks(100) }, "message", messageEnglish), "before the message, and went on from"},
		{"a page isn't taken", "present_pages", askedLoad, after(func(tv *lg.Sim) { tv.FailLoads(99, lg.PlayRefused) }, "present", "next"), "the photos: rimokon present exited 1: rimokon: no presentation is running; it had ended: "},
		{"the sound's clock stands", "cast_sound_only", askedLoad, atOnce(func(tv *lg.Sim) { tv.ClockStands(true) }), "the AIFF, converted: timed out after 25s waiting for both clocks to count up: "}, // and why, if it was asking just then
		{"another address", "whose_video", askedLoad, atOnce(elsewhere), "question 1, a file as it is: the TV named our video by another address, without our 16 characters"},
		{"it's slow to resume", "status_after_resume", slowResume, atOnce(func(*lg.Sim) {}), "the TV didn't say it plays within 6 s after cast resume (\"TRANSITIONING\" at "},
		{"its clock stands after it", "status_after_resume", askedLoad, after(func(tv *lg.Sim) { tv.ClockStands(true) }, "cast", "resume"), "clock"},
		{"somebody opens an app", "activity_plan_and_start", askedLoad, after(func(tv *lg.Sim) { tv.Set(map[string]any{"app": "netflix"}) }, "activity", "status"), "activity stop: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := setupFakeLoading(t, "living", c.load)
			before := f.tv.State()
			f.tv.VideosEnd()
			beforeJourneys = func(r *runner) { c.plant(f.tv, r) }
			t.Cleanup(func() { beforeJourneys = nil })
			var out, diag bytes.Buffer
			err := runJourneys(context.Background(), askedIntent(t, f, "^"+c.journey+"$"), f.sources, f.parent, &out, &diag, oneWhose)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q\n%s", err, c.want, diag.String())
			}
			t.Log(err)
			includes(t, out.String(), "FAIL "+c.journey+"\n")
			includes(t, diag.String(), "e2e: final restoration completed")
			f.verify(t, before)
		})
	}
}

// A TV that names nothing isn't a fault: the journey says which case that is. This one also answers Play
// late, so the stop of question 3 is one that asks first.
func TestAskedWhoseVideoOfATVThatDoesntSay(t *testing.T) {
	latePlay := askedLoad
	latePlay.Held = 5 * time.Second
	f := setupFakeLoading(t, "living", latePlay)
	before := f.tv.State()
	f.tv.VideosEnd()
	f.tv.Names(func(string) string { return "" })
	var out, diag bytes.Buffer
	err := runJourneys(context.Background(), askedIntent(t, f, "."), f.sources, f.parent, &out, &diag, []journey{questions("whose", func(*runner) {}, whoseQuestions[0], whoseQuestions[2])})
	t.Log(err, diag.String())
	check(t, err)
	includes(t, diag.String(), "#824, 1, a file as it is: CASE: an empty address: ")
	includes(t, diag.String(), "#824, 3, stopped as it starts: CASE: the caster couldn't tell that the video was its own as it stopped it, and left it alone")
	f.verify(t, before)
}

// cancels ends a run as Ctrl-C does, once it has printed text.
type cancels struct {
	bytes.Buffer
	text   string
	cancel func()
}

func (c *cancels) Write(b []byte) (int, error) {
	n, err := c.Buffer.Write(b)
	if strings.Contains(c.String(), c.text) {
		c.cancel()
	}
	return n, err
}

// Ctrl-C while a message, a page or an activity is on takes it off, and puts the TV back.
func TestAskedInterrupted(t *testing.T) {
	// another waits for the TV to have another video than the one it has as a command ends.
	another := func(tv *lg.Sim) {
		for film, end := tv.State().DLNA.URI, time.Now().Add(20*time.Second); tv.State().DLNA.URI == film && time.Now().Before(end); {
			time.Sleep(50 * time.Millisecond)
		}
	}
	for _, c := range []struct {
		journey string
		said    string   // once this has been printed
		ran     []string // or this command has ended
		then    func(*lg.Sim)
	}{
		{journey: "message_full_screen", said: "message-en: on the screen"},
		{journey: "present_pages", said: "Page 2/3"},
		{journey: "message_over_a_film", ran: []string{"message", messageEnglish}, then: another},
		{journey: "activity_plan_and_start", ran: []string{"activity", roomScene}},
	} {
		t.Run(c.journey, func(t *testing.T) {
			f := setupFakeLoading(t, "living", askedLoad)
			before := f.tv.State()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			diag := &cancels{text: cmp.Or(c.said, "nothing says this"), cancel: cancel}
			beforeJourneys = func(r *runner) {
				r.ran = func(args []string) {
					if c.then != nil && slices.Equal(args, c.ran) {
						go func() { c.then(f.tv); cancel() }()
					} else if slices.Equal(args, c.ran) {
						cancel()
					}
				}
			}
			t.Cleanup(func() { beforeJourneys = nil })
			var out bytes.Buffer
			err := runJourneys(ctx, askedIntent(t, f, "^"+c.journey+"$"), f.sources, f.parent, &out, diag, askedJourneys)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v\n%s", err, diag.String())
			}
			t.Log(err)
			includes(t, out.String(), "interrupted during "+c.journey)
			includes(t, diag.String(), "e2e: final restoration completed")
			if state := f.tv.State().DLNA.State; state != "STOPPED" && state != "NO_MEDIA_PRESENT" {
				t.Errorf("the TV's player says %s", state)
			}
			f.verify(t, before)
		})
	}
}

// A TV that's off is left off: naming a journey doesn't authorize waking it.
func TestAskedRefusesATVThatIsOff(t *testing.T) {
	f := setupFakeLoading(t, "living", askedLoad)
	check(t, f.tv.Set(map[string]any{"power": "off"}))
	before := f.tv.State()
	var out, diag bytes.Buffer
	err := runJourneys(context.Background(), askedIntent(t, f, "^message_full_screen$"), f.sources, f.parent, &out, &diag, askedJourneys)
	if err == nil {
		t.Fatal("it woke the TV")
	}
	includes(t, err.Error(), "real LG mode needs the TV on, or RIMOKON_E2E_WOL=1 to wake it explicitly")
	same(t, out.String(), "")
	f.verify(t, before)
}

// What a person is told to run, when a check is left out, has to be there.
func TestAskedSaysWhatToRun(t *testing.T) {
	err := playing(nil)(context.Background(), &runner{}, io.Discard)
	includes(t, fmt.Sprint(err), "the one rimokon firewall opens for casting")
	includes(t, fmt.Sprint(err), "run rimokon cast quit, then")
	err = peekThenInterrupt(context.Background(), &runner{}, io.Discard)
	includes(t, fmt.Sprint(err), "rimokon peek")
}

func TestAskedCommandsNeedTheJourneysNamed(t *testing.T) {
	r := &runner{root: "/scratch", intent: Intent{generic: true}}
	r.selection.TV.Name = "living"
	commands := [][]string{{"message", "--clear"}, {"message", "--for", "30s", messageArabic}, {"message", "--over", "--for", "9s", messageEnglish},
		{"present", "living", "/scratch/Pictures/album"}, {"present", "stop"}, {"cast", "--audio", "/scratch/Videos/one.aiff", "/scratch/Videos/two.mp3", "/scratch/Videos/three.flac"},
		{"cast", "--transcode", "/scratch/Videos/one.mp4"}, {"activity", roomScene}, {"activity", "stop"}}
	for _, args := range commands {
		if allowedArgs(r, args) {
			t.Errorf("without RIMOKON_E2E_RUN it allowed %q", args)
		}
	}
	r.intent.run = regexp.MustCompile("x")
	for _, args := range commands {
		if !allowedArgs(r, args) {
			t.Errorf("refused %q", args)
		}
	}
	for _, args := range [][]string{{"message", "--for", "10m", messageEnglish}, {"message", "Dinner"}, {"present", "bedroom", "/scratch/Pictures/album"},
		{"present", "living", "/home"}, {"cast", "--audio", "/home/song.mp3"}, {"activity", "movies"}, {"on"}, {"tv", "shot", "/scratch/shots/message-en.png"}} {
		if allowedArgs(r, args) {
			t.Errorf("allowed %q", args)
		}
	}
	guide, err := os.ReadFile("../../../../docs/testing-on-a-real-tv.md")
	check(t, err)
	for _, j := range askedJourneys {
		if row := fmt.Sprintf("\n| `%s` | %d | ", j.name, aboutSeconds[j.name]); aboutSeconds[j.name] == 0 || !strings.Contains(string(guide), row) {
			t.Errorf("the guide has no row that begins with %q", row)
		}
		var skip skipped
		if err := j.run(context.Background(), &runner{}, &bytes.Buffer{}); !errors.As(err, &skip) {
			t.Errorf("%s runs unnamed: %v", j.name, err)
		}
	}
}

func TestKeptScreenshotsNeedTheirOptIn(t *testing.T) {
	values := genericIntentEnv("127.80.1.20", "/staged/rimokon")
	values["RIMOKON_E2E_SHOTS"] = "/home/me/shots"
	if _, err := ParseIntent(lookup(values)); err == nil {
		t.Error("it keeps screenshots that weren't authorized")
	}
	values["RIMOKON_E2E_SCREENSHOT"] = "1"
	intent, err := ParseIntent(lookup(values))
	check(t, err)
	same(t, intent.optional.shots, "/home/me/shots")
	values["RIMOKON_E2E_SHOTS"] = "shots"
	if _, err = ParseIntent(lookup(values)); err == nil {
		t.Error("it took a relative folder")
	}
}

func TestWhoseVideoATVNames(t *testing.T) {
	const token = "AbCdEfGh_-123456"
	for _, c := range []struct {
		current, track address
		want           kind
		byTrack        bool
		text           string
	}{
		{address{uri: "http://192.0.2.4:8765/file/" + token + "/one.mp4"}, address{}, ours, false, "http://HOST:8765/file/<16 characters>/one.mp4"},
		{address{uri: "http://192.0.2.4:8765/stream/" + token + "/video.mkv?t=0&n=1"}, address{}, ours, false, "http://HOST:8765/stream/<16 characters>/video.mkv?t=0&n=1"},
		{address{uri: "http%3A%2F%2F192.0.2.4%3A8765%2Ffile%2F" + token + "%2Fone.mp4"}, address{}, oursInAny, false, "http%3A%2F%2FHOST%3A8765%2Ffile%2F<16 characters>%2Fone.mp4"},
		{address{uri: "http://tv.lan/play?of=" + token}, address{}, unknown, false, "http://HOST/play?of=<characters>"},
		{address{uri: "http://me:secret@nas.lan:5000/film.mp4"}, address{}, unknown, false, "http://HOST:5000/film.mp4"},
		{address{}, address{uri: "http://192.0.2.4:8765/file/" + token + "/one.mp4"}, empty, false, "an empty address"},
		{address{uri: "NOT_IMPLEMENTED"}, address{uri: "http://192.0.2.4:8765/file/" + token + "/one.mp4"}, ours, true, "NOT_IMPLEMENTED"},
		{address{why: "no answer (no answer)"}, address{why: "no answer (HTTP 500)"}, noAnswer, true, "no answer (no answer)"},
	} {
		got, byTrack := named{current: c.current, track: c.track}.whose()
		same(t, got, c.want)
		same(t, byTrack, c.byTrack)
		same(t, c.current.text(&runner{root: "/scratch"}), c.text)
	}
}

func TestWhereTheFilmGoesOn(t *testing.T) {
	at := func(states ...any) (out []timingSample) {
		for i := 0; i < len(states); i += 2 {
			out = append(out, timingSample{float64(i), states[i].(string), states[i+1].(int)})
		}
		return out
	}
	for _, c := range []struct {
		samples     []timingSample
		place, back int
		unseen      float64
		ok          bool
	}{
		{at("PLAYING", 40, "PAUSED_PLAYBACK", 41, "message TRANSITIONING", -1, "message PLAYING", 0, "message PLAYING", 7, "PLAYING", 0, "PLAYING", 41, "PLAYING", 42), 41, 41, 2, true},
		{at("PLAYING", 41, "PAUSED_PLAYBACK", 0, "PLAYING", 41, "PLAYING", 38, "PLAYING", 39), 41, 38, 2, true}, // it says where it was sent, then where it is
		{at("PLAYING", 41, "PAUSED_PLAYBACK", 0, "PLAYING", 1, "PLAYING", 3, "PLAYING", 4), 41, 3, 2, true},     // from the start
		{at("PLAYING", 35, "message PLAYING", 7, "message STOPPED", -1, "", -1, "PLAYING", -1, "PLAYING", 39, "PLAYING", 40), 35, 39, 6, true},
		{at("PLAYING", 41, "PLAYING", 42), 42, -1, 0, false},
	} {
		place, back, unseen, ok := filmPlaces(c.samples)
		same(t, []any{place, back, unseen, ok}, []any{c.place, c.back, c.unseen, c.ok})
	}
}

// The upright photo lies on its side in its file, its top at the left, with the note that turns it.
func TestTheAlbumsUprightPhoto(t *testing.T) {
	dir := t.TempDir()
	check(t, drawAlbum(dir))
	data, err := os.ReadFile(filepath.Join(dir, "1-upright.jpg"))
	check(t, err)
	same(t, bytes.Contains(data[:40], []byte("Exif\x00\x00II*\x00")), true)
	photo, err := jpeg.Decode(bytes.NewReader(data))
	check(t, err)
	same(t, photo.Bounds().Dx() > photo.Bounds().Dy(), true)
	middle := photo.Bounds().Dy() / 2
	if r, g, _, _ := photo.At(20, middle).RGBA(); r < 2*g {
		t.Error("the red band isn't at the left")
	}
	if r, g, _, _ := photo.At(photo.Bounds().Dx()-20, middle).RGBA(); g < 2*r {
		t.Error("the green band isn't at the right")
	}
}
