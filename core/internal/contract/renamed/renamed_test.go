//go:build linux || darwin

// Package renamed is the contract on Beam's new name, Rimokon: the command has the new name alone, the folders and
// the variables go on working by the old ones, and none of it asks for a TV to be paired again. The
// other suites' homes are an upgraded install's, with the old folders; these make their own.
package renamed

import (
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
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

// fresh is a home with none of Beam's folders, old or new.
func fresh(t *testing.T) *contract.Home {
	t.Helper()
	t.Parallel()
	h := contract.New(t)
	for _, dir := range []string{"config/beam", "state/beam", "cache/beam"} {
		if err := os.Remove(h.Path(dir)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	return h
}

// upgraded is a home from before the rename: settings, a key, state and cache.
func upgraded(t *testing.T) *contract.Home {
	t.Helper()
	h := fresh(t)
	file(t, h, "config/beam/config.toml", twoTVs)
	file(t, h, "config/beam/keys/living.lg-client-key", "a-key")
	file(t, h, "state/beam/learned", "")
	file(t, h, "cache/beam/thumbs/a.jpg", "a picture")
	for _, dir := range []string{"config/beam", "config/beam/keys", "state/beam"} {
		must(t, os.Chmod(h.Path(dir), 0o700))
	}
	return h
}

func file(t *testing.T, h *contract.Home, name, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(h.Path(name)), 0o700))
	h.File(name, text, 0o600)
}

func isThere(h *contract.Home, name string) bool {
	_, err := os.Lstat(h.Path(name))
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
	st, err := os.Lstat(h.Path(name))
	must(t, err)
	if st.Mode().Perm() != mode {
		t.Errorf("%s is %o, want %o", name, st.Mode().Perm(), mode)
	}
}

func wantLink(t *testing.T, h *contract.Home, name, to string) {
	t.Helper()
	if got, err := os.Readlink(h.Path(name)); err != nil || got != to {
		t.Errorf("%s leads to %q (%v), want %q", name, got, err, to)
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
	h := upgraded(t).Person()
	h.Run("rimokon", "tv", "host").Want(0, "127.0.0.2\n", "")
	must(t, os.Remove(h.Path("state/beam/beam.log")))
	must(t, os.Remove(h.Path("bin/beam")))
	for _, name := range []string{"beam", "cast", "dlna", "tv-screen", "beam-core"} {
		must(t, os.Symlink(h.Path("install/bin/rimokon"), h.Path("bin", name)))
		for _, args := range []string{"", "--help", "version", "stop"} {
			h.Script(name+" "+args).Wait().Want(127, "", name+": this is Rimokon, and its command is rimokon (see: rimokon --help)\n")
		}
	}
	wantThere(t, h, false, "state/beam/beam.log", "state/cast", "run/cast", "run/tv-screen")
}

// ---------- the folders ----------

func TestFreshInstallUsesTheNewNames(t *testing.T) {
	h := fresh(t)
	h.Beam("setup", "--help")
	h.Beam("status")
	wantThere(t, h, true, "state/rimokon")
	wantThere(t, h, false, "state/beam", "config/beam", "cache/beam")
}

// Each folder goes by its own: what one is called says nothing of the others.
func TestFolders(t *testing.T) {
	const inOld, inNew = "127.0.0.2\n", "127.0.0.3\n"
	conf := func(host string) string {
		return "default = 'den'\n[tv.den]\nkind = 'dlna'\nhost = '" + strings.TrimSpace(host) + "'\n"
	}
	for _, c := range []struct {
		name       string
		old, new   bool // the settings folder
		state      string
		host, logs string
	}{
		{"old settings and state", true, false, "beam", inOld, "state/beam/beam.log"},
		{"old settings, no state", true, false, "", inOld, "state/rimokon/beam.log"},
		{"new settings, old state", false, true, "beam", inNew, "state/beam/beam.log"},
		{"both", true, true, "rimokon", inNew, "state/rimokon/beam.log"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := fresh(t)
			if c.old {
				file(t, h, "config/beam/config.toml", conf(inOld))
			}
			if c.new {
				file(t, h, "config/rimokon/config.toml", conf(inNew))
			}
			if c.state != "" {
				must(t, os.MkdirAll(h.Path("state", c.state), 0o700))
			}
			h.Beam("tv", "host").Want(0, c.host, "")
			wantThere(t, h, true, c.logs)
			wantThere(t, h, c.old, "config/beam")
			wantThere(t, h, c.new, "config/rimokon")
			if filepath.Dir(c.logs) != "state/beam" {
				wantThere(t, h, false, "state/beam")
			} else {
				wantThere(t, h, false, "state/rimokon")
			}
		})
	}
}

// ---------- settings move ----------

// An empty folder by the new name (a package's or an app's stray mkdir) hides nothing: the old
// one is used until something is in the new one. `settings move` moves over an empty one.
func TestAnEmptyNewFolder(t *testing.T) {
	for _, base := range []string{"config", "state", "cache"} {
		t.Run(base, func(t *testing.T) {
			h := upgraded(t)
			must(t, os.Mkdir(h.Path(base, "rimokon"), 0o755))
			h.Beam("tvs").WantMatch(0, "(?s).*living.*bed.*", "")
			h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
			wantThere(t, h, true, "state/beam/beam.log")
			mustSay(t, h.Run("rimokon", "doctor").Out, h.Path(base, "beam")+" still has the old name, and works")
			if in, err := os.ReadDir(h.Path(base, "rimokon")); err != nil || len(in) > 0 {
				t.Errorf("in the empty folder now: %v, %v", in, err)
			}

			if r := h.Run("rimokon", "settings", "move"); r.Code != 0 || r.Err != "" {
				t.Fatalf("settings move over an empty folder: %+v", r)
			}
			wantThere(t, h, true, "config/rimokon/config.toml", "state/rimokon/learned", "cache/rimokon/thumbs/a.jpg")
			wantLink(t, h, base+"/beam", "rimokon")
			if base != "cache" {
				wantMode(t, h, base+"/rimokon", 0o700) // the old folder's, not the empty one's
			}
			h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
		})
	}
}

// With one file in it, it's the one used, and nothing replaces it.
func TestANewFolderWithAFile(t *testing.T) {
	for base, use := range map[string]func(h *contract.Home){
		"config": func(h *contract.Home) { h.Beam("tv", "host").Want(0, "127.0.0.9\n", "") },
		"state": func(h *contract.Home) {
			h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
			wantThere(t, h, true, "state/rimokon/beam.log")
			wantThere(t, h, false, "state/beam/beam.log")
		},
		"cache": func(h *contract.Home) { h.Beam("tv", "host").Want(0, "127.0.0.2\n", "") },
	} {
		t.Run(base, func(t *testing.T) {
			h := upgraded(t)
			mine := map[string]string{"config": "config.toml", "state": ".mine", "cache": ".mine"}[base]
			const text = "default = 'mine'\n[tv.mine]\nkind = 'dlna'\nhost = '127.0.0.9'\n"
			file(t, h, filepath.Join(base, "rimokon", mine), text)
			use(h)
			both := "both " + h.Path(base, "beam") + " and " + h.Path(base, "rimokon") + " are there"
			mustSay(t, h.Run("rimokon", "doctor").Out, both)
			r := h.Run("rimokon", "settings", "move")
			if r.Code != 1 {
				t.Errorf("settings move: %+v", r)
			}
			mustSay(t, r.Err, both)
			if got, err := os.ReadFile(h.Path(base, "rimokon", mine)); err != nil || string(got) != text {
				t.Errorf("the file: %q, %v", got, err)
			}
			wantThere(t, h, true, map[string]string{"config": "config/beam/config.toml", "state": "state/beam/learned", "cache": "cache/beam/thumbs/a.jpg"}[base])
		})
	}
}

// What `explain` and `cast --plan` say is the same by either name of the folders; and they only look.
func TestPlansByEitherName(t *testing.T) {
	h := upgraded(t).Person()
	file(t, h, "film.mp4", "not a film")
	var was []*contract.Result
	plans := [][]string{{"explain", "--json", "vol", "5"}, {"living", "explain", "off"}, {"explain", "cast", "x"},
		{"cast", "--plan", h.Path("film.mp4")}, {"explain", "--help"}}
	for _, args := range plans {
		was = append(was, h.Run("rimokon", args...))
		wantThere(t, h, false, "config/rimokon", "state/rimokon", "cache/rimokon")
	}
	if r := h.Run("rimokon", "settings", "move"); r.Code != 0 {
		t.Fatalf("settings move: %+v", r)
	}
	for i, args := range plans {
		if now := h.Run("rimokon", args...); now.Out != was[i].Out || now.Code != was[i].Code {
			t.Errorf("%q once the folders have moved: %+v, before %+v", args, now, was[i])
		}
	}
}

func TestSettingsMove(t *testing.T) {
	h := upgraded(t)
	r := h.Run("rimokon", "settings", "move")
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("settings move: %+v", r)
	}
	for _, base := range []string{"config", "state", "cache"} {
		mustSay(t, r.Out, h.Path(base, "rimokon"))
		wantLink(t, h, base+"/beam", "rimokon") // for a program of before, still running
	}
	wantMode(t, h, "config/rimokon", 0o700)
	wantMode(t, h, "config/rimokon/keys", 0o700)
	wantMode(t, h, "config/rimokon/config.toml", 0o600)
	wantMode(t, h, "config/rimokon/keys/living.lg-client-key", 0o600)
	wantThere(t, h, true, "cache/rimokon/thumbs/a.jpg")
	h.Beam("use", "bed").Want(0, "commands now go to bed\n", "")
	h.Beam("tv", "host").Want(0, "127.0.0.3\n", "")

	again := h.Run("rimokon", "settings", "move")
	if again.Code != 0 || again.Err != "" {
		t.Errorf("settings move, again: %+v", again)
	}
	mustSay(t, again.Out, "nothing to move")
}

