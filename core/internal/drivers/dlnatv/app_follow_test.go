//go:build linux || darwin

package dlnatv

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	shared "github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/dlna"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// played is a simulated TV, a phone that sends videos to its player, and the link to that player.
type played struct {
	*dlna.Sim
	t    *testing.T
	link device.AppLink
}

func newPlayed(t *testing.T) *played {
	t.Helper()
	tv := simulated(t)
	tv.ReportsOnly(true) // there are no such videos
	tv.ClockStands(true)
	link, err := New(device.Config{Kind: "dlna", Name: "den", Host: tv.Host()}).(device.AppFollower).FollowApp(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { link.Close() })
	return &played{tv, t, link}
}

func simulated(t *testing.T) *dlna.Sim {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("RIMOKON_DLNA_PORT", "0")
	t.Setenv("RIMOKON_CAST_HOST", "")
	tv, err := dlna.Start(dlna.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tv.Close() })
	return tv
}

func (p *played) sends(video, at string) {
	p.t.Helper()
	for _, do := range [][2]string{{"SetAVTransportURI", "<CurrentURI>" + simkit.EscapeXML(video) + "</CurrentURI>"}, {"Play", ""},
		{"Seek", "<Unit>REL_TIME</Unit><Target>" + at + "</Target>"}} {
		if status, said := p.Do(do[0], do[1]); status != 200 {
			p.t.Fatalf("%s: %d, %s", do[0], status, said)
		}
	}
}

func (p *played) now() *device.Playing {
	p.t.Helper()
	now, err := p.link.Now(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	return now
}

// A call pauses what was sent to the TV's player, from a phone for example, and has it play on: the same video,
// from the same place, and only as the player itself says that it plays.
func TestWhatWasSentToThePlayerIsPausedAndPlaysOn(t *testing.T) {
	p := newPlayed(t)
	if now := p.now(); now != nil {
		t.Errorf("nothing was sent there, and it's %+v", now)
	}
	const film = "http://192.0.2.60:8080/film.mp4?a=1&b=2"
	p.sends(film, "0:12:34")
	want := device.Playing{ID: film, State: "playing", Position: 12*time.Minute + 34*time.Second}
	if now := p.now(); now == nil || *now != want {
		t.Fatalf("%+v, want %+v", now, want)
	}
	for _, play := range []bool{false, true} {
		if err := p.link.Tell(t.Context(), play); err != nil {
			t.Error(err)
		}
		if want.State = "paused"; play {
			want.State = "playing"
		}
		if now := p.now(); now == nil || *now != want {
			t.Errorf("told to play on: %t, and it's %+v, want %+v", play, now, want)
		}
	}
	p.sends("http://192.0.2.60:8080/another.mp4", "0:12:34")
	if now := p.now(); now == nil || now.ID == film {
		t.Errorf("another video, and it's %+v", now)
	}
	for said, state := range map[string]string{"TRANSITIONING": "starting", "LG_TRANSITIONING": "starting", "NO_MEDIA_PRESENT": "", "RECORDING": ""} {
		p.SaysLoading(said)
		if now := p.now(); (now == nil) != (state == "") || now != nil && now.State != state {
			t.Errorf("its player says %s, and that's %+v", said, now)
		}
	}
	if did := slices.DeleteFunc(p.State().Actions, func(a string) bool { return a != "Pause" && a != "Play" && a != "Stop" }); !slices.Equal(did, []string{"Play", "Pause", "Play", "Play"}) {
		t.Errorf("its player was told %v", did)
	}
}

// Another program on this computer may send its sound or its screen there, which has no length. That may be the
// call itself, so it's nothing to pause. A film that's on this computer has one.
func TestThisComputersOwnSoundIsLeftAlone(t *testing.T) {
	p := newPlayed(t)
	here, err := shared.Facing(t.Context(), p.Host())
	if err != nil {
		t.Fatal(err)
	}
	p.sends("http://"+here+":8080/live.mp3", "0:12:34")
	if now := p.now(); now != nil {
		t.Errorf("this computer's own sound: %+v", now)
	}
	p.Do("SetAVTransportURI", "<CurrentURI>http://"+here+":8080/film.mp4</CurrentURI><CurrentURIMetaData>duration=&quot;1:30:00&quot;</CurrentURIMetaData>")
	p.Do("Play", "")
	if now := p.now(); now == nil || now.State != "playing" {
		t.Errorf("a film from this computer: %+v", now)
	}
}

// A film from this computer may have no length yet while the TV loads it, and its player may not say it now and then.
// Neither makes it this computer's own sound.
func TestAFilmFromThisComputerWithoutItsLengthForNow(t *testing.T) {
	p := newPlayed(t)
	here, err := shared.Facing(t.Context(), p.Host())
	if err != nil {
		t.Fatal(err)
	}
	p.sends("http://"+here+":8080/film.mp4", "0:00:00")
	p.SaysLoading("TRANSITIONING")
	if now := p.now(); now == nil || now.State != "starting" {
		t.Errorf("its player loads it, and that's %+v", now)
	}
	p.SaysLoading("")
	p.Fails("GetPositionInfo")
	if now, err := p.link.Now(t.Context()); now != nil || !errors.Is(err, device.ErrNoAnswer) {
		t.Errorf("its player didn't say how long it is: %+v, %v", now, err)
	}
}

// Some players name no video, and no place in it.
func TestAPlayerThatSaysLittle(t *testing.T) {
	p := newPlayed(t)
	p.sends("http://192.0.2.60:8080/film.mp4", "0:12:34")
	p.Names(func(string) string { return "" })
	p.SaysPlace("NOT_IMPLEMENTED")
	if now := p.now(); now == nil || *now != (device.Playing{State: "playing", Position: -1}) {
		t.Errorf("%+v", now)
	}
}

// A player that doesn't say whether it plays isn't one on which nothing does: nobody knows.
func TestAPlayerThatDoesntAnswer(t *testing.T) {
	for name, lost := range map[string]func(*played){
		"it says no state": func(p *played) { p.SaysLoading("-") },
		"it's gone":        func(p *played) { p.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlayed(t)
			p.sends("http://192.0.2.60:8080/film.mp4", "0:12:34")
			lost(p)
			if now, err := p.link.Now(t.Context()); now != nil || !errors.Is(err, device.ErrNoAnswer) {
				t.Errorf("%+v, %v", now, err)
			}
		})
	}
}

func TestATVThatIsOffHasNoLink(t *testing.T) {
	tv := simulated(t)
	if err := tv.Set(map[string]any{"power": "off"}); err != nil {
		t.Fatal(err)
	}
	link, err := New(device.Config{Kind: "dlna", Name: "den", Host: tv.Host()}).(device.AppFollower).FollowApp(t.Context())
	if link != nil || !errors.Is(err, device.ErrUnreachable) {
		t.Errorf("%v, %v", link, err)
	}
	if _, err := New(device.Config{Kind: "dlna"}).(device.AppFollower).FollowApp(context.Background()); err == nil {
		t.Error("a TV without an address has a link")
	}
}
