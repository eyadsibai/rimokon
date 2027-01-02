package lg

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/runtime"
)

// A pipe already watching this TV can vouch for one HDMI -> Sound Share
// transition. A separate close process needs proof that the pipe is still
// there. Hold a lock for this visit only: even a crashed remote loses it.
type soundVisit struct {
	last string
	file *os.File
	path string
}

func (v *soundVisit) end() {
	if v.file != nil {
		// A second remote may since have published a newer visit.
		if here, err := os.Stat(v.path); err == nil {
			if mine, err := v.file.Stat(); err == nil && os.SameFile(here, mine) {
				os.Remove(v.path)
			}
		}
		v.file.Close()
		v.file = nil
	}
	v.last = ""
}

func (v *soundVisit) observe(tv *TV, msg message) {
	if tv.eventsLost.Load() {
		v.end()
		return
	}
	payload := payloadOf(msg)
	switch msg.Get("id") {
	case "pw":
		state, _ := payload.Get("state").(string)
		if !powerOn(state) {
			v.end()
		}
	case "fg":
		id, _ := payload.Get("appId").(string)
		if id != "" && id == v.last {
			return
		}
		before := v.last
		v.end()
		v.last = id
		if id == apps.SoundShare && hdmiInput(before) != "" {
			v.path = tv.visitPath()
			v.file = watchInput(v.path, before)
		}
	}
}

func (tv *TV) visitPath() string {
	dir, err := runtime.Dir("rimokon-lg")
	if err != nil || tv.shown == "" {
		return ""
	}
	tag := sha256.Sum256([]byte(tv.conf.name + "\x00" + tv.host + "\x00" + tv.port + "\x00" + tv.shown))
	return filepath.Join(dir, fmt.Sprintf("share-%x", tag))
}

// Lock before publishing the transition, never relock an older visit's file.
func watchInput(path, id string) *os.File {
	if path == "" {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".input-")
	if err != nil {
		return nil
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
		if _, err = f.WriteString(id); err == nil && os.Rename(f.Name(), path) == nil {
			return f
		}
	}
	f.Close()
	os.Remove(f.Name())
	return nil
}

func (tv *TV) previousHDMI() (string, os.FileInfo) {
	f, err := os.Open(tv.visitPath())
	if err != nil {
		return "", nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return "", nil
	}
	if age := time.Since(info.ModTime()); age < 0 || age > 2*time.Minute {
		return "", nil
	}
	id, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil || !errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
		return "", nil
	}
	return string(id), info
}