// Stopped between the rename and the link, where the file system can't swap: the old name is
// missing. Asked again, it's made. No other command makes it.
func TestSettingsMoveMakesTheMissingLink(t *testing.T) {
	h := upgraded(t)
	must(t, os.Rename(h.Path("config/beam"), h.Path("config/rimokon")))
	h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
	h.Run("rimokon", "doctor")
	h.Beam("use", "bed").Want(0, "commands now go to bed\n", "")
	wantThere(t, h, false, "config/beam")
	r := h.Run("rimokon", "settings", "move")
	if r.Code != 0 || r.Err != "" {
		t.Fatalf("settings move: %+v", r)
	}
	mustSay(t, r.Out, h.Path("config/rimokon")+" already has the new name", h.Path("config/beam"))
	wantThere(t, h, true, "config/rimokon/config.toml", "state/rimokon/learned", "cache/rimokon/thumbs/a.jpg")
	for _, base := range []string{"config", "state", "cache"} {
		wantLink(t, h, base+"/beam", "rimokon")
	}
	h.Before().Beam("tv", "host").Want(0, "127.0.0.3\n", "")
	mustSay(t, h.Run("rimokon", "settings", "move").Out, "nothing to move")
}

func TestSettingsMoveNeverOverwrites(t *testing.T) {
	h := upgraded(t)
	file(t, h, "config/rimokon/config.toml", "# mine\n")
	r := h.Run("rimokon", "settings", "move")
	if r.Code != 1 {
		t.Errorf("settings move with both there: %+v", r)
	}
	mustSay(t, r.Err, h.Path("config/beam"), h.Path("config/rimokon"), "both")
	for name, want := range map[string]string{"config/beam/config.toml": twoTVs, "config/rimokon/config.toml": "# mine\n"} {
		if got, err := os.ReadFile(h.Path(name)); err != nil || string(got) != want {
			t.Errorf("%s: %q (%v)", name, got, err)
		}
	}
	wantThere(t, h, true, "state/rimokon/learned") // the others are moved all the same
}

