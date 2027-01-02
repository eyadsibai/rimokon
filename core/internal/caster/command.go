package caster

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/eyadsibai/rimokon/core/internal/caster/rooms"
	"github.com/eyadsibai/rimokon/core/internal/commandlist"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/dlna"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/ownfile"
	"github.com/eyadsibai/rimokon/core/internal/shared/places"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

//go:embed usage.txt
var usage string

// Help is what rimokon cast --help says.
func Help() string { return commandlist.Text(usage) }

// command is one run of cast.
type command struct {
	ctx            context.Context
	stdin          io.Reader
	stdout, stderr io.Writer
	library        Library // nil when this cast can't play from a media library
	client         *client
	stateDir       string
	warned         map[string]bool // the TVs whose cast field was warned about
	linksCame      bool            // on stdin (--stdin), which is at its end since
}

// Main is the caster: what rimokon cast passes on to it, and its service (cast daemon, which it starts
// as this program under the name cast).
func Main(args []string) int { return MainContext(context.Background(), args) }

// MainContext is Main with a lifetime of its own.
func MainContext(ctx context.Context, args []string) int {
	return mainWith(ctx, args, Libraries{}, NewPlayer(Libraries{}))
}

// mainWith is MainContext with these libraries; play makes the service's player.
func mainWith(ctx context.Context, args []string, library Library, play func(s *Service, stateDir string) player) int {
	// Plans are made by rimokon cast --plan alone. Here, don't log, start a service, or send a
	// command that the caller believed would be read-only.
	if HasPlanFlag(args) {
		fmt.Fprintln(os.Stderr, naming.New+": --plan is only available as rimokon cast --plan FILE")
		return 2
	}
	word := "(no arguments)"
	if len(args) > 0 {
		word = "…"
		if slices.Contains(logWords, args[0]) || slices.Contains([]string{"-h", "--help", "help", "--version", "--stdin", "--library"}, args[0]) {
			word = args[0]
		}
	}
	tool := rimokonlog.StartTool("cast", word)
	c := &command{ctx: ctx, stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, library: library, stateDir: stateDir()}
	if err := c.run(args, play); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", naming.New, rimokonlog.HideSecrets(err.Error()))
		code := exitcode.Of(err)
		var question unanswered
		if errors.As(err, &question) {
			code = exitcode.Unanswered
		}
		tool.End(code, forLog(err))
		return code
	}
	tool.End(0, "")
	return 0
}

// stateDir is where the queue, the positions and the service's log are.
func stateDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		base = textfmt.ExpandUser("~/.local/state")
	}
	return filepath.Join(base, "cast")
}

func port() (int, error) {
	v, err := config.Setting("RIMOKON_DLNA_PORT", "8765")
	if err != nil {
		return 0, err
	}
	n, ok := textfmt.Int(v)
	if !ok {
		return 0, fmt.Errorf("RIMOKON_DLNA_PORT isn't a number: %s", textfmt.Repr(v))
	}
	if !n.IsInt64() || n.Int64() < 0 || n.Int64() > 65535 {
		return 0, fmt.Errorf("RIMOKON_DLNA_PORT must be 0-65535, not %d", n)
	}
	return int(n.Int64()), nil
}

