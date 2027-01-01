package mqtt

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A set to one TV may take eight seconds; a press for another lives for three.
func TestAnUnansweredCommandDoesNotEatTheOtherRoomsPress(t *testing.T) {
	sandbox(t)
	slow := &stuck{started: make(chan struct{})}
	fast := &counted{}
	names := []Export{{Kind: "tv", Name: "den"}, {Kind: "tv", Name: "bed"}}
	field := []Field{{Key: "power", Component: "switch", Writable: true}}
	x, err := Review(Profile{Broker: "mqtts://broker.example:8883", Export: names}, t.TempDir()+"/owners", []Target{
		{Export: names[0], Device: slow, Fields: field}, {Export: names[1], Device: fast, Fields: field},
	})
	if err != nil {
		t.Fatal(err)
	}
	b := &countingBus{retained: map[string]string{}, ready: make(chan struct{}), messages: make(chan Message, 8), lost: make(chan struct{})}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- x.Serve(ctx, b, time.Minute) }()
	defer func() { stop(); <-done }()
	select {
	case <-b.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("not online")
	}
	power := func(name string) Message {
		want := "/" + x.manifest.Approved["tv/"+name].ID + "/power/set"
		for _, topic := range b.topics {
			if strings.HasSuffix(topic, want) {
				return Message{Topic: topic, Payload: "ON", At: time.Now()}
			}
		}
		t.Fatal("no command for " + name)
		return Message{}
	}
	b.messages <- power("den")
	select {
	case <-slow.started:
	case <-time.After(3 * time.Second):
		t.Fatal("first press never started")
	}
	b.messages <- power("bed")
	for limit := time.Now().Add(time.Second); fast.writes.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(limit) {
			t.Fatal("a TV that never answered held up a different room")
		}
	}
	if slow.ended.Load() {
		t.Error("wrong room's command cancelled")
	}
}

type heldPress struct {
	counted
	calls   chan string
	release chan struct{}
	ended   chan error
}

func holdPress() *heldPress {
	return &heldPress{calls: make(chan string, 24), release: make(chan struct{}), ended: make(chan error, 24)}
}

func (d *heldPress) Set(ctx context.Context, k, v string) error {
	d.calls <- v
	select {
	case <-d.release:
	case <-ctx.Done():
	}
	d.ended <- ctx.Err()
	return ctx.Err()
}

func TestBrokerLossFinishesOnlyThePressThatStarted(t *testing.T) {
	d := holdPress()
	b, stop, done := served(t, d, nil)
	defer stop()
	topic := b.command(t)
	b.messages <- Message{Topic: topic, Payload: "ON", At: time.Now()}
	<-d.calls
	select {
	case b.messages <- Message{Topic: topic, Payload: "OFF", At: time.Now()}:
	case <-time.After(time.Second):
		t.Error("the bridge couldn't even notice that the broker went away")
	}
	close(b.lost)
	close(d.release)
	if err := <-done; !errors.Is(err, ErrLink) {
		t.Error(err)
	}
	if err := <-d.ended; err != nil {
		t.Fatalf("the first press was cut short: %v", err)
	}
	if len(d.calls) != 0 {
		t.Fatal("a press from the old session followed the first")
	}
}