// A folder that's a link, or whose files are, is another tool's (home-manager, stow): moved, it
// would be made again under the old name.
func TestSettingsMoveLeavesManagedFolders(t *testing.T) {
	for _, linked := range []string{"the folder", "a file", "a scene"} {
		t.Run(linked, func(t *testing.T) {
			h := upgraded(t)
			switch linked {
			case "the folder":
				must(t, os.MkdirAll(h.Path("dotfiles"), 0o700))
				must(t, os.Rename(h.Path("config/beam"), h.Path("dotfiles/beam")))
				must(t, os.Symlink(h.Path("dotfiles/beam"), h.Path("config/beam")))
			case "a file":
				file(t, h, "dotfiles/config.toml", twoTVs)
				must(t, os.Remove(h.Path("config/beam/config.toml")))
				must(t, os.Symlink(h.Path("dotfiles/config.toml"), h.Path("config/beam/config.toml")))
			case "a scene":
				file(t, h, "dotfiles/movie", "tv host\n")
				must(t, os.MkdirAll(h.Path("config/beam/scenes"), 0o700))
				must(t, os.Symlink("../../../dotfiles/movie", h.Path("config/beam/scenes/movie")))
			}
			before, err := os.Lstat(h.Path("config/beam"))
			must(t, err)
			r := h.Run("rimokon", "settings", "move")
			if r.Code != 1 {
				t.Errorf("settings move: %+v", r)
			}
			mustSay(t, r.Err, h.Path("config/beam"), h.Path("config/rimokon"), "dotfiles")
			after, err := os.Lstat(h.Path("config/beam"))
			must(t, err)
			if !os.SameFile(before, after) {
				t.Error("the folder was moved")
			}
			wantThere(t, h, false, "config/rimokon")
			wantThere(t, h, true, "state/rimokon/learned")
			h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
		})
	}
}

