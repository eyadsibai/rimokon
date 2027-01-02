//go:build linux || darwin

package cast

import (
	"net"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
)

func says(t *testing.T, c net.Conn, ns, dest, payload string) *py.Object {
	t.Helper()
	sendReviewCast(t, c, ns, dest, payload)
	msg, err := castv2.ReadFrame(c)
	if err != nil {
		t.Fatal(err)
	}
	v, err := py.Load([]byte(msg.Payload))
	if err != nil {
		t.Fatal(err)
	}
	return py.AsObject(py.AsObject(v).Get("status"))
}

const askStatus = `{"type":"GET_STATUS","requestId":1}`

func TestStandbyAfterSoManyAnswers(t *testing.T) {
	s := newControlSim(t)
	if code, reply := postControl(t, s, `{"standby_after":"x"}`); code != 400 || reply != `{"error": "standby_after is an integer"}` {
		t.Errorf("%d %s", code, reply)
	}
	if err := s.Set(map[string]any{"standby_after": 2}); err != nil {
		t.Fatal(err)
	}
	c := openControlSender(t, s)
	for i, want := range []bool{false, false, true, true} {
		if got := says(t, c, castv2.NSReceiver, castv2.Platform, askStatus).Get("isStandBy"); got != want {
			t.Errorf("answer %d: isStandBy %v", i+1, got)
		}
	}
	if s.State().Get("standby") != true {
		t.Error("its state doesn't say so")
	}
}

// Launching an app turns the TV on and switches it to this input, and so does a video.
func TestACastTurnsTheTVOn(t *testing.T) {
	s := newControlSim(t)
	c := openControlSender(t, s)
	off := func() {
		t.Helper()
		if err := s.Set(map[string]any{"standby": true, "inactive_input": true}); err != nil {
			t.Fatal(err)
		}
		if st := says(t, c, castv2.NSReceiver, castv2.Platform, askStatus); st.Get("isStandBy") != true || st.Get("isActiveInput") != false {
			t.Fatalf("not off: %s", py.Dumps(st, true))
		}
	}
	on := func(how string) {
		t.Helper()
		if s.State().Has("standby") {
			t.Errorf("%s left it off", how)
		}
	}
	off()
	st := says(t, c, castv2.NSReceiver, castv2.Platform, `{"type":"LAUNCH","appId":"`+castv2.MediaReceiver+`","requestId":2}`)
	on("LAUNCH")
	if st.Get("isStandBy") != false || st.Get("isActiveInput") != true {
		t.Errorf("after the launch: %s", py.Dumps(st, true))
	}
	apps, _ := st.Get("applications").([]any)
	if len(apps) != 1 {
		t.Fatalf("no app: %s", py.Dumps(st, true))
	}
	transport, _ := py.AsObject(apps[0]).Get("transportId").(string)
	sendReviewCast(t, c, castv2.NSConnection, transport, `{"type":"CONNECT"}`)
	off()
	says(t, c, castv2.NSMedia, transport, `{"type":"LOAD","requestId":3,"media":{"contentId":"http://127.0.0.1/a.mp4","contentType":"video/mp4"}}`)
	on("LOAD")
}

// A TV that says nothing over HDMI-CEC can't be told from one that's on.
func TestNoCECSaysNothingOfTheTV(t *testing.T) {
	s := newControlSim(t)
	if err := s.Set(map[string]any{"standby": true, "no_cec": true}); err != nil {
		t.Fatal(err)
	}
	st := says(t, openControlSender(t, s), castv2.NSReceiver, castv2.Platform, askStatus)
	if st.Has("isStandBy") || st.Has("isActiveInput") || !st.Has("volume") {
		t.Errorf("%s", py.Dumps(st, true))
	}
}
