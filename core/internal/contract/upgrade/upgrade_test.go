//go:build linux

// Package upgrade is an upgrade as a person does it: v0.13.0's own program, with things of it
// still running, replaced by this tree's; its folders then moved to the new name, where it had
// gone on using the old one; and v0.13.0 put back. contract/renamed has the rules one by one,
// with a stand-in for the old program; this has the real one, so it's only run when it's given it:
//
//	gh release download v0.13.0 --pattern rimokon-linux-amd64 && chmod +x rimokon-linux-amd64
//	RIMOKON_FROM=$PWD/rimokon-linux-amd64 go test -count=1 ./internal/contract/upgrade/
//
// RIMOKON_BIN is the new program, if not this tree's. Everything is a simulator on loopback.
package upgrade

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	"github.com/eyadsibai/rimokon/core/internal/sim/lg"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

type object = map[string]any

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// place is a home with the old program installed as its packages had it: rimokon, and the other names it had as links to it.
type place struct {
	*contract.Home
	t      *testing.T
	folder string // what the folders are called in the beginning: rimokon, or beam as v0.12.0 and older made them
	plain  bool   // run with none of the XDG variables (withoutXDG)
}

// Path is a path in the home, as it's written.
func (p *place) Path(elem ...string) string { return p.Home.OldPath(elem...) }

// in is a path in one of the folders: config, state or cache.
func (p *place) in(base string, elem ...string) string {
	return filepath.Join(append([]string{base, p.folder}, elem...)...)
}

// Run is Home.Run, by way of the script without the XDG variables when the place has none.
func (p *place) Run(name string, args ...string) *contract.Result {
	p.t.Helper()
	return p.Program(name, args...).Wait()
}

func (p *place) Program(name string, args ...string) *contract.Process {
	p.t.Helper()
	if p.plain {
		return p.Home.Program("plain", append([]string{name}, args...)...)
	}
	return p.Home.Program(name, args...)
}

// withoutXDG has the programs run as most people's do, with only HOME to go by. (The harness
// wants the variables set, to be sure of where a run writes. HOME is the scratch home still.)
func (p *place) withoutXDG() {
	p.Stub("plain", `exec env -u XDG_CONFIG_HOME -u XDG_STATE_HOME -u XDG_CACHE_HOME -u XDG_DATA_HOME "$@"`)
	p.plain = true
}

func installed(t *testing.T, folder string) *place {
	t.Helper()
	old := os.Getenv("RIMOKON_FROM")
	if old == "" {
		t.Skip("RIMOKON_FROM isn't set: the program to upgrade from (the package's comment)")
	}
	p := &place{contract.New(t).With("no_proxy=127.0.0.0/8", "NO_PROXY=127.0.0.0/8").Person(), t, folder, false}
	for _, base := range []string{"config", "state", "cache"} {
		must(t, os.Remove(p.Path(base, "rimokon"))) // the harness's, empty
		must(t, os.Mkdir(p.Path(base, folder), 0o700))
	}
	must(t, os.Rename(p.Path("install/bin/rimokon"), p.Path("install/new"))) // the harness's, for later
	p.copy(old, "install/old")
	p.goBack()
	t.Parallel()
	return p
}

func (p *place) copy(from, to string) {
	p.t.Helper()
	in, err := os.Open(from)
	must(p.t, err)
	defer in.Close()
	data, err := io.ReadAll(in)
	must(p.t, err)
	p.File(to, string(data), 0o755)
}

// put installs a program in place of the one that's there, as a package manager does: whole, by a rename.
func (p *place) put(program string) {
	p.t.Helper()
	tmp := p.Path("install/bin/.rimokon")
	must(p.t, os.Link(p.Path(program), tmp))
	must(p.t, os.Rename(tmp, p.Path("install/bin/rimokon")))
}

// hadNames are what the old program answers to as well.
var hadNames = []string{"beam", "cast", "dlna", "tv-screen"}

// upgrade puts the new program in, and takes away the other names, as the packages do.
func (p *place) upgrade() {
	p.t.Helper()
	p.put("install/new")
	for _, name := range hadNames {
		must(p.t, os.Remove(p.Path("bin", name)))
	}
}

// goBack puts the old one back, with its other names. It can't read what was learned by the new names: people are told to delete
// that file, and it's found out again.
func (p *place) goBack() {
	p.t.Helper()
	for _, base := range []string{"state", ".local/state"} {
		learned := p.Path(base, "rimokon/learned")
		if b, _ := os.ReadFile(learned); strings.Contains(string(b), "RIMOKON_") {
			must(p.t, os.Remove(learned))
		}
	}
	p.put("install/old")
	for _, name := range hadNames {
		os.Remove(p.Path("bin", name))
		must(p.t, os.Symlink(p.Path("install/bin/rimokon"), p.Path("bin", name)))
	}
}

