package simkit

import (
	"encoding/binary"
	"io"
	"time"
)

// mp4Length reads an MP4 as far as its length (moov's mvhd), wherever in the file that is: 0 when it
// has none, or isn't one.
func mp4Length(r io.Reader) time.Duration {
	for {
		var head [16]byte
		if _, err := io.ReadFull(r, head[:8]); err != nil {
			return 0
		}
		size, name := int64(binary.BigEndian.Uint32(head[:])), string(head[4:8])
		switch size -= 8; size {
		case -8: // to the end of the file
			size = 1 << 62
		case -7: // its size comes after its name
			if _, err := io.ReadFull(r, head[8:]); err != nil {
				return 0
			}
			size = int64(binary.BigEndian.Uint64(head[8:])) - 16
		}
		if size < 0 {
			return 0
		}
		switch in := io.LimitReader(r, size); name {
		case "moov":
			return mp4Length(in)
		case "mvhd":
			return movieLength(in)
		default:
			if n, err := io.Copy(io.Discard, in); err != nil || n < size {
				return 0
			}
		}
	}
}

// MP4Sound reads the start of an MP4: whether it has a sound track. known is false when its description isn't
// whole in that, or it isn't one.
func MP4Sound(head []byte) (sound, known bool) {
	movie := boxes(head, "moov")
	if len(movie) != 1 {
		return false, false
	}
	for _, track := range boxes(movie[0], "trak") {
		for _, media := range boxes(track, "mdia") {
			for _, handler := range boxes(media, "hdlr") { // its version and flags, four bytes of nothing, and its kind
				sound = sound || len(handler) >= 12 && string(handler[8:12]) == "soun"
			}
		}
	}
	return sound, true
}

// boxes are what's in the boxes of this name in b, without one that b has only the start of.
func boxes(b []byte, name string) (found [][]byte) {
	for len(b) >= 8 {
		size := int64(binary.BigEndian.Uint32(b))
		if size < 8 || size > int64(len(b)) {
			return found
		}
		if string(b[4:8]) == name {
			found = append(found, b[8:size])
		}
		b = b[size:]
	}
	return found
}

// WAVLength reads the start of a WAV file: how many bytes a second it has, and how long it is by its
// header. ok is false for anything else.
func WAVLength(head []byte) (rate int, lasts time.Duration, ok bool) {
	if len(head) < 12 || string(head[:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return 0, 0, false
	}
	for at := 12; at+8 <= len(head); {
		name, size := string(head[at:at+4]), int64(binary.LittleEndian.Uint32(head[at+4:]))
		at += 8
		switch {
		case name == "fmt " && at+12 <= len(head):
			rate = int(binary.LittleEndian.Uint32(head[at+8:]))
		case name == "data" && rate > 0:
			return rate, time.Duration(float64(size) / float64(rate) * float64(time.Second)), true
		}
		at += int(min(size, 1<<20))
	}
	return 0, 0, false
}

// movieLength is what an mvhd says: its version and flags, two dates, the units in a second, and the
// length in those.
func movieLength(r io.Reader) time.Duration {
	var b [32]byte
	if _, err := io.ReadFull(r, b[:20]); err != nil {
		return 0
	}
	scale, units := uint64(binary.BigEndian.Uint32(b[12:])), uint64(binary.BigEndian.Uint32(b[16:]))
	if b[0] == 1 { // its dates and length are twice as long
		if _, err := io.ReadFull(r, b[20:]); err != nil {
			return 0
		}
		scale, units = uint64(binary.BigEndian.Uint32(b[20:])), binary.BigEndian.Uint64(b[24:])
	}
	if scale == 0 || units/scale > 1<<31 {
		return 0
	}
	return time.Duration(units/scale)*time.Second + time.Duration(units%scale)*time.Second/time.Duration(scale)
}
