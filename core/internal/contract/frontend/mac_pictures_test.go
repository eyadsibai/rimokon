//go:build linux || darwin

package frontend

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// The stand-in rimokon behind the Mac app's CI pictures answers what the app asks. When it doesn't, the
// pictures still come out, of an app that's looking for its TV.
func TestMacPicturesStandIn(t *testing.T) {
	h := contract.New(t)
	h.File("bin/stand-in", read(t, "macos", "ci-stub", "rimokon"), 0o755)
	r := h.Run("stand-in", "status", "--json", "--target")
	var status struct {
		TV struct {
			ID, Endpoint string
			WakeTarget   *string `json:"wake_target"`
			Schedule     struct{ At, Command string }
		}
		Contextual struct {
			Mode, Target string
			Controls     []any
		}
		Speaker struct {
			KindName string `json:"kind_name"`
		}
	}
	if err := json.Unmarshal([]byte(r.Out), &status); err != nil || r.Code != 0 {
		t.Fatalf("status: exit %d, %v: %q", r.Code, err, r.Out)
	}
	if status.TV.Endpoint == "" || status.TV.WakeTarget == nil {
		t.Error("the app's remote won't connect without the TV's endpoint and wake_target")
	}
	if status.TV.Schedule.Command == "" || !strings.HasSuffix(status.TV.Schedule.At, ":00Z") {
		t.Errorf("nothing is coming up: %+v", status.TV.Schedule)
	}
	if c := status.Contextual; c.Mode != "basic" || c.Target != status.TV.ID || len(c.Controls) != 0 {
		t.Errorf("Netflix has the remote's keys %+v", c)
	}
	if status.Speaker.KindName == "" {
		t.Error("the speaker's heading is empty")
	}
	r = h.Run("stand-in", "-t", "="+status.TV.ID, "tv", "pipe", "--target")
	if !strings.Contains(r.Out, `"ready":true`) || !strings.Contains(r.Out, `"endpoint":"`+status.TV.Endpoint+`"`) {
		t.Errorf("the pipe says %q", r.Out)
	}
	var videos []struct{ Path, Name, Thumb string }
	if r = h.Run("stand-in", "cast", "videos"); json.Unmarshal([]byte(r.Out), &videos) != nil || len(videos) != 4 || videos[0].Thumb == "" {
		t.Errorf("the caster has no videos to show: %q", r.Out)
	}
}

// With the file speakers among the pictures it's a home without a TV, whose speaker has a group to show.
func TestMacPicturesOfSpeakers(t *testing.T) {
	h := contract.New(t)
	h.File("bin/stand-in", read(t, "macos", "ci-stub", "rimokon"), 0o755)
	h.File("speakers", "", 0o600)
	h = h.With("SHOTS=" + h.Path())
	var status struct {
		TVs     []any
		Speaker struct {
			ID       string
			CanGroup bool `json:"can_group"`
		}
	}
	r := h.Run("stand-in", "status", "--json", "--target")
	if err := json.Unmarshal([]byte(r.Out), &status); err != nil || len(status.TVs) != 0 || status.Speaker.ID == "" || !status.Speaker.CanGroup {
		t.Fatalf("%v: %q", err, r.Out)
	}
	var group struct {
		Speakers []struct {
			ID      string
			With    bool
			CanJoin bool `json:"can_join"`
		}
	}
	r = h.Run("stand-in", "-s", "="+status.Speaker.ID, "speaker", "group", "--json")
	if err := json.Unmarshal([]byte(r.Out), &group); err != nil || len(group.Speakers) != 2 || !group.Speakers[0].With || !group.Speakers[0].CanJoin || group.Speakers[1].With || !group.Speakers[1].CanJoin {
		t.Errorf("one should play along, and one not: %v: %q", err, r.Out)
	}
}
