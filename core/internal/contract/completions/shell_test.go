//go:build linux || darwin

package completions

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// The configuration that the completions are tried with. Its hosts are on loopback, so no real
// TV, speaker or library can be reached.
const plain = `default = "bedroom"
[tv.living_room]
kind = "lg"
host = "127.0.0.20"
mac = "aa:bb:cc:dd:ee:ff"
speaker = "arc"
[tv.bedroom]
kind = "android"
host = "127.0.0.31"
[tv.box]
kind = "other"
host = "127.0.0.40"
[tv.kitchen]
kind = "chromecast"
host = "127.0.0.45"
[tv.desk]
kind = "hdmi"
host = "auto"
[speaker.arc]
kind = "sonos"
host = "127.0.0.50"
[speaker.den]
kind = "heos"
host = "127.0.0.51"
[library.home]
kind = "jellyfin"
url = "http://127.0.0.70:8096"
user = "u1"
# library.old is switched off, so completion ignores it.
[library.old]
kind = "jellyfin"
`
const learned = "RIMOKON_TV_office=\"tizen 127.0.0.60\"\nexport RIMOKON_LIBRARY_plex=\"plex http://127.0.0.71:32400\"\n"
const nonplain = "# echo \"* ran      lg\"; touch \"$HOME/ran\"\n"

var (
	tvs        = words("living_room bedroom box kitchen desk office")
	chromecast = words("status host on vol volume mute unmute play pause stop youtube cast")
	only       = map[string]string{"lg": "notify", "samsung": "", "androidtv": "next", "dlna": "volume"}
)

type shellHome struct {
	*contract.Home
	t    *testing.T
	subs map[string]set
}

func newShellHome(t *testing.T) *shellHome {
	t.Helper()
	h := contract.New(t)
	for _, dir := range []string{"config/rimokon/scenes/evenings", "state/rimokon", "videos", "cwd", "dotfiles"} {
		must(t, os.MkdirAll(h.Path(dir), 0o700))
	}
	h.File("config/rimokon/config.toml", plain, 0o600)
	h.File("state/rimokon/learned", learned, 0o600)
	h.File("config/rimokon/scenes/movie night", "tv on\n", 0o600)
	h.File("config/rimokon/scenes/morning", "tv on\n", 0o600)
	// A link to a file is a scene too, as Home Manager puts them there. A folder (evenings) isn't
	h.File("dotfiles/evening", "tv on\n", 0o600)
	must(t, os.Symlink(h.Path("dotfiles/evening"), h.Path("config/rimokon/scenes/evening")))
	h.File("videos/movie.mkv", "", 0o600)
	h.File("videos/status", "", 0o600)
	subs := helpSets(t, h)
	h.File("config/rimokon/config.toml", plain+nonplain, 0o600)
	log := h.Path("state/rimokon/rimokon.log")
	before := ifPresent(t, log)
	t.Cleanup(func() {
		if _, err := os.Stat(h.Path("ran")); !os.IsNotExist(err) {
			t.Errorf("a completion ran the config: %v", err)
		}
		if got := ifPresent(t, log); got != before {
			t.Errorf("a completion logged: %q", got)
		}
	})
	return &shellHome{h, t, subs}
}

func ifPresent(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	must(t, err)
	return string(b)
}

// Bash splits words at COMP_WORDBREAKS: = and : are words of their own, and a trailing space is
// an empty current word.
func bashWords(line string) []string {
	w := strings.Fields(strings.NewReplacer("=", " = ", ":", " : ").Replace(line))
	if strings.HasSuffix(line, " ") || strings.HasSuffix(line, ":") {
		w = append(w, "")
	}
	return w
}

// The shell executable is an explicitly chosen local dependency, via a wrapper inside
// the scratch PATH. The shell's own configuration is disabled by its caller.
func (h *shellHome) installShell(name string) {
	h.t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		h.t.Skip(name + " isn't installed")
	}
	path, err = filepath.Abs(path)
	must(h.t, err)
	h.Stub(name, "exec '"+strings.ReplaceAll(path, "'", "'\"'\"'")+"' \"$@\"")
}

type complete func(line string, env ...string) set