// Someone goes back to the Beam of before once the folders have moved: it reads and writes the
// same settings, keys and state by the old name, and this one sees what it wrote.
func TestSettingsMoveThenTheOldName(t *testing.T) {
	h := upgraded(t)
	before := h.Before()
	before.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
	if r := h.Run("rimokon", "settings", "move"); r.Code != 0 {
		t.Fatalf("settings move: %+v", r)
	}
	before.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
	before.Beam("use", "bed").Want(0, "commands now go to bed\n", "")
	h.Beam("tv", "host").Want(0, "127.0.0.3\n", "")
	h.Beam("use", "living").Want(0, "commands now go to living\n", "")
	before.Beam("tv", "host").Want(0, "127.0.0.2\n", "")

	// A file it makes new, and one it replaces, are where the new name has them
	file(t, h, "config/beam/keys/bed.lg-client-key", "another")
	file(t, h, "config/beam/keys/living.lg-client-key", "a-newer-key")
	for name, want := range map[string]string{"bed": "another", "living": "a-newer-key"} {
		got, err := os.ReadFile(h.Path("config/rimokon/keys", name+".lg-client-key"))
		if err != nil || string(got) != want {
			t.Errorf("%s's key by the new name: %q, %v", name, got, err)
		}
	}
	for _, base := range []string{"config", "state", "cache"} {
		wantLink(t, h, base+"/beam", "rimokon") // still: nothing put a folder in its place
	}
}

// home-manager links the settings folder alone; state and cache are ordinary folders. Those two
// move, the settings stay, and everything goes on through both names.
func TestSettingsMoveWithOnlyTheSettingsLinked(t *testing.T) {
	h := upgraded(t)
	must(t, os.MkdirAll(h.Path("dotfiles"), 0o700))
	must(t, os.Rename(h.Path("config/beam"), h.Path("dotfiles/beam")))
	must(t, os.Symlink(h.Path("dotfiles/beam"), h.Path("config/beam")))
	before := h.Before()
	for range 2 { // and again: still nothing to do about the settings
		r := h.Run("rimokon", "settings", "move")
		if r.Code != 1 {
			t.Errorf("settings move: %+v", r)
		}
		mustSay(t, r.Err, h.Path("config/beam"), "dotfiles")
		wantLink(t, h, "config/beam", h.Path("dotfiles/beam"))
		wantLink(t, h, "state/beam", "rimokon")
		wantLink(t, h, "cache/beam", "rimokon")
		wantThere(t, h, false, "config/rimokon")
		wantThere(t, h, true, "state/rimokon/learned", "cache/rimokon/thumbs/a.jpg")
	}
	h.Beam("use", "bed").Want(0, "commands now go to bed\n", "")
	before.Beam("tv", "host").Want(0, "127.0.0.3\n", "")
	before.Beam("use", "living").Want(0, "commands now go to living\n", "")
	h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
	text, err := os.ReadFile(h.Path("dotfiles/beam/config.toml"))
	must(t, err)
	mustSay(t, string(text), "living")
	wantLink(t, h, "config/beam", h.Path("dotfiles/beam"))
	wantThere(t, h, false, "config/rimokon")
}

