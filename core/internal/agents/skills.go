// Package agents manages the single-file skill shipped in the executable.
package agents

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

//go:generate cp ../../../skills/rimokon/SKILL.md rimokon.skill
//go:embed rimokon.skill
var skill []byte

const marker = ".rimokon-installed"

func stamp(data []byte) []byte {
	return fmt.Appendf(nil, "rimokon skill sha256 %x\n", sha256.Sum256(data))
}

type copyInfo struct {
	state string
	hash  string
}

func inspect(path string) copyInfo {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return copyInfo{state: "not installed"}
	}
	if err != nil {
		return copyInfo{state: err.Error()}
	}
	if !info.IsDir() || info.Mode().Perm()&0222 == 0 {
		return copyInfo{state: "linked, read-only or not a folder"}
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return copyInfo{state: err.Error()}
	}
	if len(entries) != 2 {
		return copyInfo{state: "unmanaged or contains extra files"}
	}
	for _, entry := range entries {
		fi, err := entry.Info()
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0222 == 0 || fi.Size() > 1<<20 || (entry.Name() != marker && entry.Name() != "SKILL.md") {
			return copyInfo{state: "linked, read-only or unmanaged file"}
		}
	}
	data, err := os.ReadFile(filepath.Join(path, "SKILL.md"))
	if err != nil {
		return copyInfo{state: err.Error()}
	}
	saved, err := os.ReadFile(filepath.Join(path, marker))
	if err != nil {
		return copyInfo{state: err.Error()}
	}
	if !bytes.Equal(saved, stamp(data)) {
		return copyInfo{state: "modified or unmanaged"}
	}
	state := "out of date"
	if bytes.Equal(data, skill) {
		state = "current"
	}
	return copyInfo{state: state, hash: string(saved)}
}

// change takes the snapshot that status reported. Check again after staging,
// before moving anything. Keep the marker and instructions together throughout.
func change(path string, before copyInfo, action string) (string, error) {
	if before.state == "not installed" && action == "remove" {
		return before.state, nil
	}
	if before.state != "not installed" && before.hash == "" {
		return "", fmt.Errorf("%s; left in place", before.state)
	}
	if before.state == "current" && action == "install" {
		return "already current", nil
	}
	stage, err := os.MkdirTemp(filepath.Dir(path), ".rimokon-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(stage) // empty after success or a successful rollback
	next := filepath.Join(stage, "new")
	if action == "install" {
		if err := os.Mkdir(next, 0700); err != nil {
			return "", err
		}
		defer os.RemoveAll(next)
		if err := os.WriteFile(filepath.Join(next, "SKILL.md"), skill, 0600); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(next, marker), stamp(skill), 0600); err != nil {
			return "", err
		}
	}
	if inspect(path) != before {
		return "", errors.New("the skill changed during the operation; try again")
	}
	old := filepath.Join(stage, "old")
	if before.hash != "" {
		if err := os.Rename(path, old); err != nil {
			return "", err
		}
	}
	if action == "install" {
		if err := os.Rename(next, path); err != nil {
			if before.hash != "" {
				if restore := os.Rename(old, path); restore != nil {
					return "", fmt.Errorf("%w; could not restore %s: %v", err, old, restore)
				}
			}
			return "", err
		}
		if before.hash == "" {
			return "installed", nil
		}
	}
	if err := os.RemoveAll(old); err != nil {
		return "", err
	}
	if action == "remove" {
		return "removed", nil
	}
	return "updated", nil
}
