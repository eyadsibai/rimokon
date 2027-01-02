//go:build linux || darwin

// Package renamed is the contract on Beam's new name, Rimokon: the command, the folders and the variables go by the new
// one alone. What's still there by an old one is never passed over: a command stops and says what to do. And
// `rimokon settings move` loses nothing, so that no TV has to be paired again.
package renamed

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

const twoTVs = "default = 'living'\n[tv.living]\nkind = 'dlna'\nhost = '127.0.0.2'\n[tv.bed]\nkind = 'dlna'\nhost = '127.0.0.3'\n"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// fresh is a home with none of Rimokon's folders, old or new.
func fresh(t *testing.T) *contract.Home {
	t.Helper()
	t.Parallel()
	h := contract.New(t)
	for _, dir := range []string{"config/rimokon", "state/rimokon", "cache/rimokon"} {
		must(t, os.Remove(h.OldPath(dir)))
	}
	return h
}

// upgraded is a home from before the rename.
func upgraded(t *testing.T) *contract.Home { t.Helper(); return home(t, "beam") }

// home is one whose folders are called this: settings, a key, what was learned of a TV, a log and a picture.
func home(t *testing.T, folder string) *contract.Home {
	t.Helper()
	h := fresh(t)
	variable := map[string]string{"beam": "BEAM_TV_living", "rimokon": "RIMOKON_TV_living"}[folder]
	file(t, h, "config/"+folder+"/config.toml", twoTVs)
	file(t, h, "config/"+folder+"/keys/living.lg-client-key", "a-key")
	file(t, h, "state/"+folder+"/learned", variable+"='dlna 127.0.0.2 mac=02:00:00:00:00:01'\n")
	file(t, h, "state/"+folder+"/"+folder+".log", "")
	file(t, h, "cache/"+folder+"/thumbs/a.jpg", "a picture")
	return h
}

func file(t *testing.T, h *contract.Home, name, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(h.OldPath(name)), 0o700))
	must(t, os.WriteFile(h.OldPath(name), []byte(text), 0o600))
}

// stillHas is what a command says while these are only in a folder by its old name.
func stillHas(h *contract.Home, base, names string) string {
	return "rimokon: " + h.OldPath(base, "beam") + " still has " + names + ", and Rimokon reads only " + h.OldPath(base, "rimokon") +
		" now; move it there: rimokon settings move\n"
}

func isThere(h *contract.Home, name string) bool {
	_, err := os.Lstat(h.OldPath(name))
	return err == nil
}

func wantThere(t *testing.T, h *contract.Home, there bool, names ...string) {
	t.Helper()
	for _, name := range names {
		if isThere(h, name) != there {
			t.Errorf("%s is there: %t, want %t", name, !there, there)
		}
	}
}

func wantMode(t *testing.T, h *contract.Home, name string, mode os.FileMode) {
	t.Helper()
	st, err := os.Lstat(h.OldPath(name))
	must(t, err)
	if st.Mode().Perm() != mode {
		t.Errorf("%s is %o, want %o", name, st.Mode().Perm(), mode)
	}
}

func wantLink(t *testing.T, h *contract.Home, name, to string) {
	t.Helper()
	if got, err := os.Readlink(h.OldPath(name)); err != nil || got != to {
		t.Errorf("%s leads to %q (%v), want %q", name, got, err, to)
	}
}

func wantText(t *testing.T, h *contract.Home, name, text string) {
	t.Helper()
	if got, err := os.ReadFile(h.OldPath(name)); err != nil || string(got) != text {
		t.Errorf("%s: %q (%v), want %q", name, got, err, text)
	}
}

func mustSay(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q isn't in:\n%s", part, text)
		}
	}
}

// ---------- the command ----------

