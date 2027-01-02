// Package omarchy asks Omarchy about Rimokon's widget on its bar.
package omarchy

import (
	"context"
	"encoding/json"
	"os/exec"
	"time"
)

const (
	ID   = "eyad.rimokon"
	Repo = "https://github.com/eyadsibai/omarchy-rimokon-plugin"

	// WidgetVersion is the widget's that came out with this Rimokon (its manifest.json): an older
	// one on the bar may run commands that aren't there any more.
	WidgetVersion = "0.6.0"
)

type State uint8

const (
	Unknown State = iota // Omarchy couldn't be asked, or its answer wasn't a list of plugins
	Missing
	Disabled
	Enabled
)

// Parse reads the widget's state from Omarchy's list, which says enabled or state.
func Parse(data []byte) State {
	var entries []struct{ ID, Enabled, State any }
	if json.Unmarshal(data, &entries) != nil || entries == nil {
		return Unknown
	}
	state := Missing
	for _, p := range entries {
		if p.ID != ID {
			continue
		}
		if p.Enabled == true || p.State == "enabled" {
			return Enabled
		}
		state = Disabled
	}
	return state
}

func Read(ctx context.Context) State {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "omarchy", "plugin", "list", "--json")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return Unknown
	}
	return Parse(out)
}
