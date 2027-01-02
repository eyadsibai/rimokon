//go:build linux || darwin

package speakers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/sim/roku"
)

const speakerCaps = `
[volume_limits]
timezone="UTC"
[volume_limits.speaker.arc]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
[volume_limits.speaker.den]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
[volume_limits.speaker.study]
quiet_hours=[{from="00:00",to="12:00",max=25},{from="12:00",to="00:00",max=25}]
`

func TestVolumeLimitsLinkedSonosAndDirectCommands(t *testing.T) {
	h := newHome(t)
	h.configured("arc", h.speakerLines(), speakerCaps)
	for _, args := range [][]string{{"vol", "40"}, {"-s", "arc", "vol", "up"}, {"sonos", "volume", "40"}, {"sonos", "relative_volume", "+5"}} {
		h.Rimokon(args...).WantMatch(1, "^$", ".*volume limit is 25 right now\n")
		if v := h.sonosVolume(); v != 25 {
			t.Fatalf("denied %v changed volume to %d", args, v)
		}
	}
	h.ok("", "vol", "down")
	h.ok("", "sonos", "relative_volume", "+5")
	if v := h.sonosVolume(); v != 25 {
		t.Fatalf("safe volume changes ended at %d, want 25", v)
	}
	set(t, h.sonos, to{"volume": 40, "muted": true})
	h.Rimokon("unmute").WantMatch(1, "^$", ".*volume limit is 25 right now\n")
	if !h.sonos.State().Muted {
		t.Fatal("unmuted above the cap")
	}
	h.ok("", "vol", "down")
	h.ok("", "mute")
	if h.sonosVolume() != 35 || !h.sonos.State().Muted {
		t.Fatal("down/mute must work above the cap")
	}
	h.tvUntouched()
}

func TestVolumeLimitsHEOSAndMusicCastSeparateZone(t *testing.T) {
	h := newHome(t)
	h.configured("den", h.speakerLines(), speakerCaps)
	h.Rimokon("vol", "40").WantMatch(1, "^$", ".*volume limit is 25 right now\n")
	h.Rimokon("-s", "den", "vol", "up").WantMatch(1, "^$", ".*volume limit is 25 right now\n")
	if v, _ := h.heosVolume(); v != 30 {
		t.Fatalf("HEOS changed to %d", v)
	}
	h.ok("", "vol", "down")
	h.ok("", "unmute")
	if v, _ := h.heosVolume(); v != 25 {
		t.Fatalf("HEOS down = %d", v)
	}
	h.Rimokon("-s", "study", "vol", "40").WantMatch(1, "^$", ".*volume limit is 25 right now\n")
	h.ok("", "-s", "study", "vol", "20")
	h.Rimokon("-s", "study", "vol", "up").WantMatch(0, "", "")
	h.ok("", "-s", "upstairs", "vol", "40")
	h.tvUntouched()
}

func TestVolumeLimitsMusicCastRounding(t *testing.T) {
	h := newHome(t)
	h.configured("study", h.speakerLines(), speakerCaps)
	set(t, h.mc, to{"zones": to{"main": to{"min": 0, "max": 3, "step": 1, "volume": 0, "mute": false}}})
	h.Rimokon("vol", "25").Want(1, "", "rimokon: study: volume limit is 25 right now; this output would round the requested level above it\n")
	if got := h.zone("main").Volume; got != 0 {
		t.Fatalf("rounded level changed to %d", got)
	}
}

func TestVolumeLimitsAppUsesLinkedPhysicalOutput(t *testing.T) {
	h := newHome(t)
	h.configured("arc", h.speakerLines(), speakerCaps, `
[volume_limits.tv.living]
app_startup={netflix=20,amazon=30}
`)
	h.Rimokon("app", "netflix").Want(0, "launched Netflix\n", "")
	if got := h.sonosVolume(); got != 20 {
		t.Fatalf("startup level = %d", got)
	}
	if got := tvState(h).Volume; got != 12 {
		t.Fatalf("changed TV instead of its speaker: %d", got)
	}
	h.Rimokon("app", "prime").WantMatch(1, "^$", ".*volume limit is 25 right now.*\n")
	if got := tvState(h).App; got != "netflix" {
		t.Fatalf("launched despite speaker refusal: %s", got)
	}
}

