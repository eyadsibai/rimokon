package androidtv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
	"github.com/eyadsibai/rimokon/core/internal/sim/atvremote"
	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// spoken is the simulator's sound, made by a formula: 28 KiB, which is sent as it is.
func spoken(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "sim", "atvremote", "testdata", "voice-synthetic.pcm"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// said is sound that's all there, and over.
func said(pieces ...[]byte) <-chan []byte {
	c := make(chan []byte, len(pieces))
	for _, p := range pieces {
		c <- p
	}
	close(c)
	return c
}

// aListener is aTV that listens to what's said. The other tests' don't: what a remote shows then depends on this
// computer too, as a Mac has no recorder.
func aListener(t *testing.T, options ...atvremote.Options) (*atvremote.Sim, *Driver) {
	t.Helper()
	tv, d := pairedWith(t, nil, append(options, atvremote.Options{})[0])
	set(t, tv, map[string]any{"features": remotev2.ClientFeatures | remotev2.FeatureVoice, "voice_mode": "accept"})
	return tv, d
}

// talkTo has the TV listen, and says how often it was told that it does.
func talkTo(ctx context.Context, d *Driver, sound <-chan []byte) (listened int, err error) {
	err = d.Talk(ctx, sound, func() { listened++ })
	return listened, err
}

// heard is the voice session that the TV had, once it's over.
func heard(t *testing.T, tv *atvremote.Sim) atvremote.VoiceState {
	t.Helper()
	eventually(t, "the end of what the TV hears", func() bool {
		v := tv.State().Voice
		return v != nil && (v.Phase == "ended" || v.Phase == "cancelled")
	})
	return *tv.State().Voice
}

func TestTalk(t *testing.T) {
	tv, d := aListener(t)
	sound := spoken(t)
	// (the first piece waits with the rest, and nothing is asked of the TV before it's there)
	late, over := make(chan []byte), time.Time{}
	go func() {
		time.Sleep(50 * time.Millisecond)
		if n := len(pressed(tv)); n != 0 {
			t.Errorf("%d keys before anything was said", n)
		}
		late <- sound[:100]
		late <- sound[100:]
		over = time.Now()
		close(late)
	}()
	listened, err := talkTo(bg, d, late)
	if err != nil || listened != 1 {
		t.Fatalf("%v, and it was told %d times that the TV listens", err, listened)
	}
	if had := time.Since(over); had < heardWait {
		t.Errorf("the TV had only %v to make the last words out", had)
	}
	sum := sha256.Sum256(sound)
	if got := heard(t, tv); got.Phase != "ended" || got.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("the TV heard %+v, want the %d bytes that were said", got, len(sound))
	}
	eventually(t, "the end of the connection", func() bool { return tv.State().Open == 0 })
}

// A TV that won't listen: what's said of it, and whether its search came up.
func TestTalk_TVsThatDont(t *testing.T) {
	for _, c := range []struct {
		name  string
		tv    map[string]any
		kind  error
		says  string
		asked bool
	}{
		{"doesn't offer it", map[string]any{"features": remotev2.ClientFeatures}, device.ErrUnsupported, "can't listen to what you say", false},
		{"in standby", map[string]any{"power": "standby"}, device.ErrOff, "the TV is in standby. Turn it on first: rimokon -t living on", false},
		{"refuses", map[string]any{"voice_mode": "refuse"}, device.ErrRefused,
			"the TV refused to listen. Is another remote talking to it?", true},
		{"says nothing", map[string]any{"voice_mode": "silent"}, device.ErrNoAnswer,
			"the TV didn't start to listen. Try again, or try the microphone of its own remote", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tv, d := aListener(t)
			set(t, tv, c.tv)
			var errs text
			d.PromptTo(&errs)
			listened, err := talkTo(bg, d, said(spoken(t)))
			says(t, err, c.kind, c.says)
			if listened != 0 || tv.State().Voice != nil || (len(pressed(tv)) > 0) != c.asked || errs.String() != "" {
				t.Errorf("it was told %d times that the TV listens: %+v, keys %v, and on stderr %q", listened, tv.State().Voice, pressed(tv), errs.String())
			}
		})
	}
	_, d := unpaired(t, nil)
	if _, err := talkTo(bg, d, said(spoken(t))); !errors.Is(err, device.ErrNotPaired) {
		t.Errorf("a TV that isn't paired: %v", err)
	}
}

