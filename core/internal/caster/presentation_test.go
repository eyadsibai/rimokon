//go:build linux || darwin

package caster

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
	"github.com/eyadsibai/rimokon/core/internal/sim/simtest"
)

// presentsShortly is an LG, and two photos to present on it, each given to it again after 2 s.
func presentsShortly(t *testing.T) (*home, *lg.Sim, string) {
	t.Helper()
	h := newHome(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Dir(h.run))
	t.Setenv("RIMOKON_DLNA_PORT", "0")
	was := pageLasts
	pageLasts = 2 * time.Second
	t.Cleanup(func() { pageLasts = was })
	tv, err := lg.Start(lg.Options{DLNA: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	dir := t.TempDir()
	for _, name := range []string{"1.jpg", "2.jpg"} {
		writePhotoJPEG(t, filepath.Join(dir, name), 640, 320, false)
	}
	return h, tv, dir
}

// A page that's on for longer than its clip is given to the TV again before that ends. Nothing is said of it, and the
// next page, which has been made, stays ready.
func TestAPageOutlastsItsClip(t *testing.T) {
	needFFmpeg(t)
	simtest.Alone(t)
	h, tv, dir := presentsShortly(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	in, write := io.Pipe()
	defer write.Close()
	out, says := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Present(ctx, []PresentationTV{{Name: "living", Host: tv.Host(), Late: true}}, dir, in, says)
		says.Close()
	}()
	var said bytes.Buffer
	lines := bufio.NewScanner(io.TeeReader(out, &said))
	shows := func(page string) {
		t.Helper()
		for lines.Scan() {
			if lines.Text() == page {
				return
			}
		}
		t.Fatalf("no %s: %v", page, <-done)
	}
	shows("Page 1/2")
	links := map[string]bool{}
	for end := time.Now().Add(20 * time.Second); len(links) < 3; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) || len(done) > 0 {
			t.Fatalf("the page was given to the TV only %d times", len(links))
		}
		links[tv.State().DLNA.URI] = true
	}
	fmt.Fprintln(write, "next")
	shows("Page 2/2")
	fmt.Fprintln(write, "stop")
	for lines.Scan() {
	}
	if err := <-done; err != nil || tv.State().DLNA.State != "STOPPED" {
		t.Errorf("it ended with %v, the TV %s", err, tv.State().DLNA.State)
	}
	if n := strings.Count(said.String(), "Page 1/2"); n != 1 {
		t.Errorf("it said %d times that page 1 is on:\n%s", n, said.String())
	}
	if left, _ := filepath.Glob(filepath.Join(h.run, "presentation-*")); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}

// Not if somebody has turned the TV off since.
func TestAPageIsntGivenAgainToATVThatsOff(t *testing.T) {
	needFFmpeg(t)
	simtest.Alone(t)
	_, tv, dir := presentsShortly(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	in, write := io.Pipe()
	defer write.Close()
	done := make(chan error, 1)
	go func() {
		done <- Present(ctx, []PresentationTV{{Name: "living", Host: tv.Host(), Late: true, Check: func(context.Context) error {
			return device.PagePower("living", tv.State().Power)
		}}}, dir, in, io.Discard)
	}()
	for tv.State().DLNA.State != "PLAYING" {
		if len(done) > 0 || ctx.Err() != nil {
			t.Fatalf("the page isn't shown: %v", <-done)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tv.Set(map[string]any{"power": "Active Standby"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || err.Error() != "the living TV is off, so nothing was shown. To turn it on: rimokon -t living on" {
		t.Errorf("it ended with %v", err)
	}
	st, loads := tv.State(), 0
	for _, action := range st.DLNA.Actions {
		if action == "SetAVTransportURI" {
			loads++
		}
	}
	if loads != 1 || st.Power != "Active Standby" || st.DLNA.State != "STOPPED" {
		t.Errorf("the TV is %q and %s, and was given the page %d times", st.Power, st.DLNA.State, loads)
	}
}
