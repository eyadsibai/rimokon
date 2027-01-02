package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

const receiverUsage = "usage: rimokon speaker power on|off | input TV|CD|GAME|... | mode [NAME] [--json] | group [--json] | join SPEAKER | leave"
const dbUsage = "receiver volume takes min, up, down or an explicit dB level (-79.5dB to +18dB in half steps, with an explicit + above 0 dB)"

var dbPattern = lazy.Pattern(`^[+-]?[0-9]{1,2}(?:\.[05])?dB$`)

func parseDB(arg string) (device.DecibelVolume, error) {
	if arg == "min" {
		return device.DecibelVolume{Minimum: true}, nil
	}
	if !dbPattern.MatchString(arg) {
		return device.DecibelVolume{}, errors.New(dbUsage)
	}
	n, err := strconv.ParseFloat(strings.TrimSuffix(arg, "dB"), 64)
	if err != nil || n < -79.5 || n > 18 {
		return device.DecibelVolume{}, errors.New(dbUsage)
	}
	if n > 0 && !strings.HasPrefix(arg, "+") {
		return device.DecibelVolume{}, fmt.Errorf("above 0 dB needs a plus: vol +%s (did you mean -%s?)", arg, arg)
	}
	return device.DecibelVolume{HalfDB: int(n * 2)}, nil
}

func (c *speakerCommand) receiverVolume(ctx context.Context, args []string) int {
	if len(args) > 1 {
		return c.usage(dbUsage)
	}
	var to device.DecibelVolume
	step := 0
	if len(args) == 1 {
		step = volumeStep(args[0])
	}
	if len(args) == 1 && step == 0 {
		var problem error
		if to, problem = parseDB(args[0]); problem != nil {
			return c.usage(problem.Error())
		}
	}
	if err := c.find(ctx, true); err != nil {
		return c.fail(err)
	}
	sp := c.sp.(device.ReceiverSpeaker)
	if len(args) == 0 {
		v, err := sp.VolumeDB(ctx)
		if err != nil {
			return c.fail(err)
		}
		fmt.Fprintln(c.stdout, v)
		return 0
	}
	var err error
	if step != 0 {
		err = sp.StepVolumeDB(ctx, step > 0)
	} else {
		err = sp.SetVolumeDB(ctx, to)
	}
	if err != nil {
		return c.fail(err)
	}
	return 0
}

func validReceiverAction(kind string, args []string) bool {
	if len(args) < 2 {
		return false
	}
	v := strings.ToUpper(strings.Join(args[1:], " "))
	k := device.AboutSpeaker(kind)
	switch args[0] {
	case "power":
		return len(args) == 2 && (v == "ON" || v == "OFF")
	case "input":
		return len(args) == 2 && k.ValidInput != nil && k.ValidInput(v)
	}
	return false
}

func (b *beam) receiverCommand(ctx context.Context, args []string, tvKind string, spk *config.Dict) int {
	if len(args) > 0 && args[0] == "mode" {
		return b.speakerMode(ctx, args[1:], tvKind, spk)
	}
	if asksGroup(args) {
		return b.speakerGroup(ctx, args, spk)
	}
	if len(args) < 2 {
		fmt.Fprintln(b.stderr, receiverUsage)
		return 2
	}
	if spk == nil {
		return b.usage("pick the receiver with -s <name>")
	}
	cfg, ok := speakerOf(spk)
	switch {
	case !ok:
		return b.die(hasNoAddress(spk.Value("name")))
	case !device.AboutSpeaker(cfg.Kind).NativeDB:
		return b.usage("speaker power and input need a configured denon-avr receiver")
	}
	if !validReceiverAction(cfg.Kind, args) {
		fmt.Fprintln(b.stderr, receiverUsage)
		return 2
	}
	c, ok := b.openSpeaker(cfg)
	if !ok {
		return b.speakerSetupError(cfg)
	}
	if c.setup != nil {
		return c.usage(c.setup.Error())
	}
	err := c.find(ctx, true)
	if err != nil {
		return c.fail(err)
	}
	sp, ok := c.sp.(device.ReceiverSpeaker)
	if !ok {
		return b.die("configured receiver does not support native controls")
	}
	value := strings.ToUpper(strings.Join(args[1:], " "))
	switch args[0] {
	case "power":
		err = sp.Power(ctx, value == "ON")
	case "input":
		err = sp.Input(ctx, value)
	}
	if err != nil {
		return c.fail(err)
	}
	return 0
}

func receiverLine(kind string, st device.SpeakerStatus) string {
	level := "?"
	if st.Receiver != nil && st.Receiver.Volume != nil {
		level = st.Receiver.Volume.String()
	}
	line := kind + ": volume " + level
	if st.Volume.Muted {
		line += ", muted"
	}
	if st.Receiver != nil {
		if st.Receiver.Power != "" {
			line += ", power " + st.Receiver.Power
		}
		if st.Receiver.Input != "" {
			line += ", input " + st.Receiver.Input
		}
		if st.Receiver.SoundMode != "" {
			line += ", " + st.Receiver.SoundMode
		}
	}
	return line
}

// linkedReceiverPower uses the exact configured link, never an ambient -s or
// BEAM_SPEAKER override. It cannot reach a receiver for an implicit TV.
func (c *command) linkedReceiverPower(ctx context.Context, tv *config.Dict, on bool) int {
	if !on || tv == nil || tv.Value("speaker_power") != "1" {
		return 0
	}
	// Address overrides can send the TV action elsewhere; never apply the
	// selected TV's receiver link to a different address.
	kind := or(tv.Value("kind"), config.DefaultKind)
	if host := config.OtherAddress(kind); host != "" && host != tv.Value("host") {
		return 0
	}
	link := device.ReceiverLink{TVName: tv.Value("name"), TVKind: kind, TVHost: tv.Value("host"), Input: strings.ToUpper(tv.Value("speaker_input"))}
	if target := device.About(kind).ExplicitTarget; target != nil {
		adapter, addr, err := target(link.TVHost, tv.Value("addr"))
		if err != nil {
			return c.die(err.Error())
		}
		link.TVHost, link.CECAddress = adapter, addr
	}
	name := config.LinkedSpeaker(tv)
	_, speakers := config.Speakers(c.settings)
	spk := speakers[name]
	cfg, ok := speakerOf(spk)
	if !ok || !device.AboutSpeaker(cfg.Kind).NativeDB {
		return c.die("speaker_power requires a linked denon-avr receiver")
	}
	cmd, ok := c.openSpeaker(cfg)
	if !ok {
		return c.speakerSetupError(cfg)
	}
	if cmd.setup != nil {
		return cmd.fail(cmd.setup)
	}
	if err := cmd.find(ctx, true); err != nil {
		return cmd.fail(err)
	}
	sp, ok := cmd.sp.(device.ReceiverLinkPower)
	if !ok {
		return c.die("linked receiver does not support coordinated power")
	}
	if err := sp.LinkPower(ctx, link, on); err != nil {
		return cmd.fail(err)
	}
	return 0
}