func (h *shellHome) capture(shell string, line string, env ...string) set {
	h.t.Helper()
	args := []string{line}
	if shell == "bash" {
		args = bashWords(line)
	}
	r := h.With(env...).Run("capture-"+shell, args...)
	if r.Code != 0 {
		h.t.Fatalf("%s complete %q: exit %d, %q", shell, line, r.Code, r.Err)
	}
	out := set{}
	for _, row := range strings.Split(r.Out, "\n") {
		if shell == "fish" {
			row, _, _ = strings.Cut(row, "\t") // complete -C puts descriptions after the match
		}
		if row != "" {
			out[row] = true
		}
	}
	if shell == "fish" {
		return best(line, out)
	}
	return out
}

// best are the rows that begin with the last word of line, or all when none does: some versions of fish give more than those.
func best(line string, rows set) set {
	typed, out := line[strings.LastIndex(line, " ")+1:], set{}
	for row := range rows {
		if strings.HasPrefix(row, typed) {
			out[row] = true
		}
	}
	if len(out) == 0 {
		return rows
	}
	return out
}

func exact(t *testing.T, line string, got, want set) {
	t.Helper()
	if !slices.Equal(got.sorted(), want.sorted()) {
		t.Errorf("%s: got %q, want %q", line, got.sorted(), want.sorted())
	}
}

func noneOf(t *testing.T, line string, got, forbidden set) {
	t.Helper()
	for word := range forbidden {
		if got[word] {
			t.Errorf("%s: unexpectedly completed %q in %q", line, word, got.sorted())
		}
	}
}

func matches(t *testing.T, c complete, line, want string) {
	t.Helper()
	exact(t, line, c(line), words(want))
}

