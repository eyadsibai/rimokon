package installer

import (
	"path/filepath"
	"strings"
	"testing"
)

const stockUnit = "[Unit]\nDescription=Show the living-room TV as a media player\n\n[Service]\nExecStart=%h/.local/bin/rimokon mpris\n\n[Install]\nWantedBy=graphical-session.target\nAlias=beam-mpris.service\n"

// What v0.13.0's installer left of a copied beam-mpris.service: links to our unit, under both names.
// An uninstall takes those out, and nothing that isn't ours.
func TestUninstallTakesOutTheUnitsLinks(t *testing.T) {
	const units = ".config/systemd/user/"
	for _, mine := range []string{"", "beam-mpris.service", "rimokon-mpris.service", "graphical-session.target.wants/beam-mpris.service"} {
		t.Run("mine: "+mine, func(t *testing.T) {
			f := newFixture(t)
			ours := f.srcPath("examples/systemd/rimokon-mpris.service")
			writeFile(t, ours, stockUnit, 0o644)
			links := map[string]string{"beam-mpris.service": "rimokon-mpris.service", "rimokon-mpris.service": ours,
				"graphical-session.target.wants/beam-mpris.service": "../beam-mpris.service", "graphical-session.target.wants/rimokon-mpris.service": "../rimokon-mpris.service"}
			foreign := f.homePath("my.service")
			writeFile(t, foreign, "mine\n", 0o600)
			if mine != "" {
				links[mine] = foreign
			}
			for name, target := range links {
				symlink(t, target, f.homePath(units+name))
			}
			f.wantCode(0)
			for name, target := range links {
				wantLink(t, f.homePath(units+name), target)
			}
			f.wantCode(0, "--uninstall")
			for name, target := range links {
				switch {
				case name == mine:
					wantLink(t, f.homePath(units+name), foreign)
				case mine == "rimokon-mpris.service", mine == "beam-mpris.service" && strings.HasSuffix(name, "/"+mine):
					// what it leads to isn't ours
					wantLink(t, f.homePath(units+name), target)
				default:
					wantAbsent(t, f.homePath(units+name))
				}
			}
		})
	}
}

// A unit of an old name that somebody has copied stays as it is.
func TestInstallLeavesACopiedUnit(t *testing.T) {
	f := newFixture(t)
	writeFile(t, f.srcPath("examples/systemd/rimokon-mpris.service"), stockUnit, 0o644)
	old := f.homePath(".config/systemd/user/beam-mpris.service")
	writeFile(t, old, "[Service]\nExecStart=%h/.local/bin/rimokon mpris\n", 0o644)
	for _, args := range [][]string{nil, {"--uninstall"}} {
		f.wantCode(0, args...)
		wantFile(t, old, "[Service]\nExecStart=%h/.local/bin/rimokon mpris\n")
		wantAbsent(t, f.homePath(".config/systemd/user/rimokon-mpris.service"))
	}
}

func TestRimokonInstallerKeepsOldSettingsAndInstallsCompletions(t *testing.T) {
	for _, args := range [][]string{nil, {"--dev"}} {
		f := newFixture(t)
		t.Setenv("HOME", f.home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
		t.Setenv("RIMOKON_NO_DISCOVERY", "1")
		writeFile(t, f.homePath(".config/beam/config.toml"), "[tv.den]\nkind = 'lg'\nhost = '192.0.2.1'\n", 0600)
		writeFile(t, f.homePath(".config/beam/keys/sentinel"), "paired\n", 0600)
		for _, path := range []string{
			".local/share/bash-completion/completions/rimokon",
			".local/share/zsh/site-functions/_rimokon",
			".config/fish/completions/rimokon.fish",
		} {
			writeFile(t, f.srcPath(path), "fixture\n", 0600)
		}
		f.wantCode(0, args...)
		for _, path := range []string{
			".local/share/bash-completion/completions/rimokon",
			".local/share/zsh/site-functions/_rimokon",
			".config/fish/completions/rimokon.fish",
		} {
			wantLink(t, f.homePath(path), f.srcPath(path))
		}
		wantAbsent(t, f.homePath(".config/rimokon"))
		wantFile(t, f.homePath(".config/beam/keys/sentinel"), "paired\n")
		f.wantCode(0, "--uninstall")
		wantAbsent(t, f.homePath(".config/rimokon"))
		wantFile(t, f.homePath(".config/beam/keys/sentinel"), "paired\n")
	}
}