// move is rimokon settings move, which all of them need after the upgrade whose folders had the old name.
func (p *place) move() string {
	p.t.Helper()
	out := p.ok("settings", "move")
	p.folder = "rimokon"
	return out
}

// stopped is that a command does nothing but say to move the folders.
func (p *place) stopped(args ...string) {
	p.t.Helper()
	if r := p.Run("rimokon", args...); r.Code != 2 || r.Out != "" || !strings.HasSuffix(r.Err, "move it there: rimokon settings move\n") {
		p.t.Errorf("rimokon %s before the folders are moved: %+v", strings.Join(args, " "), r)
	}
}

// ok is a command of the installed program that must do well, and gives what it printed.
func (p *place) ok(args ...string) string {
	p.t.Helper()
	r := p.Run("rimokon", args...)
	if r.Code != 0 {
		p.t.Fatalf("rimokon %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), r.Code, r.Out, r.Err)
	}
	return r.Out
}

func (p *place) json(args ...string) object {
	p.t.Helper()
	var o object
	out := p.ok(args...)
	if err := json.Unmarshal([]byte(out), &o); err != nil {
		p.t.Fatalf("rimokon %s: %v in %q", strings.Join(args, " "), err, out)
	}
	return o
}

func (p *place) write(name, text string) {
	p.t.Helper()
	must(p.t, os.MkdirAll(filepath.Dir(p.Path(name)), 0o700))
	must(p.t, os.WriteFile(p.Path(name), []byte(text), 0o600))
}

func (p *place) read(name string) string {
	p.t.Helper()
	b, err := os.ReadFile(p.Path(name))
	must(p.t, err)
	return string(b)
}

func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q isn't in:\n%s", part, text)
		}
	}
}

const (
	film   = "films/film.mp4"
	second = "films/second.mp4"
)

// room is a living room: an LG TV, paired with the old program, that casts go to as well.
type room struct {
	*place
	tv *contract.Sim
}

// living is one whose folders have this name.
func living(t *testing.T, folder string) *room {
	t.Helper()
	p := installed(t, folder)
	p.Home = p.With("RIMOKON_VIDEO_DIRS=" + p.Path("films"))
	r := &room{place: p}
	r.tv = contract.NewSim(t, func() (contract.Simulator, error) {
		return lg.Start(lg.Options{Host: contract.Loopback(t, lg.Ports...), DLNA: true})
	})
	p.Stub("avahi-resolve", "exit 1")
	p.Stub("ffmpeg", "exit 1")
	p.Stub("ffprobe", `cat <<'X'
{"format":{"duration":"3600.0","format_name":"mov,mp4,m4a,3gp,3g2,mj2"},"streams":[{"index":0,"codec_type":"video","codec_name":"h264","pix_fmt":"yuv420p","width":1280,"height":720,"avg_frame_rate":"25/1","r_frame_rate":"25/1","disposition":{"default":1}},{"index":1,"codec_type":"audio","codec_name":"aac","avg_frame_rate":"0/0","r_frame_rate":"0/0","disposition":{"default":1}}]}
X`)
	p.write(p.in("config", "config.toml"), "default = 'living'\n[cast]\ndlna_port = 0\n[tv.living]\nkind = 'lg'\nhost = "+
		contract.TOMLString(r.tv.Host())+"\nmac = '"+lg.DefaultMAC+"'\n[tv.bed]\nkind = 'dlna'\nhost = '127.0.0.3'\n")
	p.write(p.in("config", "scenes/quiet"), "vol 5\n")
	p.write("ask", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n")
	p.write(film, strings.Repeat("film", 1<<16))
	p.write(second, strings.Repeat("next", 1<<16))
	p.ok("vol") // pairs
	if n := r.state().Paired; n != 1 {
		t.Fatalf("paired %d times", n)
	}
	return r
}

func (r *room) state() lg.State {
	r.t.Helper()
	var s lg.State
	r.tv.State(&s)
	return s
}

// notAskedAgain is that the TV never showed another pairing prompt.
func (r *room) notAskedAgain() {
	r.t.Helper()
	if s := r.state(); s.Prompts != 1 || s.Paired != 1 {
		r.t.Errorf("the TV was asked to pair again: %d prompts, paired %d times", s.Prompts, s.Paired)
	}
}

// endCast ends the cast service, if there's one, before the TV and the home go.
func (r *room) endCast() {
	r.Run("rimokon", "cast", "quit")
}

func (r *room) playing(what string) {
	r.t.Helper()
	r.Until(what, func() bool { return r.state().DLNA.State == "PLAYING" })
}

func off(s lg.State) bool { return s.Power != "Active" }

func pause(d time.Duration) { time.Sleep(d) }
