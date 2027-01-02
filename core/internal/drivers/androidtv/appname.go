package androidtv

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// A TV says by itself which app is in front, some a moment after the rest. A status waits for that. A
// TV that said nothing several statuses in a row (its remote service isn't the keyboard in use, say) isn't
// waited for again for a while: each status would take longer for nothing. That's noted in one
// file per TV.

// appWait is how long a status waits for the app.
var appWait = time.Second

const (
	silentTimes = 3                // after so many statuses in a row without the app, none waits for it
	silentFor   = 10 * time.Minute // for so long
)

// silentNote is the file of this TV, which is known by its key.
func (s *session) silentNote() string {
	key := s.r.Peer().Key
	return filepath.Join(config.StateDir(), "androidtv-silent-"+key[:min(len(key), 16)])
}

// silentBefore is in how many statuses in a row the TV hadn't said its app, silentTimes at most. A note
// that has had its time leaves room for one more try, and so does one from the future (the clock went
// back since): it can't say how old it is.
func silentBefore(note string) int {
	st, err := os.Stat(note)
	if err != nil {
		return 0
	}
	data, _ := os.ReadFile(note) // one that can't be read is as good as none
	n, _ := strconv.Atoi(string(data))
	n = min(max(n, 0), silentTimes)
	if age := time.Since(st.ModTime()); n == silentTimes && (age < 0 || age >= silentFor) {
		n--
	}
	return n
}

// oweApp says whether the TV is on and could say its app, and hasn't.
func oweApp(st remotev2.State) bool {
	return st.On && st.App == "" && st.Features&remotev2.FeatureIME != 0
}

// settleStatus waits for what a status shows: the volume, and for a moment the app.
func (s *session) settleStatus(ctx context.Context) {
	note := s.silentNote()
	silent, wait := silentBefore(note), appWait
	if silent == silentTimes {
		wait = 0
	}
	began := time.Now()
	s.settle(ctx, func(st remotev2.State) bool {
		return hasVolume(st) && (!oweApp(st) || time.Since(began) >= wait)
	})
	st := s.r.State()
	switch {
	case st.App != "" && silent > 0:
		os.Remove(note)
	case oweApp(st) && wait > 0 && time.Since(began) >= wait: // (one that's cut short says nothing about the TV)
		// a note that can't be written only costs the next status its wait
		config.WritePrivate(note, []byte(strconv.Itoa(silent+1)))
	}
}
