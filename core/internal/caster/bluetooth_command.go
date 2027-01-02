package caster

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	goruntime "runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/bluetooth"
	"github.com/eyadsibai/rimokon/core/internal/device"
	tvscreen "github.com/eyadsibai/rimokon/core/internal/screen"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/exitcode"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

// rimokon cast --audio desktop --bluetooth [NAME], on its way to the service. Somebody may have to do
// something on the device meanwhile, so the command says each step, until the sound plays there.

const useBluetooth = "rimokon cast --audio desktop --bluetooth [NAME]"

// OverBluetooth says whether the words of cast ask for Bluetooth.
func OverBluetooth(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return a == "--bluetooth" || strings.HasPrefix(a, "--bluetooth=") })
}

// BluetoothName is the device in those words, by its name as Bluetooth shows it or its address; "" is for the TV
// that the command means. An error is a mistake in them.
func BluetoothName(args []string) (string, error) {
	if len(args) > 0 && args[0] == "add" {
		return "", exitcode.Wrong("this computer's sound over Bluetooth can't wait in the queue; use: %s", useBluetooth)
	}
	if len(args) > 0 && args[0] == "play" {
		args = args[1:]
	}
	rest, name, err := cutBluetooth(args)
	if err != nil {
		return "", err
	}
	if NamesSpeakers(rest) {
		return "", exitcode.Wrong("--bluetooth is for one TV or speaker; use: %s", useBluetooth)
	}
	targets, flags, to, everyone, err := playOptions(rest)
	if err != nil {
		return "", err
	}
	if _, at, _ := placeAsked(rest); at >= 0 { // (playOptions has looked at it)
		return "", exitcode.Wrong("--at doesn't go with --bluetooth; use: %s", useBluetooth)
	}
	if len(targets) == 0 && name == computerSound { // --audio --bluetooth desktop
		targets, name = []string{computerSound}, ""
	}
	for _, other := range playFlags {
		if flags[other] && other != "--audio" {
			return "", exitcode.Wrong("%s doesn't go with --bluetooth; use: %s", other, useBluetooth)
		}
	}
	switch {
	case to != nil || everyone:
		return "", exitcode.Wrong("--bluetooth is for one TV or speaker; use: %s", useBluetooth)
	case !flags["--audio"] || !slices.Contains(targets, computerSound):
		return "", exitcode.Wrong("--bluetooth sends this computer's sound, and nothing else; use: %s", useBluetooth)
	case len(targets) > 1:
		return "", exitcode.Wrong("--bluetooth takes one name; put one with spaces in quotes: --bluetooth \"JBL Go 3\"")
	}
	return name, nil
}

// cutBluetooth takes --bluetooth and its name out of the words. The name is the next word, or after a =.
func cutBluetooth(args []string) (rest []string, name string, err error) {
	named := false
	for i := 0; i < len(args); i++ {
		value, joined := strings.CutPrefix(args[i], "--bluetooth=")
		switch {
		case joined:
			name, named = value, true
		case args[i] != "--bluetooth":
			rest = append(rest, args[i])
		case i+1 < len(args) && !strings.HasPrefix(args[i+1], "--"):
			i++
			name, named = args[i], true
		}
	}
	if name = strings.TrimSpace(name); named && name == "" {
		return nil, "", exitcode.Wrong("the name after --bluetooth is empty. For the TV's own Sound Share, leave it out")
	}
	return rest, name, nil
}

