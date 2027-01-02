package remotev2

import "testing"

// The keys that this package names are Android's.
func TestTheKeysNamedHere(t *testing.T) {
	for name, code := range map[string]KeyCode{"KEYCODE_DPAD_CENTER": KeyDpadCenter, "KEYCODE_POWER": KeyPower, "KEYCODE_VOLUME_UP": KeyVolumeUp,
		"KEYCODE_VOLUME_DOWN": KeyVolumeDown, "KEYCODE_VOLUME_MUTE": KeyVolumeMute} {
		if got, ok := Key(name); !ok || got != code {
			t.Errorf("%s is %d here, and %d in Android", name, code, got)
		}
	}
}
