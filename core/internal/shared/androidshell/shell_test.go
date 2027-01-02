package androidshell

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

// standIn is a TV whose shell answers each line as says has it, the last answer again and again. What it was told
// is in ran, the private lines with a < before them.
type standIn struct {
	says map[string][]string
	errs map[string]string
	err  error
	ran  []string
}

func (s *standIn) Shell(_ context.Context, line string) (string, string, error) {
	s.ran = append(s.ran, line)
	out := ""
	if a := s.says[line]; len(a) > 0 {
		out = a[0]
		if len(a) > 1 {
			s.says[line] = a[1:]
		}
	}
	return out, s.errs[line], s.err
}

func (s *standIn) Private(ctx context.Context, line string) (string, string, error) {
	out, errs, err := s.Shell(ctx, line)
	s.ran[len(s.ran)-1] = "< " + line
	return out, errs, err
}

func (s *standIn) Bytes(ctx context.Context, line string) ([]byte, error) {
	out, _, err := s.Shell(ctx, line)
	return []byte(out), err
}

func (s *standIn) told(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(s.ran, want) {
		t.Errorf("it was told %q, want %q", s.ran, want)
	}
	s.ran = nil
}

func TestReadingTheShellsAnswers(t *testing.T) {
	if got := parseComponents("2 activities found:\n  com.a.b/.Main\ncom.a.b/.Other\norg.c.d/x.Y  \nnodots/.A\nbad;x.y/.A\n"); !reflect.DeepEqual(got,
		[]string{"com.a.b", "org.c.d"}) {
		t.Errorf("components: %v", got)
	}
	if got := parsePackages("package:com.a.b\n package:org.c.d \nWARNING: x.y\npackage:com.a.b\n"); !reflect.DeepEqual(got, []string{"com.a.b", "org.c.d"}) {
		t.Errorf("packages: %v", got)
	}
	for pkg, want := range map[string]string{"com.hbo.hbonow": "Hbonow", "com.disney.tv": "Disney", "a.tv": "Tv", "com.x.my_great-app": "My great app",
		"com.known.one": "Known One", "com.x._": " ", "com.x.": ""} {
		if got := Label(pkg, map[string]string{"com.known.one": "Known One"}); got != want {
			t.Errorf("%s: %q", pkg, got)
		}
	}
	for said, want := range map[string]string{"": "", " \n ": "", "one\ntwo\n": "two", "\x1b[31mred\x07": "[31mred"} {
		if got := LastLine(said); got != want {
			t.Errorf("the last line of %q: %q", said, got)
		}
	}
	for said, want := range map[string]bool{"Starting: Intent { }\n": false, "Starting\nError: no activity\n": true, "java.lang.SecurityException: x": true,
		"Exception occurred": true, "  Error in a title": false} {
		if Refused(said, "") != want || Refused("", said) != want {
			t.Errorf("refused, by %q: %v", said, !want)
		}
	}
}

func TestLine(t *testing.T) {
	if got := Line("am", "a b", "$(x)", "it's"); got != `am 'a b' '$(x)' 'it'"'"'s'` {
		t.Errorf("quoted: %s", got)
	}
	if Typeable("") || Typeable("é") || Typeable("a\nb") || !Typeable("a ~!") {
		t.Error("what can be typed")
	}
}

func TestAppsInTheLauncher(t *testing.T) {
	const one = "cmd package query-activities --components -a android.intent.action.MAIN -c " + Leanback
	const two = one + "; cmd package query-activities --components -a android.intent.action.MAIN -c " + Launcher
	known := map[string]string{"a.b": "Known"}
	tv := &standIn{says: map[string][]string{one: {"a.b/.A\nc.d/.B\n"}, two: {"a.b/.A\nc.d/.B\na.b/.A\ne.f/.C\n"}}}
	if got, err := Apps(t.Context(), tv, known, Leanback); err != nil || !reflect.DeepEqual(got, []device.App{{ID: "a.b", Name: "Known"}, {ID: "c.d", Name: "D"}}) {
		t.Errorf("%v %v", got, err)
	}
	tv.told(t, one)
	if got, err := Launchable(t.Context(), tv, Leanback, Launcher); err != nil || !slices.Equal(got, []string{"a.b", "c.d", "e.f"}) {
		t.Errorf("either entry: %v %v", got, err)
	}
	tv.told(t, two)
	tv.says = map[string][]string{"pm list packages -3": {"package:a.b\n"}}
	if got, err := Apps(t.Context(), tv, nil, Leanback, Launcher); err != nil || !reflect.DeepEqual(got, []device.App{{ID: "a.b", Name: "B"}}) {
		t.Errorf("without --components: %v %v", got, err)
	}
	tv.told(t, two, "pm list packages -3")
	tv.err = errors.New("gone")
	if got, err := Apps(t.Context(), tv, nil, Leanback); err != tv.err || got != nil {
		t.Errorf("gone: %v %v", got, err)
	}
}

