package config

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func movable(t *testing.T) (config string) {
	t.Helper()
	root := t.TempDir()
	for variable, dir := range map[string]string{"XDG_CONFIG_HOME": "config", "XDG_STATE_HOME": "state", "XDG_CACHE_HOME": "cache"} {
		t.Setenv(variable, filepath.Join(root, dir))
	}
	config = filepath.Join(root, "config")
	if err := os.MkdirAll(filepath.Join(config, "beam"), 0o700); err != nil {
		t.Fatal(err)
	}
	return config
}

// An older Beam that was running makes its folder again, just as it was moved from under it.
func TestMoveFoldersSaysWhenTheOldOneIsBack(t *testing.T) {
	base := movable(t)
	if err := os.WriteFile(filepath.Join(base, "beam", "config.toml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	swap := exchange
	t.Cleanup(func() { exchange = swap })
	exchange = func(string, string) error { return syscall.ENOSYS }
	real := rename
	t.Cleanup(func() { rename = real })
	rename = func(from, to string) error {
		if err := real(from, to); err != nil {
			return err
		}
		return os.Mkdir(from, 0o700)
	}
	left, err := MoveFolders(&bytes.Buffer{})
	if err != nil || len(left) != 1 || !strings.Contains(left[0].Error(), filepath.Join(base, "beam")+" again") {
		t.Errorf("left %v, %v", left, err)
	}
	if !there(filepath.Join(ConfigDir(), "config.toml")) {
		t.Error("the settings aren't in the new one")
	}
}

// Whoever looks for the folder while it's moved finds it, by the old name too: a Beam from
// before the rename, still running, never finds none and makes its own.
func TestMoveFoldersNeverLosesTheOldName(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, dir := range []string{a, b} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := exchange(a, b); err != nil {
		if os.Getenv("CI") != "" || os.Getenv("RIMOKON_CONTRACT_STRICT") != "" {
			t.Fatalf("two folders can't be swapped: %v", err)
		}
		t.Skipf("two folders can't be swapped here: %v", err) // a package's build, on any file system
	}
	for range 200 {
		before := filepath.Join(movable(t), "beam")
		file := filepath.Join(before, "config.toml")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		looking, stop, missing := make(chan struct{}), make(chan struct{}), make(chan int)
		go func() {
			for n, first := 0, true; ; first = false {
				if _, err := os.Stat(file); err != nil {
					n++
				}
				if first {
					close(looking)
				}
				select {
				case <-stop:
					missing <- n
					return
				default:
				}
			}
		}()
		<-looking
		left, err := MoveFolders(&bytes.Buffer{})
		close(stop)
		if n := <-missing; n > 0 {
			t.Fatalf("the old name led nowhere %d times", n)
		}
		if err != nil || len(left) > 0 {
			t.Fatalf("left %v, %v", left, err)
		}
		if to, err := os.Readlink(before); err != nil || to != "rimokon" {
			t.Fatalf("the old name leads to %q (%v)", to, err)
		}
	}
}

// Stopped just before the swap, it's as if it hadn't begun, and running it again does it.
func TestMoveFoldersAfterStoppingBeforeTheSwap(t *testing.T) {
	base := movable(t)
	before, now := filepath.Join(base, "beam"), filepath.Join(base, "rimokon")
	if err := os.Symlink("rimokon", now); err != nil {
		t.Fatal(err)
	}
	if left, err := MoveFolders(&bytes.Buffer{}); err != nil || len(left) > 0 {
		t.Fatalf("left %v, %v", left, err)
	}
	if st, err := os.Lstat(now); err != nil || !st.IsDir() {
		t.Errorf("the new folder: %v, %v", st, err)
	}
	if to, _ := os.Readlink(before); to != "rimokon" {
		t.Errorf("the old name leads to %q", to)
	}
}

// Where the file system can't swap them, it's moved and the link made after.
func TestMoveFoldersWithoutASwap(t *testing.T) {
	base := movable(t)
	real := exchange
	t.Cleanup(func() { exchange = real })
	exchange = func(string, string) error { return syscall.EINVAL }
	if left, err := MoveFolders(&bytes.Buffer{}); err != nil || len(left) > 0 {
		t.Fatalf("left %v, %v", left, err)
	}
	if st, err := os.Lstat(filepath.Join(base, "rimokon")); err != nil || !st.IsDir() {
		t.Errorf("the new folder: %v, %v", st, err)
	}
	if to, _ := os.Readlink(filepath.Join(base, "beam")); to != "rimokon" {
		t.Errorf("the old name leads to %q", to)
	}
}

// A link that stays in the folder is no other tool's.
func TestMoveFoldersFollowsLinksWithin(t *testing.T) {
	base := movable(t)
	scenes := filepath.Join(base, "beam", "scenes")
	if err := os.Mkdir(scenes, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenes, "movie"), []byte("tv on\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"film": "movie", "cinema": filepath.Join(scenes, "movie")} {
		if err := os.Symlink(to, filepath.Join(scenes, name)); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := MoveFolders(&bytes.Buffer{}); err != nil || len(left) > 0 {
		t.Fatalf("left %v, %v", left, err)
	}
	for _, name := range []string{"film", "cinema"} {
		if text, err := os.ReadFile(filepath.Join(base, "rimokon", "scenes", name)); err != nil || string(text) != "tv on\n" {
			t.Errorf("%s: %q (%v)", name, text, err)
		}
	}
}

func TestEnvironmentTableTakesTheNewNames(t *testing.T) {
	d, err := parseTOML("config.toml", "[environment]\nRIMOKON_DEBUG = \"new\"\nRIMOKON_SONOS_PORT = \"1\"\nRIMOKON_LG_DEBUG = \"2\"\nDEBUG = \"mine\"\n")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"BEAM_DEBUG": "new", "BEAM_SONOS_PORT": "1", "LGTV_DEBUG": "2", "DEBUG": "mine"} {
		if got := d.Value(key); got != want {
			t.Errorf("%s is %q, want %q", key, got, want)
		}
	}
	if d.Has("RIMOKON_DEBUG") {
		t.Error("RIMOKON_DEBUG is kept too: it would win in the programs rimokon runs")
	}
	for _, key := range []string{"RIMOKON_SCENES", "RIMOKON_TV", "RIMOKON_TEST_X", "BEAM_SCENES", "BEAM_DEBUG", "BEAM_WHATEVER", "LGTV_DEBUG"} {
		if _, err := parseTOML("config.toml", "[environment]\n"+key+" = \"x\"\n"); err == nil {
			t.Errorf("%s was taken", key)
		}
	}
}

// An empty folder by the new name was seen, and something is put in it before it's removed: it
// stays, whole, and so does the old one. (toNew then brings what's in that one.)
func TestMoveFoldersOverOneThatFillsUp(t *testing.T) {
	base := movable(t)
	o := oldFolder{what: "settings", before: filepath.Join(base, "beam"), now: filepath.Join(base, "rimokon")}
	mine := filepath.Join(o.now, "mine")
	if err := os.Mkdir(o.now, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if moved, err := o.move(); moved || err == nil {
		t.Errorf("moved %v, %v", moved, err)
	}
	if text, err := os.ReadFile(mine); err != nil || string(text) != "mine" {
		t.Errorf("the file: %q, %v", text, err)
	}
	if st, err := os.Lstat(o.before); err != nil || !st.IsDir() {
		t.Errorf("the old folder: %v, %v", st, err)
	}
}

// Two of the folders may be in the same place: that one is moved, and named, once.
func TestMoveFoldersInOnePlace(t *testing.T) {
	for _, by := range []string{"path", "link"} {
		t.Run(by, func(t *testing.T) {
			base := movable(t)
			if err := os.WriteFile(filepath.Join(base, "beam", "config.toml"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			state := base
			if by == "link" {
				state = filepath.Join(filepath.Dir(base), "same")
				if err := os.Symlink(base, state); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("XDG_STATE_HOME", state)
			if said := OldFolders(); len(said) != 1 {
				t.Errorf("doctor names %d: %v", len(said), said)
			}
			var out bytes.Buffer
			left, err := MoveFolders(&out)
			if err != nil || len(left) > 0 || strings.Count(out.String(), "moved ") != 1 {
				t.Errorf("said %q, left %v, %v", out.String(), left, err)
			}
			if to, err := os.Readlink(filepath.Join(base, "beam")); to != "rimokon" {
				t.Errorf("the old name leads to %q (%v)", to, err)
			}
		})
	}
}

// trees is a home with these files, each with its own name in it, under config, state and cache. One that ends with
// / is an empty folder, and "a -> b" a link.
func trees(t *testing.T, files ...string) (root string) {
	t.Helper()
	root = t.TempDir()
	for variable, dir := range map[string]string{"XDG_CONFIG_HOME": "config", "XDG_STATE_HOME": "state", "XDG_CACHE_HOME": "cache"} {
		t.Setenv(variable, filepath.Join(root, dir))
	}
	for _, name := range files {
		name, to, link := strings.Cut(name, " -> ")
		path := filepath.Join(root, name)
		err := os.MkdirAll(filepath.Dir(path), 0o700)
		switch {
		case err != nil:
		case link:
			err = os.Symlink(strings.Replace(to, "ROOT", root, 1), path)
		case strings.HasSuffix(name, "/"):
			err = os.MkdirAll(path, 0o700)
		default:
			err = os.WriteFile(path, []byte(name), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// tree is every file and empty folder under root, as trees takes them: "x: y" for a file x with y's name in it.
func tree(t *testing.T, root string) (files []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		name := strings.TrimPrefix(path, root+"/")
		switch {
		case err != nil || path == root:
		case e.Type()&os.ModeSymlink != 0:
			to, _ := os.Readlink(path)
			files = append(files, name+" -> "+strings.Replace(to, root, "ROOT", 1))
		case e.IsDir():
			if in, _ := os.ReadDir(path); len(in) == 0 {
				files = append(files, name+"/")
			}
		default:
			text, _ := os.ReadFile(path)
			if string(text) != name {
				name += ": " + string(text)
			}
			files = append(files, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A command stops while something of yours is only in a folder by the old name, and for nothing else.
func TestLeftBehind(t *testing.T) {
	for name, c := range map[string]struct {
		files []string
		has   string // what's named as left in the old one: "" for no stop
	}{
		"nothing":                         {nil, ""},
		"a new setup":                     {[]string{"config/rimokon/config.toml", "state/rimokon/learned"}, ""},
		"the old settings":                {[]string{"config/beam/config.toml", "config/beam/keys/den.lg-client-key"}, "config/beam still has config.toml, keys,"},
		"the old state":                   {[]string{"config/rimokon/config.toml", "state/beam/learned"}, "state/beam still has learned,"},
		"a phone's token":                 {[]string{"state/beam/web-token"}, "state/beam still has web-token,"},
		"scenes alone":                    {[]string{"config/beam/scenes/movie"}, "config/beam still has scenes,"},
		"home-manager's trap":             {[]string{"dotfiles/config.toml", "config/rimokon/config.toml -> ROOT/dotfiles/config.toml", "config/beam/keys/den.lg-client-key"}, "config/beam still has keys,"},
		"an empty folder for the keys":    {[]string{"config/rimokon/config.toml", "config/rimokon/keys/", "config/beam/keys/den.lg-client-key"}, "config/beam still has keys,"},
		"no keys to miss":                 {[]string{"config/rimokon/config.toml", "config/beam/keys/"}, ""},
		"the keys are in both":            {[]string{"config/rimokon/config.toml", "config/rimokon/keys/a", "config/beam/config.toml", "config/beam/keys/b"}, ""},
		"an empty new folder":             {[]string{"config/rimokon/", "config/beam/config.toml"}, "config/beam still has config.toml,"},
		"the settings of v0.10, old name": {[]string{"config/beam/config"}, "config/beam still has config,"},
		"their backup":                    {[]string{"config/rimokon/config.toml", "config/beam/config"}, ""},
		"a dotfiles folder":               {[]string{"dotfiles/beam/config.toml", "config/beam -> ROOT/dotfiles/beam"}, "config/beam still has config.toml,"},
		"moved":                           {[]string{"config/rimokon/config.toml", "config/beam -> rimokon", "state/beam -> rimokon"}, ""},
		"only a log":                      {[]string{"state/beam/beam.log", "state/beam/settings.lock"}, ""},
		"only pictures":                   {[]string{"cache/beam/thumbs/a.jpg"}, ""},
		"an empty old folder":             {[]string{"config/beam/", "state/beam/"}, ""},
		"another program's":               {[]string{"config/beam/profile.erl"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := trees(t, c.files...)
			before := tree(t, root)
			left := LeftBehind()
			switch {
			case c.has == "" && left != nil:
				t.Errorf("stops: %+v", left)
			case c.has != "" && (left == nil || left.Setup || !strings.HasPrefix(left.What, filepath.Join(root, c.has)) || !strings.Contains(left.Do, "rimokon settings move")):
				t.Errorf("%+v, want one that begins %q", left, filepath.Join(root, c.has))
			}
			stops := false
			for _, f := range OldFolders() {
				stops = stops || f.Stops
			}
			if stops != (c.has != "") {
				t.Errorf("doctor: %+v", OldFolders())
			}
			if now := tree(t, root); !slices.Equal(now, before) {
				t.Errorf("looking changed it: %q", now)
			}
		})
	}
}

// Whatever was there, after the move nothing of yours is in the old folder alone, and nothing is written over.
func TestMoveFoldersBringsWhatsMissing(t *testing.T) {
	for name, c := range map[string]struct {
		files, want []string
		left        string // what stays by hand
	}{
		"home-manager's trap": {
			[]string{"config/beam/keys/den.lg-client-key", "config/rimokon/config.toml -> ROOT/dotfiles/config.toml", "dotfiles/config.toml"},
			[]string{"config/beam -> rimokon", "config/rimokon/config.toml -> ROOT/dotfiles/config.toml", "config/rimokon/keys/den.lg-client-key: config/beam/keys/den.lg-client-key", "dotfiles/config.toml"}, ""},
		"before home-manager has the new name": {
			[]string{"config/beam/config.toml -> ROOT/dotfiles/config.toml", "config/beam/keys/den.lg-client-key", "dotfiles/config.toml"},
			[]string{"config/beam/config.toml -> ROOT/dotfiles/config.toml", "config/beam/keys/den.lg-client-key", "dotfiles/config.toml"}, "make it "},
		"both": {
			[]string{"config/beam/config.toml", "config/beam/keys/a", "config/beam/keys/b", "config/beam/scenes/movie", "config/rimokon/config.toml", "config/rimokon/keys/b"},
			[]string{"config/beam/config.toml", "config/beam/keys/b", "config/rimokon/config.toml", "config/rimokon/keys/a: config/beam/keys/a", "config/rimokon/keys/b",
				"config/rimokon/scenes/movie: config/beam/scenes/movie"}, "still has config.toml, keys/b,"},
		"links among them": {
			[]string{"config/beam/scenes/film -> ROOT/dotfiles/film", "config/beam/scenes/movie", "config/rimokon/config.toml", "dotfiles/film"},
			[]string{"config/beam/scenes/film -> ROOT/dotfiles/film", "config/rimokon/config.toml", "config/rimokon/scenes/movie: config/beam/scenes/movie", "dotfiles/film"}, "still has scenes/film,"},
		"a dotfiles folder, and a new one": {
			[]string{"config/beam -> ROOT/dotfiles/beam", "config/rimokon/config.toml", "dotfiles/beam/keys/a"},
			[]string{"config/beam -> ROOT/dotfiles/beam", "config/rimokon/config.toml", "dotfiles/beam/keys/a"}, "make it "},
		"the log and the lock": {
			[]string{"state/beam/beam.log", "state/beam/beam.log.1", "state/beam/learned", "state/beam/settings.lock", "state/rimokon/web-token"},
			[]string{"state/beam -> rimokon", "state/rimokon/learned: state/beam/learned", "state/rimokon/rimokon.log: state/beam/beam.log",
				"state/rimokon/rimokon.log.1: state/beam/beam.log.1", "state/rimokon/settings.lock", "state/rimokon/web-token"}, ""},
		"the touchpad's speed, of the widget of v0.12": {
			[]string{"state/beam/learned", "state/eyad-beam-remote.json"},
			[]string{"state/beam -> rimokon", "state/rimokon/learned: state/beam/learned", "state/rimokon/remote.json: state/eyad-beam-remote.json"}, ""},
		"a log by the new name": {
			[]string{"state/beam/beam.log", "state/rimokon/rimokon.log"},
			[]string{"state/beam -> rimokon", "state/rimokon/beam.log: state/beam/beam.log", "state/rimokon/rimokon.log", "state/rimokon/settings.lock"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := trees(t, c.files...)
			for range 2 { // and again: there's nothing more to do
				var said []string
				left, err := MoveFolders(&bytes.Buffer{})
				for _, why := range left {
					said = append(said, why.Error())
				}
				if err != nil || (c.left == "") != (len(said) == 0) || !strings.Contains(strings.Join(said, "\n"), c.left) {
					t.Errorf("left %q, %v, want %q", said, err, c.left)
				}
				got := slices.DeleteFunc(tree(t, root), func(f string) bool { return f == "state/rimokon/settings.lock: " })
				want := slices.DeleteFunc(slices.Clone(c.want), func(f string) bool { return f == "state/rimokon/settings.lock" })
				if !slices.Equal(got, want) {
					t.Errorf("after the move:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
			}
		})
	}
}

// The learned file's settings get their new names, where the folder has moved before too.
func TestMoveFoldersRenamesWhatsLearned(t *testing.T) {
	const old = "# BEAM_TV_x='lg 192.0.2.1'\nexport BEAM_TV=den\nBEAM_TV_den='lg 192.0.2.2 name=BEAM_TV'\nDEBUG=x\nLGTV_HOST=192.0.2.2\n"
	const now = "# RIMOKON_TV_x='lg 192.0.2.1'\nexport RIMOKON_TV=den\nRIMOKON_TV_den='lg 192.0.2.2 name=BEAM_TV'\nDEBUG=x\nRIMOKON_LG_HOST=192.0.2.2\n"
	for _, folder := range []string{"beam", "rimokon"} {
		root := trees(t)
		path := filepath.Join(root, "state", folder, "learned")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(old), 0o640); err != nil {
			t.Fatal(err)
		}
		if folder == "rimokon" { // what a command says until then
			if err := Plain(); err == nil || !strings.HasPrefix(err.Error(), LearnedFile()+":2: BEAM_TV is called RIMOKON_TV now: rimokon settings move") {
				t.Errorf("a command says %v", err)
			}
		}
		if !FoldersToMove() {
			t.Errorf("%s: nothing to do", folder)
		}
		if left, err := MoveFolders(&bytes.Buffer{}); err != nil || len(left) > 0 {
			t.Errorf("%s: left %v, %v", folder, left, err)
		}
		if got := read(t, LearnedFile()); got != now {
			t.Errorf("%s: the learned file:\n%s\nwant\n%s", folder, got, now)
		}
		if st, err := os.Stat(LearnedFile()); err != nil || st.Mode().Perm() != 0o640 {
			t.Errorf("%s: its mode: %v, %v", folder, st, err)
		}
		if err := Plain(); err != nil || FoldersToMove() {
			t.Errorf("%s: after the move: %v, more to do %t", folder, err, FoldersToMove())
		}
		if v, err := Setting("BEAM_TV", ""); err != nil || v != "den" {
			t.Errorf("%s: the TV is %q, %v", folder, v, err)
		}
	}
}

func TestMoveFoldersLeavesKeysBehindAtADestinationLink(t *testing.T) {
	movable(t)
	settings := folders()[0]
	dir := filepath.Join(settings.before, "keys")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pairing"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(settings.now, 0700); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(settings.now, "keys")); err != nil {
		t.Fatal(err)
	}
	left, err := MoveFolders(&bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if len(left) == 0 {
		t.Error("did not report the managed folder")
	}
	if _, err := os.Stat(filepath.Join(other, "pairing")); !os.IsNotExist(err) {
		t.Error("a file was moved outside the settings folder")
	}
	if _, err := os.Lstat(filepath.Join(dir, "pairing")); err != nil {
		t.Error("the original file was moved", err)
	}
}

func TestMoveFoldersLeavesSettingsBehindAtALinkedFolder(t *testing.T) {
	movable(t)
	settings := folders()[0]
	name := "config.toml"
	if err := os.WriteFile(filepath.Join(settings.before, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.Symlink(other, settings.now); err != nil {
		t.Fatal(err)
	}
	left, err := MoveFolders(&bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if len(left) == 0 {
		t.Error("did not report the managed folder")
	}
	if _, err := os.Stat(filepath.Join(other, name)); !os.IsNotExist(err) {
		t.Error("the move wrote into a different folder")
	}
}
