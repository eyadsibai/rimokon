//go:build linux || darwin

package rimokon

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return string(b)
}

func TestForget_WithoutKeysFolder(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.0.0.10'\n[tv.den_2]\nkind = 'lg'\nhost = '127.0.0.11'\n")
	h.Rimokon("forget", "den").Want(0, "forgot den\n", "")
	want := "default = 'den_2'\n[tv.den_2]\nkind = 'lg'\nhost = '127.0.0.11'\n"
	if got := readText(t, h.Path("config/rimokon/config.toml")); got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}

}

// A TV that isn't paired is known by its ID and MAC address, which go with it. A speaker and another TV may have
// almost the same name, and keep theirs.
func TestForget_WhatATVIsKnownBy(t *testing.T) {
	t.Parallel()
	h := contract.New(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'dlna'\nhost = '127.0.0.10'\n[tv.den_2]\nkind = 'dlna'\nhost = '127.0.0.11'\n" +
		"[speaker.den]\nkind = 'sonos'\nhost = '127.0.0.12'\n")
	known := h.Path("state/rimokon/known")
	must(t, os.MkdirAll(known, 0o700))
	for _, name := range []string{"dlna.den.json", "dlna.den_2.json", "sonos.den.json"} {
		must(t, os.WriteFile(filepath.Join(known, name), []byte(`{"host":"127.0.0.10","mac":"02:00:00:00:00:51","id":"uuid:1"}`), 0o600))
	}
	h.Rimokon("forget", "den").Want(0, "forgot den\n", "")
	left, err := os.ReadDir(known)
	must(t, err)
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"dlna.den_2.json", "sonos.den.json"}) {
		t.Errorf("still there: %q", names)
	}
}

func TestForget_WhenKeysCantBeListedOrRemoved(t *testing.T) {
	t.Parallel()
	const (
		conf  = "default = 'den'\n[tv.den]\nkind = 'lg'\nhost = '127.0.0.10'\n[tv.den_2]\nkind = 'lg'\nhost = '127.0.0.11'\n"
		after = "default = 'den_2'\n[tv.den_2]\nkind = 'lg'\nhost = '127.0.0.11'\n"
	)

	t.Run("non-empty directory at key path with spaces", func(t *testing.T) {
		t.Parallel()
		h := contract.New(t)
		h.File("config/rimokon/config.toml", conf, 0o600)
		keysDir := h.Path("config/rimokon/keys")
		denKey := filepath.Join(keysDir, "den.my backup")
		den2Key := filepath.Join(keysDir, "den_2.lg-client-key")
		must(t, os.MkdirAll(denKey, 0o700))
		must(t, os.WriteFile(filepath.Join(denKey, "stuck"), []byte("block"), 0o600))
		must(t, os.WriteFile(den2Key, []byte("other"), 0o600))

		h.Rimokon("forget", "den").WantMatch(1, "",
			regexp.QuoteMeta("rimokon: can't remove "+denKey+": ")+`.+; fix that and run rimokon forget again\n`)
		if got := readText(t, h.Path("config/rimokon/config.toml")); got != conf {
			t.Errorf("config changed on failure:\n%s", got)
		}
		log := readText(t, h.Path("state/rimokon/rimokon.log"))
		for _, leak := range []string{"den.my", "backup"} {
			if strings.Contains(log, leak) {
				t.Errorf("rimokon.log leaked %q:\n%s", leak, log)
			}
		}

		must(t, os.Remove(filepath.Join(denKey, "stuck")))
		h.Rimokon("forget", "den").Want(0, "forgot den\n", "")
		if got := readText(t, h.Path("config/rimokon/config.toml")); got != after {
			t.Errorf("config after retry:\n%s", got)
		}
		if _, err := os.Lstat(denKey); !os.IsNotExist(err) {
			t.Errorf("den key still present: %v", err)
		}
		if got := readText(t, den2Key); got != "other" {
			t.Errorf("den_2 key = %q", got)
		}

	})

	if os.Geteuid() == 0 {
		return
	}
	for _, c := range []struct {
		name string
		mode os.FileMode
	}{
		{"unreadable keys folder", 0},
		{"read-only keys folder", 0o500},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := contract.New(t)
			h.File("config/rimokon/config.toml", conf, 0o600)
			keysDir := h.Path("config/rimokon/keys")
			must(t, os.MkdirAll(keysDir, 0o700))
			denKey := filepath.Join(keysDir, "den.lg-client-key")
			den2Key := filepath.Join(keysDir, "den_2.lg-client-key")
			must(t, os.WriteFile(denKey, []byte("secret"), 0o600))
			must(t, os.WriteFile(den2Key, []byte("other"), 0o600))

			must(t, os.Chmod(keysDir, c.mode))
			t.Cleanup(func() { os.Chmod(keysDir, 0o700) })
			wantErr := "rimokon: can't read " + keysDir + ": permission denied\n"
			if c.mode != 0 {
				wantErr = "rimokon: can't remove " + denKey + ": permission denied; fix that and run rimokon forget again\n"
			}
			h.Rimokon("forget", "den").Want(1, "", wantErr)
			if got := readText(t, h.Path("config/rimokon/config.toml")); got != conf {
				t.Errorf("config changed on failure:\n%s", got)
			}

			must(t, os.Chmod(keysDir, 0o700))
			if readText(t, denKey) != "secret" || readText(t, den2Key) != "other" {
				t.Errorf("keys changed: den=%q den_2=%q", readText(t, denKey), readText(t, den2Key))
			}
			h.Rimokon("forget", "den").Want(0, "forgot den\n", "")
			if got := readText(t, h.Path("config/rimokon/config.toml")); got != after {
				t.Errorf("config after retry:\n%s", got)
			}
			if _, err := os.Lstat(denKey); !os.IsNotExist(err) {
				t.Errorf("den key still present: %v", err)
			}
			if got := readText(t, den2Key); got != "other" {
				t.Errorf("den_2 key = %q", got)
			}

		})
	}
}
