package remotev2

import "github.com/eyadsibai/rimokon/core/internal/shared/androidkeys"

// KeyCode is a key of the remote protocol (RemoteKeyCode in remotemessage.proto).
type KeyCode int

// Direction is how a key is pressed (RemoteDirection).
type Direction int

// The directions. A press is Short; a long press is StartLong, then EndLong.
const (
	StartLong Direction = 1
	EndLong   Direction = 2
	Short     Direction = 3
)

// The keys this package itself needs by name.
const (
	KeyDpadCenter KeyCode = 23
	KeyPower      KeyCode = 26
	KeyVolumeUp   KeyCode = 24
	KeyVolumeDown KeyCode = 25
	KeySearch     KeyCode = 84
	KeyVolumeMute KeyCode = 164
)

// Key is the key a name stands for (androidkeys.Code): the protocol has Android's own keys, as
// androidtvremote2's send_key_command reads them.
func Key(name string) (KeyCode, bool) {
	code, ok := androidkeys.Code(name)
	return KeyCode(code), ok
}

// KeyNames is every key name the protocol has, KEYCODE_ prefix and all.
func KeyNames() []string { return androidkeys.Names() }
