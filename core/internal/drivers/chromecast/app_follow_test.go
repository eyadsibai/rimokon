package chromecast

import (
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
)

// await waits until it is so.
func await(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited for this: ", what)
		}
	}
}

// A call pauses whatever plays on the device, also what a phone sent there, and has the same go on.
func TestWhatPlaysOnTheDeviceIsPausedAndGoesOn(t *testing.T) {
	d, drv := fakeDevice(t)
	link, err := drv.FollowApp(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	now := func() *device.Playing {
		t.Helper()
		p, err := link.Now(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := now(); p != nil {
		t.Errorf("nothing is on it, and it plays %+v", p)
	}
	d.Launch(castv2.MediaReceiver)
	d.SayStatus()
	await(t, "it has the app", func() bool { return link.(appLink).c.Receiver().AppID != "" })
	if p := now(); p != nil {
		t.Errorf("the app plays nothing, and it plays %+v", p)
	}
	d.Play("PLAYING")
	was := now()
	if was == nil || was.State != "playing" || was.ID == "" || was.Package != castv2.MediaReceiver {
		t.Fatalf("it plays %+v", was)
	}
	for _, c := range []struct {
		play  bool
		state string
	}{{false, "paused"}, {true, "playing"}} {
		if err := link.Tell(t.Context(), c.play); err != nil {
			t.Fatal(err)
		}
		if p := now(); p == nil || p.State != c.state || p.ID != was.ID {
			t.Errorf("told to be %s, it's %+v, and was %+v", c.state, p, was)
		}
	}
	set(d, func() { d.Session++ }) // somebody sent the same video again
	if p := now(); p == nil || p.ID == was.ID {
		t.Errorf("another sending of it is %+v, and was %+v", p, was)
	}
	d.Drop()
	await(t, "the connection is lost", func() bool { return link.(appLink).c.Err() != nil })
	if p, err := link.Now(t.Context()); err == nil {
		t.Errorf("the device is gone, and it plays %+v", p)
	}
}
