//go:build linux || darwin

package real

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

// questions is a journey that asks just these of whose_video's, once tell has set up how the simulated TV answers.
func questions(name string, tell func(*runner), ask ...whoseQuestion) journey {
	return journey{name, asked(playing(func(ctx context.Context, r *runner, diagnostic io.Writer) error {
		tell(r)
		return askWhose(ctx, r, diagnostic, ask)
	}))}
}

func hidesAddresses(t *testing.T, f *fakeSetup, said string) {
	t.Helper()
	if strings.Contains(said, f.tv.Host()) || strings.Contains(said, "127.") || ourToken.MatchString(said) {
		t.Error("the output has an address, or the 16 characters of one")
	}
}

// What a real LG answers with another app in front of our video isn't known. Of each of the three answers that the
// caster has to cope with, the check says which it was; and the app stays on the screen.
func TestWhoseVideoBehindAnotherApp(t *testing.T) {
	f := setupFakeLoading(t, "living", askedLoad)
	before := f.tv.State()
	stops := map[string]int{}
	var journeys []journey
	cases := []struct {
		name, app string
		behind    lg.Behind
		want      string
		stops     bool
	}{
		{"it_names_what_the_app_plays", youtubeApp, lg.Behind{State: "PLAYING", Names: func(string) string { return "http://192.0.2.7/the/apps/own.mp4" }},
			"with another app on the TV it names another video, and says PLAYING: a cast that ends by itself sends no stop", false},
		{"it_still_names_ours", browserApp, lg.Behind{State: "STOPPED"},
			"with another app on the TV it still names our video, and says STOPPED: a cast that ends by itself sends a stop", true},
		{"it_names_nothing", browserApp, lg.Behind{State: "NO_MEDIA_PRESENT", Names: func(string) string { return "" }},
			"with another app on the TV it names nothing, and says NO_MEDIA_PRESENT: a cast that ends by itself sends no stop", false},
	}
	for _, c := range cases {
		j := questions(c.name, func(r *runner) {
			f.tv.BehindAnApp(c.behind)
			r.intent.optional.publicYouTube = c.app == youtubeApp
			r.env["RIMOKON_TEST_LOUNGE_URL"] = lg.LoungeURL(f.tv.Host())
		}, anotherApp)
		journeys = append(journeys, journey{c.name, func(ctx context.Context, r *runner, diagnostic io.Writer) error {
			err := j.run(ctx, r, diagnostic)
			since := f.tv.State().DLNA.Actions
			for _, action := range since[lastIndex(since, "SetAVTransportURI"):] {
				if action == "Stop" {
					stops[c.name]++
				}
			}
			return err
		}})
	}
	var out, diag bytes.Buffer
	if err := runJourneys(context.Background(), askedIntent(t, f, "."), f.sources, f.parent, &out, &diag, journeys); err != nil {
		t.Fatalf("%v\n%s", err, diag.String())
	}
	t.Log(diag.String())
	for _, c := range cases {
		includes(t, diag.String(), "; on the screen: "+c.app+"\n")
		includes(t, out.String(), "PASS "+c.name+"\n")
		includes(t, diag.String(), "e2e: #824, 5, another app: CASE: "+c.want+"\n")
		if got := stops[c.name] > 0; got != c.stops {
			t.Errorf("%s: %d stops with the other app in front", c.name, stops[c.name])
		}
	}
	same(t, strings.Count(diag.String(), ": CASE: the other app stayed on the screen after cast quit\n"), 2)
	same(t, strings.Count(diag.String(), ": CASE: the other app stayed on the screen after cast quit, and after a stop\n"), 1)
	hidesAddresses(t, f, out.String()+diag.String())
	f.verify(t, before)
}

func lastIndex(actions []string, action string) int {
	for i := len(actions) - 1; i >= 0; i-- {
		if actions[i] == action {
			return i
		}
	}
	return 0
}

// Another sender's video plays on once the caster has ended. Where a firewall keeps the TV from that sender, the check
// says what to do.
func TestWhoseVideoOfAnotherSender(t *testing.T) {
	f := setupFakeLoading(t, "living", askedLoad)
	before := f.tv.State()
	journeys := []journey{
		questions("it_plays_on", func(*runner) {}, anotherSender),
		questions("it_cant_be_fetched", func(*runner) { f.tv.Walled("8766") }, anotherSender),
	}
	var out, diag bytes.Buffer
	if err := runJourneys(context.Background(), askedIntent(t, f, "."), f.sources, f.parent, &out, &diag, journeys); err != nil {
		t.Fatalf("%v\n%s", err, diag.String())
	}
	t.Log(diag.String())
	for _, want := range []string{
		"with another sender's video on the TV it names another video, and says PLAYING: a cast that ends by itself sends no stop",
		"the other sender's video went on after cast quit",
		"the TV didn't fetch the other sender's video, so this wasn't answered: let the TV in at port 8766 of this computer's firewall, and run it again",
	} {
		includes(t, diag.String(), "e2e: #824, 6, another sender: CASE: "+want+"\n")
	}
	hidesAddresses(t, f, out.String()+diag.String())
	same(t, f.tv.State().DLNA.State, "STOPPED")
	f.verify(t, before)
}

// What the caster's own stop does to somebody else's picture makes the check fail.
func TestWhoseVideoFindsAStopThatDisturbs(t *testing.T) {
	f := setupFakeLoading(t, "living", askedLoad)
	before := f.tv.State()
	last := ""
	for _, c := range []struct {
		name string
		q    whoseQuestion
		tell func(*runner)
		want string
	}{
		{"a stop closes the app in front", anotherApp, func(*runner) { f.tv.BehindAnApp(lg.Behind{State: "STOPPED", StopsApp: true}) },
			"the other app went off the screen after "},
		{"the TV still names ours for theirs", anotherSender, func(*runner) {
			f.tv.Names(func(uri string) string {
				if strings.Contains(uri, ":8765/") {
					last = uri
				}
				return last
			})
		}, "the other sender's video didn't go on after cast quit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			err := runJourneys(context.Background(), askedIntent(t, f, "."), f.sources, f.parent, &out, &diag, []journey{questions("whose", c.tell, c.q)})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q\n%s", err, c.want, diag.String())
			}
			t.Log(err)
			f.verify(t, before)
		})
	}
}

// Ctrl-C takes the other sender's video, which is the check's own, off the TV.
func TestWhoseVideoInterrupted(t *testing.T) {
	f := setupFakeLoading(t, "living", askedLoad)
	before := f.tv.State()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	beforeJourneys = func(r *runner) {
		r.ran = func(args []string) {
			if slices.Equal(args, []string{"cast", "quit"}) {
				cancel()
			}
		}
	}
	t.Cleanup(func() { beforeJourneys = nil })
	var out, diag bytes.Buffer
	err := runJourneys(ctx, askedIntent(t, f, "."), f.sources, f.parent, &out, &diag, []journey{questions("whose", func(*runner) {}, anotherSender)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v\n%s", err, diag.String())
	}
	same(t, f.tv.State().DLNA.State, "STOPPED")
	f.verify(t, before)
}
