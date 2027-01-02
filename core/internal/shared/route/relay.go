package route

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

// SSH joins command words before the remote shell sees them. Allow
// neither options nor shell syntax in either owner-supplied field.
var aliasRE = lazy.Pattern(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var nameRE = lazy.Pattern(`^[a-z0-9_]+$`)

func wakeArgs(alias, name string) ([]string, error) {
	if !aliasRE.MatchString(alias) || !nameRE.MatchString(name) {
		return nil, errors.New("give wake_relay a single SSH host alias and use a named TV")
	}
	// (quoted: zsh, a Mac's login shell, takes =den for the path of a command called den)
	return []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ConnectTimeout=10", "--", alias, "rimokon", "-t", "'=" + name + "'", "on"}, nil
}

// relayWait is for the way to the relay, and for the TV: one that's off is asked first whether it answers,
// which takes an Android TV's about 15 s.
const relayWait = 35 * time.Second

// Wake sends no key, packet or device identifier. The relay has its own
// local TV entry, and only the explicit on command opts in. What ssh says stays out of the error: it may
// name the relay's address.
func Wake(ctx context.Context, alias, name string) error {
	if demomode.Active() != nil {
		return demomode.ErrOutside
	}
	args, err := wakeArgs(alias, name)
	if err != nil {
		return err
	}
	limited, cancel := context.WithTimeout(ctx, relayWait)
	defer cancel()
	err = exec.CommandContext(limited, "ssh", args...).Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case limited.Err() != nil:
		return errors.New("the wake relay took too long, so the TV may still be off. Look at the TV with rimokon status")
	case errors.Is(err, exec.ErrNotFound):
		return errors.New("the wake relay is asked over SSH, and there's no ssh on this computer")
	case !errors.As(err, &exit):
		return errors.New("couldn't start ssh to ask the wake relay")
	case exit.ExitCode() == 255: // ssh's own
		return errors.New("couldn't reach the wake relay. ssh must get in there with the alias in wake_relay, without a password, and its host key must be saved")
	case exit.ExitCode() == 127: // the shell's there
		return errors.New("the wake relay has no rimokon command for SSH. Put it on the PATH that commands over SSH have there")
	}
	return errors.New("the wake relay couldn't turn the TV on. Run rimokon -t " + name + " on there to see why: the TV needs the same name on both computers")
}
