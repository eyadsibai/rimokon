package bluetooth

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// note is what was changed, as it's saved before each change: should Rimokon crash, the next start puts
// it back (Undo).
type note struct {
	Boot    string   `json:"boot,omitempty"`
	Name    string   `json:"name,omitempty"`   // the device's
	Address string   `json:"mac,omitempty"`    // over Bluetooth; "" while it isn't known yet
	Link    string   `json:"link,omitempty"`   // what Rimokon has connected
	Before  string   `json:"before,omitempty"` // the default output before
	Taken   bool     `json:"taken,omitempty"`  // the device's output was made the default one
	Muted   bool     `json:"muted,omitempty"`  // and muted, as the one before was
	Stay    []string `json:"stay,omitempty"`   // what played on the device's output before
	TV      string   `json:"tv,omitempty"`     // the TV whose Bluetooth screen was opened
	Was     string   `json:"was,omitempty"`    // what it showed before
}

// What Rimokon has connected, and ends: the device, or only its sound.
const (
	wholeDevice = "device"
	onlySound   = "sound"
)

// changed is whether anything has to be put back.
func (n note) changed() bool { return n.Taken || n.Link != "" || n.TV != "" }

func (n note) save(file string) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if err := config.WritePrivateSynced(file, b); err != nil {
		return errors.New("couldn't note this computer's sound output, which has to be put back later: " + err.Error())
	}
	return nil
}

// readNote is the note that's there; one that can't be read says nothing, and goes.
func readNote(file string) (n note, left bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return n, false
	}
	if json.Unmarshal(b, &n) != nil {
		dropNote(file)
		return note{}, false
	}
	return n, true
}

func dropNote(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// bootID tells this start of the computer from every other.
func bootID() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

// Left is the device that a crashed Rimokon may have left playing this computer's sound.
func Left(file string) (name string, left bool) {
	n, left := readNote(file)
	return n.Name, left
}