func checkShell(t *testing.T, h *shellHome, c complete) {
	t.Helper()
	for _, tool := range []string{"rimokon", "rimokon screen", lg, samsung, android, cec} {
		subset(t, tool, c(tool+" "), h.subs[tool])
	}
	matches(t, c, "rimokon --ver", "--version")
	subset(t, "rimokon help topics", c("rimokon help "), union(h.subs["rimokon"], words("all config help")))
	matches(t, c, "rimokon help conf", "config")
	matches(t, c, "rimokon dem", "demo")
	matches(t, c, "rimokon demo --h", "--help")
	matches(t, c, "rimokon move", "move")
	matches(t, c, "rimokon move --o", "--off")
	matches(t, c, "rimokon -t office help confi", "config")
	matches(t, c, "rimokon help test-sc", "test-screen")
	matches(t, c, "rimokon pre", "present")
	matches(t, c, "rimokon present liv", "living_room")
	matches(t, c, "rimokon test-screen --panel", "--panel-care")
	matches(t, c, "rimokon mqt", "mqtt")
	matches(t, c, "rimokon mqtt ", "review install remove withdraw")
	exact(t, "rimokon mqtt re", c("rimokon mqtt re"), set{"review": true, "remove": true})
	matches(t, c, "rimokon agen", "agents")
	matches(t, c, "rimokon agents ", "install status remove")
	matches(t, c, "rimokon agents install co", "codex")
	matches(t, c, "rimokon agents remove ge", "gemini")
	matches(t, c, "rimokon omar", "omarchy")
	matches(t, c, "rimokon omarchy ", "install status remove")
	matches(t, c, "rimokon omarchy install w", "widget windows")
	matches(t, c, "rimokon omarchy remove menu ke", "keys")
	matches(t, c, "rimokon omarchy status w", "widget windows")
	exact(t, "rimokon omarchy install --", c("rimokon omarchy install --"), set{"--yes": true, "--print": true})
	exact(t, "rimokon omarchy remove --", c("rimokon omarchy remove --"), set{"--yes": true})
	matches(t, c, "rimokon mess", "message")
	matches(t, c, "rimokon message --sav", "--save")
	matches(t, c, "rimokon message --fo", "--for --font")
	matches(t, c, "rimokon message --ov", "--over")
	matches(t, c, "rimokon message --cle", "--clear")
	matches(t, c, "rimokon message --size me", "medium")
	matches(t, c, "rimokon web --", "--port --new-token --host --simple --guest --tv --expires --max-vol --guest-list --guest-revoke")
	matches(t, c, "rimokon web --s", "--simple")
	matches(t, c, "rimokon settings ", "move")
	matches(t, c, "rimokon schedule ", "add list disable remove")
	matches(t, c, "rimokon schedule add ", "daily weekdays weekends")
	matches(t, c, "rimokon schedule list --", "--json")
	exact(t, "rimokon -t", c("rimokon -t "), tvs)
	exact(t, "rimokon --tv", c("rimokon --tv "), tvs)
	matches(t, c, "rimokon link ", "arc den none")
	matches(t, c, "rimokon --speaker ", "arc den")
	// Fish offers the complete --tv=word; Bash and Zsh just the part after =.
	office := set{}
	for word := range c("rimokon --tv=of") {
		office[word[strings.LastIndex(word, "=")+1:]] = true
	}
	exact(t, "rimokon --tv=of", office, words("office"))
	noneOf(t, "rimokon tv type -t", c("rimokon tv type -t "), tvs)
	subset(t, "rimokon mo", c("rimokon mo"), words("morning"))
	matches(t, c, "rimokon even", "evening")
	matches(t, c, "rimokon activity even", "evening")
	matches(t, c, "rimokon speaker ", "power input group join leave")
	matches(t, c, "rimokon -s arc speaker join ", "arc den")
	matches(t, c, "rimokon -s arc speaker leave ", "")
	matches(t, c, "rimokon sound-mode --", "--list --json")
	matches(t, c, "rimokon picture-mode --", "--list --json")

	for _, tc := range []struct{ line, kind string }{
		{"rimokon tv ", "androidtv"}, {"rimokon -t living_room tv ", "lg"}, {"rimokon -t liv tv ", "lg"},
		{"rimokon -t samsung tv ", "samsung"}, {"rimokon --tv office tv ", "samsung"}, {"rimokon --tv=office tv ", "samsung"},
		{"rimokon -t box tv ", "dlna"}, {"rimokon -t office -t bed tv ", "androidtv"},
	} {
		got := c(tc.line)
		subset(t, tc.line, got, words(only[tc.kind]))
		for kind, forbidden := range only {
			if kind != tc.kind {
				noneOf(t, tc.line, got, words(forbidden))
			}
		}
	}
	exact(t, "rimokon -t kitchen tv", c("rimokon -t kitchen tv "), chromecast)
	matches(t, c, "rimokon -t kitchen tv vol ", "up down")
	subset(t, "rimokon tv key VOL", c("rimokon tv key VOL"), words("VOLUMEUP VOLUMEDOWN"))
	matches(t, c, "rimokon tv off --", "--in --cancel")
	matches(t, c, "rimokon -t living_room tv off --", "--in --cancel")
	subset(t, "rimokon tv off --in", c("rimokon tv off --in "), words("45m 1h30m"))
	matches(t, c, "rimokon -t box tv off --", "")
	matches(t, c, "rimokon -t kitchen tv off --", "")
	noneOf(t, "rimokon -t desk tv", c("rimokon -t desk tv "), words("app notify youtube type"))
	subset(t, "rimokon -t desk tv key", c("rimokon -t desk tv key "), words("PLAYPAUSE GUIDE"))
	matches(t, c, cec+" find --", "--json")
	matches(t, c, "rimokon adapters --", "--json")
	matches(t, c, "rimokon status --", "--all --json")
	matches(t, c, "rimokon -t office status --", "--all --json")
	matches(t, c, "rimokon expl", "explain")
	matches(t, c, "rimokon explain --", "--json")
	matches(t, c, samsung+" find --", "")
	subset(t, samsung+" key", c(samsung+" key "), words("SOURCE RETURN CHUP"))
	matches(t, c, samsung+" vol ", "up down")
	matches(t, c, "rimokon screen audio ", "tv local toggle")
	const planOptions = "--transcode --no-subs --audio --bluetooth --from-start --at --folder --library --stdin --to --all"
	const castOptions = planOptions + " --speakers --all-speakers"
	matches(t, c, "rimokon cast play --", castOptions)
	subset(t, "rimokon cast", c("rimokon cast "), h.subs["rimokon cast"].without(castInternal))
	subset(t, "rimokon cast controls", c("rimokon cast "), words("recent history sub-offset"))
	noneOf(t, "rimokon cast", c("rimokon cast "), castInternal)
	line := "rimokon cast " + h.Path("videos/mo")
	subset(t, line, fileNames(c(line)), words("movie.mkv"))
	matches(t, c, "rimokon cast --", castOptions+" --plan --window")
	matches(t, c, "rimokon cast --plan --", planOptions+" --json")
	matches(t, c, "rimokon cast --speakers ", "arc den")
	matches(t, c, "rimokon cast vol ", "up down")
	matches(t, c, "rimokon cast speakers --", "--all-speakers --json")
	// The standalone Linux windows get window-only options.
	matches(t, c, "rimokon remote --", "--window")
	matches(t, c, "rimokon remote --window --", "--toggle --check")
	matches(t, c, "rimokon -t box cast --window --", "--toggle --check")
	matches(t, c, "rimokon cast play --", castOptions)
	matches(t, c, "rimokon -t box cast status --", "--json")
	matches(t, c, "rimokon cast history --", "--clear")
	matches(t, c, "rimokon cast history --", "--clear")

	for _, tc := range []struct{ line, want string }{
		{"rimokon firewall ", "remove"},
		{"rimokon firewall --", "--speakers --all-speakers"},
		{"rimokon firewall --speakers ", "arc den"},
		{"rimokon firewall --all-speakers ", "remove"},
		{"rimokon library ", "add list remove search recent continue browse discover"},
		{"rimokon library discover ", "dlna"},
		{"rimokon library discover dlna --", "--json"},
		{"rimokon library add dlna http://nas/description.xml --", "--name"},
		{"rimokon library browse --", "--library --container --json --offset --limit"},
		{"rimokon shows ", "add remove"},
		{"rimokon shows add family --", "--kind"},
		{"rimokon shows add family --kind ", "movie series episode"},
		{"rimokon shows remove family --", ""},
		{"rimokon library add ", "jellyfin plex dlna"},
		{"rimokon library add jellyfin http://jf:8096 --", "--name --user --api-key"},
		{"rimokon library add plex http://px:32400 --", "--name"},
		{"rimokon library remove ", "home plex"},
		{"rimokon library search news --library ", "home plex"},
		{"rimokon library recent --", "--json --library --limit --begun-first"},
		{"rimokon library continue --", "--json --library --limit"},
		{"rimokon library search --", "--json --library --limit --stdin"},
		{"rimokon apps --", "--json --refresh --all"},
		{"rimokon -t box apps --r", "--refresh"},
		{lg + " vol ", "up down"},
	} {
		matches(t, c, tc.line, tc.want)
	}
	matches(t, c, "rimokon plex ", "login servers use continue resume bind unbind titles logout")
	matches(t, c, "rimokon plex servers --", "--json")
	matches(t, c, "rimokon plex continue --", "--json")
	matches(t, c, "rimokon plex use attic --", "--name")
	matches(t, c, "rimokon plex titles living_room ", "on off")
	for sub := range words("resume bind unbind titles") {
		exact(t, "rimokon plex "+sub, c("rimokon plex "+sub+" "), tvs)
	}
	// A similarly named file in the current directory cannot turn a cast command into a path.
	exact(t, "rimokon cast status in videos", c("rimokon -t box cast status --", "COMPLETE_CWD="+h.Path("videos")), words("--json"))
	for _, line := range []string{lg + " youtube --", android + " open --", android + " ytsearch --", samsung + " youtube --", "rimokon tv youtube --", "rimokon youtube --"} {
		matches(t, c, line, "--stdin")
	}
	matches(t, c, "rimokon -t living_room notify --", "--stdin")
	matches(t, c, "rimokon -t living_room tv notify --", "--stdin")
	matches(t, c, "rimokon -t samsung notify --", "")
	matches(t, c, "rimokon -t living_room alert --", "--stdin --for")
	matches(t, c, "rimokon -t living_room tv alert --", "--stdin --for")
	matches(t, c, "rimokon -t samsung alert --", "")
	matches(t, c, lg+" ytsearch --", "--stdin --on-tv")
	matches(t, c, "rimokon youtube search --", "--stdin --on-tv")
	matches(t, c, "rimokon youtube ", "search")
	matches(t, c, cec+" youtube --", "")
	matches(t, c, lg+" gridtype --", "--replace")
	matches(t, c, "rimokon devmode ", "renew status fetch set gui install")
	matches(t, c, "rimokon devmode install ", "moonlight")
	matches(t, c, lg+" devmode install ", "moonlight")
	matches(t, c, "rimokon setup --", "--yes")
	matches(t, c, lg+" gridtype hello --", "")
	subset(t, "rimokon screen toggle --m", c("rimokon screen toggle --m"), words("--mirror --mode"))
	matches(t, c, "rimokon screen headless --mode 1920x1080@60 ", "on off toggle")
	matches(t, c, "rimokon screen headless --mode ", "3840x2160@60 2560x1440@60 1920x1080@60")
	matches(t, c, "rimokon headless --", "--mode --pos --scale")
	matches(t, c, "rimokon headless on --mode 1920x1080@60 --s", "--scale")
	matches(t, c, "rimokon headless ", "on off toggle")

	stale := []string{"RIMOKON_TV=removed", "RIMOKON_SPEAKER=missing"}
	exact(t, "stale TV", c("rimokon -t ", stale...), tvs)
	for _, line := range []string{"rimokon -s arc -t living_room tv ", "rimokon --speaker den -t living_room tv "} {
		got := c(line, stale...)
		subset(t, line, got, words(only["lg"]))
		noneOf(t, line, got, words(only["androidtv"]))
	}
	// Roku has its own native help and supported controls, independent of
	// the existing kinds and without running a receiver command.
	h.File("config/rimokon/config.toml", plain+nonplain+"\n[tv.roku_room]\nkind='roku'\nhost='127.0.0.1'\n", 0o600)
	subset(t, roku, c(roku+" "), h.subs[roku])
	noneOf(t, roku, c(roku+" "), words("rimokon cast shot peek adb notify gridtype"))
	matches(t, c, roku+" input ", "1 2 3 4 tuner av")
	matches(t, c, roku+" find --", "--json")
	matches(t, c, roku+" apps --", "--json")
	subset(t, roku+" key", c(roku+" key "), words("UP OK BACKSPACE InstantReplay"))

	h.File("config/rimokon/config.toml", plain+nonplain+"\n[tv.fire_room]\nkind='firetv'\nhost='127.0.0.1'\n", 0o600)
	subset(t, firetv, c(firetv+" "), h.subs[firetv])
	noneOf(t, firetv, c(firetv+" "), words("cast input open adb notify gridtype"))
	matches(t, c, firetv+" vol ", "up down")
	matches(t, c, firetv+" apps --", "--json")
	matches(t, c, firetv+" playing --", "--json")
	matches(t, c, firetv+" youtube --", "--stdin")
	subset(t, firetv+" type", c(firetv+" type --"), words("--enter"))
	subset(t, firetv+" key", c(firetv+" key "), words("UP ENTER BACK SETTINGS PLAYPAUSE"))

	h.File("config/rimokon/config.toml", plain+nonplain, 0o600)
}

