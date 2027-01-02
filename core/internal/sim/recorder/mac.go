package recorder

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/netdial"
)

// RimokonSound is what records on a Mac: the small app inside the Rimokon app (macos/Sources/Sound), by its name.
const RimokonSound = "Rimokon Sound"

// Open is macOS's open, for that app alone. As the real one it starts it in a session of its own, and doesn't wait for it.
func Open(args []string) int {
	if len(args) < 4 || args[0] != "-n" || args[1] != "-g" || filepath.Base(args[2]) != RimokonSound+".app" || args[3] != "--args" {
		return refuse("open", fmt.Sprintf("it's for %s alone, and not for %q", RimokonSound, args))
	}
	if fails("open") {
		fmt.Fprintf(os.Stderr, "_LSOpenURLsWithCompletionHandler() failed for the application %s with error -10810.\n", args[2])
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		return refuse("open", err.Error())
	}
	app := exec.Command(self)
	app.Args = append([]string{RimokonSound}, args[4:]...)
	app.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := app.Start(); err != nil {
		return refuse("open", err.Error())
	}
	return 0
}

// Microphone is that app as it records. It sends what it hears to a socket, in parts of a letter, a length in 4 bytes and as
// many bytes: an s is sound, an e why there's none. It's asked to end by nobody writing there any more, and sends the rest.
func Microphone(args []string) int {
	if len(args) != 2 || args[0] != "--microphone" {
		return refuse(RimokonSound, fmt.Sprintf("it can't do %q", args))
	}
	time.AfterFunc(time.Minute, func() { os.Exit(1) }) // whatever happens: it's nobody's child
	slow, _ := time.ParseDuration(os.Getenv("MIC_STUB_SLOW"))
	time.Sleep(slow)
	line, err := netdial.Dialer{}.DialContext(context.Background(), "unix", args[1])
	if err != nil {
		return 1 // nobody wants it any more
	}
	defer line.Close()
	asked := make(chan os.Signal, 1)
	go func() {
		io.Copy(io.Discard, line)
		asked <- hungUp{}
	}()
	out, why := &parts{to: line}, os.Getenv("MIC_STUB_WHY")
	if why != "" {
		Entry{Name: RimokonSound}.write() // (it's there, and doesn't record)
	} else {
		Entry{Name: RimokonSound, Argv: args}.write()
		if fails("RimokonSound") {
			return 1
		}
		gone := sounds(RimokonSound, out, asked)
		out.flush()
		switch then := os.Getenv("MIC_STUB_THEN"); {
		case !gone:
			return 0
		case then == "crash":
			line.Write([]byte{'s', 0, 0, 5, 220, 1})
			return 1
		case then == "odd":
			io.WriteString(line, "HTTP/1.1 400 Bad Request\r\n\r\n")
			<-asked
			return 0
		}
		why = "the microphone was disconnected"
	}
	out.send('e', []byte(why))
	<-asked
	return 0
}

// hungUp is the other end being closed.
type hungUp struct{}

func (hungUp) Signal()        {}
func (hungUp) String() string { return "hung up" }

// parts sends sound in pieces of a size, and holds back what's less than that.
type parts struct {
	to   io.Writer
	held []byte
}

func (p *parts) Write(b []byte) (int, error) {
	const size = 1500
	for p.held = append(p.held, b...); len(p.held) >= size; p.held = p.held[size:] {
		if err := p.send('s', p.held[:size]); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

func (p *parts) flush() {
	p.send('s', p.held)
	p.held = nil
}

func (p *parts) send(kind byte, body []byte) error {
	_, err := p.to.Write(append(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(body))), body...))
	return err
}
