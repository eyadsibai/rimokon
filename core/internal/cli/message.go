package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/caster"
	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/message"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

func messageHelp() string {
	return fmt.Sprintf(`usage: %[1]s message [--for 15s] [--over] [options] <text>|--stdin
       %[1]s message --clear
       %[1]s message --save picture.png [options] <text>|--stdin
Show a full-screen message for 5s to 10m (default 15s). Never wake the TV.
TV off or unreachable before sending: exit 3. Delivery uncertain: exit 1.
Ctrl-C or --clear ends this TV's message. A previous app may need Play again.
--over pauses a single Rimokon film and resumes it afterwards. End a broadcast or a
live stream first, and a YouTube video in a Cast device's own app.
--save makes a local 1920×1080 picture without connecting to a TV.
--size small|medium|large (default large), --font rounded|NAME|FILE,
--color '#RRGGBB' and --background '#RRGGBB' set the picture's appearance.
--stdin keeps the text out of the command line. Long text wraps and shrinks.
Requires FFmpeg with libass and, for playback, libx264. Installed font names
need fc-match (fontconfig). Use .ttf/.otf/.ttc files directly.
`, naming.Command())
}

// Parse before reading settings so help and --save also work offline.
func (b *beam) messagePicture(ctx context.Context, args []string, r *request) int {
	b.logAs = "-"
	var opts message.Options
	var path string
	var stdin, clear, over bool
	var duration time.Duration
	flags := flag.NewFlagSet("message", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&path, "save", "", "")
	flags.StringVar(&opts.Size, "size", "large", "")
	flags.StringVar(&opts.Font, "font", "rounded", "")
	flags.StringVar(&opts.Color, "color", "", "")
	flags.StringVar(&opts.Background, "background", "", "")
	flags.BoolVar(&stdin, "stdin", false, "")
	flags.BoolVar(&clear, "clear", false, "")
	flags.BoolVar(&over, "over", false, "")
	flags.DurationVar(&duration, "for", messageLasts, "")
	bad := func() int {
		fmt.Fprintln(b.stderr, naming.Command()+": invalid message options; see "+naming.Command()+" message --help")
		return 2
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(b.stdout, messageHelp())
			return 0
		}
		return bad()
	}
	set := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if set["save"] && (path == "" || set["for"] || set["over"] || set["clear"]) || duration < 5*time.Second || duration > 10*time.Minute {
		return bad()
	}
	if clear {
		if len(args) != 1 {
			return bad()
		}
	} else if stdin == (flags.NArg() != 0) {
		return bad()
	}
	if path == "" && r == nil {
		var code int
		r, code = b.settle(ctx, []string{"message"})
		if r == nil {
			return code
		}
	}
	// (what's only controlled can't show one at home either, which is said below)
	if path == "" && !clear && r != nil && !device.About(r.kind).ControlOnly && remoteTV(r.tv) && os.Getenv(config.CastAddressVariable) == "" {
		return b.failed(route.ErrMedia, b.calledFor(r))
	}
	return b.stoppablyThen(ctx, holdForCleanUp, func(ctx context.Context) int {
		if stdin {
			v, err := readMessage(ctx, os.Stdin)
			if ctx.Err() != nil {
				return 0
			}
			if err != nil || len(v) > message.MaxTextBytes {
				fmt.Fprintln(b.stderr, naming.Command()+": could not read message text or it is too long")
				return 2
			}
			opts.Text = string(v)
		} else {
			opts.Text = strings.Join(flags.Args(), " ")
		}
		if !clear {
			if err := message.Check(opts); err != nil {
				b.messageError(ctx, err)
				return exitcode.Mistake
			}
		}
		if path != "" {
			if err := message.Save(ctx, opts, path); err != nil {
				return b.messageError(ctx, err)
			}
			fmt.Fprintln(b.stdout, "Picture saved.")
			return 0
		}
		if r.tv == nil {
			if clear {
				return 0
			}
			return b.die("choose a TV with rimokon setup before sending a message")
		}
		name := r.tv.Value("name")
		c := &command{beam: b, tv: name, kind: r.kind}
		if clear {
			return b.messageError(ctx, caster.ClearMessage(ctx, name), c.called())
		}
		if k := device.About(r.kind); k.ControlOnly {
			return c.usage(k.Name + " can't receive a message video")
		}
		if device.About(r.kind).NoNetwork {
			return c.usage("an HDMI-CEC TV can't receive a message video")
		}
		b.exportFor(r)
		conf := tvConfig(name, r.tv)
		drv, err := device.Open(conf)
		if err != nil {
			return b.failed(err, c.called())
		}
		c.drv = drv
		to, err := c.messageTo(ctx, conf, screenUsesCast(r.kind, r.tv))
		if err != nil {
			return c.notShown("message", err)
		}
		if to.Host == "" {
			return c.die("no TV address; run: rimokon setup")
		}
		err = c.sendMessage(ctx, to, over, duration, opts)
		if to.other {
			c.tv = "" // what went wrong isn't about this TV
		}
		var failure *device.Error
		if errors.As(err, &failure) {
			return c.notShown("message", err)
		}
		return b.messageError(ctx, err, c.called())
	})
}