// There's one command. By a name that it had, or that a part of it goes by, it says so and does nothing else.
func TestOneCommand(t *testing.T) {
	h := home(t, "rimokon").Person()
	h.Run("rimokon", "tv", "host").Want(0, "127.0.0.2\n", "")
	must(t, os.Remove(h.OldPath("state/rimokon/rimokon.log")))
	must(t, os.Remove(h.OldPath("bin/beam")))
	for _, name := range []string{"beam", "cast", "dlna", "tv-screen", "beam-core"} {
		must(t, os.Symlink(h.OldPath("install/bin/rimokon"), h.OldPath("bin", name)))
		for _, args := range []string{"", "--help", "version", "stop"} {
			h.Script(name+" "+args).Wait().Want(127, "", name+": this is Rimokon, and its command is rimokon (see: rimokon --help)\n")
		}
	}
	wantThere(t, h, false, "state/rimokon/rimokon.log", "state/cast", "run/cast", "run/tv-screen")
}

// ---------- the folders ----------

func TestFreshInstallUsesTheNewNames(t *testing.T) {
	h := fresh(t)
	h.Beam("setup", "--help")
	h.Beam("status")
	wantThere(t, h, true, "state/rimokon/rimokon.log")
	wantThere(t, h, false, "state/beam", "config/beam", "cache/beam")
}

// Until the folders have their new name, no command goes on as if nothing were set up: with no settings it looks for
// a TV by itself, and could turn off another than theirs. It says what to do, and writes nothing.
func TestNothingRunsBeforeTheMove(t *testing.T) {
	topics := strings.Fields(home(t, "rimokon").Person().Run("rimokon", "--complete", "help").Out)
	if len(topics) < 50 {
		t.Fatalf("the help has %d topics: %q", len(topics), topics)
	}
	for name, c := range map[string]struct {
		home func(t *testing.T, h *contract.Home) // what has moved already
		says func(h *contract.Home) string
	}{
		"nothing moved":  {func(*testing.T, *contract.Home) {}, func(h *contract.Home) string { return stillHas(h, "config", "config.toml, keys") }},
		"the keys alone": {theKeysAlone, func(h *contract.Home) string { return stillHas(h, "config", "keys") }},
		"the state alone": {func(t *testing.T, h *contract.Home) {
			must(t, os.Rename(h.OldPath("config/beam"), h.OldPath("config/rimokon")))
		}, func(h *contract.Home) string { return stillHas(h, "state", "learned") }},
	} {
		t.Run(name, func(t *testing.T) {
			h := upgraded(t).Person()
			c.home(t, h)
			was := files(t, h)
			for _, topic := range topics {
				if slices.Contains([]string{"help", "version", "doctor", "demo"}, topic) { // (the demo has folders of its own)
					continue
				}
				h.Run("rimokon", topic).Want(2, "", c.says(h))
			}
			for _, args := range [][]string{{"-t", "living", "off"}, {"-s", "kitchen", "vol", "5"}, {"cast", "film.mp4"}, {"cast", "stop"}, {"screen", "on"},
				{"status", "--json"}, {"living", "off"}, {"nonsense"}, {"--complete", "tvs"}, {"setup", "lg"}, {"setup", "--remove", "living"}, {"settings"},
				{"schedule", "list"}, {"explain", "off"}, {"cast", "--plan", "film.mp4"}, {"menu", "install"}} {
				h.Run("rimokon", args...).Want(2, "", c.says(h))
			}
			for _, args := range [][]string{{"--help"}, {"help", "vol"}, {"cast", "--help"}, {"--version"}, {"version"}, {"settings", "move", "--help"}} {
				if r := h.Run("rimokon", args...); r.Code != 0 || r.Err != "" {
					t.Errorf("%q: %+v", args, r)
				}
			}
			h.Run("rimokon", "doctor")
			if now := files(t, h); !slices.Equal(now, was) {
				t.Errorf("there's now:\n%s\nwas:\n%s", strings.Join(now, "\n"), strings.Join(was, "\n"))
			}
			if r := h.Run("rimokon", "cast", "quit"); r.Code != 0 || r.Err != "" { // the move asks for it while a film is on
				t.Errorf("cast quit: %+v", r)
			}
			wantThere(t, h, false, "state/rimokon", "state/cast", "cache/rimokon")
		})
	}
}

