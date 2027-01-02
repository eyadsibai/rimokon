//go:build linux || darwin

package caster

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCastOfflinePlanProbesRealMediaWithoutFetching(t *testing.T) {
	f := bareFixture(t)
	f.configure(tvConfig{"living", "lg", "127.0.0.9"})
	f.realMediaTools("ffmpeg", "ffprobe")
	dir := t.TempDir()
	movie := f.makeMedia(dir, "source.mp4", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac")
	plan := func(path string) object {
		r := f.Rimokon("cast", "--plan", "--json", path)
		r.Want(0, r.Out, "")
		var p object
		must(t, json.Unmarshal([]byte(r.Out), &p))
		return p
	}
	if p := plan(movie); p["complete"] != true || obj(p["targets"].([]any)[0])["mode"] != "direct" {
		t.Fatalf("local MP4 did not plan direct playback: %v", p)
	}
	var calls atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "test source must never be visited", http.StatusForbidden)
	}))
	t.Cleanup(s.Close)
	manifest := filepath.Join(dir, "disguised.mp4")
	must(t, os.WriteFile(manifest, []byte("#EXTM3U\n#EXT-X-TARGETDURATION:5\n#EXTINF:5,\n"+s.URL+"/piece.ts\n#EXT-X-ENDLIST\n"), 0o600))
	if p := plan(manifest); p["complete"] != false || obj(p["targets"].([]any)[0])["mode"] != "unknown" || calls.Load() != 0 {
		t.Fatalf("a disguised remote playlist was resolved: %v (requests %d)", p, calls.Load())
	}
}

// The caster itself has no offline plan command: `rimokon cast` answers that. It refuses a
// plan flag even on commands that historically ignored extra arguments, before
// creating a runtime directory or starting the service.
func TestCasterRefusesPlanFlag(t *testing.T) {
	for _, args := range [][]string{{"stop", "--plan"}, {"next", "--plan"}, {"resume", "--plan"}, {"--plan", "movie.mp4"}, {"daemon", "--plan"}} {
		t.Run(args[0], func(t *testing.T) {
			f := bareFixture(t)
			f.configure(tvConfig{"living", "lg", "127.0.0.9"})
			f.ForbidTools("rimokon", "ffprobe", "ffmpeg")
			p := f.Program("cast", args...)
			f.Within(15*time.Second, "the caster to refuse --plan", p.Ended)
			r := p.Wait()
			if r.Code != 2 || !strings.Contains(r.Err, "--plan") {
				t.Fatalf("misplaced plan flag: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
			}
			for _, path := range []string{"run/cast", "state/cast", "state/rimokon/rimokon.log"} {
				if _, err := os.Stat(f.Path(path)); !os.IsNotExist(err) {
					t.Errorf("the caster created %s", path)
				}
			}
		})
	}
}

// Music, and only the sound of a video, are planned as they'd be cast (#279).
func TestCastOfflinePlanOfSound(t *testing.T) {
	f := bareFixture(t)
	f.configure(tvConfig{"living", "lg", "127.0.0.9"}, tvConfig{"kitchen", "chromecast", "127.0.0.8"}, tvConfig{"den", "dlna", "127.0.0.7"})
	f.realMediaTools("ffmpeg", "ffprobe")
	dir := t.TempDir()
	sound := func(name string, args ...string) string {
		path := filepath.Join(dir, name)
		out, err := f.mediaCommand("ffmpeg", append(append([]string{"-v", "error", "-f", "lavfi", "-i", "sine=d=1"}, args...), path)...).CombinedOutput()
		if err != nil {
			t.Fatalf("make %s: %v %s", name, err, out)
		}
		return path
	}
	covered := sound("covered.mp3", "-f", "lavfi", "-i", "color=c=red:s=64x64:d=0.1", "-map", "0:a", "-map", "1:v",
		"-c:a", "libmp3lame", "-c:v", "mjpeg", "-frames:v", "1", "-disposition:v", "attached_pic")
	film := f.makeMedia(dir, "film.mp4", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac")
	silent := f.makeMedia(dir, "silent.mp4", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-an")
	renamed := filepath.Join(dir, "renamed.mp3")
	must(t, os.Rename(f.makeMedia(dir, "renamed.mp4", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac"), renamed))
	broken := filepath.Join(dir, "broken.flac")
	must(t, os.WriteFile(broken, []byte("not music"), 0o600))
	all := func(mode string) map[string]string {
		return map[string]string{"living": mode, "kitchen": mode, "den": mode}
	}
	// Only a DLNA TV says what it plays, and only when it's asked.
	asked := map[string]string{"living": "unknown", "kitchen": "convert", "den": "unknown"}
	for _, c := range []struct {
		name string
		want map[string]string
		code int
		args []string
	}{
		{"an MP3 with a cover", all("direct"), 0, []string{covered}},
		{"AAC in M4A", all("direct"), 0, []string{sound("song.m4a", "-c:a", "aac")}},
		{"FLAC", asked, 0, []string{sound("song.flac")}},
		{"FLAC, converted anyway", all("convert"), 0, []string{"--transcode", sound("again.flac")}},
		{"AIFF, which no TV is asked about", all("convert"), 0, []string{sound("song.aiff")}},
		{"an MP3, converted anyway", all("convert"), 0, []string{"--transcode", covered}},
		{"a film's sound", all("convert"), 0, []string{"--audio", film}},
		{"a film with none", nil, 1, []string{"--audio", silent}},
		{"a film named as music", nil, 1, []string{renamed}},
		{"not music at all", all("unknown"), 0, []string{broken}},
		{"a link's", all("unknown"), 0, []string{"--audio", "https://radio.example/listen"}},
	} {
		r := f.Rimokon(append([]string{"cast", "--plan", "--json", "--to", "living,kitchen,den"}, c.args...)...)
		var p object
		if r.Code != c.code || json.Unmarshal([]byte(r.Out), &p) != nil {
			t.Fatalf("%s: exit %d %q %q", c.name, r.Code, r.Out, r.Err)
		}
		if c.code != 0 {
			if text(p["error"]) == "" {
				t.Errorf("%s: no reason: %v", c.name, p)
			}
			continue
		}
		if len(list(p["targets"])) != len(c.want) {
			t.Errorf("%s: %v", c.name, p["targets"])
		}
		for _, tv := range list(p["targets"]) {
			name, reason := text(obj(tv)["name"]), text(obj(tv)["reason"])
			want, stream := c.want[name], "MP3"
			if name == "living" {
				stream = "WAV"
			}
			if obj(tv)["mode"] != want || reason == "" || want == "convert" && !strings.Contains(reason, stream) {
				t.Errorf("%s: %v, want %s (%s)", c.name, tv, want, stream)
			}
		}
	}
	// The plan is whole unless a TV has to be asked. (With a Cast device it never is.)
	for name, complete := range map[string]bool{"song.flac": false, "song.aiff": true} {
		r := f.Rimokon("cast", "--plan", "--json", "--to", "living,den", filepath.Join(dir, name))
		var p object
		if r.Code != 0 || json.Unmarshal([]byte(r.Out), &p) != nil || p["complete"] != complete {
			t.Errorf("%s: exit %d %q, want complete: %v", name, r.Code, r.Out, complete)
		}
	}
	if len(f.conversions()) != 0 {
		t.Error("planning converted something")
	}
}