func TestVolumeLimitsSonosGroupAndDelegation(t *testing.T) {
	t.Parallel()
	h, member, coordinator := groupedSonos(t)
	fixture := &home{Home: h, t: t, sonos: member}
	fixture.installSoco(socoSays{Do: "ran"})
	h.Rimokon("sonos", "group_volume", "80").Want(0, "ran\n", "")
	h.ConfigTOML(`
[speaker.member]
kind="sonos"
host="127.0.0.1"
[volume_limits]
timezone="UTC"
[volume_limits.speaker.member]
quiet_hours=[{from="00:00",to="12:00",max=20},{from="12:00",to="00:00",max=20}]
`)
	for _, args := range [][]string{{"group_volume", "80"}, {"group_mute", "off"}, {"list_queue", ":", "group_volume", "80"}} {
		r := h.Rimokon(append([]string{"sonos"}, args...)...)
		r.Want(1, "", "rimokon: volume limits are configured for Sonos; can't safely delegate this command to soco-cli\n")
	}
	for _, args := range [][]string{{"list_queue"}, {"list_queue", "1"}, {"group_volume"}, {"group_mute"}} {
		h.Rimokon(append([]string{"sonos"}, args...)...).Want(0, "ran\n", "")
	}
	h.Rimokon("sonos", "volume", "20").Want(0, "", "")
	if member.State().Volume != 20 || coordinator.State().Volume != 25 {
		t.Fatal("native room volume went to the group coordinator")
	}
	h.Rimokon("sonos", "volume", "30").Want(1, "", "rimokon: volume limit is 20 right now\n")
	h.Rimokon("sonos", "pause").Want(0, "", "")
	if coordinator.State().Playback != "PAUSED_PLAYBACK" {
		t.Fatal("transport no longer goes to coordinator")
	}
}

func TestVolumeLimitsHostOnlySonos(t *testing.T) {
	t.Parallel()
	h, member, _ := groupedSonos(t)
	fixture := &home{Home: h, t: t, sonos: member}
	fixture.installSoco(socoSays{Do: "ran"})
	h.ConfigTOML(`[speaker.member]
host="127.0.0.1"
[volume_limits]
timezone="UTC"
[volume_limits.speaker.member]
quiet_hours=[{from="00:00",to="12:00",max=20},{from="12:00",to="00:00",max=20}]
`)
	h.Rimokon("-s", "member", "sonos", "group_volume", "80").Want(1, "", "rimokon: volume limits are configured for Sonos; can't safely delegate this command to soco-cli\n")
	h.Rimokon("-s", "member", "sonos", "volume", "30").Want(1, "", "rimokon: volume limit is 20 right now\n")
	if got := member.State().Volume; got != 25 {
		t.Fatalf("host-only speaker changed to %d", got)
	}
}

// Where the linked speaker can't have an app's startup volume, the app opens, the speaker stays as it was, and a line
// says so (#789). The TV's own volume isn't taken for it.
func TestVolumeLimitsAppOpensWithoutItsStartupVolume(t *testing.T) {
	const unset, startup = `rimokon: warning: opened Netflix, but couldn't set its startup volume \(20\): `, `
[volume_limits.tv.living]
app_startup={netflix=20,amazon=30}
`
	t.Run("a speaker without that step", func(t *testing.T) {
		h := newHome(t)
		h.configured("study", h.speakerLines(), speakerCaps, startup)
		set(t, h.mc, to{"zones": to{"main": to{"min": 0, "max": 6, "step": 1, "volume": 0, "mute": false}}})
		h.Rimokon("app", "netflix").WantMatch(0, "launched Netflix\n", unset+"the speaker has no level of exactly 20; the nearest is 17\n")
		for _, r := range h.mc.State().Requests {
			if strings.Contains(r.Path, "setVolume") {
				t.Errorf("the speaker was asked for %s", r.Path)
			}
		}
		want(t, "the speaker's volume", h.zone("main").Volume, 0)
		h.Rimokon("app", "prime").WantMatch(1, "^$", ".*volume limit is 25 right now\n")
		want(t, "the app on screen", tvState(h).App, "netflix")
		h.tvUntouched()
	})
	t.Run("a speaker that's off", func(t *testing.T) {
		h := newHome(t)
		h.configured("gone", []string{speakerTable("gone", "musiccast", loopback, fmt.Sprintf("port = %d", closedPort(t)))}, "[volume_limits]\ntimezone=\"UTC\"", startup)
		h.Rimokon("app", "netflix").WantMatch(0, "launched Netflix\n", unset+".*MusicCast.*\n")
		h.tvUntouched()
	})
	t.Run("a receiver that counts in dB", func(t *testing.T) {
		h, receiver, speakers := newDenon(t)
		tv, err := roku.Start(roku.Options{Host: receiver.Host(), Port: roku.FreePort, SSDPPort: roku.FreePort})
		must(t, err)
		t.Cleanup(func() { must(t, tv.Close()) })
		h.ConfigTOML(fmt.Sprintf("default='box'\n[tv.box]\nkind='roku'\nhost='%s'\napi_port=%d\nspeaker='avr'\n", tv.Host(), tv.Port()) + speakers +
			"[volume_limits]\ntimezone='UTC'\n[volume_limits.tv.box]\napp_startup={\"12\"=20}\n")
		before := receiver.State().Volume
		h.Rimokon("app", "netflix").WantMatch(0, "launched Netflix\n", unset+"speaker avr doesn't take a volume as a number\n")
		want(t, "the receiver's volume", receiver.State().Volume, before)
		if st := tv.State(); st.App != "12" || len(st.Keys) != 0 {
			t.Errorf("the TV shows %q after the keys %v", st.App, st.Keys)
		}
	})
}

