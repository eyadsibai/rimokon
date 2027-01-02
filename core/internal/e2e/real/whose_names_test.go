//go:build linux || darwin

package real

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// said is what a program that goes on has printed so far.
type said struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (s *said) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(b)
}

func (s *said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

func (s *said) waits(t *testing.T, want string) {
	t.Helper()
	for until := time.Now().Add(20 * time.Second); !strings.Contains(s.String(), want); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("%q wasn't printed:\n%s", want, s)
		}
	}
}

// What any TV names over DLNA can be printed, without its address, this computer's or the 16 characters of a cast.
// The TV is only asked.
func TestWhatItNames(t *testing.T) {
	requireSynthetic(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // where the TV's player is gets written down there
	tv, err := samsung.Start(samsung.Options{Host: contract.Loopback(t, samsung.Ports...)})
	check(t, err)
	t.Cleanup(func() { check(t, tv.Close()) })
	videos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 1000)) }))
	t.Cleanup(videos.Close)

	var out, diag said
	code := make(chan int, 1)
	run := func(args ...string) int {
		return mainWithRun(append([]string{"rimokon-e2e-real"}, args...), lookup(nil), strings.NewReader(""), &out, &diag, nil)
	}
	same(t, run(namesArg), 2)
	includes(t, diag.String(), "--what-it-names needs the TV's address")
	go func() { code <- run(namesArg, tv.Host()) }()
	out.waits(t, " s: NO_MEDIA_PRESENT: GetMediaInfo an empty address; GetPositionInfo an empty address\n")
	player, err := dlna.FindPlayer(context.Background(), tv.Host(), 0)
	check(t, err)
	check(t, player.Load(context.Background(), dlna.Video{Title: "One", URL: videos.URL + "/file/abcdefghijklmnop/one.mp4", MIME: "video/mp4"}))
	check(t, player.Play(context.Background(), 5*time.Second))
	out.waits(t, " s: PLAYING: GetMediaInfo http://HOST:")
	check(t, player.Stop(context.Background()))
	out.waits(t, " s: STOPPED: GetMediaInfo http://HOST:")
	check(t, syscall.Kill(syscall.Getpid(), syscall.SIGINT))
	same(t, <-code, 0)
	t.Log(out.String())
	includes(t, out.String(), "/file/<16 characters>/one.mp4; GetPositionInfo http://HOST:")
	if strings.Contains(out.String(), "127.") || strings.Contains(out.String(), "abcdefghijklmnop") {
		t.Error("it printed an address, or the 16 characters of one")
	}
	got := slices.DeleteFunc(tv.State().DLNA.Actions, func(action string) bool { return strings.HasPrefix(action, "Get") })
	if !slices.Equal(got, []string{"Stop", "SetAVTransportURI", "Play", "Stop"}) { // the video of above, and no more
		t.Errorf("the TV was told %v", got)
	}
}