// bluetoothAsked is what the service is asked for: the device's name, and the TV that takes the sound. What
// can't work is refused here, while whatever plays goes on.
func bluetoothAsked(ctx context.Context, name string) (*jsonv.Object, error) {
	if demomode.Active() != nil {
		return nil, demomode.ErrOutside
	}
	if goruntime.GOOS != "linux" {
		return nil, errors.New("sound over Bluetooth works on Linux only. On a Mac, connect the speaker in System Settings, under Bluetooth. For an LG TV, open its screen for that first: rimokon app \"Sound Share\"")
	}
	// With a device's name, the TV is one that was named too (rimokon -t)
	tv := ""
	if name == "" || os.Getenv("RIMOKON_TV") != "" {
		line := tvLine("")
		switch {
		case line != nil && device.About(line.Value("kind")).BluetoothScreen != "":
			if tv = line.Value("name"); name == "" && remoteReceiver(tv, line.Value("host")) {
				return nil, fmt.Errorf("%s is on a remote route, and Bluetooth only reaches what's near this computer. If the TV is near, give its Bluetooth name too: %s", tv, bluetooth.ByName(tv))
			}
		case name != "": // somebody has it wait for a connection
		case line == nil:
			return nil, errors.New("no TV is set up. Give the name that Bluetooth shows for the speaker or TV: " + useBluetooth)
		default:
			return nil, exitcode.Wrong("%s has no Sound Share, as an LG has. Put it into pairing mode, and give the name that Bluetooth shows for it: %s", line.Value("name"), useBluetooth)
		}
	}
	if err := bluetooth.Ready(ctx, tvscreen.Pactl{}); err != nil && err != bluetooth.ErrNoSound {
		return nil, err
	}
	return jsonv.NewObject().Set("name", name).Set("tv", tv), nil
}

// castBluetooth has the service send the sound there, and says what happens until it plays. Interrupted, it
// ends what it began.
func (c *command) castBluetooth(cmd string, args []string) error {
	name, err := BluetoothName(append([]string{cmd}, args...))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	asked, err := bluetoothAsked(ctx, name)
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	if err != nil {
		return err
	}
	answer, err := c.client.send("play", []any{computerSound}, jsonv.NewObject().Set(byBluetooth, asked), c.via)
	if err != nil {
		return err
	}
	if why := text(answer.Get("error")); why != "" {
		return errors.New(why)
	}
	id := text(bluetoothField(jsonv.AsObject(answer.Get("state"))).Get("id"))
	err = c.followBluetooth(ctx, id)
	if ctx.Err() == nil {
		return err
	}
	stop() // a second Ctrl-C doesn't wait
	answer, err = c.client.send("stop", nil, jsonv.NewObject().Set(byBluetooth, jsonv.NewObject().Set("id", id)), nil)
	switch {
	case err != nil:
		return err
	case text(answer.Get("error")) != "":
		return errors.New(text(answer.Get("error")))
	}
	return errors.New("interrupted. This computer's sound goes where it went before")
}

// overBluetoothTo is the device of a state that's this computer's sound over Bluetooth, for a person: "" for
// any other.
func overBluetoothTo(state *jsonv.Object) string {
	name := text(bluetoothField(state).Get("name"))
	if name == "" {
		return ""
	}
	return name + " over Bluetooth"
}

// bluetoothField is what a state has of a device that gets this computer's sound, {} for none.
func bluetoothField(state *jsonv.Object) *jsonv.Object {
	if o := jsonv.AsObject(state.Get(byBluetooth)); o != nil {
		return o
	}
	return jsonv.NewObject()
}

const endedMeanwhile = "it was ended meanwhile, or something else was cast"

// followBluetooth reads the service's states until the sound plays, or doesn't.
func (c *command) followBluetooth(ctx context.Context, id string) error {
	conn, _, err := c.client.reach("watch", false)
	if err != nil {
		return err
	}
	if conn == nil || id == "" {
		return errNoAnswer
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	if _, err := io.WriteString(conn, `{"cmd": "watch"}`+"\n"); err != nil {
		return errNoAnswer
	}
	said := ""
	for lines := bufio.NewReader(conn); ; {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return errNoAnswer
		}
		v, _ := jsonv.LoadText(line)
		st := jsonv.AsObject(v)
		now := bluetoothField(st)
		if text(now.Get("id")) != id {
			return errors.New(endedMeanwhile)
		}
		message, step := text(st.Get("message")), text(now.Get("step"))
		if step == string(bluetooth.Ended) {
			return errors.New(cmp.Or(message, endedMeanwhile))
		}
		playing := step == string(bluetooth.Playing)
		if playing {
			fmt.Fprintf(c.stdout, "This computer's sound plays on %s, with the volume at %d %%\n", overBluetoothTo(st), int(number(now.Get("volume"))))
		}
		if message != "" && message != said {
			said = message
			fmt.Fprintln(c.stdout, message)
		}
		if playing || step == bluetoothAlready {
			return nil
		}
	}
}
