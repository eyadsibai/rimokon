package caster

import (
	"bytes"
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

const aYouTubeLink = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"

// aRokuAndAnother are the settings of a Roku and a DLNA TV.
func aRokuAndAnother(t *testing.T) {
	h := newHome(t)
	t.Setenv("HOME", h.dir)
	t.Setenv("XDG_CONFIG_HOME", h.path("config"))
	t.Setenv("XDG_STATE_HOME", h.path("state"))
	t.Setenv("RIMOKON_NO_DISCOVERY", "1")
	h.write("config/rimokon/config.toml", "[tv.roku]\nkind='roku'\nhost='127.0.0.1'\n[tv.dlna]\nkind='dlna'\nhost='127.0.0.2'\n", 0o600)
}

func TestGroupSkipsRokuAndKeepsOtherTargets(t *testing.T) {
	aRokuAndAnother(t)
	var stderr bytes.Buffer
	c := &command{stderr: &stderr}
	members, skipped, err := c.group(nil, false)
	if err != nil || len(members) != 1 || len(skipped) != 1 {
		t.Fatalf("group=%v skipped=%v err=%v", members, skipped, err)
	}
	if jsonv.AsObject(members[0]).Get("name") != "dlna" || jsonv.AsObject(skipped[0]).Get("name") != "roku" || stderr.String() != "rimokon: skipping roku: Roku can't take a video\n" {
		t.Fatal("broadcast did not preserve the supported member and skip metadata")
	}
	// Its own YouTube app opens a link
	stderr.Reset()
	members, skipped, err = c.group(nil, true)
	if err != nil || len(members) != 2 || len(skipped) != 0 || stderr.String() != "" {
		t.Fatalf("for the TVs' own apps: group=%v skipped=%v err=%v, said %q", members, skipped, err, stderr.String())
	}
}

// What a command names is for the TVs' own YouTube apps, or not, or only the caster can say, which reads stdin.
func TestWhatIsForTheTVsOwnApps(t *testing.T) {
	for _, c := range []struct {
		args []string
		may  bool
	}{
		{[]string{"--all", aYouTubeLink}, true},
		{[]string{"play", "--to", "a,b", "https://youtu.be/dQw4w9WgXcQ?t=40"}, true},
		{[]string{"play", "--all", "--from-start", "--no-subs", aYouTubeLink}, true},
		{[]string{"--all", "--stdin"}, true},
		{[]string{"--all", aYouTubeLink, aYouTubeLink}, false}, // a broadcast plays one
		{[]string{"--all"}, false},
		{[]string{"--all", "--transcode", aYouTubeLink}, false},
		{[]string{"--all", "--audio", "--stdin"}, false},
		{[]string{"--all", "--library", "abc"}, false},
		{[]string{"--all", "https://example.com/watch?v=dQw4w9WgXcQ"}, false},
		{[]string{"--all", "https://www.youtube.com/@somebody"}, false}, // no video
		{[]string{"--all", "dQw4w9WgXcQ"}, false},                       // a file's name
		{[]string{"--all", "--no-such-option", aYouTubeLink}, false},
	} {
		if got := OpensInApps(c.args); got != c.may {
			t.Errorf("%q: %t, want %t", c.args, got, c.may)
		}
	}
}

// The plan has a Roku in a broadcast for a link that its YouTube app opens, as the caster does.
func TestAPlanOfABroadcastWithARoku(t *testing.T) {
	aRokuAndAnother(t)
	snapshot, err := config.ReadDispatchSettings()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args                     []string
		capability, mode, reason string
	}{
		{[]string{"--all", aYouTubeLink}, "supported", "unknown", "links, library items and manifests are resolved only at execution"},
		{[]string{"--all", "--stdin"}, "unknown", "unknown", "input contents need runtime resolution"},
		{[]string{"--all", "https://example.com/a.mp4"}, "unsupported", "skipped", "Roku can't take a video"},
		{[]string{"--all", "--transcode", aYouTubeLink}, "unsupported", "skipped", "Roku can't take a video"},
		{[]string{"--all", "--audio", "--stdin"}, "unsupported", "skipped", "Roku can't take a video"},
	} {
		plan, code := OfflinePlan(t.Context(), snapshot, nil, "", c.args)
		if code != 0 || len(plan.Targets) != 2 {
			t.Fatalf("%q: exit %d, %+v", c.args, code, plan)
		}
		roku, other := plan.Targets[0], plan.Targets[1]
		if got := []string{roku.Capability, roku.Mode, roku.Reason}; !slices.Equal(got, []string{c.capability, c.mode, c.reason}) {
			t.Errorf("%q: the Roku is %q", c.args, got)
		}
		if other.Capability != "supported" || other.Mode != "unknown" {
			t.Errorf("%q: the other TV is %+v", c.args, other)
		}
	}
}