// theKeysAlone is a home where home-manager has made the folder by its new name, with the settings linked in it.
func theKeysAlone(t *testing.T, h *contract.Home) {
	t.Helper()
	must(t, os.Mkdir(h.OldPath("dotfiles"), 0o700))
	must(t, os.Rename(h.OldPath("config/beam/config.toml"), h.OldPath("dotfiles/config.toml")))
	must(t, os.Mkdir(h.OldPath("config/rimokon"), 0o700))
	must(t, os.Symlink(h.OldPath("dotfiles/config.toml"), h.OldPath("config/rimokon/config.toml")))
}

// files is what's in the folders, with its size and when it was written.
func files(t *testing.T, h *contract.Home) (all []string) {
	t.Helper()
	for _, base := range []string{"config", "state", "cache", "run"} {
		must(t, filepath.WalkDir(h.OldPath(base), func(path string, e os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			st, err := e.Info()
			if err == nil {
				all = append(all, fmt.Sprint(path, " ", st.Mode(), " ", st.Size(), " ", st.ModTime().UnixNano()))
			}
			return err
		}))
	}
	return all
}

// ---------- settings move ----------

func TestSettingsMove(t *testing.T) {
	h := upgraded(t)
	r := h.Run("rimokon", "settings", "move")
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("settings move: %+v", r)
	}
	for _, base := range []string{"config", "state", "cache"} {
		mustSay(t, r.Out, h.OldPath(base, "rimokon"))
		wantLink(t, h, base+"/beam", "rimokon") // for a program of before, still running
	}
	wantMode(t, h, "config/rimokon", 0o700)
	wantMode(t, h, "config/rimokon/keys", 0o700)
	wantMode(t, h, "config/rimokon/config.toml", 0o600)
	wantMode(t, h, "config/rimokon/keys/living.lg-client-key", 0o600)
	wantThere(t, h, true, "cache/rimokon/thumbs/a.jpg", "state/rimokon/rimokon.log")
	wantThere(t, h, false, "state/rimokon/beam.log")
	wantText(t, h, "state/rimokon/learned", "RIMOKON_TV_living='dlna 127.0.0.2 mac=02:00:00:00:00:01'\n")
	h.Beam("use", "bed").Want(0, "commands now go to bed\n", "")
	h.Beam("tv", "host").Want(0, "127.0.0.3\n", "")

	again := h.Run("rimokon", "settings", "move")
	if again.Code != 0 || again.Err != "" {
		t.Errorf("settings move, again: %+v", again)
	}
	mustSay(t, again.Out, "nothing to move")
}

// What the new folder has stays as it is, and it gets what it lacks: the keys above all. What it has too stays in the old
// one, and is named.
func TestSettingsMoveNeverOverwrites(t *testing.T) {
	h := upgraded(t)
	file(t, h, "config/beam/keys/bed.lg-client-key", "another")
	file(t, h, "config/rimokon/config.toml", "# mine\n")
	file(t, h, "config/rimokon/keys/bed.lg-client-key", "a newer one")
	for range 2 { // and again: nothing more is done
		r := h.Run("rimokon", "settings", "move")
		if r.Code != 1 {
			t.Errorf("settings move with both there: %+v", r)
		}
		mustSay(t, r.Err, h.OldPath("config/beam")+" still has config.toml, keys/bed.lg-client-key, which "+h.OldPath("config/rimokon")+" has too",
			"copy what you still need, then remove "+h.OldPath("config/beam"))
		wantText(t, h, "config/beam/config.toml", twoTVs)
		wantText(t, h, "config/beam/keys/bed.lg-client-key", "another")
		wantText(t, h, "config/rimokon/config.toml", "# mine\n")
		wantText(t, h, "config/rimokon/keys/bed.lg-client-key", "a newer one")
		wantText(t, h, "config/rimokon/keys/living.lg-client-key", "a-key")
		wantMode(t, h, "config/rimokon/keys/living.lg-client-key", 0o600)
		wantThere(t, h, true, "state/rimokon/learned") // the others are moved all the same
	}
	h.Beam("tvs")
	mustSay(t, h.Run("rimokon", "doctor").Out, h.OldPath("config/beam")+" is still there, and Rimokon reads only "+h.OldPath("config/rimokon"))
}

