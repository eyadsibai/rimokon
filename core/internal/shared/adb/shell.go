package adb

import (
	"bytes"
	"context"
	"encoding/binary"
	"strconv"
	"strings"
)

// Reply is what a command in the TV's shell said. A TV with Android 6 or older writes its errors among the rest.
type Reply struct {
	Out, Err []byte
	Code     int // its exit status
}

// maxReply is the most that a command may write: the longest dump is a few hundred KB.
const maxReply = 16 << 20

// mark is before the exit status, where the shell itself doesn't say it.
const mark = "~rimokon "

// Shell runs a line in the TV's shell, and waits for its end. Whatever isn't the line's own has to be quoted in
// it. An error is the connection's or ctx's: a command that fails says so in Reply.
func (c *Conn) Shell(ctx context.Context, line string) (Reply, error) {
	if c.v2 {
		b, err := c.run(ctx, "shell,v2,raw:"+line, maxReply)
		if err != nil {
			return Reply{}, err
		}
		return readFrames(b)
	}
	b, err := c.run(ctx, "shell:"+line+"\necho \""+mark+"$?\"", maxReply)
	if err != nil {
		return Reply{}, err
	}
	return readMarked(b)
}

// Exec runs a line and gives the bytes that it writes, as they are, at most limit of them.
func (c *Conn) Exec(ctx context.Context, line string, limit int) ([]byte, error) {
	return c.run(ctx, "exec:"+line, limit)
}

// readFrames reads the shell's own protocol: frames of output (1), errors (2) and the exit status (3), which comes
// last. (AOSP: packages/modules/adb, shell_protocol.h.)
func readFrames(b []byte) (Reply, error) {
	var r Reply
	for len(b) >= 5 {
		id, n := b[0], binary.LittleEndian.Uint32(b[1:5])
		b = b[5:]
		if uint64(n) > uint64(len(b)) {
			break
		}
		data := b[:n]
		b = b[n:]
		switch id {
		case 1:
			r.Out = append(r.Out, data...)
		case 2:
			r.Err = append(r.Err, data...)
		case 3:
			if n != 1 {
				return Reply{}, ErrCut
			}
			r.Code = int(data[0])
			return r, nil
		}
	}
	return Reply{}, ErrCut
}

// readMarked reads what the older shell gives: everything together, through a terminal on Android 5 and 6, which
// ends each line with CR and LF, and the exit status after the mark.
func readMarked(b []byte) (Reply, error) {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	i := bytes.LastIndex(b, []byte(mark))
	if i < 0 {
		return Reply{}, ErrCut
	}
	code, err := strconv.Atoi(strings.TrimRight(string(b[i+len(mark):]), "\n"))
	if err != nil || b[len(b)-1] != '\n' {
		return Reply{}, ErrCut
	}
	return Reply{Out: b[:i], Code: code}, nil
}
