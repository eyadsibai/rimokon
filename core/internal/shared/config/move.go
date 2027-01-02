package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/eyadsibai/rimokon/core/internal/shared/naming"
)

// Until v0.13.0 the folders were called beam. Nothing reads them by that name: a command stops while something of
// yours is only there (LeftBehind), and `rimokon settings move` is how they get the new one.

// oldFolder is one of Rimokon's folders, by the name it had: before, and now is its own.
type oldFolder struct {
	what, before, now string
	yours             []string // what's in it that a command mustn't go on without
}

// folders are the settings, state and cache folders, whatever is there. Those in the same place (XDG_STATE_HOME may
// be XDG_CONFIG_HOME's folder) are one, by the first's name.
func folders() (all []oldFolder) {
	for _, o := range []oldFolder{
		{what: "settings", now: ConfigDir(), yours: []string{"config.toml", "config", "keys", "scenes"}},
		{what: "state", now: StateDir(), yours: []string{"learned", "web-token"}},
		{what: "cache", now: CacheDir()},
	} {
		base := filepath.Dir(o.now)
		o.before = filepath.Join(base, naming.Old)
		if i := slices.IndexFunc(all, func(a oldFolder) bool { return same(filepath.Dir(a.now), base) }); i >= 0 {
			all[i].yours = append(all[i].yours, o.yours...)
			continue
		}
		all = append(all, o)
	}
	return all
}

// oldFolders are those that are there by the old name. One that only leads to the new one (the move leaves that)
// isn't old.
func oldFolders() []oldFolder {
	return slices.DeleteFunc(folders(), func(o oldFolder) bool { return !there(o.before) || same(o.before, o.now) })
}

// missed is what of yours is in the old folder alone.
func (o oldFolder) missed() (names []string) {
	for _, name := range o.yours {
		if name == "config" && (there(filepath.Join(o.now, "config.toml")) || there(filepath.Join(o.before, "config.toml"))) {
			continue // the backup that its conversion left
		}
		if inUse(filepath.Join(o.before, name)) && !inUse(filepath.Join(o.now, name)) {
			names = append(names, name)
		}
	}
	return names
}

// OldFolder is a folder that's there by the name it had, for rimokon doctor: what's wrong, and what to do. Stops: no
// command works until then.
type OldFolder struct {
	Title, Detail, Fix string
	Stops              bool
}

// OldFolders are those that are still there.
func OldFolders() (said []OldFolder) {
	for _, o := range oldFolders() {
		f := OldFolder{Title: o.what + " folder", Detail: o.before + " is still there, and Rimokon reads only " + o.now,
			Fix: "rimokon settings move brings what's missing there, then remove the old one"}
		if names := o.missed(); len(names) > 0 {
			f.Stops, f.Detail, f.Fix = true, o.has(names), "rimokon settings move"
		}
		said = append(said, f)
	}
	return said
}

// has says what of yours is only in the old folder.
func (o oldFolder) has(names []string) string {
	return o.before + " still has " + strings.Join(names, ", ") + ", and Rimokon reads only " + o.now + " now"
}

// managed is why the folder isn't moved, or nil: another tool looks after it.
func (o oldFolder) managed() error {
	link, to, err := ledOut(o.before)
	if err != nil || link == "" {
		return err
	}
	return fmt.Errorf("%s is a link to %s, so another tool looks after %s and it isn't moved; "+
		"in your dotfiles (home-manager, stow), make it %s, then run rimokon settings move again", link, to, o.before, o.now)
}

// ledOut is the first link that leads out of the folder dir (dir itself may be one), and where
// to; "" when none does.
func ledOut(dir string) (link, to string, err error) {
	if isLink(dir) {
		return dir, resolve(dir), nil
	}
	root := resolve(dir)
	err = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.Type()&fs.ModeSymlink == 0 {
			return err
		}
		if at := resolve(path); at != root && !strings.HasPrefix(at, root+string(filepath.Separator)) {
			link, to = path, at
			return fs.SkipAll
		}
		return nil
	})
	return link, to, err
}