func (c *command) run(args []string, play func(*Service, string) player) error {
	if len(args) == 0 || slices.Contains([]string{"-h", "--help", "help"}, args[0]) {
		fmt.Fprint(c.stdout, Help())
		return nil
	}
	cmd, args := args[0], args[1:]
	if cmd == "history" { // whatever state the settings are in
		return history(c.stateDir, args, c.stdout)
	}
	switch cmd {
	case "recent":
		return c.recentItems(args)
	case "videos":
		return c.videos()
	case "thumbs":
		return c.thumbs()
	}
	var dir string
	var err error
	if demo := demomode.Active(); demo != nil {
		dir, err = demo.CasterDir(cmd == "daemon")
	} else {
		dir, err = runtime.Dir("cast")
	}
	if err != nil {
		return err
	}
	if cmd == "daemon" {
		n, err := port()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(c.stateDir, 0o700); err != nil {
			return err
		}
		ctx := c.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		err = newService(dir, n, &serviceLog{w: c.stderr}).RunContext(ctx, func(s *Service) player { return play(s, c.stateDir) })
		if errors.Is(err, errAnother) {
			return nil // the client that started this one finds it
		}
		return err
	}
	if c.client == nil {
		c.client = newClient(dir, c.stateDir, c.stderr)
	}
	switch cmd {
	case "watch":
		defer endQuietly()()
		return c.client.watch(c.stdout)
	case "speakers":
		return c.speakers(args)
	case "vol":
		return c.volume(args)
	}
	if (cmd == "play" || cmd == "add") && OverBluetooth(args) {
		return c.castBluetooth(cmd, args)
	}
	sent, opts, err := c.parse(cmd, args)
	if err != nil {
		return err
	}
	asJSON := slices.Contains(args, "--json")
	if cmd == "status" {
		sent = nil
	}
	answer, err := c.client.send(cmd, sent, opts, c.via)
	if err == nil {
		answer, err = c.asks(cmd, sent, opts, answer, asJSON)
	}
	if err != nil {
		return err
	}
	if answer == nil {
		if cmd == "stop" {
			// One started where the runtime folder is another, or whose socket was cleaned away,
			// may well be playing
			if n, err := port(); err == nil {
				// (it listens at one address: another program can have the port at another)
				for _, h := range portHolders("", n) {
					if h.name == "cast" {
						return fmt.Errorf("can't reach the background service that's running (process %d), so it goes on as it is", h.pid)
					}
				}
			}
			if held(dir) { // it has the port only while a TV fetches something
				return errors.New("can't reach the background service that's running, so it goes on as it is")
			}
			fmt.Fprintln(c.stdout, "nothing is playing")
		}
		if cmd == "status" && held(dir) {
			return errors.New("can't reach the background service that's running")
		}
		answer = jsonv.NewObject().Set("state", withoutService(c.client.stateDir))
	}
	if e := answer.Get("error"); jsonv.Truthy(e) {
		return errors.New(jsonv.Str(e))
	}
	if note := text(answer.Get("note")); note != "" {
		fmt.Fprintln(c.stderr, naming.New+": "+note)
	}
	st := jsonv.AsObject(answer.Get("state"))
	if st == nil {
		st = jsonv.NewObject()
	}
	if cmd == "stop" && st.Get("regrouping") == true {
		if said := text(c.returned(st).Get("message")); said != "" {
			fmt.Fprintln(c.stdout, said)
		}
	}
	if name, left := soundLeft(c.client.stateDir); cmd == "status" && left && st.Get(byBluetooth) == nil {
		fmt.Fprintln(c.stderr, naming.New+": this computer's sound may still go to "+cmp.Or(name, "a Bluetooth device")+", as Rimokon was ended before it could put it back. To put it back: rimokon cast stop")
	}
	switch {
	case cmd == "sub-offset":
		fmt.Fprintln(c.stdout, subtitleDelayText(st))
	case cmd == "status" && asJSON:
		fmt.Fprintln(c.stdout, jsonv.Dumps(st, true))
	case cmd == "status" || (cmd == "play" || cmd == "add") && c.onTerminal():
		c.printStatus(st)
	}
	return nil
}

// withoutService is the state while no service runs: the queue that waits in its file, or nothing.
func withoutService(stateDir string) *jsonv.Object {
	st := savedQueue(stateDir)
	if st == nil {
		st = jsonv.NewObject().Set("state", "idle").Set("message", "").
			Set("index", -1).Set("title", "").Set("queue", []any{}).Set("position", 0).Set("duration", 0)
	}
	if left := rooms.Left(roomsIn(stateDir)); len(left) > 0 {
		st.Set("message", "The groups of "+textfmt.And(left)+" are still as a cast that ended early left them. To put them back, run: rimokon cast stop")
	}
	return st
}

// StatusNow is what cast status --json prints, for a program that asks all the time (the web
// page's server): it asks the service there is, and never stops one, starts one or waits for one that isn't
// ready. When it can't say, ok is false, and cast status is to be run. ctx has an end: a service that's
// busy with a TV answers once it's done.
func StatusNow(ctx context.Context) (out string, ok bool) {
	if demomode.Active() != nil {
		return "", false
	}
	dir, err := runtime.Find("cast")
	if err != nil {
		return "", false
	}
	var conn *net.UnixConn
	if dir != "" { // ("": none has run)
		if conn, err = connect(dir, time.Second); err != nil || conn == nil && held(dir) {
			return "", false
		}
	}
	if conn == nil {
		return jsonv.Dumps(withoutService(stateDir()), true), true
	}
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	answer, err := ask(conn, request("status", nil, nil))
	if err != nil || jsonv.Truthy(answer.Get("error")) {
		return "", false
	}
	st := jsonv.AsObject(answer.Get("state"))
	if st == nil {
		return "", false
	}
	return jsonv.Dumps(st, true), true
}

