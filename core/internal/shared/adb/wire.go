package adb

import (
	"encoding/binary"
	"fmt"
	"io"
)

// ADB's messages: a command of four letters, two numbers, and data. (AOSP: packages/modules/adb,
// docs/dev/protocol.md.)

const (
	cnxn = "CNXN" // who I am: the version, the most data in a message, and a banner
	auth = "AUTH" // what kind of data (below)
	stls = "STLS" // go on with TLS
	open = "OPEN" // a stream: my ID for it, and the service
	okay = "OKAY" // ready for more: my ID, yours
	wrte = "WRTE" // data: my ID, yours
	clse = "CLSE" // the end of a stream: my ID, yours
)

const (
	authToken uint32 = iota + 1
	authSignature
	authPublicKey
)

const (
	// version is the one that lets a side leave checksums out. Every message here has one all the same: Android
	// before 9 checks them.
	version uint32 = 0x01000001
	// maxData is the most that a message to this computer may have. An older TV sends 4096 bytes anyway.
	maxData = 256 << 10
	// oldMaxData is the most that the oldest TVs take in one, before they have said how much.
	oldMaxData = 4096
)

type message struct {
	verb string
	a, b uint32
	data []byte
}

func (m message) bytes() []byte {
	var sum uint32
	for _, b := range m.data {
		sum += uint32(b)
	}
	out := make([]byte, 0, 24+len(m.data))
	out = append(out, m.verb...)
	for _, n := range []uint32{m.a, m.b, uint32(len(m.data)), sum, ^binary.LittleEndian.Uint32(out)} {
		out = binary.LittleEndian.AppendUint32(out, n)
	}
	return append(out, m.data...)
}

// readMessage reads one. What doesn't look like one is ErrNotADB.
func readMessage(r io.Reader) (message, error) {
	var h [24]byte
	if n, err := io.ReadFull(r, h[:]); err != nil {
		if n > 0 && err == io.ErrUnexpectedEOF {
			return message{}, ErrNotADB
		}
		return message{}, err
	}
	number := func(at int) uint32 { return binary.LittleEndian.Uint32(h[at:]) }
	if number(20) != ^number(0) || number(12) > maxData {
		return message{}, ErrNotADB
	}
	m := message{string(h[:4]), number(4), number(8), make([]byte, number(12))}
	if _, err := io.ReadFull(r, m.data); err != nil {
		return message{}, fmt.Errorf("in the middle of a message: %w", err)
	}
	return m, nil
}