func fileNames(s set) set {
	out := set{}
	for w := range s {
		out[filepath.Base(w)] = true
	}
	return out
}

func TestBash(t *testing.T) {
	h := newShellHome(t)
	// Some package builders provide a minimal Bash without programmable completion.
	r := h.Run("bash", "-c", "type -t complete && type -t compgen")
	if r.Code != 0 || r.Out != "builtin\nbuiltin\n" {
		t.Fatalf("completion tests need Bash's complete and compgen builtins: exit %d, stdout %q, stderr %q", r.Code, r.Out, r.Err)
	}
	h.Stub("capture-bash", `cd "${COMPLETE_CWD:-$HOME/cwd}" || exit 1
exec bash -c '
source "$BASH_COMPLETIONS/rimokon" || exit 1
declare -F _rimokon >/dev/null || exit 1
COMP_WORDS=("$@")
COMP_CWORD=$((${#COMP_WORDS[@]} - 1))
_rimokon
printf "%s\n" "${COMPREPLY[@]}"
' _ "$@"`)
	t.Run("capture prerequisites", func(t *testing.T) {
		for _, tc := range []struct {
			name, source string
			code         int
			out          string
		}{
			{"invalid script", "(\n", 1, ""},
			{"source fails despite function", "_rimokon() { :; }\nfalse\n", 1, ""},
			{"missing function", ":\n", 1, ""},
			{"valid empty result", "_rimokon() { COMPREPLY=(); return 1; }\n", 0, "\n"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				must(t, os.WriteFile(filepath.Join(dir, "rimokon"), []byte(tc.source), 0o600))
				r := h.With("BASH_COMPLETIONS="+dir).Run("capture-bash", "rimokon", "zzzz")
				if r.Code != tc.code || r.Out != tc.out {
					t.Errorf("capture: exit %d, stdout %q, stderr %q; want exit %d, stdout %q", r.Code, r.Out, r.Err, tc.code, tc.out)
				}
			})
		}
	})
	c := func(line string, env ...string) set {
		return h.capture("bash", line, append(env, "BASH_COMPLETIONS="+contract.Repo(bashDir))...)
	}
	checkShell(t, h, c)
	exact(t, "rimokon -t", c("rimokon -t "), tvs)
	subset(t, "rimokon mov", c("rimokon mov"), set{`movie\ night`: true})
	exact(t, "rimokon --tv=", c("rimokon --tv="), tvs)
	matches(t, c, "rimokon --tv=of", "office")
}