// endQuietly makes Ctrl-C an end like any other (exit 0), for a command that only listens. A
// reader that has gone away is one too.
func endQuietly() (undo func()) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT)
	signal.Ignore(syscall.SIGPIPE) // the write fails instead
	go func() {
		if _, ok := <-signals; ok {
			os.Exit(0)
		}
	}()
	return func() { signal.Stop(signals); close(signals) }
}

func (c *command) onTerminal() bool { return isTerminal(c.stdout) }

func anys(words []string) []any {
	out := make([]any, len(words))
	for i, w := range words {
		out[i] = w
	}
	return out
}

// parse is what a command asks the service for.
func (c *command) parse(cmd string, args []string) ([]any, *jsonv.Object, error) {
	opts := jsonv.NewObject()
	if cmd == "play" || cmd == "add" {
		var err error
		if args, err = c.parsePlay(cmd, args, opts); err != nil {
			return nil, nil, err
		}
	} else {
		var err error
		if args, err = agrees(cmd, args, opts); err != nil {
			return nil, nil, err
		}
		if err := checkWords(cmd, args); err != nil {
			return nil, nil, err
		}
	}
	again := slices.Contains(startsAgain, cmd)
	if opts.Has("speakers") || again && c.onSpeakers() { // no TV has a part in it
		return anys(args), opts, nil
	}
	if (cmd == "play" || cmd == "add" || again) && !opts.Has("group") {
		// The service may be casting to another TV: this command means this one (rimokon -t sets RIMOKON_TV)
		if cmd == "play" || cmd == "add" {
			if name := controlOnlyTarget(); name != "" {
				return nil, nil, fmt.Errorf("%s: %s can't take a video", name, device.About(tvLine(name).Value("kind")).Name)
			}
		}
		name, host, err := tvTarget(context.Background())
		if tv := os.Getenv("RIMOKON_TV"); err != nil && tv != "" {
			if cmd != "play" && cmd != "add" && c.casting() {
				return anys(args), opts, nil // it's for the cast that's on, wherever that is (queuePlayer.Do)
			}
			// With no address it would play on whichever TV the service has now
			return nil, nil, fmt.Errorf("can't find the address of the TV %s%w", textfmt.Repr(tv), err)
		}
		if (cmd == "play" || cmd == "add") && remoteReceiver(name, host) {
			if err := takenAway(args, tvLine(name), jsonv.Truthy(opts.Get("transcode")), jsonv.Truthy(opts.Get("audio"))); err != nil {
				return nil, nil, err
			}
		}
		opts.Set("host", host).Set("tv", name)
		if c.via(name) == "chromecast" {
			opts.Set("via", "chromecast")
		}
	}
	return anys(args), opts, nil
}

// takes are the commands but play and add, and the words that each takes, as its usage line has them.
var takes = map[string][]string{"seek": {"<secs|M:SS|H:MM:SS|+N|-N>"}, "sub-offset": {"<+N|-N|reset>"}, "jump": {"<n>"}, "remove": {"<n>"},
	"move": {"<from>", "<to>"}, "pause": nil, "resume": nil, "toggle": nil, "next": nil, "prev": nil, "restart": nil, "clear": nil,
	"stop": nil, "status": {"[--json]"}, "quit": nil, "resync": nil}

// checkWords says what's wrong with a command's words, before a service is started or asked.
func checkWords(cmd string, args []string) error {
	words, known := takes[cmd]
	if !known {
		return exitcode.Wrong("unknown command %s; see: rimokon cast --help", textfmt.Repr(cmd))
	}
	if cmd == "status" && (len(args) == 0 || slices.Equal(args, []string{"--json"})) {
		return nil
	}
	if cmd == "status" || len(args) != len(words) {
		return exitcode.Wrong("usage: %s", strings.Join(append([]string{"rimokon", "cast", cmd}, words...), " "))
	}
	for _, arg := range args {
		var err error
		switch cmd {
		case "seek":
			_, _, err = seekTo(arg)
		case "sub-offset":
			_, err = subtitleOffset(0).adjusted(arg)
		default:
			_, err = itemNumber(arg)
		}
		if err != nil {
			return exitcode.Wrong("%s", err)
		}
	}
	return nil
}

// casting is whether the service has something on, or a queue that waits. It starts none.
func (c *command) casting() bool {
	if c.client == nil {
		return false
	}
	answer, err := c.client.send("status", nil, nil, nil)
	if err != nil {
		return false
	}
	st := savedQueue(c.client.stateDir)
	if answer != nil {
		st = jsonv.AsObject(answer.Get("state"))
	}
	return active(text(st.Get("state")))
}

