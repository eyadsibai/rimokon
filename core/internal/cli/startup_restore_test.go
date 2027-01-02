package cli

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// failingTV has a startup volume of 20 for the app that it then doesn't open.
type failingTV struct {
	startupTV
	during func() error // the launch
	unread bool         // it doesn't say its volume before the launch
	sets   []int
	asked  int
}

func (s *failingTV) SetVolume(ctx context.Context, ch device.VolumeChange) error {
	return s.AudioDestination().ChangeVolume(ctx, ch, 1, nil, func(ch device.VolumeChange, _ int, _ bool) error {
		s.level = ch.To
		s.sets = append(s.sets, ch.To)
		return nil
	})
}

func (s *failingTV) Volume(ctx context.Context) (device.Volume, error) {
	if s.asked++; s.asked == 1 && s.unread {
		return device.Volume{}, errors.New("no level")
	}
	return s.startupTV.Volume(ctx)
}

func (s *failingTV) Launch(context.Context, device.App, device.Params) error { return s.during() }

const startupConf = `[tv.den]
kind="lg"
host="127.0.0.1"
[volume_limits]
timezone="UTC"
[volume_limits.tv.den]
app_startup={netflix=20}
`

// An app that doesn't open leaves the volume as it was, when that's safe and nobody has changed it since.
func TestTheVolumeIsPutBackWhenTheAppDoesntOpen(t *testing.T) {
	refused := func(*failingTV) error { return device.Errorf(device.ErrRefused, "404 no such app") }
	for name, c := range map[string]struct {
		before int
		unread bool
		during func(s *failingTV) error
		want   int
		sets   int
		note   string
	}{
		"quieter before":   {12, false, refused, 12, 2, ""},
		"louder before":    {35, false, refused, 35, 2, ""},
		"the same before":  {20, false, refused, 20, 1, ""},
		"not known before": {35, true, refused, 35, 0, ""}, // it couldn't be put back, so it isn't touched
		"changed by hand meanwhile": {35, false, func(s *failingTV) error { s.level = 8; return refused(s) },
			8, 1, ""},
		"a limit began meanwhile": {35, false, func(s *failingTV) error {
			conf := startupConf + `quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]` + "\n"
			if err := os.WriteFile(config.ConfigFile(), []byte(conf), 0o600); err != nil {
				s.t.Fatal(err)
			}
			return refused(s)
		}, 20, 1, "the volume is still 20; it was 35 before"},
		"no answer, so it may have opened": {35, false, func(*failingTV) error { return device.Errorf(device.ErrNoAnswer, "no answer") }, 20, 1, ""},
		"it opened":                        {35, false, func(*failingTV) error { return nil }, 20, 1, ""},
	} {
		t.Run(name, func(t *testing.T) {
			sandbox(t, startupConf)
			settings, err := config.Settings()
			if err != nil {
				t.Fatal(err)
			}
			s := &failingTV{startupTV: startupTV{t: t, level: c.before}, unread: c.unread}
			s.during = func() error { return c.during(s) }
			var out, stderr strings.Builder
			cmd := &command{rimokon: &rimokon{stdout: &out, stderr: &stderr, settings: settings}, drv: fakeDriver{s: s}}
			code := cmd.app(t.Context(), []string{"netflix"})
			if (code == 0) != (name == "it opened") || s.level != c.want || len(s.sets) != c.sets {
				t.Errorf("exit %d, the volume is %d after %v", code, s.level, s.sets)
			}
			if note := strings.Contains(stderr.String(), "the volume is still"); note != (c.note != "") || !strings.Contains(stderr.String(), c.note) {
				t.Errorf("said %q", stderr.String())
			}
		})
	}
}

// An app can take a minute and more to open. The volume is only locked for the first second of that, and what somebody sets
// meanwhile stays.
func TestASlowAppLeavesTheVolumeToOthers(t *testing.T) {
	was := startupHold
	startupHold = time.Millisecond
	t.Cleanup(func() { startupHold = was })
	for name, c := range map[string]struct {
		theirs int // what somebody sets meanwhile, 0 for nothing
		opens  bool
		want   int
	}{
		"it opens":                           {0, true, 20},
		"set meanwhile, and it opens":        {11, true, 11},
		"it doesn't open":                    {0, false, 35},
		"set meanwhile, and it doesn't open": {11, false, 11},
	} {
		t.Run(name, func(t *testing.T) {
			sandbox(t, startupConf)
			settings, err := config.Settings()
			if err != nil {
				t.Fatal(err)
			}
			s := &failingTV{startupTV: startupTV{t: t, level: 35}}
			s.during = func() error {
				if err := s.AudioDestination().WithVolumePolicy(context.Background(), func(context.Context) error {
					if c.theirs > 0 {
						s.level = c.theirs
					}
					return nil
				}); err != nil {
					t.Errorf("nobody else can set the volume: %v", err)
				}
				if c.opens {
					return nil
				}
				return device.Errorf(device.ErrRefused, "404 no such app")
			}
			var out, stderr strings.Builder
			cmd := &command{rimokon: &rimokon{stdout: &out, stderr: &stderr, settings: settings}, drv: fakeDriver{s: s}}
			if code := cmd.app(t.Context(), []string{"netflix"}); (code == 0) != c.opens || s.level != c.want {
				t.Errorf("exit %d, the volume is %d, want %d; %q", code, s.level, c.want, stderr.String())
			}
		})
	}
}

// Somebody who changes the volume right after that, or opens another app, waits for two seconds at most. The volume is free
// again before that, however long the app takes.
func TestTheNextVolumeChangeWaitsForASlowApp(t *testing.T) {
	sandbox(t, startupConf)
	settings, err := config.Settings()
	if err != nil {
		t.Fatal(err)
	}
	s := &failingTV{startupTV: startupTV{t: t, level: 35}}
	s.during = func() error {
		if err := s.SetVolume(context.Background(), device.VolumeChange{To: 11}); err != nil {
			t.Errorf("the next change: %v", err)
		}
		return nil
	}
	var out, stderr strings.Builder
	cmd := &command{rimokon: &rimokon{stdout: &out, stderr: &stderr, settings: settings}, drv: fakeDriver{s: s}}
	if code := cmd.app(t.Context(), []string{"netflix"}); code != 0 || s.level != 11 {
		t.Errorf("exit %d, the volume is %d; %q", code, s.level, stderr.String())
	}
}

// Ctrl-C while the app opens: it may have opened, and nothing more is sent.
func TestTheVolumeStaysWhenTheLaunchIsStopped(t *testing.T) {
	sandbox(t, startupConf)
	settings, err := config.Settings()
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	s := &failingTV{startupTV: startupTV{t: t, level: 35}}
	s.during = func() error { stop(); return ctx.Err() }
	var out, stderr strings.Builder
	cmd := &command{rimokon: &rimokon{stdout: &out, stderr: &stderr, settings: settings}, drv: fakeDriver{s: s}}
	if code := cmd.app(ctx, []string{"netflix"}); code == 0 || s.level != 20 || strings.Contains(stderr.String(), "the volume") {
		t.Errorf("exit %d, the volume is %d; %q", code, s.level, stderr.String())
	}
}