// rimokon is the only command, so nothing else is completed.
func TestOnlyRimokonIsCompleted(t *testing.T) {
	for dir, file := range map[string]string{bashDir: "rimokon", fishDir: "rimokon.fish", zshDir: "_rimokon"} {
		entries, err := os.ReadDir(contract.Repo(dir))
		must(t, err)
		if len(entries) != 1 || entries[0].Name() != file || !entries[0].Type().IsRegular() {
			t.Errorf("%s has %v, want only the file %s", dir, entries, file)
		}
	}
	newShellHome(t).Run("bash", "-c", `source "$1" && complete -p | grep -- "-F _rimokon "`, "_", contract.Repo(bashDir, "rimokon")).
		Want(0, "complete -o bashdefault -o default -F _rimokon rimokon\n", "")
}

func TestFish(t *testing.T) {
	h := newShellHome(t)
	h.installShell("fish")
	h.Stub("capture-fish", `cd "${COMPLETE_CWD:-$HOME/cwd}" || exit 1
exec fish --no-config -c 'for f in "$argv[1]"/*.fish; source $f; end; complete -C "$argv[2]"' "$FISH_COMPLETIONS" "$1"`)
	c := func(line string, env ...string) set {
		return h.capture("fish", line, append(env, "FISH_COMPLETIONS="+contract.Repo(fishDir))...)
	}
	checkShell(t, h, c)
	exact(t, "rimokon -t", c("rimokon -t "), tvs)
	subset(t, "rimokon mov", c("rimokon mov"), set{"movie night": true})
	noneOf(t, "rimokon screen --audio", c("rimokon screen --audio "), words("on extend"))
	line := "rimokon shot " + h.Path("videos/mo")
	subset(t, line, fileNames(c(line)), words("movie.mkv"))
	subset(t, "rimokon shot", c("rimokon shot "), words("-"))
}

