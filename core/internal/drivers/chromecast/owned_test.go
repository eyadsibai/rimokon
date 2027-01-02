package chromecast

import "testing"

// A video that the device hasn't taken is nil to whoever sent it. That's how they know: the error alone doesn't say it,
// as the command may have been ended just as the device took the video (#772).
func TestNoOwnedVideoAfterARefusal(t *testing.T) {
	d, _ := fakeDevice(t)
	set(d, func() { d.LoadType = "LOAD_FAILED" })
	s, _, err := connectCast(t.Context(), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, err := s.LoadScreenVideo(t.Context(), "http://h/a", "White"); v != nil || err == nil {
		t.Errorf("%#v, %v", v, err)
	}
}