// An empty folder by the new name (a package's or an app's stray mkdir) doesn't count: it gets the old one's place, and who
// may read it is as it was.
func TestSettingsMoveOverAnEmptyFolder(t *testing.T) {
	h := upgraded(t)
	for _, base := range []string{"config", "state", "cache"} {
		must(t, os.Mkdir(h.OldPath(base, "rimokon"), 0o755))
	}
	h.Person().Run("rimokon", "tv", "host").Want(2, "", stillHas(h, "config", "config.toml, keys"))
	if r := h.Run("rimokon", "settings", "move"); r.Code != 0 || r.Err != "" {
		t.Fatalf("settings move over empty folders: %+v", r)
	}
	for _, base := range []string{"config", "state", "cache"} {
		wantLink(t, h, base+"/beam", "rimokon")
		wantMode(t, h, base+"/rimokon", 0o700)
	}
	wantThere(t, h, true, "config/rimokon/config.toml", "state/rimokon/learned", "cache/rimokon/thumbs/a.jpg")
	h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
}

// home-manager has made the new folder, with the settings linked in. The move brings the keys, and the link stays as it is.
func TestSettingsMoveBringsTheKeys(t *testing.T) {
	h := upgraded(t)
	theKeysAlone(t, h)
	if r := h.Run("rimokon", "settings", "move"); r.Code != 0 || r.Err != "" {
		t.Fatalf("settings move: %+v", r)
	}
	wantText(t, h, "config/rimokon/keys/living.lg-client-key", "a-key")
	wantMode(t, h, "config/rimokon/keys", 0o700)
	wantMode(t, h, "config/rimokon/keys/living.lg-client-key", 0o600)
	wantLink(t, h, "config/rimokon/config.toml", h.OldPath("dotfiles/config.toml"))
	wantLink(t, h, "config/beam", "rimokon")
	h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
}