// What's said here is only for the TV that was paired. A key press still goes to one with another key at the same
// address, as an update may have changed that.
func TestTalk_OnlyToTheTVThatWasPaired(t *testing.T) {
	tv, d := aListener(t)
	if err := pair.Save(fingerprintFile("living"), strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	shown := tv.State().Shown
	listened, err := talkTo(bg, d, said(spoken(t)))
	says(t, err, device.ErrNotPaired, "the TV at "+tv.Host()+" has another key than when living was paired, so what you say doesn't go there. "+
		"If it's the right TV, pair it again with: rimokon -t living pair")
	if s := tv.State(); listened != 0 || s.Voice != nil || s.Shown != shown {
		t.Errorf("it was told %d times that the TV listens: %+v, and the TV was shown %d certificates", listened, s.Voice, s.Shown-shown)
	}
	open(t, d).Close()
	// With none saved it's the TV that's there, as for the first key press, and its key is saved
	if err := config.WritePrivate(config.ConfigFile(), []byte(savedAt(d, tv.Host()))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fingerprintFile("living")); err != nil {
		t.Fatal(err)
	}
	if _, err := talkTo(bg, d, said(spoken(t))); err != nil || savedPrint(t) != keyOf(t, tv) {
		t.Errorf("with none saved: %v, and then it's %q", err, savedPrint(t))
	}
}

// Another TV has got its address, and nothing but the key tells them apart.
func TestTalk_FollowsTheTVThatMoved(t *testing.T) {
	tv, d, searches := moved(t, emptied, "127.0.0.1")
	set(t, tv, map[string]any{"features": remotev2.ClientFeatures | remotev2.FeatureVoice, "voice_mode": "accept"})
	other := onTheSamePorts(t, tv, emptied, atvremote.Options{})
	if _, err := talkTo(bg, d, said(spoken(t))); err != nil || *searches != 1 {
		t.Errorf("%v, after %d searches", err, *searches)
	}
	if v := heard(t, tv); v.Phase != "ended" || other.State().Shown != 0 {
		t.Errorf("the TV heard %+v, and the other one was shown %d certificates", v, other.State().Shown)
	}
}

// With nothing recorded there's nothing to ask of the TV.
func TestTalk_NothingSaid(t *testing.T) {
	tv, d := aListener(t)
	if listened, err := talkTo(bg, d, said()); err != nil || listened != 0 || len(pressed(tv)) != 0 {
		t.Errorf("%v, it was told %d times that the TV listens, keys %v", err, listened, pressed(tv))
	}
}

// The person goes before it's over: wherever it's at, that ends at once, and the TV no longer listens.
func TestTalk_Stopped(t *testing.T) {
	for _, when := range []string{"before anything was said", "before the TV listens", "while the TV listens"} {
		t.Run(when, func(t *testing.T) {
			tv, d := aListener(t)
			ctx, stop := context.WithCancel(bg)
			defer stop()
			sound := make(chan []byte, 1)
			reached := func() bool { return tv.State().Open == 1 }
			switch when {
			case "before the TV listens":
				set(t, tv, map[string]any{"voice_mode": "silent"})
				reached = func() bool { return len(pressed(tv)) == 1 }
				sound <- spoken(t)
			case "while the TV listens":
				reached = func() bool { v := tv.State().Voice; return v != nil && v.Bytes > 0 }
				sound <- spoken(t)
			}
			done := make(chan error, 1)
			go func() { done <- d.Talk(ctx, sound, func() {}) }()
			eventually(t, when, reached)
			stop()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("it goes on")
			}
			if when == "while the TV listens" && heard(t, tv).Phase != "ended" {
				t.Errorf("the TV heard %+v", heard(t, tv))
			}
			eventually(t, "the end of the connection", func() bool { return tv.State().Open == 0 })
		})
	}
}

// The TV has heard enough before the person is done. What was still on its way is refused, and nobody is told.
func TestTalk_TheTVHasHeardEnough(t *testing.T) {
	tv, d := aListener(t)
	set(t, tv, map[string]any{"voice_enough": 1})
	var errs text
	d.PromptTo(&errs)
	sound := make(chan []byte, 1) // never over
	sound <- append(spoken(t), spoken(t)...)
	if listened, err := talkTo(bg, d, sound); err != nil || listened != 1 || errs.String() != "" {
		t.Errorf("%v, it was told %d times that the TV listens, and on stderr %q", err, listened, errs.String())
	}
	if got := heard(t, tv); got.Phase != "ended" || got.Chunks != 1 {
		t.Errorf("the TV heard %+v", got)
	}
}

// So little is said that all of it goes at the end, and the TV refuses that. The person is told.
func TestTalk_TheLastOfItIsRefused(t *testing.T) {
	tv, d := aListener(t)
	for range 10 { // (the TV's no comes before the end is sent, or after it)
		set(t, tv, map[string]any{"voice_mode": "accept"})
		sound := make(chan []byte, 1)
		sound <- spoken(t)[:6000]
		err := d.Talk(bg, sound, func() {
			eventually(t, "the TV listens", func() bool { v := tv.State().Voice; return v != nil && v.Phase == "streaming" })
			set(t, tv, map[string]any{"voice_mode": "refuse"})
			close(sound)
		})
		says(t, err, device.ErrRefused, "the TV refused to listen. Is another remote talking to it?")
		eventually(t, "the end of the connection", func() bool { return tv.State().Open == 0 })
	}
}

// The TV goes away while it listens, or before.
func TestTalk_TheTVGoesAway(t *testing.T) {
	for _, when := range []string{"before anything was said", "while it listens"} {
		t.Run(when, func(t *testing.T) {
			gate := simkit.NewGate()
			tv, d := aListener(t, atvremote.Options{Gate: gate})
			sound := make(chan []byte, 1)
			reached := func() bool { // a TV that goes before Rimokon is connected gives another error
				d.at.mu.Lock()
				defer d.at.mu.Unlock()
				return d.at.met
			}
			if when == "while it listens" {
				reached = func() bool { v := tv.State().Voice; return v != nil && v.Bytes > 0 }
				sound <- spoken(t)
			}
			done := make(chan error, 1)
			go func() { done <- d.Talk(bg, sound, func() {}) }()
			eventually(t, when, reached)
			gate.Drop()
			select {
			case err := <-done:
				says(t, err, device.ErrUnreachable, "the connection to the TV closed")
			case <-time.After(5 * time.Second):
				t.Fatal("it goes on")
			}
		})
	}
}
