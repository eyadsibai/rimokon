//go:build linux || darwin

package speakers

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/roku"
)

// Sound modes (#272): rimokon sound-mode lists them and marks the one that's on, and with a name
// sets it. Only what a speaker's kind has a documented request for is offered.

// eqs are the EQ settings sent to the Sonos, in order.
func (h *home) eqs() (sent []string) {
	for _, a := range h.sonos.State().Actions {
		if a.Action == "SetEQ" {
			sent = append(sent, a.Args.Get("EQType")+"="+a.Args.Get("DesiredValue"))
		}
	}
	return sent
}

func (h *home) wantEQ(what string, eq map[string]int) {
	h.t.Helper()
	got := h.sonos.State().EQ
	for name, value := range eq {
		if got[name] != value {
			h.t.Errorf("%s: %s is %d, want %d", what, name, got[name], value)
		}
	}
}

// programs has study's main zone be a receiver with these sound programs.
func (h *home) programs(more to) {
	zone := to{"programs": []any{"munich", "sci-fi", "2ch_stereo", "straight"}, "program": "straight"}
	for k, v := range more {
		zone[k] = v
	}
	must(h.t, h.mc.Set(to{"zones": to{"main": zone}}))
}

func modesJSON(t *testing.T, r *contract.Result) (got struct {
	Speaker, Kind, Current string
	Modes                  []struct{ ID, Name string }
	From                   string `json:"modes_from"`
}) {
	t.Helper()
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("exit %d: %s", r.Code, r.Err)
	}
	must(t, json.Unmarshal([]byte(r.Out), &got))
	return got
}

func TestModes_Sonos(t *testing.T) {
	h := newHome(t)
	must(t, h.sonos.Set(to{"eq": to{"NightMode": 0, "DialogLevel": 0}}))
	h.Rimokon("sound-mode").Want(0, "* normal\n  night_sound\n  speech_enhancement\n  night_sound_and_speech\n", "")
	for _, step := range []struct {
		mode string
		eq   map[string]int
	}{
		{"night_sound", map[string]int{"NightMode": 1, "DialogLevel": 0}},
		{"speech_enhancement", map[string]int{"NightMode": 0, "DialogLevel": 1}},
		{"night_sound_and_speech", map[string]int{"NightMode": 1, "DialogLevel": 1}},
		{"normal", map[string]int{"NightMode": 0, "DialogLevel": 0}},
	} {
		h.Rimokon("sound-mode", step.mode).Want(0, "", "")
		h.wantEQ(step.mode, step.eq)
		if out := h.Rimokon("sound-mode").Out; !strings.Contains(out, "* "+step.mode+"\n") || strings.Count(out, "*") != 1 {
			t.Errorf("%s isn't the one marked:\n%s", step.mode, out)
		}
	}
	h.Rimokon("-s", "arc", "sound-mode", "Night", "Sound").Want(0, "", "")
	must(t, h.sonos.Set(to{"clear": true}))
	h.Rimokon("sound-mode", "night_sound").Want(0, "", "")
	if sent := h.eqs(); len(sent) != 0 {
		t.Error("the mode it's at was set again:", sent)
	}
	got := modesJSON(t, h.Rimokon("sound-mode", "--json"))
	if got.Speaker != "arc" || got.Kind != "sonos" || got.Current != "night_sound" || len(got.Modes) != 4 || got.From != "speaker" {
		t.Errorf("--json: %+v", got)
	}
	if got := modesJSON(t, h.Rimokon("sound-mode", "normal", "--json")); got.Current != "normal" {
		t.Errorf("setting with --json: %+v", got)
	}
}

// A newer player has a switch for speech, and DialogLevel is how strong it is: that stays as it was.
func TestModes_SonosWithASpeechSwitch(t *testing.T) {
	h := newHome(t)
	must(t, h.sonos.Set(to{"eq": to{"NightMode": 0, "DialogLevel": 3, "SpeechEnhanceEnabled": 0}}))
	h.Rimokon("sound-mode", "speech_enhancement").Want(0, "", "")
	h.wantEQ("on", map[string]int{"SpeechEnhanceEnabled": 1, "DialogLevel": 3})
	h.Rimokon("sound-mode", "normal").Want(0, "", "")
	h.wantEQ("off", map[string]int{"SpeechEnhanceEnabled": 0, "DialogLevel": 3})
}

func TestModes_SonosThatHasNone(t *testing.T) {
	h := newHome(t)
	const none = "rimokon: arc: this Sonos has no night sound or speech enhancement (its home theatre players do)\n"
	h.Rimokon("sound-mode").Want(1, "", none)
	h.Rimokon("sound-mode", "night_sound").Want(1, "", none)
	if sent := h.eqs(); len(sent) != 0 {
		t.Error("it was sent", sent)
	}
}

