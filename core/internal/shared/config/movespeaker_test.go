package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// moveHome is a home with this config, which has this mode, and what Rimokon learned beside it.
func moveHome(t *testing.T, conf, learned string, mode os.FileMode) {
	t.Helper()
	root := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME"} {
		t.Setenv(k, filepath.Join(root, k))
	}
	for _, dir := range []string{ConfigDir(), StateDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, file := range map[string]struct {
		text string
		mode os.FileMode
	}{ConfigFile(): {conf, mode}, LearnedFile(): {learned, 0o600}} {
		if file.text == "" {
			continue
		}
		if err := os.WriteFile(path, []byte(file.text), file.mode); err != nil {
			t.Fatal(err)
		}
	}
}

// A speaker's new address goes in its own table, with the rest of it as it was, and only while the old one
// is there.
func TestMoveSpeaker(t *testing.T) {
	const old, now = "192.0.2.5", "192.0.2.9"
	const others = "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '192.0.2.5'\nspeaker = 'arc'\n[speaker.other]\nkind = 'heos'\nhost = '192.0.2.5'\n"
	for name, tc := range map[string]struct {
		conf, kind, name, from, to string
		moved, fails               bool
	}{
		"a Sonos":           {others + "[speaker.arc] # ours\nkind = 'sonos'\nhost = '192.0.2.5'\n", "sonos", "arc", old, now, true, false},
		"a zone":            {others + "[speaker.arc]\nkind = 'musiccast'\nhost = '192.0.2.5' # upstairs\nport = 8080\nzone = 'zone2'\n", "musiccast", "arc", old, now, true, false},
		"a player":          {others + "[speaker.arc]\nkind = 'heos'\nhost = '192.0.2.5'\npid = '-12'\n", "heos", "arc", old, now, true, false},
		"changed meanwhile": {others + "[speaker.arc]\nkind = 'sonos'\nhost = '192.0.2.4'\n", "sonos", "arc", old, now, false, false},
		"of another kind":   {others + "[speaker.arc]\nkind = 'heos'\nhost = '192.0.2.5'\n", "sonos", "arc", old, now, false, false},
		"gone":              {others, "sonos", "arc", old, now, false, false},
		"a TV of that name": {others, "sonos", "den", old, now, false, false},
		"where it was":      {others + "[speaker.arc]\nkind = 'sonos'\nhost = '192.0.2.5'\n", "sonos", "arc", old, old, false, false},
		"not an address":    {others + "[speaker.arc]\nkind = 'sonos'\nhost = '192.0.2.5'\n", "sonos", "arc", old, "a b", false, true},
	} {
		t.Run(name, func(t *testing.T) {
			moveHome(t, tc.conf, "", 0o600)
			moved, err := MoveSpeaker(tc.kind, tc.name, tc.from, tc.to)
			if moved != tc.moved || err != nil != tc.fails {
				t.Errorf("%v, %v", moved, err)
			}
			want := tc.conf
			if tc.moved { // the last one there is the speaker's
				at := strings.LastIndex(want, old)
				want = want[:at] + now + want[at+len(old):]
			}
			if got, _ := os.ReadFile(ConfigFile()); string(got) != want {
				t.Errorf("the config is %q", got)
			}
		})
	}
}

// One with no kind is a Sonos, as for its commands.
func TestMoveSpeakerWithoutAKind(t *testing.T) {
	moveHome(t, "[speaker.arc]\nhost = '192.0.2.5'\n", "", 0o600)
	moved, err := MoveSpeaker("sonos", "arc", "192.0.2.5", "192.0.2.9")
	s, _ := Settings()
	_, all := Speakers(s)
	if !moved || err != nil || all["arc"].Value("host") != "192.0.2.9" {
		t.Errorf("%v, %v, %q", moved, err, all["arc"].Value("host"))
	}
}

// As for a TV: a read-only config that has the address itself keeps it, and the new one is remembered beside it.
func TestMoveSpeakerInAReadOnlyConfig(t *testing.T) {
	for name, tc := range map[string]struct{ conf, learned, want string }{
		"has the address": {"[speaker.arc]\nkind = 'sonos'\nhost = '192.0.2.5'\n", "", "RIMOKON_MOVED_SPEAKER_arc='sonos 192.0.2.5 192.0.2.9'\n"},
		"learned":         {"default = 'den'\n", "RIMOKON_SONOS_arc=192.0.2.5\n", "RIMOKON_SONOS_arc=192.0.2.9\n"},
	} {
		t.Run(name, func(t *testing.T) {
			moveHome(t, tc.conf, tc.learned, 0o400)
			cantBeChanged(t)
			if moved, err := MoveSpeaker("sonos", "arc", "192.0.2.5", "192.0.2.9"); !moved || err != nil {
				t.Errorf("%v, %v", moved, err)
			}
			if got, _ := os.ReadFile(LearnedFile()); string(got) != tc.want {
				t.Errorf("learned %q, want %q", got, tc.want)
			}
			if got, _ := os.ReadFile(ConfigFile()); string(got) != tc.conf {
				t.Errorf("the config is %q", got)
			}
		})
	}
}