const wantsTVs = "--to takes the TVs' names, with commas between them: --to living,bedroom"

// The options of cast play and add. LinksOnStdin goes by these too: it refuses a link beside any other.
var (
	playFlags  = []string{"--folder", "--transcode", "--no-subs", "--library", "--stdin", "--from-start", "--audio"}
	playValues = []string{"--to", "--at", "--speakers"} // --to A or --to=A
)

// placeAsked takes --at TIME out of the options: where the video is to start, in seconds, -1 when none is said.
func placeAsked(args []string) (rest []string, at int, err error) {
	at = -1
	for i := 0; i < len(args); i++ {
		option, value, joined := strings.Cut(args[i], "=")
		if option != "--at" {
			rest = append(rest, args[i])
			continue
		}
		if !joined {
			if i++; i < len(args) {
				value = args[i]
			}
		}
		t, ok := dlna.Seconds(value)
		if !ok || t < 0 {
			return nil, 0, exitcode.Wrong("--at takes a place in the video: --at 90, or --at 1:02:03")
		}
		at = int(t)
	}
	return rest, at, nil
}

func playOptions(args []string) ([]string, map[string]bool, *string, bool, error) {
	args, at, err := placeAsked(args)
	if err != nil {
		return nil, nil, nil, false, err
	}
	var to *string
	everyone := false
	flags := map[string]bool{}
	var targets []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--to":
			if i++; i == len(args) || strings.HasPrefix(args[i], "--") {
				return nil, nil, nil, false, exitcode.Wrong(wantsTVs)
			}
			to = &args[i]
		case strings.HasPrefix(a, "--to="):
			names := strings.TrimPrefix(a, "--to=")
			to = &names
		case a == "--all":
			everyone = true
		case strings.HasPrefix(a, "--"):
			flags[a] = true
		default:
			targets = append(targets, a)
		}
	}
	if to != nil && everyone {
		return nil, nil, nil, false, exitcode.Wrong("--to or --all, not both")
	}
	if at >= 0 && flags["--from-start"] {
		return nil, nil, nil, false, exitcode.Wrong("--at or --from-start, not both")
	}
	for _, f := range slices.Sorted(maps.Keys(flags)) {
		if !slices.Contains(playFlags, f) {
			return nil, nil, nil, false, exitcode.Wrong("unknown option %s", f)
		}
	}
	return targets, flags, to, everyone, nil
}

func (c *command) parsePlay(cmd string, args []string, opts *jsonv.Object) ([]string, error) {
	args, chosen, err := forSpeakers(args)
	if err != nil {
		return nil, err
	}
	targets, flags, to, everyone, err := playOptions(args)
	if err != nil {
		return nil, err
	}
	speakers, err := speakersFor(chosen, to != nil || everyone)
	if err != nil {
		return nil, err
	}
	if speakers != nil {
		flags["--audio"] = true
		opts.Set("speakers", speakers.object()).Set("yes", chosen.yes)
	}
	piped := len(targets)                            // those from here on came on stdin
	if c.linksCame = flags["--stdin"]; c.linksCame { // one a line: kept off this command line and the service's
		lines, err := textfmt.StdinLines(c.stdin)
		if err != nil {
			return nil, err
		}
		for _, l := range lines {
			// As they come: a path may end in a space. A link with spaces around it is still a link
			if s := textfmt.Strip(l); looksLikeURL(s) {
				l = s
			}
			targets = append(targets, l)
		}
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("usage: rimokon cast %s <file|dir|url>...  (or --stdin: one a line on stdin)", cmd)
	}
	srcs, start, titles, err := c.expand(targets, piped, flags["--folder"], flags["--library"], flags["--audio"])
	if err != nil {
		return nil, err
	}
	opts.Set("transcode", flags["--transcode"]).Set("no_subs", flags["--no-subs"]).Set("start", start)
	if flags["--audio"] {
		opts.Set("audio", true)
	}
	if flags["--from-start"] {
		opts.Set("from_start", true)
	}
	if _, at, _ := placeAsked(args); at >= 0 { // (playOptions has looked at it)
		opts.Set("at", at)
	}
	if len(titles.Keys) > 0 {
		opts.Set("titles", titles)
	}
	if to == nil && !everyone {
		return srcs, nil
	}
	switch {
	case cmd == "add":
		return nil, exitcode.Wrong("a broadcast plays one video now; use: rimokon cast play <file|link> --to A,B (or --all)")
	case len(srcs) != 1:
		return nil, exitcode.Wrong("a broadcast plays one video at a time")
	case isLibrary(srcs[0]):
		return nil, exitcode.Wrong("a broadcast plays files and links; play a library item on one TV")
	}
	group, skipped, err := c.group(to, ownAppVideo(srcs[0], flags["--transcode"], flags["--audio"]) != "")
	if err != nil {
		return nil, err
	}
	opts.Set("group", group).Set("skipped", skipped)
	return srcs, nil
}