func TestZsh(t *testing.T) {
	h := newShellHome(t)
	h.installShell("zsh")
	h.Run("zsh", "-n", contract.Repo(zshDir, "_rimokon")).Want(0, "", "")
	h.Stub("capture-zsh", `cd "${COMPLETE_CWD:-$HOME/cwd}" || exit 1
exec zsh -f "$ZSH_CAPTURE" "$ZSH_COMPLETIONS" "$1"`)
	c := func(line string, env ...string) set {
		return h.capture("zsh", line, append(env, "ZSH_CAPTURE="+contract.Repo("tests/zsh_complete.zsh"), "ZSH_COMPLETIONS="+contract.Repo(zshDir))...)
	}
	checkShell(t, h, c)
	exact(t, "rimokon -t", c("rimokon -t "), tvs)
	subset(t, "rimokon mov", c("rimokon mov"), set{`movie\ night`: true})
}

func TestInvalidTOMLDoesNotRunOrComplete(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	h.ConfigTOML("default = 'desk'\n[tv.desk]\nkind = 'cec'\nhost = 'auto'\n" + `touch "$HOME/ran"` + "\n")
	for _, list := range []string{"tvs", "speakers", "libraries"} {
		h.Rimokon("--complete", list).Want(1, "", "")
	}
	if _, err := os.Stat(h.Path("ran")); !os.IsNotExist(err) {
		t.Errorf("a completion ran the config: %v", err)
	}
	if _, err := os.Stat(h.Path("state/rimokon/rimokon.log")); !os.IsNotExist(err) {
		t.Errorf("a completion logged: %v", err)
	}
}
