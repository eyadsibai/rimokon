package castv2

import "testing"

// What a Cast device calls itself and its app goes to the terminal, the bar and the phone page.
func TestNamesArePrintable(t *testing.T) {
	const bad, want = "\x1b]0;x\x07Den\u009b2J\nTV", "]0;xDen2J TV"
	info := parseInfo(map[string]any{"device_info": map[string]any{"name": bad, "model_name": bad}})
	if info.Name != want || info.Model != want || !info.NameKnown {
		t.Errorf("%+v", info)
	}
	if info = parseInfo(map[string]any{"name": "\x1b"}); info.NameKnown {
		t.Errorf("a name of nothing printable: %+v", info)
	}
	st := parseReceiverStatus(Payload{"status": map[string]any{"applications": []any{map[string]any{"appId": "A\x1b", "displayName": bad, "statusText": bad}}}})
	if st.DisplayName != want || st.StatusText != want || st.AppID != "A\x1b" { // an ID is compared: it stays
		t.Errorf("%+v", st)
	}
}
