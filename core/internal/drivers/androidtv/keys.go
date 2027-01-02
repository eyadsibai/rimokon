package androidtv

import (
	"github.com/eyadsibai/rimokon/core/internal/drivers/androidtv/remotev2"
	"github.com/eyadsibai/rimokon/core/internal/shared/androidkeys"
)

// keyCode is the key a name stands for: Rimokon's name, else Android's own (androidkeys.Named).
// ok is false for a name the protocol hasn't got.
func keyCode(name string) (remotev2.KeyCode, bool) {
	code, ok := androidkeys.Named(name)
	return remotev2.KeyCode(code), ok
}
