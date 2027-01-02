// Package runtime keeps sockets, locks and temporary files in private folders.
// A file lock lets just one process use the HDMI-CEC adapter at a time.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"syscall"
	"time"
)

// RefusedError is a folder Dir or PrivateDir won't use: someone else could have made it,
// or could plant files in it.
type RefusedError struct {
	Path string
	Why  string // "it isn't a directory", "another user owns it", "other users can write to it"
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("won't use %s: %s. Remove it, or set XDG_RUNTIME_DIR.", e.Path, e.Why)
}

// PrivateDir creates path with mode 0700 if needed, subject to the umask for parent
// folders. It returns a *RefusedError for links, files, folders owned by someone else
// and folders others can write to. It makes a readable but otherwise safe folder private.
func PrivateDir(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return "", err
	}
	// Mkdir, not MkdirAll: a file or a dangling link there is refused below, not followed
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	st, err := usable(path)
	if err != nil {
		return "", err
	}
	if st.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(path, 0o700); err != nil {
			return "", err
		}
	}
	return path, nil
}

// usable is path as it is, refused (a *RefusedError) when PrivateDir would refuse it.
func usable(path string) (os.FileInfo, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	why := ""
	switch sys, _ := st.Sys().(*syscall.Stat_t); {
	case !st.IsDir():
		why = "it isn't a directory"
	case sys != nil && int(sys.Uid) != os.Getuid():
		why = "another user owns it"
	case st.Mode().Perm()&0o022 != 0:
		why = "other users can write to it"
	}
	if why != "" {
		return nil, &RefusedError{Path: path, Why: why}
	}
	return st, nil
}

// Dir creates a private folder under XDG_RUNTIME_DIR. When that variable is unset,
// use the user's temporary folder on macOS and /tmp/<name>-<uid> elsewhere.
// Check the owner and permissions even if the folder already exists.
func Dir(name string) (string, error) { return dir(name, PrivateDir, canWrite) }

// Find is Dir for who only looks: it writes nothing, and is "" when the folder isn't there.
func Find(name string) (string, error) {
	path, err := dir(name, func(path string) (string, error) {
		_, err := usable(path)
		return path, err
	}, mayWrite)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return path, err
}

func dir(name string, private func(path string) (string, error), writable func(dir string) bool) (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" && goruntime.GOOS == "darwin" {
		if tmp := tempDir(writable); tmp != "" {
			if st, err := os.Stat(tmp); err == nil && ownedBy(st, os.Getuid()) && st.Mode().Perm()&0o022 == 0 {
				base = tmp
			}
		}
	}
	if base == "" {
		var err error
		if base, err = private("/tmp/" + name + "-" + strconv.Itoa(os.Getuid())); err != nil {
			return "", err
		}
	}
	return private(join(base, name))
}

// join adds a slash between base and name only if needed, preserving the rest of the path.
func join(base, name string) string {
	if base == "" || base[len(base)-1] == '/' {
		return base + name
	}
	return base + "/" + name
}

func ownedBy(st os.FileInfo, uid int) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == uid
}

// tempDir returns the absolute path of the first writable folder among TMPDIR, TEMP,
// TMP, /tmp, /var/tmp, /usr/tmp and the working folder. It returns "" if none work.
func tempDir(writable func(dir string) bool) string {
	var dirs []string
	for _, env := range []string{"TMPDIR", "TEMP", "TMP"} {
		if d := os.Getenv(env); d != "" {
			dirs = append(dirs, d)
		}
	}
	dirs = append(dirs, "/tmp", "/var/tmp", "/usr/tmp")
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}
	for _, d := range dirs {
		if abs, err := filepath.Abs(d); err == nil {
			d = abs
		}
		if writable(d) {
			return d
		}
	}
	return ""
}

// canWrite tries creating and removing a file in dir.
func canWrite(dir string) bool {
	f, err := os.CreateTemp(dir, ".rimokon-probe-")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

// mayWrite goes by dir's permissions alone, and writes nothing.
func mayWrite(dir string) bool {
	st, err := os.Stat(dir)
	return err == nil && st.IsDir() && syscall.Access(dir, 2|1) == nil // W_OK|X_OK
}

// ErrBusy is a lock another process (or another open of the file) held for longer than
// Lock waited.
var ErrBusy = errors.New("the lock is held elsewhere")

// Lock takes an exclusive flock on path (made 0600 if it isn't there) and holds it until
// unlock is called. While another holds it, it asks again every 0.1 s until wait has
// passed, then fails with ErrBusy.
func Lock(path string, wait time.Duration) (unlock func(), err error) {
	return LockContext(context.Background(), path, wait)
}

// LockContext is Lock, giving up with ctx's error as soon as ctx is done.
func LockContext(ctx context.Context, path string, wait time.Duration) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	end := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return func() { f.Close() }, nil
		case errors.Is(err, syscall.EINTR):
			continue
		case !errors.Is(err, syscall.EWOULDBLOCK):
			f.Close()
			return nil, err
		}
		if !time.Now().Before(end) {
			f.Close()
			return nil, ErrBusy
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// LockExistingDir takes a nonblocking lock on a private directory itself.
// A rename carries the lock with it. Never recreate a stale path while a
// settings move is between the rename and the compatibility link.
func LockExistingDir(path string) (unlock func(), err error) {
	st, err := usable(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	current, err := f.Stat()
	if err == nil && !os.SameFile(st, current) {
		err = ErrBusy
	}
	if err == nil {
		for {
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if err != syscall.EINTR {
				break
			}
		}
	}
	if err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}