func TestModes_SonosThatAnswersSomethingElse(t *testing.T) {
	h := newHome(t)
	must(t, h.sonos.Set(to{"eq": to{"NightMode": 0, "DialogLevel": 0}, "garbled": to{"GetEQ": "http503"}}))
	h.Rimokon("sound-mode").Want(1, "", "rimokon: arc: the speaker refused GetEQ (HTTP 503)\n")
	must(t, h.sonos.Set(to{"garbled": to{}, "silent": []any{"GetEQ"}}))
	if r := h.Rimokon("sound-mode"); r.Code != 1 || !strings.Contains(r.Err, "no answer from the Sonos") {
		t.Errorf("one that doesn't answer: exit %d, %q", r.Code, r.Err)
	}
	must(t, h.sonos.Set(to{"silent": []any{}, "eq": to{"NightMode": 0, "DialogLevel": 3}}))
	if r := h.Rimokon("sound-mode"); r.Code != 1 || r.Out != "" || !strings.Contains(r.Err, "DialogLevel is 3") {
		t.Errorf("a level with no switch: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
}

func TestModes_SonosChangesBothOrNeither(t *testing.T) {
	h := newHome(t)
	must(t, h.sonos.Set(to{"eq": to{"NightMode": 0, "DialogLevel": 0}, "eq_refused": []any{"DialogLevel"}}))
	r := h.Rimokon("sound-mode", "night_sound_and_speech")
	if r.Code != 1 || !strings.Contains(r.Err, "refused SetEQ") {
		t.Errorf("a refusal: exit %d, %q", r.Code, r.Err)
	}
	h.wantEQ("after a refusal", map[string]int{"NightMode": 0, "DialogLevel": 0})
	must(t, h.sonos.Set(to{"eq_refused": []any{}, "eq_stuck": true}))
	r = h.Rimokon("sound-mode", "night_sound")
	if r.Code != 1 || r.Out != "" || !strings.Contains(r.Err, "still at normal") {
		t.Errorf("one that says yes and does nothing: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
}

func TestModes_MusicCast(t *testing.T) {
	h := newMusicCast(t)
	h.programs(nil)
	h.Rimokon("sound-mode").Want(0, "  munich\n  sci_fi\n  2ch_stereo\n* straight\n", "")
	h.Rimokon("sound-mode", "sci_fi").Want(0, "", "")
	want(t, "the program", h.mc.State().Programs["main"], "sci-fi")
	got := modesJSON(t, h.Rimokon("sound-mode", "--json"))
	if got.Current != "sci-fi" || got.Speaker != "study" || got.Kind != "musiccast" || got.From != "speaker" || len(got.Modes) != 4 {
		t.Errorf("--json: %+v", got)
	}
	h.Rimokon("-s", "upstairs", "sound-mode").Want(1, "", "rimokon: upstairs: this zone (zone2) has no sound programs (MusicCast)\n")
	h.programs(to{"program_code": 5})
	r := h.Rimokon("sound-mode", "munich")
	if r.Code != 1 || !strings.Contains(r.Err, "refused main/setSoundProgram (response_code 5)") {
		t.Errorf("a refusal: exit %d, %q", r.Code, r.Err)
	}
	h.programs(to{"program_code": 0})
	if r := h.Rimokon("sound-mode", "munich"); r.Code != 1 || !strings.Contains(r.Err, "still at straight") {
		t.Errorf("one that says yes and does nothing: exit %d, %q", r.Code, r.Err)
	}
}

func TestModes_Denon(t *testing.T) {
	h, sim, _ := newDenon(t)
	const all = "  movie\n  music\n  game\n  auto\n  direct\n  pure_direct\n* stereo\n  mch_stereo\n  standard\n  dolby_digital\n" +
		"  dts_surround\n  rock_arena\n  jazz_club\n  mono_movie\n  matrix\n  video_game\n  virtual\n  wide_screen\n" +
		"  super_stadium\n  classic_concert\n  auro3d\n  auro2dsurr\n"
	h.Rimokon("sound-mode").Want(0, all, "")
	h.Rimokon("sound-mode", "pure_direct").Want(0, "", "")
	want(t, "the mode", sim.State().Mode, "PURE DIRECT")
	h.Rimokon("sound-mode", "MCH", "STEREO").Want(0, "", "") // as it was written before the names had underscores
	want(t, "the mode", sim.State().Mode, "MCH STEREO")
	// The receiver picks a mode for a movie itself, and has a name for it that isn't one to set
	h.Rimokon("sound-mode", "movie").Want(0, "the receiver chose dolby_pl2_c\n", "")
	if out := h.Rimokon("sound-mode").Out; out != strings.Replace(all, "* stereo", "  stereo", 1)+"* dolby_pl2_c\n" {
		t.Errorf("a mode that isn't one to set:\n%s", out)
	}
	got := modesJSON(t, h.Rimokon("sound-mode", "--json"))
	if got.Current != "DOLBY PL2 C" || got.From != "document" || len(got.Modes) != 22 {
		t.Errorf("--json: %+v", got)
	}
	st := sim.State()
	st.Mode = "DTS NEO:6 C" // page 11 has a colon in it
	sim.Set(st)
	if out := h.Rimokon("sound-mode").Out; !strings.HasSuffix(out, "\n* dts_neo:6_c\n") {
		t.Errorf("a name with a colon:\n%s", out)
	}
	// This model has no Auro-3D, and the document doesn't have it say so
	h.Rimokon("sound-mode", "auro3d").Want(1, "", "rimokon: the receiver didn't take that sound mode; this model may not have it\n")
	want(t, "the mode", sim.State().Mode, "DTS NEO:6 C")
	sim.Reply("MSDIRECT", "MSDTS NEO:6 C\rMSDSD DIRECT\r") // page 9: with DSD playing
	h.Rimokon("sound-mode", "direct").Want(0, "", "")

	h.Rimokon("sound-mode", "dolby_digital").Want(0, "the receiver chose dolby_surround\n", "")
}

func TestModes_AnUnknownNameChangesNothing(t *testing.T) {
	h := newHome(t)
	h.programs(nil)
	must(t, h.sonos.Set(to{"eq": to{"NightMode": 1, "DialogLevel": 0}}))
	h.Rimokon("sound-mode", "cinema").Want(2, "", "rimokon: arc: there's no sound mode called \"cinema\" here; rimokon sound-mode lists them\n")
	h.Rimokon("-s", "study", "sound-mode", "cinema").Want(2, "", "rimokon: study: there's no sound mode called \"cinema\" here; rimokon sound-mode lists them\n")
	h.Rimokon("sound-mode", "--jsn").Want(2, "", "rimokon: usage: rimokon sound-mode [--list | NAME] [--json]\n")
	h.wantEQ("after", map[string]int{"NightMode": 1, "DialogLevel": 0})
	want(t, "study's program", h.mc.State().Programs["main"], "straight")
	h.sonos.Close() // one that's off isn't needed to know that
	h.Rimokon("sound-mode", "cinema").Want(2, "", "rimokon: arc: there's no sound mode called \"cinema\" here; rimokon sound-mode lists them\n")
	d, sim, _ := newDenon(t)
	if r := d.Rimokon("sound-mode", "cinema"); r.Code != 2 || len(sim.State().Calls) != 0 {
		t.Errorf("the receiver: exit %d %q, asked %v", r.Code, r.Err, sim.State().Calls)
	}
}

func TestModes_WhereThereAreNone(t *testing.T) {
	h := newHEOS(t)
	for _, words := range [][]string{{"sound-mode"}, {"sound-mode", "--json"}, {"sound-mode", "movie"}} {
		h.Rimokon(words...).Want(2, "", "rimokon: Rimokon can't list or set sound modes on den (HEOS speaker).\n")
	}
	h.link = ""
	h.config()
	h.Rimokon("sound-mode").Want(2, "", "rimokon: Changing the sound mode on this TV (LG webOS) hasn't been tried yet.\n")
	h.tv.Set(to{"clear": true})
	h.Rimokon("status", "--json")
	for _, a := range h.sonos.State().Actions {
		if strings.HasSuffix(a.Action, "EQ") {
			t.Error("status asked for the sound mode")
		}
	}
}

// A TV of any other kind says the same.
func TestModes_OnOtherTVs(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	tv, err := roku.Start(roku.Options{Host: loopback, Port: roku.FreePort, SSDPPort: roku.FreePort})
	must(t, err)
	t.Cleanup(func() { must(t, tv.Close()) })
	for kind, name := range map[string]string{"roku": "Roku", "samsung": "Samsung", "androidtv": "Android TV", "firetv": "Fire TV", "cec": "HDMI-CEC", "lg": "LG webOS", "dlna": "DLNA", "chromecast": "Google Cast"} {
		h.ConfigTOML("default = 'box'\n[tv.box]\nkind = '" + kind + "'\nhost = '" + map[bool]string{true: "auto", false: loopback}[kind == "cec"] + "'\n")
		for _, what := range []string{"sound", "picture"} {
			for _, args := range [][]string{nil, {"--list"}, {"--list", "--json"}, {"movie"}} {
				h.Rimokon(append([]string{what + "-mode"}, args...)...).Want(2, "", "rimokon: Changing the "+what+" mode on this TV ("+name+") hasn't been tried yet.\n")
			}
		}
	}
}

func TestModes_InAScene(t *testing.T) {
	h := newHome(t)
	h.programs(nil)
	must(t, h.sonos.Set(to{"eq": to{"NightMode": 0, "DialogLevel": 0}}))
	must(t, os.MkdirAll(h.Path("config/rimokon/scenes"), 0o700))
	h.File("config/rimokon/scenes/late", "sound-mode night_sound\n-s study sound-mode munich\n", 0o600)
	h.Rimokon("late").Want(0, "> rimokon sound-mode night_sound\n> rimokon -s study sound-mode munich\n", "")
	h.wantEQ("late", map[string]int{"NightMode": 1})
	want(t, "study's program", h.mc.State().Programs["main"], "munich")
	r := h.Rimokon("explain", "sound-mode", "night_sound")
	if r.Code != 0 || !strings.Contains(r.Out, "arc") {
		t.Errorf("explain: exit %d, %q %q", r.Code, r.Out, r.Err)
	}
}

func TestModes_StayOutOfTheLog(t *testing.T) {
	h := newMusicCast(t)
	h.programs(nil)
	h.Rimokon("sound-mode", "2ch_stereo")
	h.Rimokon("sound-mode", "private_name")
	log := h.Rimokon("logs", "-n", "50").Out
	if !strings.Contains(log, "sound-mode: exit 0") || strings.Contains(log, "2ch") || strings.Contains(log, "private") {
		t.Errorf("the log:\n%s", log)
	}
}

func TestModes_TheTVAndItsLinkedSpeaker(t *testing.T) {
	h := newHome(t)
	must(t, h.sonos.Set(to{"eq": to{"NightMode": 0, "DialogLevel": 0}, "clear": true}))
	h.Rimokon("tv", "sound-mode", "--list").Want(2, "", "rimokon: Changing the sound mode on this TV (LG webOS) hasn't been tried yet.\n")
	h.Rimokon("picture-mode", "cinema").Want(2, "", "rimokon: Changing the picture mode on this TV (LG webOS) hasn't been tried yet.\n")
	h.Rimokon("-s", "arc", "picture-mode", "--list").Want(2, "", "rimokon: A picture mode needs a TV, so leave out -s.\n")
	h.Rimokon("sound-mode", "--list", "night_sound").Want(2, "", "rimokon: usage: rimokon sound-mode [--list | NAME] [--json]\n")
	h.Rimokon("picture-mode", "--list", "movie").Want(2, "", "rimokon: usage: rimokon picture-mode [--list | NAME] [--json]\n")
	h.Rimokon("speaker", "mode", "night_sound").Want(2, "", "rimokon: usage: rimokon speaker power on|off | input TV|CD|GAME|... | group [--json] | join SPEAKER | leave\n")
	if calls := h.sonos.State().Actions; len(calls) > 0 {
		t.Fatalf("asked the linked speaker: %v", calls)
	}
	h.Rimokon("-s", "arc", "sound-mode", "--list").Want(0, "* normal\n  night_sound\n  speech_enhancement\n  night_sound_and_speech\n", "")
}

// MusicCast gives the zone's own spellings. Two different programs
// can have the same short name. Neither is safe to pick by that name.
func TestModes_TheProgramsKeepTheirIDs(t *testing.T) {
	h := newMusicCast(t)
	h.programs(to{"programs": []any{"straight", "sci-fi", "sci_fi"}})
	for _, input := range []string{"sci_fi", "Sci Fi", "sci-fi"} {
		r := h.Rimokon("sound-mode", input)
		if r.Code != 2 || !strings.Contains(r.Err, "more than one") {
			t.Errorf("%q: exit %d, %q", input, r.Code, r.Err)
		}
	}
	want(t, "nothing was set", h.mc.State().Programs["main"], "straight")
	got := modesJSON(t, h.Rimokon("sound-mode", "--list", "--json"))
	if len(got.Modes) != 3 || got.Modes[1].ID != "sci-fi" || got.Modes[2].ID != "sci_fi" || got.Modes[1].Name != got.Modes[2].Name {
		t.Errorf("the two IDs: %+v", got.Modes)
	}
}

func TestModes_TheListGivesTheIDAndName(t *testing.T) {
	h := newMusicCast(t)
	h.programs(nil)
	got := modesJSON(t, h.Rimokon("sound-mode", "--json"))
	if len(got.Modes) != 4 || got.Modes[1].ID != "sci-fi" || got.Modes[1].Name != "Sci Fi" {
		t.Errorf("the programs: %+v", got.Modes)
	}
}
