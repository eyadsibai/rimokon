//go:build linux || darwin

package rimokon

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func TestShowWithoutSettings(t *testing.T) {
	h := contract.New(t)
	must(t, os.MkdirAll(h.Path("config/rimokon/scenes"), 0o700))
	h.File("config/rimokon/scenes/evening", "show x\n", 0o600)
	h.Run("rimokon", "shows").Want(0, "", "")
	h.Run("rimokon", "show").Want(2, "", "rimokon: usage: rimokon show NAME  (see rimokon shows)\n")
	h.Run("rimokon", "show", "x").Want(2, "", "rimokon: no such saved show; see rimokon shows\n")
	for _, name := range []string{"x", "Family Night", ""} { // (no show can have the last two)
		h.Run("rimokon", "shows", "remove", name).Want(2, "", "rimokon: no such saved show; see rimokon shows\n")
	}
	h.Run("rimokon", "evening").Want(1, "", "rimokon: "+h.Path("config/rimokon/scenes/evening")+":1: no such saved show; see rimokon shows; nothing in the scene ran\n")
}

// What the Share button of Prime Video's app copies, as people have published it: a line of words, and the
// link on the next one.
const (
	gti    = "amzn1.dv.gti.1f1322dd-9340-4847-81b9-cb81fb6b5cf0"
	shared = "Hey I'm watching The Boys. Check it out now on Prime Video!\nhttps://app.primevideo.com/detail?gti=" + gti + "&territory=SA&ref_=share_ios_season&r=web\n"
)

func TestShowsAddTakesWhatAShareButtonCopies(t *testing.T) {
	h := contract.New(t)
	h.Input(shared).Run("rimokon", "shows", "add", "heroes").Want(0, "saved heroes\n", "")
	h.Input("\n\n"+shared).Run("rimokon", "shows", "add", "again").Want(0, "saved again\n", "")
	// Arabic, with the marks round the link that a message puts there and nobody sees
	h.Input("شاهد على نتفليكس:\u2068https://www.netflix.com/title/814111000001?s=i\u2069.\n").Run("rimokon", "shows", "add", "مسلسل").Want(0, "saved مسلسل\n", "")
	h.Run("rimokon", "shows").WantMatch(0, "(?s).*مسلسل.*Netflix.*", "")
	raw, err := os.ReadFile(h.Path("config/rimokon/config.toml"))
	if err != nil || strings.Count(string(raw), gti) != 2 || strings.Contains(string(raw), "http") || strings.Contains(string(raw), "share_ios") || strings.Contains(string(raw), "Hey") {
		t.Errorf("config: %v\n%s", err, raw)
	}
	for _, none := range []string{"", "\n", "no link here\n", strings.Repeat("no link here\n", 10) + shared} {
		if r := h.Input(none).Run("rimokon", "shows", "add", "none"); r.Code != 2 || r.Out != "" || !strings.Contains(r.Err, "no link in that") {
			t.Errorf("%.20q: exit %d, %q %q", none, r.Code, r.Out, r.Err)
		}
	}
}

// The line with the link was left in the terminal, where the shell ran it and kept it in its history.
func TestShowsAddLeavesNoLineOfThePasteToTheShell(t *testing.T) {
	h := contract.New(t)
	tm := h.ScriptInTerminal(`rimokon shows add heroes; echo "ended: $?"; read -r line; echo "the shell read: $line"`)
	tm.WaitFor("(hidden)")
	tm.Type(shared)
	tm.WaitFor("ended: ")
	tm.Type("nothing of it\n")
	tm.WaitFor("the shell read: ")
	tm.End()
	said := tm.Screen()
	if !strings.Contains(said, "saved heroes") || !strings.Contains(said, "ended: 0") || !strings.Contains(said, "the shell read: nothing of it") {
		t.Errorf("the terminal shows %q", said)
	}
	if strings.Contains(said, "https") || strings.Contains(said, "Hey") {
		t.Errorf("the paste was shown: %q", said)
	}
}

