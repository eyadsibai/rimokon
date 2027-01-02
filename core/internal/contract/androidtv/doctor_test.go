//go:build linux || darwin

package androidtv

import (
	"encoding/json"
	"testing"
)

// A TV that's paired and on has nothing to fix, as the checks for volunteers want (#82).
func TestDoctor_ATVThatWorks(t *testing.T) {
	h := newTV(t)
	h.Rimokon("status").Want(0, status, "")
	r := h.Rimokon("doctor", "--json")
	var got struct {
		OK     bool
		Checks []struct{ Group, Status, Title, Detail string }
	}
	if err := json.Unmarshal([]byte(r.Out), &got); r.Code != 0 || err != nil {
		t.Fatalf("doctor: %d %q %q (%v)", r.Code, r.Out, r.Err, err)
	}
	ofTV := map[string]string{}
	for _, c := range got.Checks {
		if c.Group == "tv living" {
			ofTV[c.Title] = c.Status
		}
		if c.Status == "fail" {
			t.Errorf("%s: %s: %s", c.Group, c.Title, c.Detail)
		}
	}
	if !got.OK || ofTV["paired"] != "ok" || ofTV["answers"] != "ok" {
		t.Errorf("doctor: ok %v, and for the TV %v", got.OK, ofTV)
	}
	h.wantKeys()
}