func TestFind(t *testing.T) {
	apps := []device.App{{ID: "com.a.player", Name: "Player"}, {ID: "org.b.player", Name: "Player"}, {ID: "com.x.films", Name: "Films+"}}
	if got, err := Find("films+", apps, "the list"); got != "com.x.films" || err != nil {
		t.Errorf("%s %v", got, err)
	}
	for name, msg := range map[string]string{"player": "'player' could be com.a.player, org.b.player; give the package name",
		"zzz": "no app called 'zzz' is installed on the TV (see: the list)"} {
		if _, err := Find(name, apps, "the list"); err == nil || err.Error() != msg || !errors.Is(err, device.ErrCantDo) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOpeningAndClosing(t *testing.T) {
	tv := &standIn{says: map[string][]string{"pm path a.b": {"package:/data/app/a.b\n"}}}
	if there, err := Installed(t.Context(), tv, "a.b"); !there || err != nil {
		t.Error(there, err)
	}
	if there, err := Installed(t.Context(), tv, "c.d"); there || err != nil {
		t.Error(there, err)
	}
	tv.told(t, "pm path a.b", "pm path c.d")
	if opened, err := Open(t.Context(), tv, "a.b", Leanback); !opened || err != nil {
		t.Error(opened, err)
	}
	if opened, err := Open(t.Context(), tv, "a.b", Launcher, "--pct-syskeys", "0"); !opened || err != nil {
		t.Error(opened, err)
	}
	if err := Stop(t.Context(), tv, "a.b"); err != nil {
		t.Error(err)
	}
	tv.told(t, "monkey -p a.b -c "+Leanback+" 1", "monkey -p a.b -c "+Launcher+" --pct-syskeys 0 1", "am force-stop a.b")
	tv.says = map[string][]string{"monkey -p a.b -c " + Leanback + " 1": {"** No activities found to run, monkey aborted.\n"}}
	if opened, err := Open(t.Context(), tv, "a.b", Leanback); opened || err != nil {
		t.Errorf("no entry: %v %v", opened, err)
	}
	tv.ran = nil
	for _, bad := range []string{"nodots", "a.b;x", "-p"} {
		_, err := Open(t.Context(), tv, bad, Leanback)
		if stop := Stop(t.Context(), tv, bad); err == nil || stop == nil || !errors.Is(stop, device.ErrNoAnswer) {
			t.Errorf("%s: %v, %v", bad, err, stop)
		}
	}
	tv.told(t)
}

// A link goes to one app only, privately, and a refusal says nothing of it.
func TestView(t *testing.T) {
	const line = `am start -a android.intent.action.VIEW -d 'https://x.test/?a=1&b=2' -p a.b`
	tv := &standIn{}
	if opened, err := View(t.Context(), tv, "https://x.test/?a=1&b=2", "a.b"); !opened || err != nil {
		t.Error(opened, err)
	}
	tv.told(t, "< "+line)
	tv.errs = map[string]string{line: "Error: Activity not started, unable to resolve Intent { dat=https://x.test/... }\n"}
	if opened, err := View(t.Context(), tv, "https://x.test/?a=1&b=2", "a.b"); opened || err != nil {
		t.Errorf("refused: %v %v", opened, err)
	}
	tv.err = errors.New("gone")
	if opened, err := View(t.Context(), tv, "https://x.test/", "a.b"); opened || err != tv.err {
		t.Errorf("gone: %v %v", opened, err)
	}
}

func TestScreencap(t *testing.T) {
	tv := &standIn{says: map[string][]string{"screencap -p": {string(pngMagic) + "x", "", "no\x1b[31m display\n" + strings.Repeat("y", 500)}}}
	if got, err := Screencap(t.Context(), tv); err != nil || string(got) != string(pngMagic)+"x" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := Screencap(t.Context(), tv); err == nil || err.Error() != "the TV didn't send a picture" {
		t.Errorf("nothing: %v", err)
	}
	if _, err := Screencap(t.Context(), tv); err == nil || !strings.HasPrefix(err.Error(), "the TV didn't send a picture: no[31m displayy") || len(err.Error()) > 250 {
		t.Errorf("words: %v", err)
	}
}

// Spaces go as %s, and a %s that somebody typed is split between two calls.
func TestType(t *testing.T) {
	tv := &standIn{}
	if err := Type(t.Context(), tv, "50%s %%ss it's"); err != nil {
		t.Error(err)
	}
	tv.told(t, "< input text 50%", "< input text s%s%%", `< input text 'ss%sit'"'"'s'`)
	if err := Type(t.Context(), tv, "é"); err == nil || err.Error() != ASCIIOnly {
		t.Error(err)
	}
	tv.told(t)
}