// Nor do the lines after the link answer the next question, or end up in the shell.
func TestShowsAddDropsWhatComesAfterTheLink(t *testing.T) {
	h := contract.New(t)
	tm := h.ScriptInTerminal(`rimokon shows add film; echo "ended: $?"; read -r line; echo "the shell read: $line"`)
	tm.WaitFor("(hidden)")
	tm.Type("Watch this\nhttps://www.netflix.com/title/814111000001?s=i\n\nsent from a phone\nhttps://example.com/SECRET\n")
	tm.WaitFor("Enter if unsure")
	tm.Type("series\n")
	tm.WaitFor("ended: ")
	tm.Type("nothing of it\n")
	tm.WaitFor("the shell read: ")
	tm.End()
	if said := tm.Screen(); !strings.Contains(said, "ended: 0") || !strings.Contains(said, "the shell read: nothing of it") || strings.Contains(said, "SECRET") || strings.Contains(said, "no such kind") {
		t.Errorf("the terminal shows %q", said)
	}
	raw, err := os.ReadFile(h.Path("config/rimokon/config.toml"))
	if err != nil || !strings.Contains(string(raw), "series:814111000001") {
		t.Errorf("settings: %v\n%s", err, raw)
	}
}

func TestShowsAddStopsOnCtrlC(t *testing.T) {
	h := contract.New(t)
	for _, c := range []struct{ typed, prompt string }{{"", "(hidden)"}, {"https://www.netflix.com/title/814111000001\n", "Enter if unsure"}} {
		tm := h.Terminal("shows", "add", "film")
		tm.WaitFor("(hidden)")
		if c.typed != "" {
			tm.Type(c.typed)
			tm.WaitFor(c.prompt)
		}
		tm.CtrlC()
		tm.WantEnd(-int(syscall.SIGINT))
		if said := tm.Screen(); strings.Count(said, "rimokon: ") != 1 || !strings.Contains(said, "rimokon: cancelled") {
			t.Errorf("at %q the terminal shows %q", c.prompt, said)
		}
	}
	h.Run("rimokon", "shows").Want(0, "", "")
}

// The kind is asked for only where it can matter, and a typing error in it doesn't cost the paste.
func TestShowsAddAsksForAKindOnlyWhenALinkCanHaveOne(t *testing.T) {
	h := contract.New(t)
	for _, c := range []struct{ name, link, typed, kind, id string }{
		{"film", "https://www.netflix.com/browse?jbv=814111000001", "flim\nmovie\n", "Netflix kind (movie, series or episode; Enter if unsure): ", "movie:814111000001"},
		{"unsure", "https://www.netflix.com/title/814111000001", "\n", "Netflix kind (movie, series or episode; Enter if unsure): ", "814111000001"},
		{"old", "https://www.disneyplus.com/video/e878689c-487f-4041-bd45-cc4551f0a2e5", "Movie\n", "Disney+ kind (movie; Enter if unsure): ", "movie:e878689c-487f-4041-bd45-cc4551f0a2e5"},
		{"new", "https://www.disneyplus.com/browse/entity-e878689c-487f-4041-bd45-cc4551f0a2e5", "", "", "entity-e878689c-487f-4041-bd45-cc4551f0a2e5"},
		{"songs", "https://youtube.com/playlist?list=PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf&si=marker", "", "", "playlist/PLrAXtmErZgOeiKm4sgNOknGvNjby9efdf"},
	} {
		tm := h.Terminal("shows", "add", c.name)
		tm.WaitFor("(hidden)")
		tm.Type(c.link + "\n")
		if c.kind != "" {
			tm.WaitFor(c.kind)
			tm.Type(c.typed)
		}
		tm.WantEnd(0)
		if said := tm.Screen(); strings.Contains(said, "kind") != (c.kind != "") || strings.Contains(said, "no such kind") != (c.name == "film") || !strings.Contains(said, "saved "+c.name) {
			t.Errorf("%s: the terminal shows %q", c.name, said)
		}
		raw, err := os.ReadFile(h.Path("config/rimokon/config.toml"))
		if err != nil || !strings.Contains(string(raw), `"`+c.id+`"`) && !strings.Contains(string(raw), `'`+c.id+`'`) {
			t.Errorf("%s: no %q in the settings: %v\n%s", c.name, c.id, err, raw)
		}
	}
}