func TestVolumePolicySpeakerLockUnavailable(t *testing.T) {
	h := newHome(t)
	h.configured("arc", h.speakerLines(), speakerCaps)
	for _, target := range []device.AudioTarget{
		{Output: "speaker", Info: device.Info{Kind: "sonos", Host: loopback}},
		{Output: "speaker", Info: device.Info{Kind: "heos", Host: loopback}, Channel: pid},
		{Output: "speaker", Info: device.Info{Kind: "musiccast", Host: loopback}, Channel: "main"},
	} {
		for _, name := range target.PolicyLockNames(t.Context()) {
			if err := os.MkdirAll(h.Path("state/rimokon", name), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, speaker := range []string{"arc", "den", "study"} {
		if speaker == "study" {
			h.Rimokon("-s", speaker, "vol", "down").WantMatch(1, "^$", ".*volume policy lock.*\n")
		} else {
			h.Rimokon("-s", speaker, "vol", "down").Want(0, "", "")
		}
		h.Rimokon("-s", speaker, "mute").Want(0, "", "")
		h.Rimokon("-s", speaker, "unmute").WantMatch(1, "^$", ".*volume policy lock.*\n")
		h.Rimokon("-s", speaker, "vol", "up").WantMatch(1, "^$", ".*volume policy lock.*\n")
	}
	heosLevel, heosMuted := h.heosVolume()
	if h.sonosVolume() != 20 || !h.sonos.State().Muted || heosLevel != 25 || !heosMuted || !h.zone("main").Mute || h.zone("main").Volume != 80 {
		t.Fatalf("safe speaker writes missing or unsafe writes reached speaker: sonos=%d/%t HEOS=%d/%t MusicCast=%+v", h.sonosVolume(), h.sonos.State().Muted, heosLevel, heosMuted, h.zone("main"))
	}
	h.tvUntouched()
}

func TestVolumePolicySlowTVDoesNotHoldSpeaker(t *testing.T) {
	h := newHome(t)
	from := time.Now().UTC().Add(12 * time.Hour)
	h.configured("arc", h.speakerLines(), fmt.Sprintf(`
[volume_limits]
timezone="UTC"
[volume_limits.tv.living]
quiet_hours=[{from=%q,to=%q,max=25}]
`, from.Format("15:04"), from.Add(time.Hour).Format("15:04")))
	h.tv.Set(to{"unanswered": []string{"ssap://audio/setVolume"}})
	slow := h.Start("tv", "vol", "10")
	h.Within(10*time.Second, "LG command holds its audio lock", func() bool {
		paths, _ := filepath.Glob(h.Path("state/rimokon/volume-policy*.lock"))
		for _, path := range paths {
			f, err := os.OpenFile(path, os.O_RDWR, 0600)
			if err != nil {
				continue
			}
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			f.Close()
			if err == syscall.EWOULDBLOCK {
				return true
			}
		}
		return slow.Ended()
	})
	if slow.Ended() {
		t.Fatalf("LG command finished before test: %+v", slow.Wait())
	}
	// Outside the quiet window, a different output can still raise and
	// mute. Direct mute must not need a timeout/fallback behind the TV.
	h.Rimokon("-s", "arc", "vol", "40").Want(0, "", "")
	h.Rimokon("-s", "arc", "mute").Want(0, "", "")
	if h.sonosVolume() != 40 || !h.sonos.State().Muted {
		t.Fatalf("unrelated speaker blocked: %d/%t", h.sonosVolume(), h.sonos.State().Muted)
	}
	if slow.Ended() {
		t.Error("slow LG command ended before speaker writes")
	}
	slow.Signal(syscall.SIGTERM)
	slow.Wait()
}

// An app that opens at its startup volume holds the volume of the output that gets it, here the linked speaker, and not the
// TV's own.
func TestVolumePolicyStartupHoldsOnlyLinkedOutput(t *testing.T) {
	h := newHome(t)
	h.configured("arc", h.speakerLines(), speakerCaps, `
[volume_limits.tv.living]
app_startup={netflix=20}
`)
	free := h.holds(device.AudioTarget{Output: "tv", Info: device.Info{Kind: "lg", Host: h.tvHost}})
	h.ok("launched Netflix\n", "app", "netflix")
	free()
	if v := h.sonosVolume(); v != 20 {
		t.Errorf("with somebody at the TV's own volume, the speaker is at %d", v)
	}
	set(t, h.sonos, to{"volume": 15})
	free = h.holds(device.AudioTarget{Output: "speaker", Info: device.Info{Kind: "sonos", Host: loopback}})
	h.Rimokon("app", "netflix").WantMatch(0, "^launched Netflix\n$", ".*warning: opened Netflix, but couldn't set its startup volume \\(20\\): volume policy lock.*\n")
	free()
	if v := h.sonosVolume(); v != 15 {
		t.Errorf("with somebody at the speaker's volume, the speaker is at %d", v)
	}
	h.tvUntouched()
}

// An app that takes long to open leaves the volume to others after a moment.
func TestVolumeWhileAnAppTakesLongToOpen(t *testing.T) {
	h := newHome(t)
	h.configured("arc", h.speakerLines(), speakerCaps, `
[volume_limits.tv.living]
app_startup={netflix=20}
`)
	h.tv.Set(to{"unanswered": []string{"ssap://system.launcher/launch"}})
	p := h.Start("app", "netflix")
	h.Until("startup volume sent before slow launch", func() bool { return h.sonosVolume() == 20 || p.Ended() })
	h.ok("", "tv", "vol", "15")
	h.Until("the speaker's volume is free", func() bool { return h.Rimokon("-s", "arc", "vol", "25").Code == 0 })
	if p.Ended() {
		t.Fatalf("app ended early: %+v", p.Wait())
	}
	if h.sonosVolume() != 25 || tvState(h).Volume != 15 {
		t.Errorf("the speaker is at %d and the TV at %d, want 25 and 15", h.sonosVolume(), tvState(h).Volume)
	}
	p.Signal(syscall.SIGTERM)
	p.Wait()
}

// holds keeps the volume of this output locked, as a command does that's at it, until what it returns is called.
func (h *home) holds(out device.AudioTarget) (free func()) {
	h.t.Helper()
	var held []*os.File
	for _, name := range out.PolicyLockNames(h.t.Context()) {
		path := h.Path("state/rimokon", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			h.t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			h.t.Fatal(err)
		}
		held = append(held, f)
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			h.t.Fatal(err)
		}
	}
	return func() {
		for _, f := range held {
			f.Close()
		}
	}
}

// The speaker's volume is put back too when the TV refuses to open the app.
func TestVolumePolicyStartupVolumeIsPutBackOnTheSpeaker(t *testing.T) {
	h := newHome(t)
	h.configured("arc", h.speakerLines(), speakerCaps, `
[volume_limits.tv.living]
app_startup={netflix=10}
`)
	h.tv.Set(to{"errors": to{"ssap://system.launcher/launch": "500 not now"}})
	h.Rimokon("app", "netflix").WantMatch(1, "^$", ".*500 not now.*\n")
	if got := h.sonosVolume(); got != 25 { // as it was
		t.Errorf("the speaker is at %d", got)
	}
}
