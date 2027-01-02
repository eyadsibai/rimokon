// Package calls says when this computer is on a call: while an app records from a microphone. The sound
// server knows which apps do, and says so through pactl, with PulseAudio and with PipeWire.
package calls

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// Tool is the program that asks the sound server.
const Tool = "pactl"

// ErrNoTool is for a computer without it.
var ErrNoTool = errors.New(Tool + " isn't here, and only that says when this computer is on a call")

// askWait is how long the sound server may take for an answer.
const askWait = 5 * time.Second

// stream is what an app records, as pactl lists it.
type stream struct {
	Source     int64  `json:"source"`
	Client     any    `json:"client"` // who asked the sound server for it: nobody, for one of its own
	Corked     bool   `json:"corked"` // it's there, and paused
	Properties labels `json:"properties"`
}

// labels are what the sound server was told of an app or a source.
type labels struct {
	Name    string `json:"application.name"`
	Program string `json:"application.process.binary"`
	ID      string `json:"application.id"`
	Sandbox string `json:"pipewire.access.portal.app_id"`
	Class   string `json:"device.class"`
}

func (s stream) app() config.Recorder {
	id := s.Properties.ID
	if id == "" {
		id = s.Properties.Sandbox
	}
	return config.Recorder{Name: s.Properties.Name, Program: s.Properties.Program, ID: id}
}

// own says whether the sound server records for itself: a loopback, or a filter in front of the microphone, which
// takes the noise out for whichever app asks. That's no app, and it names none.
func (s stream) own() bool {
	return (s.Client == nil || s.Client == "n/a") && s.app() == (config.Recorder{})
}

// source is what can be recorded from.
type source struct {
	Index      int64  `json:"index"`
	Name       string `json:"name"`
	Properties labels `json:"properties"`
}

// monitor is what the computer plays itself: that isn't a microphone.
func (s source) monitor() bool {
	return s.Properties.Class == "monitor" || strings.HasSuffix(s.Name, ".monitor")
}

// Recording are the apps that record from a microphone now, of those that counts takes. An app that only
// has its recording paused isn't among them: maybe says whether there's one.
func Recording(ctx context.Context, counts func(config.Recorder) bool) (apps []config.Recorder, maybe bool, err error) {
	var streams []stream
	if err := ask(ctx, &streams, "source-outputs"); err != nil {
		return nil, false, err
	}
	var on []stream
	for _, s := range streams {
		if !s.own() && counts(s.app()) {
			if maybe = true; !s.Corked {
				on = append(on, s)
			}
		}
	}
	if len(on) == 0 {
		return nil, maybe, nil
	}
	var sources []source
	if err := ask(ctx, &sources, "sources"); err != nil {
		return nil, maybe, err
	}
	microphone := map[int64]bool{}
	for _, s := range sources {
		microphone[s.Index] = !s.monitor()
	}
	for _, s := range on {
		if microphone[s.Source] { // (one that isn't there is no source at all: nothing comes from it)
			apps = append(apps, s.app())
		}
	}
	return apps, maybe, nil
}

// ask has pactl list what's asked for, as JSON.
func ask(ctx context.Context, into any, what string) error {
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	var out, errs bytes.Buffer
	cmd := run(ctx, "-f", "json", "list", what)
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return ErrNoTool
	case ctx.Err() != nil:
		return errors.New("the sound server didn't answer " + Tool + " in time")
	case errors.As(err, &exit):
		said, _, _ := strings.Cut(strings.TrimSpace(errs.String()), "\n")
		return fmt.Errorf("%s can't list %s: %s", Tool, what, said)
	case err != nil:
		return err
	}
	if err := json.Unmarshal(out.Bytes(), into); err != nil {
		return fmt.Errorf("what %s said of its %s isn't JSON: an older one can't write that", Tool, what)
	}
	return nil
}

// run is pactl, in English: it translates the words of its events, and writes numbers as the
// computer's language has them, which isn't JSON.
func run(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, Tool, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = time.Second
	return cmd
}
