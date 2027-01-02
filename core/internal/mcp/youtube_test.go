package mcp

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

// app is an AI app that talks to a server whose rimokon is a script.
type app struct {
	*testing.T
	in    *io.PipeWriter
	out   replies
	ended chan struct{}
	dir   string // the script's folder, $DIR
}

func launch(t *testing.T, script string) *app {
	t.Helper()
	a := &app{T: t, ended: make(chan struct{}), dir: t.TempDir()}
	b := stubRimokon(t, script)
	b.Env = append(b.Env, "DIR="+a.dir, "WAITING="+youtube.Waiting, "WAKING="+youtube.Waking)
	r, w := io.Pipe()
	a.in = w
	go func() {
		defer close(a.ended)
		(&Server{Rimokon: b, Out: &a.out}).Serve(r)
	}()
	t.Cleanup(func() { w.Close() })
	return a
}

func (a *app) send(line string) {
	a.Helper()
	if _, err := io.WriteString(a.in, line+"\n"); err != nil {
		a.Fatal(err)
	}
}

func (a *app) until(what string, is func() bool) {
	a.Helper()
	for began := time.Now(); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Since(began) > 10*time.Second {
			a.Fatalf("no %s; the app heard %q", what, a.out.String())
		}
	}
}

func (a *app) hears(said string) {
	a.Helper()
	a.until(said, func() bool { return strings.Contains(a.out.String(), said) })
}

func (a *app) has(file string) bool {
	_, err := os.Stat(filepath.Join(a.dir, file))
	return err == nil
}

func (a *app) touch(file string) {
	a.Helper()
	if err := os.WriteFile(filepath.Join(a.dir, file), nil, 0o600); err != nil {
		a.Fatal(err)
	}
}

const (
	playACat  = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"youtube_play","arguments":{"video":"dQw4w9WgXcQ"}}}`
	runAScene = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_scene","arguments":{"name":"evening"}}}`
)

// A video that waits for an account (#152) is answered while it does, a scene's too: the agent can only ask the
// people at the TV to choose one, and only while there's time to. Its command goes on, whatever becomes of the app,
// and is no longer one of the calls that run.
func TestAVideoThatWaitsForAnAccountIsAnswered(t *testing.T) {
	t.Run("by itself", func(t *testing.T) { answeredWhileItWaits(t, playACat, "The video doesn't play yet.") })
	t.Run("in a scene", func(t *testing.T) { answeredWhileItWaits(t, runAScene, "the rest of the scene follows") })
}

func answeredWhileItWaits(t *testing.T, call, says string) {
	a := launch(t, `case "$*" in
scenes) echo evening ;;
"tv youtube --stdin"|evening) echo "$WAITING"; while [ ! -e "$DIR/chosen" ]; do sleep 0.01; done; touch "$DIR/plays" ;;
esac`)
	a.send(call)
	a.hears(`"id":1`)
	said := a.out.String()
	for _, part := range []string{says, "asking who's watching", "choose an account there", "starts by itself", `"isError":false`} {
		if !strings.Contains(said, part) {
			t.Errorf("the app heard %q, without %q", said, part)
		}
	}
	a.send(strings.Replace(playACat, "youtube_play", "no_tool", 1)) // the id is free again
	a.hears("Unknown tool")
	a.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`) // too late
	a.in.Close()
	select {
	case <-a.ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the end of the app waits for the account")
	}
	if a.has("plays") {
		t.Fatal("it plays without an account")
	}
	a.touch("chosen")
	a.until("video", func() bool { return a.has("plays") })
	if got := strings.Count(a.out.String(), "\n"); got != 2 {
		t.Errorf("%d answers: %s", got, a.out.String())
	}
}

// Called off before it waits for anybody, the command is stopped, and the call gets no reply.
func TestAVideoThatIsCalledOff(t *testing.T) {
	a := launch(t, `trap 'touch "$DIR/stopped"; exit 1' TERM; echo "$WAKING"; touch "$DIR/started"; while :; do sleep 0.01; done`)
	a.send(playACat)
	a.until("start", func() bool { return a.has("started") })
	a.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	a.until("end of the command", func() bool { return a.has("stopped") })
	a.in.Close()
	<-a.ended
	if said := a.out.String(); said != "" {
		t.Errorf("the app heard %q", said)
	}
}

// The answer at the end is how it went, and not what the video waited for.
func TestWhatYouTubePlayAnswersAtItsEnd(t *testing.T) {
	for script, want := range map[string]outcome{
		`echo "$WAKING"`: {"done", false},
		`echo`:           {"done", false},
		`echo "x $NONE"`: {"x", false},
		`echo "$WAKING"; echo "the TV didn't turn on" >&2; exit 1`: {"rimokon tv youtube failed: the TV didn't turn on", true},
	} {
		b := stubRimokon(t, script)
		b.Env = append(b.Env, "WAKING="+youtube.Waking)
		if got, err := call(t, b, "youtube_play", `{"video":"dQw4w9WgXcQ"}`); got != want || err != nil {
			t.Errorf("%s: %+v, %v; want %+v", script, got, err, want)
		}
	}
}

// The tool waits for the command longer than that waits for the TV, and so hears why a video didn't start.
func TestTheToolWaitsLongerThanTheProgram(t *testing.T) {
	if limit := tools()["youtube_play"].limit; limit < youtube.Most+10*time.Second {
		t.Errorf("youtube_play has %v, and its command up to %v", limit, youtube.Most)
	}
	if limit := tools()["run_scene"].limit; limit < youtube.Most+time.Minute { // it has other lines too
		t.Errorf("run_scene has %v, and a video in it up to %v", limit, youtube.Most)
	}
}