func isLibrary(src string) bool { return strings.HasPrefix(src, LibraryPrefix) }

// looksLikeURL is whether cast takes a word for a link; IsURL refuses some of those later.
func looksLikeURL(s string) bool { return urlRe.MatchString(s) }

// expand makes files, folders, links and a library's videos into one list. With folder, the rest
// of the file's folder goes in too, and start is where the file itself is. An error about a
// target that came on stdin (from piped on) names its line: what's on it may hold a token.
func (c *command) expand(targets []string, piped int, folder, library, audio bool) (srcs []string, start int, titles *jsonv.Object, err error) {
	titles = jsonv.NewObject()
	for i, t := range targets {
		what := t
		if i >= piped {
			what = fmt.Sprintf("line %d of stdin", i-piped+1)
		}
		if library || isLibrary(t) && !textfmt.Exists(t) {
			if c.library == nil {
				return nil, 0, nil, errors.New("this cast can't play from a media library")
			}
			found, err := c.library.Describe(context.Background(), []string{t}, folder)
			if err != nil {
				without := func(text string) string {
					return strings.ReplaceAll(strings.ReplaceAll(text, textfmt.Repr(t), what), t, what)
				}
				return nil, 0, nil, &Error{without(err.Error()), without(forLog(err))}
			}
			for _, v := range found {
				titles.Set(v.Src, v.Title)
				srcs = append(srcs, v.Src)
			}
			continue
		}
		if audio && t == computerSound {
			if err := noComputerSound(context.Background()); err != nil {
				return nil, 0, nil, err
			}
			srcs = append(srcs, t)
			continue
		}
		if looksLikeURL(t) {
			srcs = append(srcs, t)
			continue
		}
		p, err := filepath.Abs(textfmt.ExpandUser(t))
		if err != nil {
			return nil, 0, nil, err
		}
		st, err := os.Stat(p)
		switch {
		case err == nil && st.IsDir():
			found := FolderMedia(p)
			if len(found) == 0 {
				return nil, 0, nil, fmt.Errorf("no videos or music in %s", what)
			}
			srcs = append(srcs, found...)
		case err == nil && st.Mode().IsRegular():
			if folder {
				found := FolderMedia(filepath.Dir(p))
				if at := slices.Index(found, p); at >= 0 {
					start = len(srcs) + at
					srcs = append(srcs, found...)
					continue
				}
			}
			srcs = append(srcs, p)
		default:
			return nil, 0, nil, fmt.Errorf("no such file: %s", what)
		}
	}
	if len(srcs) == 0 {
		return nil, 0, nil, errors.New("nothing to play")
	}
	return srcs, start, titles, nil
}

// noTV is why a TV's address can't be told, to say after "can't find ... TV".
type noTV string

// Error has rimokon's own words, which say what to do (what to install, or to set up).
func (e noTV) Error() string {
	if e == "" {
		return "; is it on? (`rimokon tvs` lists them)"
	}
	return ": " + string(e)
}

// tvTarget is the TV this command means, by its name, and its address. They're settled
// together, so that a later `rimokon use` can't change which TV this one wakes.
func tvTarget(ctx context.Context) (name, host string, err error) {
	name = os.Getenv("RIMOKON_TV") // a name that isn't set up: rimokon says so when it's used
	if tv := tvLine(""); tv != nil {
		name = tv.Value("name")
	}
	host, err = tvHost(ctx, name)
	return name, host, err
}

