package castv2

import (
	"encoding/json"
	"testing"
)

func TestInventoryReceiverFieldPresence(t *testing.T) {
	st := parseReceiverStatus(Payload{"status": map[string]any{}})
	if st.VolumeKnown || st.MutedKnown || st.Level != 1 || st.Muted {
		t.Fatalf("receiver defaults presented as observed: %+v", st)
	}
	st = parseReceiverStatus(Payload{"status": map[string]any{"volume": map[string]any{"level": json.Number("0"), "muted": false}}})
	if !st.VolumeKnown || !st.MutedKnown || st.Level != 0 || st.Muted {
		t.Fatalf("real zero/false fields not observed: %+v", st)
	}
}

func TestInventoryInvalidReceiverVolume(t *testing.T) {
	for _, level := range []json.Number{"-1", "2", "1e100"} {
		st := parseReceiverStatus(Payload{"status": map[string]any{"volume": map[string]any{"level": level}}})
		if st.VolumeKnown {
			t.Errorf("invalid level %s was marked observed", level)
		}
	}
}

// Only a receiver that says so itself is known to be off. Another input isn't off, and one whose TV says
// nothing over HDMI-CEC leaves the fields out.
func TestStandbyIsOnlyWhatTheReceiverSays(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		status                map[string]any
		standby, inactive, on bool
	}{
		{"says nothing", map[string]any{}, false, false, false},
		{"on", map[string]any{"isStandBy": false, "isActiveInput": true}, false, false, true},
		{"on another input", map[string]any{"isStandBy": false, "isActiveInput": false}, false, true, true},
		{"another input alone", map[string]any{"isActiveInput": false}, false, true, false},
		{"off", map[string]any{"isStandBy": true, "isActiveInput": false}, true, true, false},
		{"off alone", map[string]any{"isStandBy": true}, true, true, false},
		{"null", map[string]any{"isStandBy": nil, "isActiveInput": nil}, false, false, false},
		{"a word", map[string]any{"isStandBy": "true"}, false, false, false},
		{"a number", map[string]any{"isStandBy": json.Number("1")}, false, false, false},
	} {
		if st := parseReceiverStatus(Payload{"status": tc.status}); st.Standby != tc.standby || st.Inactive != tc.inactive || st.On != tc.on {
			t.Errorf("%s: standby %v, inactive %v, on %v", tc.name, st.Standby, st.Inactive, st.On)
		}
	}
	if st := parseReceiverStatus(Payload{}); st.Standby || st.Inactive || st.On {
		t.Errorf("no status: %+v", st)
	}
}
