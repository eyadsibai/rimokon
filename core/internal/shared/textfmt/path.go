package textfmt

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// Splitext takes the last dot in the final path component as the start of the extension.
// Leading dots alone do not count, so ".bashrc" has no extension.
func Splitext(p string) (root, ext string) {
	sep := strings.LastIndexByte(p, '/')
	dot := strings.LastIndexByte(p, '.')
	if dot > sep {
		for i := sep + 1; i < dot; i++ {
			if p[i] != '.' {
				return p[:dot], p[dot:]
			}
		}
	}
	return p, ""
}

// ExpandUser replaces a leading ~ with HOME or the account home if HOME is unset.
// It expands ~name to that account's home and leaves it alone when the lookup fails.
func ExpandUser(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	rest := p[1:]
	if i := strings.IndexByte(rest, '/'); i != 0 && rest != "" {
		name := rest
		if i > 0 {
			name, rest = rest[:i], rest[i:]
		} else {
			rest = ""
		}
		u, err := user.Lookup(name) // ~name: that user's home, as pwd.getpwnam finds it
		if err != nil {
			return p // no such user: kept as is
		}
		if home := strings.TrimRight(u.HomeDir, "/"); home+rest != "" {
			return home + rest
		}
		return "/"
	}
	home, set := os.LookupEnv("HOME")
	if !set { // no HOME at all: the account's home, as pwd.getpwuid finds it
		u, err := user.Current()
		if err != nil || u.HomeDir == "" {
			return p
		}
		home = u.HomeDir
	}
	if out := strings.TrimRight(home, "/") + rest; out != "" {
		return out
	}
	return "/" // HOME set but empty, or "/": "~" is "/"
}

// PathStr removes repeated slashes and single-dot components.
func PathStr(p string) string {
	if p == "" {
		return "."
	}
	abs := strings.HasPrefix(p, "/")
	var parts []string
	for _, part := range strings.Split(p, "/") {
		if part != "" && part != "." {
			parts = append(parts, part)
		}
	}
	out := strings.Join(parts, "/")
	if abs {
		if strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "///") {
			return "//" + out
		}
		return "/" + out
	}
	if out == "" {
		return "."
	}
	return out
}

// Suffix is pathlib's Path.suffix: the last component's extension, "" for ".png" or "a.".
func Suffix(p string) string {
	name := filepath.Base(p)
	if i := strings.LastIndexByte(name, '.'); i > 0 && i < len(name)-1 {
		return name[i:]
	}
	return ""
}

// Exists reports whether path can be read by os.Stat, following links.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