// tvHost is a TV's address: its driver tells a Cast device's and an Android TV's, and `rimokon tv host`
// any other's. An error is a noTV.
func tvHost(ctx context.Context, name string) (string, error) {
	if demo := demomode.Active(); demo != nil {
		if name != "" && name != "demo_tv" {
			return "", demomode.ErrOutside
		}
		return demo.Endpoints().LGTLS.Addr().String(), nil
	}
	if host := os.Getenv(config.CastAddressVariable); host != "" {
		return host, nil
	}
	limited, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if tv := tvLine(name); tv != nil {
		kind := tv.Value("kind")
		if host := cmp.Or(config.OtherAddress(kind), tv.Value("host")); device.About(kind).Cast != device.ByDLNA && host != "" {
			d, err := device.Open(driverConfig(tv))
			if err != nil {
				return host, nil // what it's opened for says why
			}
			l, ok := d.(device.Locator)
			if !ok {
				return host, nil
			}
			if host, err = l.Host(limited); err != nil {
				return "", noTV(err.Error())
			}
			return host, nil
		}
	}
	cmd := ownfile.Command(limited, naming.New, "tv", "host")
	cmd.WaitDelay = time.Second
	cmd.Env = rimokonEnv(name)
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.Output()
	if limited.Err() != nil {
		return "", noTV("rimokon tv host took more than 15 s")
	}
	if cmd.Process == nil {
		why := err.Error()
		var errno syscall.Errno
		if errors.Is(err, exec.ErrNotFound) {
			errno = syscall.ENOENT
		}
		if errno != 0 || errors.As(err, &errno) {
			why = textfmt.Strerror(errno)
		}
		return "", noTV("can't run rimokon (" + why + ")")
	}
	if host := textfmt.Strip(string(out)); host != "" {
		return host, nil
	}
	var lines []string
	for _, l := range strings.Split(said.String(), "\n") {
		if textfmt.Strip(l) != "" {
			// Without how it begins: what this is said in has the TV's name
			lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(l, naming.New+": "), name+": "))
		}
	}
	why := []rune(strings.Join(lines, "; "))
	return "", noTV(why[:min(len(why), 800)])
}

// rimokonEnv is the environment for a run of rimokon that means this TV; nil with no name.
func rimokonEnv(name string) []string {
	if name == "" {
		return nil
	}
	return append(os.Environ(), "RIMOKON_TV="+name)
}

// tvLine is a TV's line in the settings, or the current TV's; nil when there's none.
func tvLine(name string) *config.Dict {
	s, err := config.Settings()
	if err != nil {
		return nil
	}
	tv, err := config.ResolveTV(name, s)
	if err != nil {
		return nil
	}
	return tv
}

// via is how a TV is sent its videos: "chromecast" for a Google Cast device, and an Android or
// Google TV with a cast field (Chromecast built-in); else "dlna".
func (c *command) via(name string) string {
	tv := tvLine(name)
	if tv == nil {
		return "dlna"
	}
	kind := tv.Value("kind")
	wants := wantsCast(tv)
	if usesCast(tv) {
		return "chromecast"
	}
	if name := tv.Value("name"); wants && !c.warned[name] {
		if c.warned == nil {
			c.warned = map[string]bool{}
		}
		c.warned[name] = true
		if name == "" {
			name = "the TV"
		}
		fmt.Fprintf(c.stderr, "%s: ignoring the cast field on %s (%s): only androidtv takes it\n", naming.New, name, kind)
	}
	return "dlna"
}

func wantsCast(tv *config.Dict) bool {
	return tv != nil && config.CastOn(tv.Value("cast"))
}

func usesCast(tv *config.Dict) bool {
	return tv != nil && device.UsesGoogleCast(tv.Value("kind"), tv.Value("cast"))
}