// move gives the folder its new name and leaves the old one as a link to it, in one step where
// the file system can: the new name is made a link to itself first, which there() takes
// for nothing, and the two are swapped. Elsewhere there's a moment with no old name.
func (o oldFolder) move() (moved bool, err error) {
	// What's there is an empty folder, or the link of one that was stopped before the swap. Something put in the
	// folder since then keeps it (rmdir)
	if isLink(o.now) && !there(o.now) {
		err = os.Remove(o.now)
	} else if err = syscall.Rmdir(o.now); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err == nil {
		err = os.Symlink(naming.New, o.now)
	}
	if err != nil {
		return false, err
	}
	if exchange(o.before, o.now) == nil {
		return true, nil
	}
	if err := os.Remove(o.now); err != nil {
		return false, err
	}
	if err := rename(o.before, o.now); err != nil {
		return false, err
	}
	return true, o.link()
}

// link leaves the old name as a link to the new one: a program of an older version that's still running goes on
// finding the same files and the same locks, rather than making a folder of its own.
func (o oldFolder) link() error {
	if err := os.Symlink(naming.New, o.before); errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("a Beam that was running has made %s again: stop it, then remove that folder", o.before)
	} else if err != nil {
		return fmt.Errorf("%s has the new name, but %s couldn't be left as a link: %w", o.now, o.before, err)
	}
	return nil
}

// toNew gives the folder its new name; where there's one by that name already, it brings what that one lacks. What
// stays is in left.
func (o oldFolder) toNew(out io.Writer) (left []error) {
	if !inUse(o.now) {
		if why := o.managed(); why != nil {
			return []error{why}
		}
		moved, err := o.move()
		if moved {
			fmt.Fprintf(out, "moved %s to %s\n", o.before, o.now)
		}
		if err != nil && (moved || !inUse(o.now)) { // (in use: something was put there meanwhile)
			return []error{err}
		} else if moved {
			return nil
		}
	}
	return o.bring(out)
}

// bring moves what's in the old folder, and isn't in the new one, to that one. Nothing is written over, and a link
// stays where it is: another tool made it.
func (o oldFolder) bring(out io.Writer) (left []error) {
	if isLink(o.now) {
		return []error{fmt.Errorf("%s is a link. Move the settings by hand or replace the link with a folder", o.now)}
	}
	if isLink(o.before) {
		return []error{o.managed()}
	}
	var stays []string
	var all func(in string) error
	all = func(in string) error {
		entries, err := os.ReadDir(filepath.Join(o.before, in))
		if err != nil {
			return err
		}
		for _, e := range entries {
			name := filepath.Join(in, e.Name())
			if name == settingsLock { // held by this command
				continue
			}
			from, to := filepath.Join(o.before, name), filepath.Join(o.now, name)
			link, _, err := ledOut(from)
			if err != nil {
				return err
			}
			st, err := os.Lstat(to)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			switch whole := link == "" && !inUse(to); {
			case whole:
				if err := syscall.Rmdir(to); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return err
				}
				if err := rename(from, to); err != nil {
					return err
				}
				fmt.Fprintf(out, "moved %s to %s\n", from, to)
			case e.IsDir() && (st == nil || st.IsDir()): // some of what's in it
				if info, err := e.Info(); err != nil {
					return err
				} else if err := os.Mkdir(to, info.Mode().Perm()); err != nil && !errors.Is(err, fs.ErrExist) {
					return err
				}
				if err := all(name); err != nil {
					return err
				}
				syscall.Rmdir(from) // only if it's empty now
			default:
				stays = append(stays, name)
			}
		}
		return nil
	}
	if err := all(""); err != nil {
		left = append(left, err)
	}
	if len(stays) > 0 {
		const few = 5
		names := strings.Join(stays[:min(len(stays), few)], ", ")
		if len(stays) > few {
			names += fmt.Sprintf(" and %d more", len(stays)-few)
		}
		return append(left, fmt.Errorf("%s still has %s, which %s has too or another tool made (a link): only %s is read, "+
			"so copy what you still need, then remove %s", o.before, names, o.now, o.now, o.before))
	}
	if len(left) > 0 {
		return left
	}
	if err := os.Remove(filepath.Join(o.before, settingsLock)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return []error{err}
	}
	if err := syscall.Rmdir(o.before); err != nil {
		return []error{fmt.Errorf("%s: %w", o.before, err)}
	}
	if err := o.link(); err != nil {
		return []error{err}
	}
	return nil
}

