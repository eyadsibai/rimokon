package cli

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
)

// oddTV has a startup volume of 20 for an app, and its own way with a volume. It opens every app.
type oddTV struct {
	startupTV
	says     func(s *oddTV) (device.Volume, error) // nil: its level
	takes    func(s *oddTV, to int) error          // nil: it goes there
	launched error
	asked    []int // each level that it was asked for
	opened   int
}

func (s *oddTV) AudioDestination() device.AudioTarget {
	return device.AudioTarget{Output: "tv", Info: device.Info{Kind: "lg", Name: "den", Host: "127.0.0.1"}}
}

func (s *oddTV) SetVolume(ctx context.Context, ch device.VolumeChange) error {
	return s.AudioDestination().ChangeVolume(ctx, ch, 1, nil, func(ch device.VolumeChange, _ int, _ bool) error {
		s.asked = append(s.asked, ch.To)
		if s.takes != nil {
			return s.takes(s, ch.To)
		}
		s.level = ch.To
		return nil
	})
}

func (s *oddTV) Volume(context.Context) (device.Volume, error) {
	if s.says != nil {
		return s.says(s)
	}
	return device.Volume{Level: s.level, Known: true}, nil
}

func (s *oddTV) Launch(context.Context, device.App, device.Params) error {
	s.opened++
	return s.launched
}

// limited has the config say a quiet time of this level from now on.
func limited(t *testing.T, max string) {
	t.Helper()
	conf := startupConf + `quiet_hours=[{from="00:00",to="12:00",max=` + max + `},{from="12:00",to="00:00",max=` + max + "}]\n"
	if err := os.WriteFile(config.ConfigFile(), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Where an app's startup volume can't be set, the app opens with the volume as it was, and one line says so (#789).
// The app stays closed when the level is above the limit of right now, and when the volume isn't back where it was.
func TestAnAppOpensWithoutItsStartupVolume(t *testing.T) {
	const line = "rimokon: warning: opened Netflix, but couldn't set its startup volume (20): "
	unsure := func(*oddTV) (device.Volume, error) { return device.Volume{Level: 35}, nil }
	to := func(level int) func(*oddTV, int) error {
		return func(s *oddTV, to int) error {
			if to == 20 {
				to = level
			}
			s.level = to
			return nil
		}
	}
	for name, c := range map[string]struct {
		from     int
		says     func(s *oddTV) (device.Volume, error)
		takes    func(s *oddTV, to int) error
		limit    string
		launched error
		asked    []int
		level    int
		said     string // after line
		closed   string // what's said instead when the app stays closed
	}{
		"it doesn't say its volume": {from: 35, says: unsure, level: 35, said: "the TV doesn't say its volume"},
		"it can't say it": {from: 35, says: func(*oddTV) (device.Volume, error) { return device.Volume{}, errors.New("no level") },
			level: 35, said: "the TV doesn't say its volume: no level"},
		"it takes no number": {from: 35, says: func(*oddTV) (device.Volume, error) { return device.Volume{}, device.Unsupported("read its volume") },
			level: 35, said: "the TV doesn't take a volume as a number"},
		"it refuses it": {from: 35, takes: func(*oddTV, int) error { return device.Errorf(device.ErrRefused, "401 denied") },
			asked: []int{20}, level: 35, said: "401 denied"},
		"its answer got lost": {from: 35, takes: func(s *oddTV, to int) error { s.level = to; return device.Errorf(device.ErrNoAnswer, "no answer") },
			asked: []int{20}, level: 20},
		"it stays where it is":        {from: 35, takes: func(*oddTV, int) error { return nil }, asked: []int{20}, level: 35, said: "the TV stays at 35"},
		"it goes to another level":    {from: 35, takes: to(18), asked: []int{20, 35}, level: 35, said: "the TV went to 18 instead"},
		"it goes louder than before":  {from: 12, takes: to(40), asked: []int{20, 12}, level: 12, said: "the TV went to 40 instead"},
		"within a limit":              {from: 12, limit: "25", says: unsure, level: 12, said: "the TV doesn't say its volume"},
		"above a limit":               {from: 12, limit: "15", level: 12, closed: "rimokon: volume limit is 15 right now\n"},
		"above a limit, and not said": {from: 12, limit: "15", says: unsure, level: 12, closed: "rimokon: volume limit is 15 right now\n"},
		"it doesn't go back": {from: 35, takes: func(s *oddTV, _ int) error { s.level = 18; return nil }, asked: []int{20, 35}, level: 18,
			closed: "rimokon: the volume is still 18; it was 35 before\nrimokon: the app stays closed, as its startup volume (20) couldn't be set: the TV went to 18 instead\n"},
		"it stops saying it": {from: 35, says: func(s *oddTV) (device.Volume, error) {
			return device.Volume{Level: s.level, Known: len(s.asked) == 0}, nil
		}, asked: []int{20}, level: 20,
			closed: "rimokon: the app stays closed, as its startup volume (20) couldn't be set: the TV doesn't say its volume\n"},
		"a limit begins, and it can't be put back": {from: 35, takes: func(s *oddTV, _ int) error { s.level = 18; limited(s.t, "25"); return nil }, asked: []int{20}, level: 18,
			closed: "rimokon: the volume is still 18; it was 35 before\nrimokon: the app stays closed, as its startup volume (20) couldn't be set: the TV went to 18 instead\n"},
		"the app doesn't open either": {from: 35, says: unsure, launched: device.Errorf(device.ErrRefused, "404 no such app"), level: 35, closed: "rimokon: app failed: 404 no such app\n"},
	} {
		t.Run(name, func(t *testing.T) {
			sandbox(t, startupConf)
			if c.limit != "" {
				limited(t, c.limit)
			}
			settings, err := config.Settings()
			if err != nil {
				t.Fatal(err)
			}
			s := &oddTV{startupTV: startupTV{t: t, level: c.from}, says: c.says, takes: c.takes, launched: c.launched}
			var out, stderr strings.Builder
			cmd := &command{rimokon: &rimokon{stdout: &out, stderr: &stderr, settings: settings}, drv: fakeDriver{s: s}}
			code := cmd.app(t.Context(), []string{"netflix"})
			if s.level != c.level || !slices.Equal(s.asked, c.asked) {
				t.Errorf("the volume is %d after %v, want %d after %v", s.level, s.asked, c.level, c.asked)
			}
			want, opens := c.closed, c.closed == ""
			if c.said != "" {
				want = line + c.said + "\n"
			}
			if (code == 0) != opens || (out.String() == "launched Netflix\n") != opens || stderr.String() != want {
				t.Errorf("exit %d, %q, %q, want %q", code, out.String(), stderr.String(), want)
			}
			if tried := opens || c.launched != nil; (s.opened == 1) != tried {
				t.Errorf("opened %d times", s.opened)
			}
			if log, _ := os.ReadFile(rimokonlog.Path()); c.said != "" && !strings.Contains(string(log), " rimokon WARN [") {
				t.Errorf("the log has %q, want a line of rimokon's", log)
			}
		})
	}
}