// A folder that's a link, or whose files are, is another tool's (home-manager, stow): moved, it would be made again by
// the old name. It says what's left to do, and once that's done, everything is there.
func TestSettingsMoveLeavesManagedFolders(t *testing.T) {
	for _, linked := range []string{"the folder", "a file", "a scene"} {
		t.Run(linked, func(t *testing.T) {
			h := upgraded(t)
			switch linked {
			case "the folder":
				must(t, os.MkdirAll(h.OldPath("dotfiles"), 0o700))
				must(t, os.Rename(h.OldPath("config/beam"), h.OldPath("dotfiles/beam")))
				must(t, os.Symlink(h.OldPath("dotfiles/beam"), h.OldPath("config/beam")))
			case "a file":
				file(t, h, "dotfiles/config.toml", twoTVs)
				must(t, os.Remove(h.OldPath("config/beam/config.toml")))
				must(t, os.Symlink(h.OldPath("dotfiles/config.toml"), h.OldPath("config/beam/config.toml")))
			case "a scene":
				file(t, h, "dotfiles/movie", "tv host\n")
				must(t, os.MkdirAll(h.OldPath("config/beam/scenes"), 0o700))
				must(t, os.Symlink("../../../dotfiles/movie", h.OldPath("config/beam/scenes/movie")))
			}
			before, err := os.Lstat(h.OldPath("config/beam"))
			must(t, err)
			for range 2 { // and again: still nothing that it can do
				r := h.Run("rimokon", "settings", "move")
				if r.Code != 1 {
					t.Errorf("settings move: %+v", r)
				}
				mustSay(t, r.Err, h.OldPath("config/beam"), "dotfiles", "make it "+h.OldPath("config/rimokon")+", then run rimokon settings move again")
				after, err := os.Lstat(h.OldPath("config/beam"))
				must(t, err)
				if !os.SameFile(before, after) {
					t.Error("the folder was moved")
				}
				wantThere(t, h, false, "config/rimokon")
				wantThere(t, h, true, "state/rimokon/learned")
				if r := h.Person().Run("rimokon", "tv", "host"); r.Code != 2 || !strings.HasPrefix(r.Err, "rimokon: "+h.OldPath("config/beam")+" still has ") {
					t.Errorf("a command: %+v", r)
				}
			}

			switch linked { // what it says to do
			case "the folder":
				must(t, os.Rename(h.OldPath("config/beam"), h.OldPath("config/rimokon")))
			case "a file":
				must(t, os.Mkdir(h.OldPath("config/rimokon"), 0o700))
				must(t, os.Rename(h.OldPath("config/beam/config.toml"), h.OldPath("config/rimokon/config.toml")))
			case "a scene":
				must(t, os.MkdirAll(h.OldPath("config/rimokon/scenes"), 0o700))
				must(t, os.Rename(h.OldPath("config/beam/scenes/movie"), h.OldPath("config/rimokon/scenes/movie")))
			}
			if r := h.Run("rimokon", "settings", "move"); r.Code != 0 || r.Err != "" {
				t.Errorf("settings move at last: %+v", r)
			}
			wantText(t, h, "config/rimokon/config.toml", twoTVs)
			wantText(t, h, "config/rimokon/keys/living.lg-client-key", "a-key")
			h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
		})
	}
}

// What was learned of a TV has its setting by the old name. In the new folder, where only a person can have put it, that's
// refused, not skipped; and the move changes the names there too.
func TestLearnedNames(t *testing.T) {
	h := home(t, "rimokon").Person()
	file(t, h, "state/rimokon/learned", "# mine\nBEAM_TV_living='dlna 127.0.0.2 mac=02:00:00:00:00:01'\n")
	h.Run("rimokon", "tv", "host").Want(2, "", "rimokon: "+h.OldPath("state/rimokon/learned")+
		":2: BEAM_TV_living is called RIMOKON_TV_living now: rimokon settings move changes the names in this file\n")
	h.Run("rimokon", "settings", "move").Want(0, h.OldPath("state/rimokon/learned")+" has the settings by their new names\n", "")
	wantText(t, h, "state/rimokon/learned", "# mine\nRIMOKON_TV_living='dlna 127.0.0.2 mac=02:00:00:00:00:01'\n")
	h.Run("rimokon", "tv", "host").Want(0, "127.0.0.2\n", "")
	mustSay(t, h.Run("rimokon", "settings", "move").Out, "nothing to move")
}

// One that holds its lock and can't be asked what it's doing may be playing: the folders stay.
func TestSettingsMoveLeavesAServiceItCantReach(t *testing.T) {
	h := upgraded(t)
	must(t, os.MkdirAll(h.OldPath("run/cast"), 0o700))
	unlock, err := runtime.Lock(h.OldPath("run/cast/service.lock"), 0) // as the service holds it
	must(t, err)
	r := h.Run("rimokon", "settings", "move")
	if r.Code != 1 || r.Out != "" {
		t.Errorf("settings move while the cast service runs: %+v", r)
	}
	mustSay(t, r.Err, "cast service", "cast quit")
	wantThere(t, h, false, "config/rimokon", "state/rimokon", "cache/rimokon")
	unlock()
	if r := h.Run("rimokon", "settings", "move"); r.Code != 0 {
		t.Errorf("settings move once it has ended: %+v", r)
	}
}

