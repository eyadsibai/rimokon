package lg

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/ws/wstest"
)

// A TV is on that says Active, or has its screen saver up, and isn't on its way out of it. In standby it still answers, and says
// so. It's asked with the key it took lately: no other asks it anything, as that could bring up its pairing prompt.
func TestOnNow(t *testing.T) {
	for _, tc := range []struct {
		name  string
		says  map[string]any // nil: it doesn't answer
		key   time.Duration  // since when it's saved
		other string         // RIMOKON_LG_HOST
		on    device.Power
		asked []string
	}{
		{"on", map[string]any{"state": "Active"}, 0, "", device.On, []string{"register", "power"}},
		{"nothing under way", map[string]any{"state": "Active", "processing": ""}, 0, "", device.On, []string{"register", "power"}},
		{"turning off", map[string]any{"state": "Active", "processing": "Request Power Off"}, 0, "", device.Asleep, []string{"register", "power"}},
		{"its screen off", map[string]any{"state": "Screen Off"}, 0, "", device.Dark, []string{"register", "power"}},
		{"its screen saver", map[string]any{"state": "Screen Saver"}, 0, "", device.On, []string{"register", "power"}},
		{"turning off from its screen saver", map[string]any{"state": "Screen Saver", "processing": "Request Power Off"}, 0, "", device.Asleep, []string{"register", "power"}},
		{"standby", map[string]any{"state": "Active Standby"}, 0, "", device.Asleep, []string{"register", "power"}},
		{"coming on", map[string]any{"state": "Active Standby", "processing": "Request Power On"}, 0, "", device.Asleep, []string{"register", "power"}},
		{"a state nobody knows", map[string]any{"state": "Gallery"}, 0, "", "", []string{"register", "power"}},
		{"it doesn't say", map[string]any{}, 0, "", "", []string{"register", "power"}},
		{"refused", map[string]any{"returnValue": false, "errorText": "401 insufficient permissions"}, 0, "", "", []string{"register", "power"}},
		{"silent", nil, 0, "", "", []string{"register", "power"}},
		{"an old key", map[string]any{"state": "Active"}, 2 * keyFresh, "", "", nil},
		{"another TV meant", map[string]any{"state": "Active"}, 0, "192.0.2.7", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("RIMOKON_LG_HOST", tc.other)
			srv := wstest.NewTLS(t, func(c *wstest.Conn, text string) {
				var req struct{ Type, ID string }
				if json.Unmarshal([]byte(text), &req) != nil {
					return
				}
				reply := map[string]any{"type": "response", "id": req.ID, "payload": tc.says}
				if req.Type == "register" {
					reply["type"], reply["payload"] = "registered", map[string]any{"client-key": "k"}
				} else if tc.says == nil {
					return
				}
				data, _ := json.Marshal(reply)
				c.Text(string(data))
			})
			host, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
			if err != nil {
				t.Fatal(err)
			}
			conf := tvConf{name: "living", host: host}
			freshKey(t, conf, time.Now().Add(-tc.key))
			ctx, cancel := context.WithTimeout(t.Context(), 700*time.Millisecond)
			defer cancel()
			start := time.Now()
			if on := (&Driver{conf: conf, port: port}).OnNow(ctx); on != tc.on {
				t.Errorf("it says %q, not %q", on, tc.on)
			}
			if took := time.Since(start); took > 1500*time.Millisecond {
				t.Errorf("it took %v", took)
			}
			var asked []string
			for _, m := range srv.Messages() {
				if strings.Contains(m, `"register"`) {
					asked = append(asked, "register")
				} else if strings.Contains(m, "getPowerState") {
					asked = append(asked, "power")
				} else {
					asked = append(asked, m)
				}
			}
			if !slices.Equal(asked, tc.asked) {
				t.Errorf("it was asked %q", asked)
			}
		})
	}
}