func TestBurstDropsTheOldestWaitingPressAndSaysSoOnce(t *testing.T) {
	d := holdPress()
	var notes []string
	b, stop, done := served(t, d, func(line string) { notes = append(notes, line) })
	defer stop()
	topic := b.command(t)
	b.messages <- Message{Topic: topic, Payload: "ON", At: time.Now()}
	<-d.calls
	for _, v := range []string{"OFF", "OFF", "ON", "OFF", "ON", "ON", "OFF", "ON", "OFF", "ON"} {
		select {
		case b.messages <- Message{Topic: topic, Payload: v, At: time.Now()}:
		case <-time.After(time.Second):
			t.Fatal("a burst blocked delivery")
		}
	}
	close(d.release)
	for _, v := range []string{"ON", "OFF", "ON", "ON", "OFF", "ON", "OFF", "ON"} {
		select {
		case got := <-d.calls:
			if got != v {
				t.Errorf("press %s, want %s", got, v)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("lost a current press")
		}
	}
	stop()
	<-done
	if len(notes) != 1 || !strings.Contains(notes[0], "dropped") || len(d.calls) != 0 {
		t.Fatalf("overflow: %v, extra writes %d", notes, len(d.calls))
	}
}

// A slider drag is one intent. Its last value keeps its place relative
// to buttons pressed meanwhile. Only the state read afterwards is shared.
func TestOnlyTheLatestWaitingVolumeIsUsed(t *testing.T) {
	_, _, _, exports, path := setup(t)
	d := holdPress()
	x, err := Review(Profile{Broker: "mqtts://broker.example:8883", Export: exports}, path, []Target{
		{Export: exports[0], Device: d, Fields: []Field{
			{Key: "power", Component: "switch", Writable: true}, {Key: "volume", Component: "number", Writable: true, Max: 100},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	bus := &countingBus{retained: map[string]string{}, ready: make(chan struct{}), messages: make(chan Message), lost: make(chan struct{})}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- x.Serve(ctx, bus, time.Minute) }()
	defer func() { stop(); <-done }()
	select {
	case <-bus.ready:
	case <-time.After(3 * time.Second):
		t.Fatal("not ready")
	}
	power := bus.command(t)
	var vol string
	for _, k := range bus.topics {
		if strings.HasSuffix(k, "/volume/set") {
			vol = k
		}
	}
	if vol == "" {
		t.Fatal("no volume topic")
	}
	send := func(topic, v string) {
		t.Helper()
		select {
		case bus.messages <- Message{Topic: topic, Payload: v, At: time.Now()}:
		case <-time.After(time.Second):
			t.Fatal("didn't accept " + topic)
		}
	}
	send(power, "ON")
	<-d.calls
	send(vol, "13")
	send(power, "OFF")
	send(vol, "22")
	send("sentinel", "")
	close(d.release)
	for _, want := range []string{"OFF", "22"} {
		select {
		case got := <-d.calls:
			if got != want {
				t.Fatalf("applied %q; wanted %q", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no next press")
		}
	}
}

// A new session never reads a TV mid-scene or brings its old reading
// back. The rest of the installation comes online without waiting for it.
func TestRestartWhileADeviceIsStillWaking(t *testing.T) {
	x, _, _, _, _ := setup(t)
	d := holdPress()
	x.targets[0].Device = d
	x.manifest.Approved["tv/den"] = authorization{ID: strings.Repeat("a", 26), Revision: fingerprint(x.targets[0]), Fields: x.targets[0].Fields}
	w := newWrites(len(x.targets))
	ctx, stop := context.WithCancel(t.Context())
	defer func() { stop(); w.join() }()
	open := func() (*countingBus, chan error) {
		t.Helper()
		b := &countingBus{retained: map[string]string{}, ready: make(chan struct{}), messages: make(chan Message), lost: make(chan struct{})}
		ended := make(chan error, 1)
		go func() { ended <- x.serve(ctx, b, time.Minute, w) }()
		return b, ended
	}
	b, done := open()
	<-b.ready
	b.messages <- Message{Topic: b.command(t), Payload: "ON", At: time.Now()}
	<-d.calls
	close(b.lost)
	select {
	case err := <-done:
		if !errors.Is(err, ErrLink) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		stop()
		<-done
		t.Fatal("the session waited for the TV")
	}
	baseline := d.reads.Load()
	b, done = open()
	defer func() { stop(); <-done }()
	select {
	case <-b.ready:
	case <-time.After(time.Second):
		t.Fatal("a slow wake held up the new session")
	}
	if d.reads.Load() != baseline {
		t.Fatal("read state while the TV was waking")
	}
	var available string
	for _, field := range x.fields {
		if field.Key == "power" {
			available = field.base + "available"
		}
	}
	b.Lock()
	got := b.retained[available]
	b.Unlock()
	if got != "offline" {
		t.Fatalf("availability before a new read: %q", got)
	}
	close(d.release)
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		b.Lock()
		value := b.retained[available]
		b.Unlock()
		if value == "online" {
			break
		}
		if time.Now().After(end) {
			t.Fatal("never verified the TV when the command finished")
		}
	}
	if d.reads.Load() != baseline+1 || len(d.calls) != 0 {
		t.Fatal("replayed or failed to check the result")
	}
}