// The remote's window runs cast watch, and again 2 s after it has ended (Service.qml), which starts
// the service again. With nothing playing, the move ends that service by itself; the window goes on
// after it. (Something of an older version is left here, though nothing that a command stops for.)
func TestSettingsMoveWithTheRemoteOpen(t *testing.T) {
	h := home(t, "rimokon")
	file(t, h, "state/beam/beam.log", "a line\n")
	window := h.Script("while [ ! -e closed ]; do rimokon cast watch >>seen; echo ended >>seen; sleep 2; done")
	seen := func() string { text, _ := os.ReadFile(h.OldPath("seen")); return string(text) }
	t.Cleanup(func() {
		file(t, h, "closed", "")
		h.Run("rimokon", "cast", "quit")
		window.Wait()
	})
	h.Until("the window to have the state", func() bool { return strings.Contains(seen(), `"idle"`) })
	r := h.Run("rimokon", "settings", "move")
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("settings move with the window open: %+v", r)
	}
	h.Until("the window to have the state again", func() bool {
		_, after, ended := strings.Cut(seen(), "ended\n")
		return ended && strings.Contains(after, `"idle"`)
	})
	wantLink(t, h, "state/beam", "rimokon")
	h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
}

// Of two moves at once, the one that waited for the other says there's nothing left to move.
func TestSettingsMoveTwiceAtOnce(t *testing.T) {
	h := upgraded(t)
	must(t, os.MkdirAll(h.OldPath("run/cast"), 0o700))
	unlock, err := runtime.Lock(h.OldPath("run/cast/service.lock"), 0) // both wait here
	must(t, err)
	one, two := h.Program("rimokon", "settings", "move"), h.Program("rimokon", "settings", "move")
	time.Sleep(time.Second)
	if one.Ended() || two.Ended() {
		t.Error("a move didn't wait")
	}
	unlock()
	moved := 0
	for _, r := range []*contract.Result{one.Wait(), two.Wait()} {
		if r.Code != 0 || r.Err != "" {
			t.Errorf("settings move: %+v", r)
		}
		if strings.Contains(r.Out, h.OldPath("config/rimokon")) {
			moved++
		} else if !strings.Contains(r.Out, "nothing to move") {
			t.Errorf("the other move said %q", r.Out)
		}
	}
	if moved != 1 {
		t.Errorf("%d moves say they moved the folders", moved)
	}
}

func TestSettingsMoveUsage(t *testing.T) {
	h := upgraded(t)
	if r := h.Run("rimokon", "settings", "move", "now"); r.Code != 2 {
		t.Errorf("settings move now: %+v", r)
	}
	r := h.Run("rimokon", "settings", "--help")
	mustSay(t, r.Out, "settings move")
	wantThere(t, h, false, "config/rimokon")
}

// ---------- the variables ----------

func TestVariables(t *testing.T) {
	h := home(t, "rimokon").Person()
	file(t, h, "config/rimokon/scenes/hosts", "tv host\n-t living tv host\n")
	const living, bed = "127.0.0.2\n", "127.0.0.3\n"
	for _, c := range []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"it", []string{"RIMOKON_TV=bed"}, []string{"tv", "host"}, bed},
		{"with the name it had beside it", []string{"BEAM_TV=living", "RIMOKON_TV=bed"}, []string{"tv", "host"}, bed},
		{"set to nothing, with the other", []string{"BEAM_TV=bed", "RIMOKON_TV="}, []string{"tv", "host"}, living},
		{"-t over it", []string{"RIMOKON_TV=bed"}, []string{"-t", "living", "tv", "host"}, living},
		// What Rimokon tells the programs it runs isn't undone by the one it was given itself
		{"a scene's lines", []string{"RIMOKON_TV=bed"}, []string{"hosts"}, bed + living},
		{"a scene for another TV", []string{"RIMOKON_TV=bed"}, []string{"-t", "living", "hosts"}, living + living},
	} {
		r := h.With(c.env...).Run("rimokon", c.args...)
		hosts := regexp.MustCompile("(?m)^> .*\n").ReplaceAllString(r.Out, "") // (a scene says each line)
		if r.Code != 0 || hosts != c.want || r.Err != "" {
			t.Errorf("%s: %+v, want %q", c.name, r, c.want)
		}
	}
}

