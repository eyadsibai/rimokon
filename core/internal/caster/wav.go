package caster

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// wavRate is how many bytes a second a WAV stream has: 48 kHz, in 16 bits, twice (Target.sound).
const wavRate = 48000 * 2 * 2

// wavHolds is how many seconds of sound go in one WAV stream at most. Its header has to say how long it is,
// and the real LG takes that for 2 GiB at most, 3 h 6 min. Longer sound goes on in another stream, and live
// sound too. (A var for the tests.)
var wavHolds = 3 * 3600.0

const longerThanOne = "the sound is longer than one stream: it goes on in another"

// errCut is the end of a WAV stream, or of a part of a file (piece), that's full when there's more.
var errCut = errors.New("the sound is longer than its stream")

// holds is how many seconds of sound fit in its WAV stream from `at` on. That's 2 s more than are left, as a
// length may be rounded, and the real LG stops at the end of what it gets all the same. One that's wrong
// altogether (at is past it) doesn't count.
func (c *Conversion) holds(at float64) float64 {
	if left := c.length - at; left > 0 && left+2 < wavHolds {
		return math.Floor(left + 2)
	}
	return wavHolds
}

// wavOut writes a WAV stream: its header before the first of the sound, so that there's nothing at all when
// there's no sound, and then no more than that says.
type wavOut struct {
	to   io.Writer
	head []byte // nil once it's written
	left int    // the bytes of sound that it still takes
}

// wavFrom is for the sound from `at` seconds on.
func (c *Conversion) wavFrom(at float64, to io.Writer) *wavOut {
	size := int(c.holds(at)) * wavRate
	return &wavOut{to: to, head: wavHeader(uint32(size)), left: size}
}

func wavHeader(size uint32) []byte {
	n := binary.LittleEndian
	h := n.AppendUint32([]byte("RIFF"), 36+size)
	h = n.AppendUint32(append(h, "WAVEfmt "...), 16)
	h = n.AppendUint16(n.AppendUint16(h, 1), 2) // PCM, two channels
	h = n.AppendUint32(n.AppendUint32(h, 48000), wavRate)
	h = n.AppendUint16(n.AppendUint16(h, 4), 16) // the bytes of one moment, and the bits of each channel's
	return n.AppendUint32(append(h, "data"...), size)
}

func (w *wavOut) Write(p []byte) (int, error) {
	if w.head != nil {
		if _, err := w.to.Write(w.head); err != nil {
			return 0, err
		}
		w.head = nil
	}
	n, err := w.to.Write(p[:min(len(p), w.left)])
	if w.left -= n; err == nil && n < len(p) {
		err = errCut
	}
	return n, err
}
