//go:build linux || darwin

package cast

import (
	"net"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/shared/castv2"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
)

func says(t *testing.T, c net.Conn, ns, dest, payload string) *jsonv.Object {
	t.Helper()
	sendReviewCast(t, c, ns, dest, payload)
	msg, err := castv2.ReadFrame(c)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonv.Load([]byte(msg.Payload))
	if err != nil {
		t.Fatal(err)
	}
	return jsonv.AsObject(jsonv.AsObject(v).Get("status"))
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
			t.Fatalf("not off: %s", jsonv.Dumps(st, true))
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
		t.Errorf("after the launch: %s", jsonv.Dumps(st, true))
	}
	apps, _ := st.Get("applications").([]any)
	if len(apps) != 1 {
		t.Fatalf("no app: %s", jsonv.Dumps(st, true))
	}
	transport, _ := jsonv.AsObject(apps[0]).Get("transportId").(string)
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
		t.Errorf("%s", jsonv.Dumps(st, true))
	}
}

// One that always says "standby" says so of a TV that's on, too, and after a launch.
func TestStuckStandby(t *testing.T) {
	s := newControlSim(t)
	if err := s.Set(map[string]any{"stuck_standby": true}); err != nil {
		t.Fatal(err)
	}
	c := openControlSender(t, s)
	for _, ask := range []string{askStatus, `{"type":"LAUNCH","appId":"` + castv2.MediaReceiver + `","requestId":2}`} {
		if st := says(t, c, castv2.NSReceiver, castv2.Platform, ask); st.Get("isStandBy") != true {
			t.Errorf("%s: %s", ask, jsonv.Dumps(st, true))
		}
	}
	if s.State().Has("standby") {
		t.Error("its TV is off")
	}
}

// A device that takes its time to start an app says nothing of it until the app is up.
func TestALaunchThatTakesItsTime(t *testing.T) {
	s := newControlSim(t)
	if code, reply := postControl(t, s, `{"slow_launch":"x"}`); code != 400 || reply != `{"error": "slow_launch is a number"}` {
		t.Errorf("%d %s", code, reply)
	}
	if err := s.Set(map[string]any{"slow_launch": 0.2}); err != nil {
		t.Fatal(err)
	}
	c := openControlSender(t, s)
	launch := `{"type":"LAUNCH","appId":"` + castv2.MediaReceiver + `","requestId":2}`
	sendReviewCast(t, c, castv2.NSReceiver, castv2.Platform, launch)
	if st := says(t, c, castv2.NSReceiver, castv2.Platform, askStatus); st.Has("applications") {
		t.Errorf("it's up at once: %s", jsonv.Dumps(st, true))
	}
	msg, err := castv2.ReadFrame(c)
	if err != nil || !strings.Contains(msg.Payload, `"requestId":2`) || !strings.Contains(msg.Payload, castv2.MediaReceiver) {
		t.Errorf("the answer to LAUNCH: %s (%v)", msg.Payload, err)
	}
}

// It can refuse the next videos and take the one after them.
func TestRefusesSoManyLoads(t *testing.T) {
	s := newControlSim(t)
	if code, reply := postControl(t, s, `{"refuse_loads":"x"}`); code != 400 || reply != `{"error": "refuse_loads is an integer"}` {
		t.Errorf("%d %s", code, reply)
	}
	if err := s.Set(map[string]any{"refuse_loads": 1}); err != nil {
		t.Fatal(err)
	}
	c := openControlSender(t, s)
	st := says(t, c, castv2.NSReceiver, castv2.Platform, `{"type":"LAUNCH","appId":"`+castv2.MediaReceiver+`","requestId":1}`)
	transport, _ := jsonv.AsObject(st.Get("applications").([]any)[0]).Get("transportId").(string)
	sendReviewCast(t, c, castv2.NSConnection, transport, `{"type":"CONNECT"}`)
	for _, want := range []string{"LOAD_FAILED", "MEDIA_STATUS"} {
		sendReviewCast(t, c, castv2.NSMedia, transport, `{"type":"LOAD","requestId":2,"media":{"contentId":"http://127.0.0.1/a.mp4","contentType":"video/mp4"}}`)
		if msg, err := castv2.ReadFrame(c); err != nil || !strings.Contains(msg.Payload, `"type":"`+want+`"`) {
			t.Errorf("the answer is %s (%v), not %s", msg.Payload, err, want)
		}
	}
}