// A variable by the name it had stops every command: with BEAM_TV=bed passed over, the command would go to another TV.
func TestOldVariables(t *testing.T) {
	h := home(t, "rimokon").Person()
	const one = "rimokon: the variable BEAM_TV is called RIMOKON_TV now; set that one instead\n"
	old := h.With("BEAM_TV=bed")
	for _, args := range [][]string{{"tv", "host"}, {"off"}, {"status", "--json"}, {"tvs"}, {"use", "bed"}, {"setup"}, {"scenes"}, {"cast", "stop"}, {"logs"},
		{"nonsense"}, {"--complete", "tvs"}} {
		old.Run("rimokon", args...).Want(2, "", one)
	}
	for _, args := range [][]string{{"--help"}, {"help", "vol"}, {"vol", "--help"}, {"--version"}} {
		if r := old.Run("rimokon", args...); r.Code != 0 || r.Err != "" {
			t.Errorf("%q: %+v", args, r)
		}
	}
	h.With("LGTV_HOST=127.0.0.3", "BEAM_NO_PAIRING=1").Run("rimokon", "off").Want(2, "",
		"rimokon: the variables BEAM_NO_PAIRING, LGTV_HOST are called RIMOKON_NO_PAIRING, RIMOKON_LG_HOST now; set those instead\n")
	h.With("RIMOKON_SONOS=arc").Run("rimokon", "vol", "20").Want(2, "", "rimokon: the variable RIMOKON_SONOS is called RIMOKON_SPEAKER now; set that one instead\n")
	for _, others := range []string{"BEAM_RUNNER=direct", "FIRETV_HOST=127.0.0.3"} { // (the Fire TV came after the renaming)
		h.With(others).Run("rimokon", "tv", "host").Want(0, "127.0.0.2\n", "")
	}
}

// ---------- doctor ----------

// The doctor works whatever is old, and names each with what to do.
func TestDoctorNamesWhatIsOld(t *testing.T) {
	h := upgraded(t).Person()
	old := h.With("BEAM_TV=living", "LGTV_HOST=127.0.0.2")
	r := old.Run("rimokon", "doctor")
	if r.Code == 0 {
		t.Error("the doctor finds nothing wrong")
	}
	mustSay(t, r.Out, h.OldPath("config/beam")+" still has config.toml, keys, and", h.OldPath("state/beam")+" still has learned, and", h.OldPath("cache/beam"),
		"rimokon settings move", "the variables BEAM_TV, LGTV_HOST are called RIMOKON_TV, RIMOKON_LG_HOST now", "set those instead")

	h.Run("rimokon", "settings", "move")
	unit := func(by string) {}
	if goruntime.GOOS == "linux" { // doctor reads systemd's units there alone
		unit = func(by string) {
			file(t, h, "config/systemd/user/devmode.service", "[Service]\nExecStart="+h.OldPath("was", by)+" devmode renew\n")
		}
		unit("beam")
		mustSay(t, h.Run("rimokon", "doctor").Out, "devmode.service runs beam")
	}
	unit("rimokon")
	r = h.With("RIMOKON_TV=living").Run("rimokon", "doctor")
	if strings.Contains(r.Out, "old name") || strings.Contains(r.Out, "RIMOKON_") || strings.Contains(r.Out, "still") {
		t.Errorf("nothing is old here:\n%s", r.Out)
	}
}

// ---------- while other commands run ----------

