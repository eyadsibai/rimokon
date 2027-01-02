package cec

import (
	"math"
	"os"
	"strconv"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// secs prints whole seconds without a decimal point. A fractional test cap keeps the decimal point
// even in a wait such as 3.0s.
type secs struct {
	n     float64
	float bool
}

func (s secs) String() string {
	if s.float {
		return jsonv.FloatRepr(s.n)
	}
	return strconv.FormatFloat(s.n, 'f', 0, 64)
}

func (s secs) plus(o secs) secs { return secs{s.n + o.n, s.float || o.float} }

func (s secs) dur() time.Duration { return time.Duration(s.n * float64(time.Second)) }

// USB adapters can take a second or two to open. Most commands take less than a second, but libcec
// retries when the TV is silent.
type waits struct {
	lock    secs // for another command (the bar's status, the remote) to let the adapter go
	open    secs // for cec-client to open the adapter
	command secs // for one command's answer
	active  secs // `as` in single-command mode waits up to 15 s for the switch itself
	list    secs // cec-client -l
	poll    secs // the pipe asks the TV's power this often
	stop    secs // for a cec-client sent SIGINT to close the adapter and end, before it's killed
}

// idle is how long the remote and the pipe hold the adapter unused before letting it go,
// so the bar's status and other commands get it between bursts of keys. Not capped.
const idle = 3 * time.Second

// MaxSteps is how many times vol N presses volume up or down at most.
const maxSteps = 60

// waitsNow caps waits in tests so a stuck adapter or lock fails quickly. Give shutdown extra time
// because the tests need to see how cec-client was stopped.
func waitsNow() waits {
	w := waits{lock: secs{n: 20}, open: secs{n: 15}, command: secs{n: 10}, active: secs{n: 25}, list: secs{n: 15},
		poll: secs{n: 15}, stop: secs{n: 5}}
	f, ok := textfmt.ParseFloat(os.Getenv("RIMOKON_TEST_CEC_WAIT"))
	if !ok || !(f > 0) || math.IsInf(f, 1) {
		return w
	}
	w.stop = secs{n: 60}
	capped := secs{n: f, float: f != math.Trunc(f)}
	for _, s := range []*secs{&w.lock, &w.open, &w.command, &w.active, &w.list, &w.poll} {
		if capped.n < s.n { // min(w, cap): the wait itself when they're equal
			*s = capped
		}
	}
	return w
}
