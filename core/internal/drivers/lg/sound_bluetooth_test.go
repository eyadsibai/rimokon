package lg

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wstest"
)

type says = map[string]any

// soundTV is a TV that says this of its power and has this app on screen, and the apps that it's told to open.
func soundTV(t *testing.T, power says, app string) (*session, <-chan string) {
	t.Helper()
	opened := make(chan string, 8)
	srv := wstest.New(t, func(c *wstest.Conn, text string) {
		var req struct {
			ID, URI string
			Payload struct{ ID string }
		}
		json.Unmarshal([]byte(text), &req)
		payload := power
		switch req.URI {
		case "ssap://com.webos.applicationManager/getForegroundAppInfo":
			payload = says{"returnValue": true, "appId": app}
		case "ssap://system.launcher/launch":
			app = req.Payload.ID
			opened <- app
			payload = says{"returnValue": true}
		}
		reply, _ := json.Marshal(says{"id": req.ID, "type": "response", "payload": payload})
		c.Text(string(reply))
	})
	conn, err := ws.Dial(t.Context(), srv.WSURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Abort)
	tv := &TV{host: "127.0.0.1", ws: conn, pending: map[string]chan message{}, events: make(chan message, 8), done: make(chan struct{})}
	go tv.read()
	return &session{tv: tv}, opened
}

// Sound Share is opened on a TV that's on, also with its picture off. One that's in standby, or on its way
// there, isn't on, and one that doesn't say is taken for on.
func TestBluetoothShown(t *testing.T) {
	for _, tc := range []struct {
		name  string
		power says
		app   string
		shown bool
		off   bool
	}{
		{"on", says{"state": "Active", "processing": ""}, "netflix", false, false},
		{"shown already", says{"state": "Active"}, apps.SoundShare, true, false},
		{"its picture off", says{"state": "Screen Off"}, "netflix", false, false},
		{"standby", says{"state": "Active Standby"}, "netflix", false, true},
		{"turning off", says{"state": "Active", "processing": "Request Power Off"}, apps.SoundShare, false, true},
		{"it doesn't say", says{}, "netflix", false, false},
		{"refused", says{"returnValue": false, "errorText": "401 insufficient permissions"}, "netflix", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := soundTV(t, tc.power, tc.app)
			shown, now, err := s.BluetoothShown(t.Context())
			if tc.off != errors.Is(err, device.ErrOff) || err != nil && !tc.off {
				t.Fatalf("it says %v", err)
			}
			if !tc.off && (shown != tc.shown || now != tc.app) {
				t.Errorf("shown: %v, %q", shown, now)
			}
		})
	}
}

// A TV goes back to what it showed, unless somebody has chosen something else or turned it off. One in standby
// may still name what it showed last.
func TestLeaveBluetooth(t *testing.T) {
	for _, tc := range []struct {
		name, power, app string
		opens            []string
	}{
		{"on", "Active", apps.SoundShare, []string{"netflix"}},
		{"something else on it", "Active", "youtube.leanback.v4", nil},
		{"in standby", "Active Standby", apps.SoundShare, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, opened := soundTV(t, says{"state": tc.power}, tc.app)
			if err := s.LeaveBluetooth(t.Context(), "netflix"); err != nil {
				t.Fatal(err)
			}
			var opens []string
			for len(opened) > 0 {
				opens = append(opens, <-opened)
			}
			if !slices.Equal(opens, tc.opens) {
				t.Errorf("it was told to open %q", opens)
			}
		})
	}
}