// Commands that come while the folders move work once they have, and stop before that: no change is lost, and
// none makes a folder of its own.
func TestSettingsMoveWhileOthersWrite(t *testing.T) {
	h := upgraded(t)
	var running []*contract.Process
	var move *contract.Process
	for i := range 12 {
		if i == 6 {
			move = h.Program("rimokon", "settings", "move")
		}
		p := h.Start("use", []string{"living", "bed"}[i%2])
		p.CloseInput()
		running = append(running, p)
	}
	for _, p := range running {
		if r := p.Wait(); r.Code != 0 && (r.Code != 2 || !strings.Contains(r.Err, ": rimokon settings move") || r.Out != "") { // (or learned is there, its names not done yet)
			t.Errorf("%+v", r)
		}
	}
	if r := move.Wait(); r.Code != 0 || r.Err != "" {
		t.Errorf("settings move: %+v", r)
	}
	wantLink(t, h, "config/beam", "rimokon")
	wantLink(t, h, "state/beam", "rimokon")
	wantThere(t, h, true, "config/rimokon/keys/living.lg-client-key", "state/rimokon/learned")
	h.Beam("use", "bed")
	h.Beam("tv", "host").Want(0, "127.0.0.3\n", "")
	if left, _ := filepath.Glob(h.OldPath("config/rimokon/.*")); len(left) > 0 {
		t.Errorf("left behind: %q", left)
	}
}

// A change to the settings that's half made is waited for.
func TestSettingsMoveTakesTheSettingsLock(t *testing.T) {
	h := upgraded(t)
	unlock, err := runtime.Lock(h.OldPath("state/beam/settings.lock"), 0)
	must(t, err)
	p := h.Program("rimokon", "settings", "move")
	time.Sleep(500 * time.Millisecond)
	wantThere(t, h, false, "config/rimokon", "state/rimokon")
	unlock()
	if r := p.Wait(); r.Code != 0 {
		t.Errorf("once it's free: %+v", r)
	}
	wantThere(t, h, true, "config/rimokon", "state/rimokon")
}

// Where there was never a state folder, the move leaves no old name for one.
func TestSettingsMoveLinksNoFolderThatWasNotThere(t *testing.T) {
	h := fresh(t)
	file(t, h, "config/beam/config.toml", twoTVs)
	if r := h.Run("rimokon", "settings", "move"); r.Code != 0 || strings.Contains(r.Out, "already") {
		t.Errorf("settings move: %+v", r)
	}
	wantLink(t, h, "config/beam", "rimokon")
	wantThere(t, h, false, "state/beam", "cache/beam")
}

// No cast can start during the move, though none has run since the boot: the run folder is made
// for the lock.
func TestSettingsMoveKeepsACastFromStarting(t *testing.T) {
	h := upgraded(t)
	const lock = "run/cast/service.lock"
	settings, err := runtime.Lock(h.OldPath("state/beam/settings.lock"), 0) // the move waits here
	must(t, err)
	p := h.Program("rimokon", "settings", "move")
	busy := func() bool {
		if !isThere(h, lock) {
			return false
		}
		unlock, err := runtime.Lock(h.OldPath(lock), 0) // as a service would take it
		if err == nil {
			unlock()
		}
		return err != nil
	}
	held := false
	for end := time.Now().Add(5 * time.Second); !held && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		held = busy()
	}
	settings()
	if r := p.Wait(); r.Code != 0 {
		t.Errorf("settings move: %+v", r)
	}
	if !held {
		t.Error("a cast service could start during the move")
	}
	if busy() {
		t.Error("none can start after it")
	}
}

func TestSettingsMoveMakesNothingWhenThereIsNothingToMove(t *testing.T) {
	h := fresh(t)
	if r := h.Run("rimokon", "settings", "move"); r.Code != 0 || !strings.Contains(r.Out, "nothing to move") {
		t.Errorf("settings move with nothing to move: %+v", r)
	}
	wantThere(t, h, false, "run/cast", "state/rimokon", "state/beam")
}