// A kind that's wrong every time isn't "unsure".
func TestShowsAddSavesNothingWithAWrongKind(t *testing.T) {
	h := contract.New(t)
	tm := h.Terminal("shows", "add", "film")
	tm.WaitFor("(hidden)")
	tm.Type("https://www.netflix.com/title/814111000001\n")
	tm.WaitFor("Enter if unsure")
	tm.Type(strings.Repeat("flim\n", 10))
	tm.WantEnd(2)
	if said := tm.Screen(); !strings.Contains(said, "there's no such kind; nothing is saved") {
		t.Errorf("the terminal shows %q", said)
	}
	h.Run("rimokon", "shows").Want(0, "", "")
}

// The name is checked before anybody looks for the link.
func TestShowsAddSaysThatTheNameIsTakenBeforeItAsks(t *testing.T) {
	h := contract.New(t)
	h.Input("https://youtu.be/dQw4w9WgXcQ\n").Run("rimokon", "shows", "add", "clip").Want(0, "saved clip\n", "")
	tm := h.Terminal("shows", "add", "clip")
	tm.WantEnd(2)
	if said := tm.Screen(); strings.Contains(said, "(hidden)") || !strings.Contains(said, "already has that name") {
		t.Errorf("the terminal shows %q", said)
	}
}

// Nor when the settings are kept elsewhere, and can't be changed here.
func TestShowsAddSaysThatTheSettingsAreReadOnlyBeforeItAsks(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write a read-only file")
	}
	h := contract.New(t)
	h.File("config/rimokon/config.toml", "# kept elsewhere\n", 0o444)
	tm := h.Terminal("shows", "add", "clip")
	tm.WantEnd(2)
	if said := tm.Screen(); strings.Contains(said, "(hidden)") || !strings.Contains(said, "edit the shows in config.toml where you manage it") {
		t.Errorf("the terminal shows %q", said)
	}
}

// Shows saved at the same moment, in two terminals say, are all there after it, and a name goes to one of them.
func TestShowsSavedAtTheSameMoment(t *testing.T) {
	h := contract.New(t)
	h.File("config/rimokon/config.toml", "# mine\napps = [\"Netflix\"]\n", 0o600)
	names := []string{"one", "two", "three", "both", "both", "four"}
	var adding []*contract.Process
	for i, name := range names {
		p := h.Script("exec rimokon shows add " + name)
		p.Write("https://www.netflix.com/title/" + strconv.Itoa(814111000001+i))
		adding = append(adding, p)
	}
	for _, p := range adding { // they waited for the end of the line
		p.CloseInput()
	}
	taken := 0
	for i, p := range adding {
		switch r := p.Wait(); {
		case r.Code == 0 && r.Out == "saved "+names[i]+"\n" && r.Err == "":
		case names[i] == "both" && r.Code == 2 && r.Out == "" && r.Err == "rimokon: a show already has that name; choose another or remove it first\n":
			taken++
		default:
			t.Errorf("%s: exit %d, %q %q", names[i], r.Code, r.Out, r.Err)
		}
	}
	listed := strings.Fields(h.Run("rimokon", "shows").Out)
	slices.Sort(listed)
	if taken != 1 || strings.Join(listed, " ") != "Netflix Netflix Netflix Netflix Netflix both four one three two" {
		t.Errorf("%d were refused; saved %q", taken, listed)
	}
	if raw, err := os.ReadFile(h.Path("config/rimokon/config.toml")); err != nil || !strings.HasPrefix(string(raw), "# mine\napps = [\"Netflix\"]\n") {
		t.Errorf("config: %v\n%s", err, raw)
	}
}