// messageLasts is how long a message is shown unless --for says.
const messageLasts = 15 * time.Second

// messageTarget is where a message goes. conf is the TV for its driver. With other, the address given may be
// another's, and conf has no name.
type messageTarget struct {
	caster.MessageTarget
	conf  device.Config
	other bool
}

func (c *command) messageTo(ctx context.Context, conf device.Config, overCast bool) (messageTarget, error) {
	to := messageTarget{MessageTarget: caster.MessageTarget{Name: conf.Name, Host: os.Getenv(config.CastAddressVariable), Cast: overCast,
		LG: device.About(c.kind).LatePlayer, Remember: c.rememberScreen}, conf: conf}
	given := to.Host != ""
	if given {
		to.Remember = func(context.Context) caster.ScreenForeground { return caster.ScreenForeground{} }
	} else {
		to.Host = conf.Host
		if locator, ok := c.drv.(device.Locator); ok {
			host, err := locator.Host(ctx)
			if err != nil {
				return to, err
			}
			to.Host = host
		}
	}
	if to.Host != conf.Host && (given || config.OtherAddress(c.kind) != "") {
		to.conf.Name, to.other = "", true
	}
	return to, nil
}

func (c *command) sendMessage(ctx context.Context, to messageTarget, over bool, lasts time.Duration, opts message.Options) error {
	to.Check = func(ctx context.Context) error { return c.checkMessage(ctx, to.conf, to.Host) }
	err := caster.ShowMessage(ctx, to.MessageTarget, over, lasts, c.stdout, func(ctx context.Context, dir string) (string, error) {
		return message.Movie(ctx, dir, opts, lasts)
	})
	return c.ofATVThatsOff(to, err, device.MessageUnreachable, device.MessageOff)
}

// ofATVThatsOff is err, in the words of unreachable or off when it's that the TV is, as the caster says it.
func (c *command) ofATVThatsOff(to messageTarget, err error, unreachable, off func(device.Driver, string, error) error) error {
	drv := c.drv
	if to.other {
		drv = nil // what turns on the TV set up doesn't turn on another
	}
	switch {
	case errors.Is(err, caster.ErrMessageUnreachable):
		return unreachable(drv, to.conf.Name, err)
	case errors.Is(err, caster.ErrMessageStandby):
		return off(drv, to.conf.Name, err)
	}
	return err
}

func (c *command) checkMessage(ctx context.Context, conf device.Config, host string) error {
	// Never send a configured TV's key to a different cast receiver.
	if host != conf.Host && os.Getenv(config.CastAddressVariable) != "" {
		return nil
	}
	if checker, ok := c.drv.(device.MessageChecker); ok {
		return checker.CheckMessage(ctx, host)
	}
	if host == conf.Host {
		return device.MessagePower(conf.Name, powerNow(ctx, c.drv, conf))
	}
	return nil
}

// powerNow is what a TV with power control says of it, from the read-only status probe. A media-only
// receiver can't report whether the display is on.
func powerNow(ctx context.Context, drv device.Driver, conf device.Config) string {
	_, controlsPower := drv.(device.Waker)
	reader, ok := drv.(device.InventoryReader)
	if !ok || !controlsPower {
		return ""
	}
	wait, cancel := route.WithTimeout(ctx, conf.Host, 3*time.Second)
	defer cancel()
	return reader.Inventory(wait, conf).Power
}

func (b *beam) messageError(ctx context.Context, err error, about ...string) int {
	if err == nil || err == ctx.Err() {
		return 0
	}
	say(b.stderr, err, about...)
	return 1
}

// The command owns stdin until it exits. A writer may keep the pipe open
// while the user cancels the command, just as for test-screen.
func readMessage(ctx context.Context, r io.Reader) ([]byte, error) {
	type result struct {
		data []byte
		err  error
	}
	read := make(chan result, 1)
	go func() {
		data, err := io.ReadAll(io.LimitReader(r, message.MaxTextBytes+1))
		read <- result{data, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case got := <-read:
		return got.data, got.err
	}
}