// FoldersToMove says whether MoveFolders has anything to do.
func FoldersToMove() bool { return len(oldFolders()) > 0 || oldNamesLearned() }

// MoveFolders is `rimokon settings move`: the settings, state and cache folders get their new name, and what has a
// name of its own inside them too (the log, the settings in the learned file). It says so on out. A folder keeps its
// files and who may read them. It holds the locks for changing the settings, so none is half changed. Each folder is moved
// in one step, so after an interruption the rest can be moved by running it again. What it couldn't do is in left.
func MoveFolders(out io.Writer) (left []error, err error) {
	unlock, err := lockMove()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for _, o := range oldFolders() { // as it is now that nobody changes it
		left = append(left, o.toNew(out)...)
	}
	for before, now := range map[string]string{"beam.log": "rimokon.log", "beam.log.1": "rimokon.log.1", "beam.log.lock": "rimokon.log.lock",
		"../eyad-beam-remote.json": "remote.json"} { // (the touchpad's speed: until v0.12.0 the bar's widget had the remote)
		from, to := filepath.Join(StateDir(), before), filepath.Join(StateDir(), now)
		if there(from) && !there(to) {
			if err := os.Rename(from, to); err != nil {
				left = append(left, err)
			}
		}
	}
	if oldNamesLearned() {
		if err := renameLearned(); err != nil {
			return append(left, err), nil
		}
		fmt.Fprintf(out, "%s has the settings by their new names\n", LearnedFile())
	}
	return left, nil
}

// lockMove holds what somebody who changes the settings holds, in each state folder that's there: the old one's for
// a program of an older version that still runs. Where there's none, the new one is made for it.
func lockMove() (unlock func(), err error) {
	var held []func()
	unlock = func() {
		for _, release := range held {
			release()
		}
	}
	dirs := []string{filepath.Join(filepath.Dir(StateDir()), naming.Old), StateDir()}
	if same(dirs[0], dirs[1]) || !inUse(dirs[0]) {
		dirs = dirs[1:]
	} else if !inUse(dirs[1]) {
		dirs = dirs[:1]
	}
	for _, dir := range dirs {
		release, err := lockSettingsIn(dir)
		if err != nil {
			unlock()
			return nil, err
		}
		held = append(held, release)
	}
	return unlock, nil
}

// inUse says whether something has this path, other than an empty folder. A folder that can't
// be read is in use, and so is a link, wherever it leads.
func inUse(path string) bool {
	if !there(path) {
		return false
	}
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() {
		return true
	}
	dir, err := os.Open(path)
	if err != nil {
		return true
	}
	defer dir.Close()
	_, err = dir.Readdirnames(1)
	return !errors.Is(err, io.EOF)
}

// same says whether two paths lead to the same file or folder.
func same(a, b string) bool {
	inA, errA := os.Stat(a)
	inB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(inA, inB)
}

// there says whether something has this path, if only a link that leads nowhere. A link to
// itself is nothing: `settings move` makes one of the new name just before it swaps the two.
func there(path string) bool {
	if to, err := os.Readlink(path); err == nil && to == filepath.Base(path) {
		return false
	}
	_, err := os.Lstat(path)
	return err == nil || !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
}
