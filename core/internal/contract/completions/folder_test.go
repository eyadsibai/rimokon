//go:build linux || darwin

package completions

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

// Each shell looks for the scenes and the libraries in the settings folder, and nowhere else.
func TestSettingsFolder(t *testing.T) {
	const function = `eval "$(sed -n '/^_rimokon_config()/,/}$/p' "$1")"; _rimokon_config`
	for _, shell := range []struct {
		name, flags, unset, function, file string
	}{
		{"bash", "-c", "unset XDG_CONFIG_HOME; ", function, contract.Repo(bashDir, "rimokon")},
		{"zsh", "-fc", "unset XDG_CONFIG_HOME; ", function, contract.Repo(zshDir, "_rimokon")},
		{"fish", "-Nc", "set -e XDG_CONFIG_HOME; ", `source $argv[2]; __rimokon_config`, contract.Repo(fishDir, "rimokon.fish")},
	} {
		t.Run(shell.name, func(t *testing.T) {
			h := &shellHome{Home: contract.New(t), t: t}
			if shell.name != "bash" {
				h.installShell(shell.name)
			}
			dir := h.Path("with space")
			must(t, os.MkdirAll(filepath.Join(dir, "beam"), 0o700)) // the folder's name before v0.13
			h.With("XDG_CONFIG_HOME="+dir).Run(shell.name, shell.flags, shell.function, "_", shell.file).Want(0, filepath.Join(dir, "rimokon/config.toml")+"\n", "")
			h.Run(shell.name, shell.flags, shell.unset+shell.function, "_", shell.file).Want(0, h.Path(".config/rimokon/config.toml")+"\n", "")
		})
	}
}
