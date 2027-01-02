package mpris

import (
	"context"

	"github.com/eyadsibai/rimokon/core/internal/shared/dbus"
)

// Running says whether a rimokon mpris has the media keys of this desktop.
func Running(ctx context.Context) (bool, error) {
	conn, err := dbus.Session()
	if err != nil {
		return false, err
	}
	defer conn.Close()
	owner, err := conn.NameOwner(ctx, lockName)
	return owner != "", err
}