// One that holds its lock and can't be asked what it's doing may be playing: the folders stay.
func TestSettingsMoveLeavesAServiceItCantReach(t *testing.T) {
	h := upgraded(t)
	must(t, os.MkdirAll(h.Path("run/cast"), 0o700))
	unlock, err := runtime.Lock(h.Path("run/cast/service.lock"), 0) // as the service holds it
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
// after it, and no folder by the old name is made again.
func TestSettingsMoveWithTheRemoteOpen(t *testing.T) {
	h := upgraded(t)
	window := h.Script("while [ ! -e closed ]; do rimokon cast watch >>seen; echo ended >>seen; sleep 2; done")
	seen := func() string { text, _ := os.ReadFile(h.Path("seen")); return string(text) }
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
	for _, dir := range []string{"config", "state", "cache"} {
		wantLink(t, h, dir+"/beam", "rimokon")
	}
	wantThere(t, h, true, "config/rimokon/keys/living.lg-client-key", "state/rimokon/learned", "cache/rimokon/thumbs/a.jpg")
	h.Beam("tv", "host").Want(0, "127.0.0.2\n", "")
}

// Of two moves at once, the one that waited for the other says there's nothing left to move.
func TestSettingsMoveTwiceAtOnce(t *testing.T) {
	h := upgraded(t)
	must(t, os.MkdirAll(h.Path("run/cast"), 0o700))
	unlock, err := runtime.Lock(h.Path("run/cast/service.lock"), 0) // both wait here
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
		if strings.Contains(r.Out, h.Path("config/rimokon")) {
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
	h := upgraded(t).Person()
	file(t, h, "config/beam/scenes/hosts", "tv host\n-t living tv host\n")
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
		// What Beam tells the programs it runs isn't undone by the one it was given itself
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
	h := upgraded(t).Person()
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
	// One of another program's, and one of a unit's that v0.13.0 made
	h.With("BEAM_RUNNER=direct").Run("rimokon", "tv", "host").Want(0, "127.0.0.2\n", "")
	if r := old.Run("rimokon", "--sleep-timer", "fire", "living", "none"); strings.Contains(r.Err, "BEAM_TV") {
		t.Errorf("a timer: %+v", r)
	}
	wantThere(t, h, false, "config/rimokon", "state/rimokon", "cache/rimokon")
}

// ---------- doctor ----------

func TestDoctorNamesWhatIsOld(t *testing.T) {
	h := upgraded(t).Person()
	unit := func(by string) {}
	if goruntime.GOOS == "linux" { // doctor reads systemd's units there alone
		unit = func(by string) {
			file(t, h, "config/systemd/user/devmode.service", "[Service]\nExecStart="+h.Path("was", by)+" devmode renew\n")
		}
	}
	unit("beam")
	r := h.With("BEAM_TV=living", "LGTV_HOST=127.0.0.2").Run("rimokon", "doctor")
	mustSay(t, r.Out, h.Path("config/beam"), h.Path("state/beam"), h.Path("cache/beam"), "rimokon settings move",
		"the variables BEAM_TV, LGTV_HOST are called RIMOKON_TV, RIMOKON_LG_HOST now", "set those instead")
	if goruntime.GOOS == "linux" {
		mustSay(t, r.Out, "devmode.service runs beam")
	}

	h.Run("rimokon", "settings", "move")
	unit("rimokon")
	r = h.With("RIMOKON_TV=living").Run("rimokon", "doctor")
	if strings.Contains(r.Out, "old name") || strings.Contains(r.Out, "RIMOKON_") {
		t.Errorf("nothing is old here:\n%s", r.Out)
	}
}

func TestDoctorSaysBothFoldersAreThere(t *testing.T) {
	h := upgraded(t)
	file(t, h, "config/rimokon/config.toml", twoTVs)
	r := h.Run("rimokon", "doctor")
	mustSay(t, r.Out, "both "+h.Path("config/beam")+" and "+h.Path("config/rimokon")+" are there")
}

// ---------- while other commands run ----------

// Commands that change the settings while they're moved wait for the same lock, before and
// after: no change is lost, and none makes the old folder again.
func TestSettingsMoveWhileOthersWrite(t *testing.T) {
	h := upgraded(t)
	var running []*contract.Process
	for i := range 12 {
		if i == 6 {
			running = append(running, h.Program("rimokon", "settings", "move"))
		}
		p := h.Start("use", []string{"living", "bed"}[i%2])
		p.CloseInput()
		running = append(running, p)
	}
	for _, p := range running {
		if r := p.Wait(); r.Code != 0 {
			t.Errorf("%+v", r)
		}
	}
	wantLink(t, h, "config/beam", "rimokon")
	wantLink(t, h, "state/beam", "rimokon")
	h.Beam("use", "bed")
	h.Beam("tv", "host").Want(0, "127.0.0.3\n", "")
	if left, _ := filepath.Glob(h.Path("config/rimokon/.*")); len(left) > 0 {
		t.Errorf("left behind: %q", left)
	}
}

// A change to the settings that's half made is waited for.
func TestSettingsMoveTakesTheSettingsLock(t *testing.T) {
	h := upgraded(t)
	unlock, err := runtime.Lock(h.Path("state/beam/settings.lock"), 0)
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
	settings, err := runtime.Lock(h.Path("state/beam/settings.lock"), 0) // the move waits here
	must(t, err)
	p := h.Program("rimokon", "settings", "move")
	busy := func() bool {
		if !isThere(h, lock) {
			return false
		}
		unlock, err := runtime.Lock(h.Path(lock), 0) // as a service would take it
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