// groupNames resolves the same named broadcast targets for play and its offline plan.
func groupNames(s *config.Dict, to *string) ([]string, map[string]*config.Dict, error) {
	names, known := config.TVs(s)
	if len(names) == 0 {
		return nil, nil, errors.New("no TVs are set up yet; run: rimokon setup")
	}
	if to != nil {
		var words []string
		for _, w := range strings.Split(*to, ",") {
			if w = textfmt.Strip(w); w != "" {
				words = append(words, w)
			}
		}
		if len(words) == 0 {
			return nil, nil, exitcode.Wrong(wantsTVs)
		}
		names = nil
		for _, w := range words {
			tv, err := config.ResolveTV(w, s)
			if err != nil {
				return nil, nil, err
			}
			if tv == nil {
				return nil, nil, errors.New("broadcast TV selection is missing or invalid")
			}
			n := tv.Value("name")
			if d := known[n]; d == nil || d.Value("host") != tv.Value("host") || d.Value("kind") != tv.Value("kind") {
				return nil, nil, errors.New("broadcast TV identity is missing or invalid")
			}
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names, known, nil
}

// group is a broadcast's TVs: those named in to (exactly, or by a start only one has), or all
// there are. inApps is for what the TVs' own YouTube apps open (ownAppVideo). A TV that can't take it is
// skipped, and said so.
func (c *command) group(to *string, inApps bool) (members, skipped []any, err error) {
	s, err := config.Settings()
	if err != nil {
		return nil, nil, err
	}
	names, known, err := groupNames(s, to)
	if err != nil {
		return nil, nil, err
	}
	members, skipped = []any{}, []any{}
	for _, name := range names {
		kind, host, why := known[name].Value("kind"), known[name].Value("host"), ""
		if kind == "" {
			kind = config.DefaultKind
		}
		why = groupRefusal(kind, host, route.To(host, known[name].Value("remote")).Remote(), inApps)
		if why != "" {
			skipped = append(skipped, jsonv.NewObject().Set("name", name).Set("kind", kind).Set("why", why))
			fmt.Fprintf(c.stderr, "%s: skipping %s: %s\n", naming.New, name, why)
			continue
		}
		members = append(members, jsonv.NewObject().Set("name", name).Set("kind", kind).Set("host", host).Set("via", c.via(name)))
	}
	if len(members) == 0 {
		return nil, nil, errors.New("none of those TVs can take a video")
	}
	return members, skipped, nil
}

const remoteSkip = "it's reached over a remote route"

// groupRefusal is the offline condition that excludes a configured TV from
// a broadcast, shared by the actual caster and its plan. A kind that takes no video may have a YouTube
// app of its own, for what a broadcast opens there (inApps).
func groupRefusal(kind, host string, remote, inApps bool) string {
	switch {
	case device.About(kind).ControlOnly && !(inApps && device.About(kind).YouTube):
		return device.About(kind).Name + " can't take a video"
	case device.About(kind).NoNetwork:
		return "it's controlled over HDMI-CEC, which can't take a video"
	case host == "":
		return "it has no address in the settings"
	case remote:
		return remoteSkip
	default:
		return ""
	}
}

// clock is 1:02:03, or 2:03.
func clock(secs any) string {
	s := int(number(secs))
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func subtitleDelayText(st *jsonv.Object) string {
	line := fmt.Sprintf("Subtitle offset %+.3f s", number(st.Get("subtitle_offset_ms"))/1000)
	if jsonv.Truthy(st.Get("subtitle_offset_pending")) {
		line += ". This player cannot replace captions live. To apply now, run rimokon cast stop, then rimokon cast resume. This keeps your place from 30 s in until the last minute."
	}
	return line
}

// jumpText says of a TV that takes no jump while it's paused where it goes on from (#782).
func jumpText(o *jsonv.Object) string {
	if o.Get("jump_waits") != true || text(o.Get("state")) != "paused" {
		return ""
	}
	return "  (goes on from " + clock(o.Get("position")) + " when it plays again)"
}

func (c *command) printStatus(st *jsonv.Object) {
	var b strings.Builder
	defer func() { io.WriteString(c.stdout, b.String()) }()
	queue, _ := st.Get("queue").([]any)
	going := func(o *jsonv.Object) bool { s := text(o.Get("state")); return s == "playing" || s == "paused" }
	say := func(v any) string { return textfmt.OneLine(text(v)) } // a file's name is in it, which may be anything
	if len(queue) == 0 {
		b.WriteString("nothing queued")
	} else {
		b.WriteString(text(st.Get("state")))
	}
	if on := listed(st.Get("speakers")); len(on) > 0 && active(text(st.Get("state"))) {
		b.WriteString(" on " + textfmt.And(stringsIn(on)))
	}
	if going(st) && st.Get("live") == true {
		b.WriteString("  live")
	}
	if to := overBluetoothTo(st); to != "" && active(text(st.Get("state"))) { // else the message has the name
		b.WriteString("  on " + to)
	}
	if going(st) && jsonv.Truthy(st.Get("duration")) {
		b.WriteString("  " + clock(st.Get("position")) + " / " + clock(st.Get("duration")))
	}
	group, _ := st.Get("group").([]any) // a broadcast: each TV
	if len(group) == 0 {
		b.WriteString(jumpText(st))
	}
	if m := say(st.Get("message")); m != "" {
		b.WriteString("  (" + m + ")")
	}
	if st.Get("regrouping") == true {
		b.WriteString("  (the speakers' groups are being put back)")
	}
	b.WriteByte('\n')
	if st.Has("subtitle_offset_ms") {
		fmt.Fprintln(&b, subtitleDelayText(st))
	}
	width := 0
	for _, v := range group {
		width = max(width, utf8.RuneCountInString(text(jsonv.AsObject(v).Get("name"))))
	}
	for _, v := range group {
		tv := jsonv.AsObject(v)
		name := text(tv.Get("name"))
		b.WriteString("  " + name + strings.Repeat(" ", width-utf8.RuneCountInString(name)) + "  " + text(tv.Get("state")))
		if going(tv) && (text(tv.Get("mode")) != "tvapp" || number(tv.Get("position")) > 0) { // (not every own app says where it is)
			b.WriteString("  " + clock(tv.Get("position")))
		}
		b.WriteString(jumpText(tv))
		if m := say(tv.Get("message")); m != "" {
			b.WriteString("  (" + m + ")")
		}
		if name == text(st.Get("leader")) {
			b.WriteString("  [leader]")
		}
		b.WriteByte('\n')
	}
	for i, v := range queue {
		mark := " "
		if float64(i) == number(st.Get("index")) {
			mark = "▶"
		}
		row := jsonv.AsObject(v)
		title := say(row.Get("title"))
		if by := say(row.Get("artist")); by != "" {
			title += " · " + by
		}
		fmt.Fprintf(&b, "%s %2d. %s\n", mark, i+1, title)
	}
}

// localVideos is what `rimokon videos` lists.
func localVideos() ([]any, error) {
	r, err := run(context.Background(), 30*time.Second, "", naming.New, "videos")
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		// A failed listing may contain partial results or private diagnostics.
		return nil, errors.New("rimokon videos failed")
	}
	v, err := jsonv.LoadText([]byte(r.out))
	rows, ok := v.([]any)
	if r.out != "" && (err != nil || !ok) {
		return nil, errors.New("rimokon videos didn't give a list")
	}
	return rows, nil
}

// videos lists this computer's videos with where each was stopped, as JSON.
func (c *command) videos() error {
	rows, err := localVideos()
	if err != nil {
		return err
	}
	if rows == nil {
		rows = []any{}
	}
	remembered, _ := (&places.Store{Path: filepath.Join(c.stateDir, "positions.json")}).Places() // (none when it can't be read)
	for _, row := range rows {
		v := jsonv.AsObject(row)
		if v == nil {
			return errors.New("rimokon videos didn't give a list")
		}
		path := text(v.Get("path"))
		place := remembered[path]
		if place.Stale(path) {
			place = places.Place{}
		}
		v.Set("position", place.ResumeAt()).Set("duration", int(place.Length))
		thumb := thumbPath(path)
		if !textfmt.Exists(thumb) {
			thumb = ""
		}
		v.Set("thumb", thumb)
	}
	fmt.Fprintln(c.stdout, jsonv.Dumps(rows, true))
	return nil
}

// thumbPath is where a video's picture is kept, by its path, size and time, so that another
// video in its place gets another one. "" when the video isn't there.
func thumbPath(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	sum := sha1.Sum(fmt.Appendf(nil, "%s\x00%d\x00%d", path, st.Size(), st.ModTime().UnixNano()))
	return filepath.Join(config.CacheDir(), "thumbs", hex.EncodeToString(sum[:])+".jpg")
}

// thumbs makes the pictures that are missing, and prints each video that has one as it goes: as
// many as the window lists.
func (c *command) thumbs() error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil
	}
	rows, err := localVideos()
	if err != nil {
		return err
	}
	signal.Ignore(syscall.SIGPIPE) // the window closed: the write fails, and that's all
	for _, row := range rows[:min(len(rows), 500)] {
		path := text(jsonv.AsObject(row).Get("path"))
		thumb := thumbPath(path)
		if thumb == "" || !textfmt.Exists(thumb) && !makeThumb(path, thumb) {
			continue
		}
		if _, err := fmt.Fprintln(c.stdout, jsonv.Dumps(jsonv.NewObject().Set("path", path).Set("thumb", thumb), true)); err != nil {
			return nil
		}
	}
	return nil
}

// makeThumb keeps the most typical of 60 frames a little way in (not a black one), 320 pixels wide.
func makeThumb(path, thumb string) bool {
	dir := filepath.Dir(thumb)
	if os.MkdirAll(dir, 0o777) != nil {
		return false
	}
	f, err := os.CreateTemp(dir, "tmp*.jpg") // one each, if two run at once
	if err != nil {
		return false
	}
	f.Close()
	defer os.Remove(f.Name())
	for _, at := range []string{"30", "3", "0"} {
		os.Remove(f.Name())
		if _, err := run(context.Background(), 30*time.Second, "", "nice", "-n", "19", "ffmpeg", "-nostdin", "-v", "error", "-y", "-ss", at,
			"-i", path, "-frames:v", "1", "-vf", "thumbnail=60,scale=320:-2", "-q:v", "5", f.Name()); err != nil {
			return false
		}
		if st, err := os.Stat(f.Name()); err == nil && st.Size() > 0 {
			return os.Rename(f.Name(), thumb) == nil
		}
	}
	return false
}
