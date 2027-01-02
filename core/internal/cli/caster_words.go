package cli

import (
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/device"
	proc "github.com/eyadsibai/rimokon/core/internal/shared/command"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/ownfile"
	"github.com/eyadsibai/rimokon/core/internal/shared/rimokonlog"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// castForWindows says whether the words are one of the cast commands that a window follows the cast
// with, or fills its lists with. They're for no TV, and the caster runs in this process, which the window
// ends by a signal.
func castForWindows(words []string) bool {
	return len(words) > 1 && words[0] == "cast" && slices.Contains([]string{"watch", "videos", "thumbs"}, words[1])
}

// castQueue says whether the words are a cast command for what is playing or its queue, which the
// caster's service has, wherever it plays.
func castQueue(words []string) bool {
	return len(words) > 1 && words[0] == "cast" && slices.Contains([]string{"pause", "resume", "toggle", "seek", "sub-offset", "next",
		"prev", "jump", "restart", "remove", "move", "clear", "stop", "status", "quit", "resync", "speakers", "vol"}, words[1])
}

// casterWords runs the caster, or opens its window, with the selected TV's settings already
// exported. Only casting media needs a target that can receive it.
func (b *rimokon) casterWords(ctx context.Context, words []string) int {
	args := words[1:]
	switch words[0] {
	case "gui":
		if len(args) != 0 {
			return b.die("usage: rimokon gui   (the caster window, as rimokon cast --window)")
		}
		return b.openWindow(ctx, "cast", nil)
	case "seek":
		if len(args) != 1 {
			return b.die("usage: rimokon seek <secs|M:SS|H:MM:SS>")
		}
		return b.runCast(ctx, "", "seek", args[0])
	}
	if len(args) == 0 {
		return b.die("usage: rimokon cast <file|dir|url>... | --library <id>...  or  rimokon cast pause|next|status|...  (rimokon cast --help)")
	}
	if castQueue(words) || slices.Contains([]string{"recent", "history", "-h", "--help", "help"}, args[0]) {
		return b.runCast(ctx, "", args...)
	}
	if caster.OverBluetooth(args) { // not every device for that is a TV in the settings
		return b.castsOverBluetooth(ctx, args)
	}
	onTV := !caster.NamesSpeakers(args) // else no TV has a part in it
	if onTV && device.About(os.Getenv("RIMOKON_TV_KIND")).NoNetwork && os.Getenv(config.CastAddressVariable) == "" &&
		!slices.ContainsFunc(args, func(arg string) bool {
			return arg == "--to" || strings.HasPrefix(arg, "--to=") || arg == "--all"
		}) {
		return b.usage(os.Getenv("RIMOKON_TV") + " is controlled over HDMI-CEC, which can't cast; cast to another TV: rimokon -t <tv> cast ...")
	}
	if onTV {
		if code := b.controlOnlyTargets(args); code != 0 {
			return code
		}
	}
	if onTV && !slices.ContainsFunc(args, func(arg string) bool { return arg == "--to" || strings.HasPrefix(arg, "--to=") || arg == "--all" }) && route.Remote(os.Getenv("RIMOKON_TV_HOST")) {
		if err := caster.Away(args); err != nil {
			return b.failed(err)
		}
	}
	if args[0] != "play" && args[0] != "add" {
		args = append([]string{"play"}, args...)
	}
	if ofScene {
		rest, input, err := caster.LinksOnStdin(args[1:])
		if err != nil {
			return b.failed(err)
		}
		if input != "" && slices.Contains(args, "--stdin") { // the scene's own has more
			more, err := io.ReadAll(io.LimitReader(os.Stdin, textfmt.StdinMax+1)) // cast says when that's too much
			if err != nil {
				return b.die("can't read stdin: " + err.Error())
			}
			input += string(more)
		}
		return b.runCast(ctx, input, append(args[:1:1], rest...)...)
	}
	return b.runCast(ctx, "", args...)
}

// runCast runs the caster as a process of its own, with input on its stdin, or none for this one's own. Bash
// waited for this foreground child before acting on its own signals. Keep the terminal attached to the child,
// so a terminal Ctrl-C reaches both processes by itself.
func (b *rimokon) runCast(ctx context.Context, input string, args ...string) int {
	ctx, catching := untilSignalThen(ctx, func(func()) {}, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer catching.stop()
	cmd := ownfile.Command(context.Background(), append([]string{"cast"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, b.stdout, b.stderr
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	if last, ok := b.stderr.(*rimokonlog.LastLine); ok {
		cmd.Stderr = last.W
	}
	var report string
	if file, err := os.CreateTemp("", "rimokon-cast-*.err"); err == nil {
		report = file.Name()
		file.Close()
		defer os.Remove(report)
		cmd.Env = append(os.Environ(), "RIMOKON_ERRFILE="+report)
	}
	err := cmd.Run()
	catching.last()
	if ctx.Err() != nil {
		return b.stopped(ctx)
	}
	if cmd.Process == nil {
		b.die("can't run cast, a part of Rimokon: " + proc.Why(err))
		return 126
	}
	if err != nil && report != "" {
		if detail, readErr := os.ReadFile(report); readErr == nil {
			b.logErr, _, _ = strings.Cut(string(detail), "\n")
		}
	}
	return codeOf(err)
}
